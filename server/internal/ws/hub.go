package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Dev-Moura/vokko/server/internal/auth"
	"github.com/coder/websocket"
	"github.com/google/uuid"
)

type Event struct {
	V       int            `json:"v"`
	Type    string         `json:"type"`
	EventID string         `json:"event_id"`
	TS      string         `json:"ts"`
	Payload map[string]any `json:"payload"`
}

type Client struct {
	conn      *websocket.Conn
	sessionID uuid.UUID
	role      auth.Role
	name      string
}

type Hub struct {
	log   *slog.Logger
	mu    sync.RWMutex
	conns map[uuid.UUID]*Client
}

func NewHub(log *slog.Logger) *Hub { return &Hub{log: log, conns: map[uuid.UUID]*Client{}} }

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request, claims *auth.Claims) {
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		h.log.Warn("ws accept", "err", err)
		return
	}
	sid, err := uuid.Parse(claims.Subject)
	if err != nil {
		_ = c.Close(websocket.StatusPolicyViolation, "invalid session")
		return
	}
	client := &Client{conn: c, sessionID: sid, role: claims.Role, name: claims.DisplayName}
	h.add(client)
	defer h.remove(sid)
	defer c.Close(websocket.StatusNormalClosure, "bye")

	_ = h.send(client, Event{V: 1, Type: "welcome", EventID: uuid.NewString(), TS: time.Now().UTC().Format(time.RFC3339), Payload: map[string]any{"session_id": sid.String(), "role": claims.Role, "room_name": claims.RoomName}})
	h.Broadcast(Event{V: 1, Type: "room.state", EventID: uuid.NewString(), TS: time.Now().UTC().Format(time.RFC3339), Payload: map[string]any{"participant_event": "join_or_connect", "session_id": sid.String(), "display_name": claims.DisplayName, "role": claims.Role}})

	ctx := r.Context()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var msg map[string]any
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		_ = msg
	}
}

func (h *Hub) add(c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old, ok := h.conns[c.sessionID]; ok {
		_ = old.conn.Close(websocket.StatusNormalClosure, "replaced")
	}
	h.conns[c.sessionID] = c
}

func (h *Hub) remove(id uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if cur, ok := h.conns[id]; ok {
		delete(h.conns, id)
		_ = cur.conn.Close(websocket.StatusNormalClosure, "closed")
	}
}

func (h *Hub) Broadcast(evt Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.conns {
		_ = h.send(c, evt)
	}
}

func (h *Hub) SendTo(sessionID uuid.UUID, evt Event) {
	h.mu.RLock()
	c := h.conns[sessionID]
	h.mu.RUnlock()
	if c != nil {
		_ = h.send(c, evt)
	}
}

func (h *Hub) send(c *Client, evt Event) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	return c.conn.Write(ctx, websocket.MessageText, b)
}
