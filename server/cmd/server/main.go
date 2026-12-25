package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Dev-Moura/vokko/server/internal/config"
	"github.com/Dev-Moura/vokko/server/internal/httpapi"
	"github.com/Dev-Moura/vokko/server/internal/room"
	"github.com/Dev-Moura/vokko/server/internal/store"
	"github.com/Dev-Moura/vokko/server/internal/voice"
	"github.com/Dev-Moura/vokko/server/internal/ws"
)

func main() {
	logger := newLogger(slog.LevelInfo)
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("falha ao iniciar servidor", "err", err)
		os.Exit(1)
	}
}

func newLogger(level slog.Level) *slog.Logger {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	return httpapi.RedactSlog(logger, "password", "token", "session_id")
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger = newLogger(parseLevel(cfg.LogLevel))
	slog.SetDefault(logger)

	db, err := store.Open(cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()

	roomSvc := room.New(cfg, db)
	hub := ws.NewHub(logger)
	api := httpapi.New(logger, db, roomSvc, hub)
	voiceSvc, err := voice.NewServer(logger, voice.Config{Port: cfg.VoiceUDPPort, CertFile: cfg.TLSCertFile, KeyFile: cfg.TLSKeyFile, MaxParticipants: cfg.MaxParticipants}, roomSvc)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() {
		logger.Info("servidor iniciando",
			"addr", cfg.ListenAddr,
			"room", cfg.RoomName,
			"voice_udp_port", cfg.VoiceUDPPort,
			"max_participants", cfg.MaxParticipants,
		)
		errCh <- srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	}()
	go func() {
		errCh <- voiceSvc.ListenAndServe()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	var runErr error
	select {
	case sig := <-stop:
		logger.Info("sinal recebido, encerrando", "signal", sig.String())
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, voice.ErrServerClosed) {
			runErr = err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return err
	}
	if err := voiceSvc.Close(); err != nil {
		return err
	}
	if runErr != nil {
		return runErr
	}
	logger.Info("servidor encerrado")
	return nil
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
