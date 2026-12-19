package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	RoomName        string
	RoomPassword    string
	HostPassword    string
	JWTSecret       string
	DatabaseURL     string
	ListenAddr      string
	VoiceUDPPort    int
	MaxParticipants int
	TLSCertFile     string
	TLSKeyFile      string
	LogLevel        string
}

func Load() (Config, error) {
	cfg := Config{
		RoomName:        os.Getenv("ROOM_NAME"),
		RoomPassword:    os.Getenv("ROOM_PASSWORD"),
		HostPassword:    os.Getenv("HOST_PASSWORD"),
		JWTSecret:       os.Getenv("JWT_SECRET"),
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		ListenAddr:      envOr("LISTEN_ADDR", "0.0.0.0:8443"),
		VoiceUDPPort:    envInt("VOICE_UDP_PORT", 8444),
		MaxParticipants: envInt("MAX_PARTICIPANTS", 10),
		TLSCertFile:     os.Getenv("TLS_CERT_FILE"),
		TLSKeyFile:      os.Getenv("TLS_KEY_FILE"),
		LogLevel:        envOr("LOG_LEVEL", "info"),
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	var errs []error
	if c.RoomName == "" {
		errs = append(errs, errors.New("ROOM_NAME é obrigatório"))
	}
	if c.RoomPassword == "" {
		errs = append(errs, errors.New("ROOM_PASSWORD é obrigatório"))
	}
	if c.HostPassword == "" {
		errs = append(errs, errors.New("HOST_PASSWORD é obrigatório"))
	}
	if c.RoomPassword != "" && c.HostPassword != "" && c.RoomPassword == c.HostPassword {
		errs = append(errs, errors.New("ROOM_PASSWORD e HOST_PASSWORD devem ser diferentes"))
	}
	if c.JWTSecret == "" {
		errs = append(errs, errors.New("JWT_SECRET é obrigatório"))
	}
	if len(c.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET deve ter pelo menos 32 caracteres"))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL é obrigatório"))
	}
	if c.TLSCertFile == "" {
		errs = append(errs, errors.New("TLS_CERT_FILE é obrigatório"))
	}
	if c.TLSKeyFile == "" {
		errs = append(errs, errors.New("TLS_KEY_FILE é obrigatório"))
	}
	if c.VoiceUDPPort < 1 || c.VoiceUDPPort > 65535 {
		errs = append(errs, fmt.Errorf("VOICE_UDP_PORT inválida: %d", c.VoiceUDPPort))
	}
	if c.MaxParticipants < 2 || c.MaxParticipants > 10 {
		errs = append(errs, fmt.Errorf("MAX_PARTICIPANTS deve estar entre 2 e 10: %d", c.MaxParticipants))
	}
	return errors.Join(errs...)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
