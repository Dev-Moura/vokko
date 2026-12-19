package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"log/slog"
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
