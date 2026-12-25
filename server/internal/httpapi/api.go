package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Dev-Moura/vokko/server/internal/auth"
	"github.com/Dev-Moura/vokko/server/internal/room"
	"github.com/Dev-Moura/vokko/server/internal/store"
	"github.com/Dev-Moura/vokko/server/internal/ws"
	"github.com/google/uuid"
)

type ReadinessChecker interface {
	Ping(ctx context.Context) error
}

// rateLimiter aplica janela deslizante por IP e expõe contadores para /metrics.
type rateLimiter struct {
	mu       sync.Mutex
	requests map[string][]time.Time
	limit    int
	window   time.Duration
	allowed  atomic.Uint64
	rejected atomic.Uint64
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{requests: make(map[string][]time.Time), limit: limit, window: window}
}

func (rl *rateLimiter) check(ip string, now time.Time) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := now.Add(-rl.window)
	if len(rl.requests) > 256 {
		for k, v := range rl.requests {
			if k == ip {
				continue
			}
			n := 0
			for _, ts := range v {
				if ts.After(cutoff) {
					v[n] = ts
					n++
				}
			}
			if n == 0 {
				delete(rl.requests, k)
			} else {
				rl.requests[k] = v[:n]
			}
		}
	}

	times := rl.requests[ip]
	kept := times[:0]
	for _, ts := range times {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		delete(rl.requests, ip)
	} else {
		rl.requests[ip] = kept
	}
	if len(kept) >= rl.limit {
		rl.rejected.Add(1)
		retryAfter := int(rl.window.Seconds())
		if len(kept) > 0 {
			oldest := kept[0]
			wait := rl.window - now.Sub(oldest)
			if wait > 0 {
				retryAfter = int((wait + time.Second - 1) / time.Second)
			}
		}
		if retryAfter < 1 {
			retryAfter = 1
		}
		return false, retryAfter
	}
	rl.requests[ip] = append(kept, now)
	rl.allowed.Add(1)
	return true, 0
}

func (rl *rateLimiter) snapshot() (allowed, rejected uint64, activeClients int) {
	rl.mu.Lock()
	activeClients = len(rl.requests)
	rl.mu.Unlock()
	return rl.allowed.Load(), rl.rejected.Load(), activeClients
}

func withRateLimit(lim *rateLimiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		ok, retryAfter := lim.check(ip, time.Now())
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Muitas requisições. Tente novamente em instantes.")
			return
		}
		next(w, r)
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

type API struct {
	log         *slog.Logger
	ready       ReadinessChecker
	room        *room.Service
	hub         *ws.Hub
	rateLimiter *rateLimiter
}

func New(log *slog.Logger, ready ReadinessChecker, roomSvc *room.Service, hub *ws.Hub) *API {
	return &API{log: log, ready: ready, room: roomSvc, hub: hub, rateLimiter: newRateLimiter(60, time.Minute)}
}

// rateLimitHandler retorna um http.HandlerFunc que aplica rate limiting ao handler recebido.
func (a *API) rateLimitHandler(next http.HandlerFunc) http.HandlerFunc {
	return withRateLimit(a.rateLimiter, next)
}

func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.rateLimitHandler(a.handleHealthz))
	mux.HandleFunc("GET /readyz", a.rateLimitHandler(a.handleReadyz))
	mux.HandleFunc("GET /api/v1/health", a.rateLimitHandler(a.handleHealthz))
	mux.HandleFunc("GET /metrics", a.rateLimitHandler(a.handleMetrics))
	mux.HandleFunc("POST /api/v1/auth/host", a.rateLimitHandler(a.handleAuthHost))
	mux.HandleFunc("POST /api/v1/room/join", a.rateLimitHandler(a.handleJoin))
	mux.HandleFunc("GET /api/v1/room/requests", a.rateLimitHandler(a.auth(a.handleListRequests, auth.RoleHost)))
	mux.HandleFunc("POST /api/v1/room/requests/{id}/approve", a.rateLimitHandler(a.auth(a.handleApprove, auth.RoleHost)))
	mux.HandleFunc("POST /api/v1/room/requests/{id}/deny", a.rateLimitHandler(a.auth(a.handleDeny, auth.RoleHost)))
	mux.HandleFunc("POST /api/v1/room/invites", a.rateLimitHandler(a.auth(a.handleCreateInvite, auth.RoleHost)))
	mux.HandleFunc("GET /api/v1/room", a.rateLimitHandler(a.auth(a.handleRoomState, auth.RoleHost, auth.RoleParticipant, auth.RolePending)))
	mux.HandleFunc("GET /api/v1/ws", a.rateLimitHandler(a.handleWS))
	mux.HandleFunc("POST /api/v1/session/leave", a.rateLimitHandler(a.handleLeave))
	return a.withLogging(mux)
}

type statusResponse struct {
	Status string `json:"status"`
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (a *API) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, statusResponse{Status: "ok"})
}

func (a *API) handleMetrics(w http.ResponseWriter, r *http.Request) {
	allowed, rejected, activeClients := a.rateLimiter.snapshot()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	lines := []string{
		"# HELP vokko_http_rate_limit_requests_total Requests evaluated by the in-memory HTTP rate limiter.",
		"# TYPE vokko_http_rate_limit_requests_total counter",
		fmt.Sprintf("vokko_http_rate_limit_requests_total{result=\"allowed\"} %d", allowed),
		fmt.Sprintf("vokko_http_rate_limit_requests_total{result=\"rejected\"} %d", rejected),
		"# HELP vokko_http_rate_limit_active_clients Number of client IPs currently tracked by the rate limiter.",
		"# TYPE vokko_http_rate_limit_active_clients gauge",
		fmt.Sprintf("vokko_http_rate_limit_active_clients %d", activeClients),
		"# HELP vokko_http_rate_limit_window_seconds Rate limiter sliding window size in seconds.",
		"# TYPE vokko_http_rate_limit_window_seconds gauge",
		fmt.Sprintf("vokko_http_rate_limit_window_seconds %d", int(a.rateLimiter.window.Seconds())),
		"# HELP vokko_http_rate_limit_limit Requests allowed per IP within the sliding window.",
		"# TYPE vokko_http_rate_limit_limit gauge",
		fmt.Sprintf("vokko_http_rate_limit_limit %d", a.rateLimiter.limit),
	}
	_, _ = fmt.Fprintln(w, strings.Join(lines, "\n"))
}

func (a *API) handleLeave(w http.ResponseWriter, r *http.Request) {
	sessionIDStr := r.URL.Query().Get("session_id")
	sid, err := uuid.Parse(sessionIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SESSION", "ID de sessão inválido.")
		return
	}
	if err := a.room.Store().RevokeSession(r.Context(), sid); err != nil {
		a.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "revogado"})
}

func (a *API) handleReadyz(w http.ResponseWriter, r *http.Request) {
	if a.ready == nil {
		writeError(w, http.StatusServiceUnavailable, "NOT_READY", "Dependências não inicializadas.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.ready.Ping(ctx); err != nil {
		a.log.Warn("readyz falhou", "err", err)
		writeError(w, http.StatusServiceUnavailable, "NOT_READY", "Banco de dados indisponível.")
		return
	}
	writeJSON(w, http.StatusOK, statusResponse{Status: "ready"})
}

func (a *API) handleAuthHost(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RoomName      string `json:"room_name"`
		HostPassword  string `json:"host_password"`
		DisplayName   string `json:"display_name"`
		ClientVersion string `json:"client_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "JSON inválido.")
		return
	}
	res, err := a.room.AuthenticateHost(r.Context(), req.RoomName, req.HostPassword, req.DisplayName, req.ClientVersion)
	if err != nil {
		a.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RoomName      string `json:"room_name"`
		RoomPassword  string `json:"room_password"`
		DisplayName   string `json:"display_name"`
		InviteCode    string `json:"invite_code"`
		ClientVersion string `json:"client_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "JSON inválido.")
		return
	}
	res, err := a.room.Join(r.Context(), req.RoomName, req.RoomPassword, req.DisplayName, req.InviteCode, req.ClientVersion)
	if err != nil {
		a.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *API) handleListRequests(w http.ResponseWriter, r *http.Request, _ *auth.Claims) {
	items, err := a.room.Store().ListPendingJoinRequests(r.Context(), a.room.Config().RoomName)
	if err != nil {
		a.log.Error("list requests", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro interno.")
		return
	}
	type item struct {
		JoinRequestID string    `json:"join_request_id"`
		DisplayName   string    `json:"display_name"`
		RequestedAt   time.Time `json:"requested_at"`
		Status        string    `json:"status"`
		InviteUsed    bool      `json:"invite_used"`
	}
	out := make([]item, 0, len(items))
	for _, jr := range items {
		out = append(out, item{JoinRequestID: jr.JoinRequestID.String(), DisplayName: jr.DisplayName, RequestedAt: jr.RequestedAt, Status: jr.Status, InviteUsed: jr.InviteID != nil})
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": out})
}

func (a *API) handleApprove(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	hostID, err := uuid.Parse(claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token inválido.")
		return
	}
	reqID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "ID inválido.")
		return
	}
	jr, voiceInfo, err := a.room.Approve(r.Context(), hostID, reqID)
	if err != nil {
		a.writeDomainError(w, err)
		return
	}
	if a.hub != nil {
		a.hub.SendTo(jr.SessionID, ws.Event{V: 1, Type: "join.approved", EventID: uuid.NewString(), TS: time.Now().UTC().Format(time.RFC3339), Payload: map[string]any{"join_request_id": jr.JoinRequestID, "status": jr.Status, "voice": voiceInfo}})
		a.hub.Broadcast(ws.Event{V: 1, Type: "participant.joined", EventID: uuid.NewString(), TS: time.Now().UTC().Format(time.RFC3339), Payload: map[string]any{"session_id": jr.SessionID, "display_name": jr.DisplayName, "role": "participant"}})
	}
	writeJSON(w, http.StatusOK, map[string]any{"join_request_id": jr.JoinRequestID, "status": jr.Status, "participant_session_id": jr.SessionID, "voice": voiceInfo})
}

func (a *API) handleDeny(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	hostID, err := uuid.Parse(claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token inválido.")
		return
	}
	reqID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "ID inválido.")
		return
	}
	jr, err := a.room.Deny(r.Context(), hostID, reqID)
	if err != nil {
		a.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"join_request_id": jr.JoinRequestID, "status": jr.Status})
}

func (a *API) handleCreateInvite(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	hostID, err := uuid.Parse(claims.Subject)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token inválido.")
		return
	}
	var req struct {
		ExpiresInSeconds int    `json:"expires_in_seconds"`
		MaxUses          int    `json:"max_uses"`
		Note             string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	out, err := a.room.CreateInvite(r.Context(), hostID, req.MaxUses, req.ExpiresInSeconds, req.Note)
	if err != nil {
		a.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (a *API) handleRoomState(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	info := a.room.RoomInfo()
	if claims.Role == auth.RolePending {
		writeJSON(w, http.StatusOK, map[string]any{"room": map[string]any{"name": info.Name, "max_participants": info.MaxParticipants}})
		return
	}
	// MVP: contagem ativa via DB; lista detalhada fica para WS/estado em memória (próximo PR).
	count, err := a.room.Store().CountActiveParticipants(r.Context(), info.Name)
	if err != nil {
		a.log.Error("room state", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro interno.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"room": map[string]any{"name": info.Name, "max_participants": info.MaxParticipants, "participant_count": count}})
}

func (a *API) auth(next func(http.ResponseWriter, *http.Request, *auth.Claims), roles ...auth.Role) http.HandlerFunc {
	allowed := map[auth.Role]bool{}
	for _, r := range roles {
		allowed[r] = true
	}
	return func(w http.ResponseWriter, r *http.Request) {
		claims, err := a.claimsFromRequest(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token ausente ou inválido.")
			return
		}
		if !allowed[claims.Role] {
			writeError(w, http.StatusForbidden, "FORBIDDEN", "Sem permissão.")
			return
		}
		next(w, r, claims)
	}
}

func (a *API) claimsFromRequest(r *http.Request) (*auth.Claims, error) {
	h := r.Header.Get("Authorization")
	tok := ""
	if strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	} else {
		tok = r.URL.Query().Get("token")
	}
	if tok == "" {
		return nil, errors.New("missing token")
	}
	return a.room.ParseToken(tok)
}

func (a *API) handleWS(w http.ResponseWriter, r *http.Request) {
	claims, err := a.claimsFromRequest(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Token ausente ou inválido.")
		return
	}
	if a.hub == nil {
		writeError(w, http.StatusServiceUnavailable, "NOT_READY", "WS indisponível.")
		return
	}
	a.hub.ServeHTTP(w, r, claims)
}

func (a *API) writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, room.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Credenciais inválidas.")
	case errors.Is(err, room.ErrRoomFull):
		writeError(w, http.StatusConflict, "ROOM_FULL", "A sala atingiu o limite de participantes.")
	case errors.Is(err, room.ErrNameInUse):
		writeError(w, http.StatusConflict, "NAME_IN_USE", "Nome já em uso na sala.")
	case errors.Is(err, room.ErrInviteInvalid):
		writeError(w, http.StatusGone, "GONE", "Convite inválido ou expirado.")
	case errors.Is(err, room.ErrNotFound), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Recurso não encontrado.")
	default:
		if err != nil && err.Error() == "request not pending" {
			writeError(w, http.StatusConflict, "CONFLICT", "Pedido não está pendente.")
			return
		}
		a.log.Error("erro interno", "err", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Erro interno.")
	}
}

func (a *API) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		a.log.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status, "dur_ms", time.Since(start).Milliseconds(), "remote", r.RemoteAddr)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hijacker.Hijack()
}

func (w *statusWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	var env errorEnvelope
	env.Error.Code = code
	env.Error.Message = message
	writeJSON(w, status, env)
}

// RedactSlog remove campos sensíveis de um registro slog.
func RedactSlog(logger *slog.Logger, keys ...string) *slog.Logger {
	keysMap := make(map[string]bool, len(keys))
	for _, k := range keys {
		keysMap[k] = true
	}
	return slog.New(&RedactHandler{handler: logger.Handler(), keys: keysMap})
}

type RedactHandler struct {
	handler slog.Handler
	keys    map[string]bool
}

func (h *RedactHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.handler.Enabled(ctx, level)
}

func (h *RedactHandler) Handle(ctx context.Context, r slog.Record) error {
	newR := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(attr slog.Attr) bool {
		if filtered := h.filterAttr(attr); filtered.Key != "" {
			newR.AddAttrs(filtered)
		}
		return true
	})
	return h.handler.Handle(ctx, newR)
}

func (h *RedactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	filtered := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		if a := h.filterAttr(attr); a.Key != "" {
			filtered = append(filtered, a)
		}
	}
	return &RedactHandler{handler: h.handler.WithAttrs(filtered), keys: h.keys}
}

func (h *RedactHandler) WithGroup(name string) slog.Handler {
	return &RedactHandler{handler: h.handler.WithGroup(name), keys: h.keys}
}

func (h *RedactHandler) filterAttr(attr slog.Attr) slog.Attr {
	if h.keys[attr.Key] {
		return slog.Attr{}
	}
	if attr.Value.Kind() == slog.KindGroup {
		attrs := make([]slog.Attr, 0, len(attr.Value.Group()))
		for _, child := range attr.Value.Group() {
			if a := h.filterAttr(child); a.Key != "" {
				attrs = append(attrs, a)
			}
		}
		return slog.Attr{Key: attr.Key, Value: slog.GroupValue(attrs...)}
	}
	return attr
}
