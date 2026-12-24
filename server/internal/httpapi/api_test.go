package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeReady struct{ err error }

func (f fakeReady) Ping(context.Context) error { return f.err }

func TestHealthz(t *testing.T) {
	api := New(slog.Default(), fakeReady{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestReadyz_NotReady(t *testing.T) {
	api := New(slog.Default(), fakeReady{err: errors.New("db down")}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "NOT_READY") {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func TestReadyz_OK(t *testing.T) {
	api := New(slog.Default(), fakeReady{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
}

func TestRedactSlog(t *testing.T) {
	var buf bytes.Buffer
	base := slog.New(slog.NewJSONHandler(&buf, nil))
	logger := RedactSlog(base, "password", "token", "session_id")

	logger.Info("login", "user", "alice", "password", "secret", "session_id", "s-1")
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if entry["msg"] != "login" || entry["user"] != "alice" {
		t.Fatalf("entry=%v", entry)
	}
	for _, key := range []string{"password", "token", "session_id"} {
		if _, ok := entry[key]; ok {
			t.Fatalf("campo sensível %q vazou: %v", key, entry)
		}
	}
}

func TestRedactSlog_WithAttrsAndGroup(t *testing.T) {
	var buf bytes.Buffer
	base := slog.New(slog.NewJSONHandler(&buf, nil))
	logger := RedactSlog(base, "password", "token", "session_id").
		With("component", "http", "token", "attached").
		WithGroup("auth")

	logger.Info("request", "password", "secret", "user", "bob", slog.Group("meta", "token", "nested", "ip", "127.0.0.1"))
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if entry["component"] != "http" {
		t.Fatalf("WithAttrs não preservou atributo não sensível: %v", entry)
	}
	auth, ok := entry["auth"].(map[string]any)
	if !ok {
		t.Fatalf("WithGroup não aplicou grupo: %v", entry)
	}
	if auth["user"] != "bob" {
		t.Fatalf("atributos do grupo ausentes: %v", auth)
	}
	meta, ok := auth["meta"].(map[string]any)
	if !ok || meta["ip"] != "127.0.0.1" {
		t.Fatalf("grupo aninhado ausente: %v", auth)
	}
	for _, key := range []string{"password", "token", "session_id"} {
		if _, ok := entry[key]; ok {
			t.Fatalf("campo sensível %q vazou no nível raiz: %v", key, entry)
		}
		if _, ok := auth[key]; ok {
			t.Fatalf("campo sensível %q vazou no grupo: %v", key, auth)
		}
		if _, ok := meta[key]; ok {
			t.Fatalf("campo sensível %q vazou no grupo aninhado: %v", key, meta)
		}
	}
}
