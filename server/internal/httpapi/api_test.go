package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestStatusWriter_ImplementsHijacker(t *testing.T) {
	var hijacked bool
	base := &hijackRecorder{hijacked: &hijacked}
	sw := &statusWriter{ResponseWriter: base, status: http.StatusOK}
	var h http.Hijacker = sw
	_, _, err := h.Hijack()
	if err != nil {
		t.Fatalf("Hijack: %v", err)
	}
	if !hijacked {
		t.Fatal("Hijack não delegou ao ResponseWriter")
	}
}

type hijackRecorder struct {
	*httptest.ResponseRecorder
	hijacked *bool
}

func (h *hijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	*h.hijacked = true
	return nil, nil, nil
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

func TestRateLimiter_SlidingWindowAndRetryAfter(t *testing.T) {
	lim := newRateLimiter(2, time.Minute)
	now := time.Unix(100, 0)

	ok, _ := lim.check("1.2.3.4", now)
	if !ok {
		t.Fatal("first request should pass")
	}
	ok, _ = lim.check("1.2.3.4", now.Add(10*time.Second))
	if !ok {
		t.Fatal("second request should pass")
	}
	ok, retryAfter := lim.check("1.2.3.4", now.Add(20*time.Second))
	if ok || retryAfter != 40 {
		t.Fatalf("third request should be blocked with retryAfter=40, got ok=%v retryAfter=%d", ok, retryAfter)
	}

	ok, _ = lim.check("1.2.3.4", now.Add(61*time.Second))
	if !ok {
		t.Fatal("request after window slide should pass")
	}
}

func TestRateLimitHandler_ReturnsRetryAfter(t *testing.T) {
	api := New(slog.Default(), fakeReady{}, nil, nil)
	api.rateLimiter = newRateLimiter(1, time.Minute)

	req1 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req1.RemoteAddr = "10.0.0.1:12345"
	rec1 := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("status=%d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req2.RemoteAddr = "10.0.0.1:12345"
	rec2 := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	retryAfter := rec2.Header().Get("Retry-After")
	if retryAfter == "" {
		t.Fatal("missing Retry-After")
	}
	secs, err := strconv.Atoi(retryAfter)
	if err != nil || secs < 1 || secs > 60 {
		t.Fatalf("retry-after=%q err=%v", retryAfter, err)
	}
	if !strings.Contains(rec2.Body.String(), "RATE_LIMITED") {
		t.Fatalf("body=%s", rec2.Body.String())
	}
}

func TestMetricsEndpoint_ExposesRateLimitCounters(t *testing.T) {
	api := New(slog.Default(), fakeReady{}, nil, nil)
	api.rateLimiter = newRateLimiter(1, time.Minute)

	okReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	okReq.RemoteAddr = "10.0.0.2:1111"
	okRec := httptest.NewRecorder()
	api.Routes().ServeHTTP(okRec, okReq)

	blockedReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	blockedReq.RemoteAddr = "10.0.0.2:1111"
	blockedRec := httptest.NewRecorder()
	api.Routes().ServeHTTP(blockedRec, blockedReq)

	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.RemoteAddr = "10.0.0.9:2222"
	rec := httptest.NewRecorder()
	api.Routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"vokko_http_rate_limit_requests_total{result=\"allowed\"} 2",
		"vokko_http_rate_limit_requests_total{result=\"rejected\"} 1",
		"vokko_http_rate_limit_active_clients 2",
		"vokko_http_rate_limit_window_seconds 60",
		"vokko_http_rate_limit_limit 1",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in metrics:\n%s", want, body)
		}
	}
}
