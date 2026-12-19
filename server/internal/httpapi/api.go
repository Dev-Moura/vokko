package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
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

type API struct {
	log   *slog.Logger
	ready ReadinessChecker
	room  *room.Service
	hub   *ws.Hub
}

func New(log *slog.Logger, ready ReadinessChecker, roomSvc *room.Service, hub *ws.Hub) *API {
	return &API{log: log, ready: ready, room: roomSvc, hub: hub}
}

func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /readyz", a.handleReadyz)
	mux.HandleFunc("GET /api/v1/health", a.handleHealthz)
	mux.HandleFunc("POST /api/v1/auth/host", a.handleAuthHost)
	mux.HandleFunc("POST /api/v1/room/join", a.handleJoin)
	mux.HandleFunc("GET /api/v1/room/requests", a.auth(a.handleListRequests, auth.RoleHost))
	mux.HandleFunc("POST /api/v1/room/requests/{id}/approve", a.auth(a.handleApprove, auth.RoleHost))
	mux.HandleFunc("POST /api/v1/room/requests/{id}/deny", a.auth(a.handleDeny, auth.RoleHost))
	mux.HandleFunc("POST /api/v1/room/invites", a.auth(a.handleCreateInvite, auth.RoleHost))
	mux.HandleFunc("GET /api/v1/room", a.auth(a.handleRoomState, auth.RoleHost, auth.RoleParticipant, auth.RolePending))
	mux.HandleFunc("GET /api/v1/ws", a.handleWS)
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
