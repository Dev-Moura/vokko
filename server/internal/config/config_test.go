package config

import "testing"

func TestLoad_RequiresFields(t *testing.T) {
	t.Setenv("ROOM_NAME", "")
	t.Setenv("ROOM_PASSWORD", "")
	t.Setenv("HOST_PASSWORD", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("TLS_CERT_FILE", "")
	t.Setenv("TLS_KEY_FILE", "")
	if _, err := Load(); err == nil {
		t.Fatalf("esperava erro quando campos obrigatórios ausentes")
	}
}

func TestLoad_RejectsSamePasswords(t *testing.T) {
	t.Setenv("ROOM_NAME", "sala")
	t.Setenv("ROOM_PASSWORD", "same")
	t.Setenv("HOST_PASSWORD", "same")
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("TLS_CERT_FILE", "cert.pem")
	t.Setenv("TLS_KEY_FILE", "key.pem")
	if _, err := Load(); err == nil {
		t.Fatalf("esperava erro quando senhas são iguais")
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("ROOM_NAME", "sala")
	t.Setenv("ROOM_PASSWORD", "room")
	t.Setenv("HOST_PASSWORD", "host")
	t.Setenv("DATABASE_URL", "postgres://localhost/db")
	t.Setenv("TLS_CERT_FILE", "cert.pem")
	t.Setenv("TLS_KEY_FILE", "key.pem")
	t.Setenv("LISTEN_ADDR", "")
	t.Setenv("VOICE_UDP_PORT", "")
	t.Setenv("MAX_PARTICIPANTS", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if cfg.ListenAddr != "0.0.0.0:8443" || cfg.VoiceUDPPort != 8444 || cfg.MaxParticipants != 10 {
		t.Fatalf("defaults inesperados: %+v", cfg)
	}
}
