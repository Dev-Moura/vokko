package main

import (
	"log/slog"
	"os"

	"github.com/Dev-Moura/vokko/server/internal/config"
	"github.com/Dev-Moura/vokko/server/internal/store"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	dbURL := os.Getenv("DATABASE_URL")
	migrationsPath := os.Getenv("MIGRATIONS_PATH")
	if migrationsPath == "" {
		migrationsPath = "migrations"
	}
	if dbURL == "" {
		cfg, err := config.Load()
		if err != nil {
			logger.Error("config inválida", "err", err)
			os.Exit(1)
		}
		dbURL = cfg.DatabaseURL
	}
	db, err := store.Open(dbURL)
	if err != nil {
		logger.Error("erro ao abrir banco", "err", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := store.MigrateUp(db.DB(), migrationsPath); err != nil {
		logger.Error("erro ao aplicar migrações", "err", err)
		os.Exit(1)
	}
	logger.Info("migrações aplicadas", "path", migrationsPath)
}
