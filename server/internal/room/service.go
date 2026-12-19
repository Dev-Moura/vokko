package room

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Dev-Moura/vokko/server/internal/auth"
	"github.com/Dev-Moura/vokko/server/internal/config"
	"github.com/Dev-Moura/vokko/server/internal/store"
	"github.com/Dev-Moura/vokko/server/internal/voice"
	"github.com/google/uuid"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrRoomFull           = errors.New("room full")
	ErrNameInUse          = errors.New("name in use")
	ErrUnauthorized       = errors.New("unauthorized")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("not found")
	ErrInviteInvalid      = errors.New("invite invalid")
)

type voiceCredential struct {
	SessionID uuid.UUID
	ExpiresAt time.Time
}

type Service struct {
	cfg     config.Config
	store   *store.Store
	tokens  *auth.TokenManager
	voiceMu sync.Mutex
	voice   map[string]voiceCredential
}

func New(cfg config.Config, st *store.Store) *Service {
	return &Service{cfg: cfg, store: st, tokens: auth.NewTokenManager(cfg.JWTSecret), voice: map[string]voiceCredential{}}
}

type HostAuthResult struct {
	SessionToken string     `json:"session_token"`
	SessionID    uuid.UUID  `json:"session_id"`
	Role         string     `json:"role"`
	ExpiresAt    time.Time  `json:"expires_at"`
	Room         RoomInfo   `json:"room"`
	Voice        *VoiceInfo `json:"voice,omitempty"`
}

type RoomInfo struct {
	Name            string `json:"name"`
	MaxParticipants int    `json:"max_participants"`
}

type JoinResult struct {
	JoinRequestID uuid.UUID  `json:"join_request_id"`
	SessionToken  string     `json:"session_token"`
	SessionID     uuid.UUID  `json:"session_id"`
	Role          string     `json:"role"`
	Status        string     `json:"status"`
	ExpiresAt     time.Time  `json:"expires_at"`
	Voice         *VoiceInfo `json:"voice,omitempty"`
}

type VoiceInfo struct {
	UDPPort        int    `json:"udp_port"`
	Token          string `json:"token"`
	TokenExpiresAt string `json:"token_expires_at"`
	Codec          string `json:"codec"`
	SampleRateHz   int    `json:"sample_rate_hz"`
	Channels       int    `json:"channels"`
	FrameMS        int    `json:"frame_ms"`
}

func (s *Service) AuthenticateHost(ctx context.Context, roomName, hostPassword, displayName, clientVersion string) (HostAuthResult, error) {
	if roomName != s.cfg.RoomName || hostPassword != s.cfg.HostPassword {
		return HostAuthResult{}, ErrInvalidCredentials
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || len([]rune(displayName)) > 32 {
		return HostAuthResult{}, fmt.Errorf("display_name inválido")
	}
	count, err := s.store.CountActiveParticipants(ctx, s.cfg.RoomName)
	if err != nil {
		return HostAuthResult{}, err
	}
	if count >= s.cfg.MaxParticipants {
		return HostAuthResult{}, ErrRoomFull
	}
	used, err := s.store.ActiveDisplayNameExists(ctx, s.cfg.RoomName, displayName)
	if err != nil {
		return HostAuthResult{}, err
	}
	if used {
		return HostAuthResult{}, ErrNameInUse
	}
	sessionID := uuid.New()
	token, exp, err := s.tokens.Issue(sessionID, s.cfg.RoomName, displayName, auth.RoleHost)
	if err != nil {
		return HostAuthResult{}, err
	}
	if err := s.store.CreateSession(ctx, store.Session{SessionID: sessionID, RoomName: s.cfg.RoomName, DisplayName: displayName, Role: string(auth.RoleHost), Status: "active", ClientVersion: clientVersion, ExpiresAt: exp}); err != nil {
		return HostAuthResult{}, err
	}
	_ = s.store.InsertAudit(ctx, "host.login", &sessionID, nil, []byte(`{}`))
	res := HostAuthResult{SessionToken: token, SessionID: sessionID, Role: string(auth.RoleHost), ExpiresAt: exp, Room: RoomInfo{Name: s.cfg.RoomName, MaxParticipants: s.cfg.MaxParticipants}}
	voiceToken, err := s.IssueVoiceToken(sessionID, exp)
	if err != nil {
		return HostAuthResult{}, err
	}
	res.Voice = newVoiceInfo(s.cfg, voiceToken, exp)
	return res, nil
}

func (s *Service) Join(ctx context.Context, roomName, roomPassword, displayName, inviteCode, clientVersion string) (JoinResult, error) {
	if roomName != s.cfg.RoomName || roomPassword != s.cfg.RoomPassword {
		return JoinResult{}, ErrInvalidCredentials
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || len([]rune(displayName)) > 32 {
		return JoinResult{}, fmt.Errorf("display_name inválido")
	}
	used, err := s.store.ActiveDisplayNameExists(ctx, s.cfg.RoomName, displayName)
	if err != nil {
		return JoinResult{}, err
	}
	if used {
		return JoinResult{}, ErrNameInUse
	}
	var inviteID *uuid.UUID
	preapproved := false
	if strings.TrimSpace(inviteCode) != "" {
		inv, err := s.store.FindInviteByHash(ctx, hashInvite(inviteCode))
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return JoinResult{}, ErrInviteInvalid
			}
			return JoinResult{}, err
		}
		if inv.RevokedAt != nil || time.Now().After(inv.ExpiresAt) || inv.UsesCount >= inv.MaxUses || inv.RoomName != s.cfg.RoomName {
			return JoinResult{}, ErrInviteInvalid
		}
		if err := s.store.ConsumeInviteUse(ctx, inv.InviteID); err != nil {
			return JoinResult{}, ErrInviteInvalid
		}
		inviteID = &inv.InviteID
		preapproved = true
	}
	sessionID := uuid.New()
	role := auth.RolePending
	status := "pending_approval"
	if preapproved {
		count, err := s.store.CountActiveParticipants(ctx, s.cfg.RoomName)
		if err != nil {
			return JoinResult{}, err
		}
		if count >= s.cfg.MaxParticipants {
			return JoinResult{}, ErrRoomFull
		}
		role = auth.RoleParticipant
		status = "active"
	}
	token, exp, err := s.tokens.Issue(sessionID, s.cfg.RoomName, displayName, role)
	if err != nil {
		return JoinResult{}, err
	}
	if err := s.store.CreateSession(ctx, store.Session{SessionID: sessionID, RoomName: s.cfg.RoomName, DisplayName: displayName, Role: string(role), Status: status, ClientVersion: clientVersion, ExpiresAt: exp}); err != nil {
		return JoinResult{}, err
	}
	jrID := uuid.New()
	jrStatus := "pending"
	if preapproved {
		jrStatus = "approved"
	}
	if err := s.store.CreateJoinRequest(ctx, store.JoinRequest{JoinRequestID: jrID, SessionID: sessionID, RoomName: s.cfg.RoomName, DisplayName: displayName, Status: jrStatus, InviteID: inviteID}); err != nil {
		return JoinResult{}, err
	}
	_ = s.store.InsertAudit(ctx, "join.requested", &sessionID, nil, []byte(`{}`))
	res := JoinResult{JoinRequestID: jrID, SessionToken: token, SessionID: sessionID, Role: string(role), Status: map[bool]string{true: "approved", false: "pending"}[preapproved], ExpiresAt: exp}
	if preapproved {
		voiceToken, err := s.IssueVoiceToken(sessionID, exp)
		if err != nil {
			return JoinResult{}, err
		}
		res.Voice = newVoiceInfo(s.cfg, voiceToken, exp)
	}
	return res, nil
}

func (s *Service) Approve(ctx context.Context, hostSessionID, requestID uuid.UUID) (store.JoinRequest, *VoiceInfo, error) {
	jr, err := s.store.GetJoinRequest(ctx, requestID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.JoinRequest{}, nil, ErrNotFound
		}
		return store.JoinRequest{}, nil, err
	}
	if jr.Status != "pending" {
		return store.JoinRequest{}, nil, fmt.Errorf("request not pending")
	}
	count, err := s.store.CountActiveParticipants(ctx, s.cfg.RoomName)
	if err != nil {
		return store.JoinRequest{}, nil, err
	}
	if count >= s.cfg.MaxParticipants {
		return store.JoinRequest{}, nil, ErrRoomFull
	}
	if err := s.store.ApproveJoinRequest(ctx, requestID, hostSessionID); err != nil {
		return store.JoinRequest{}, nil, err
	}
	if err := s.store.SetSessionRoleStatus(ctx, jr.SessionID, string(auth.RoleParticipant), "active"); err != nil {
		return store.JoinRequest{}, nil, err
	}
	_ = s.store.InsertAudit(ctx, "join.approved", &hostSessionID, &jr.SessionID, []byte(`{}`))
	jr.Status = "approved"
	exp := time.Now().UTC().Add(s.tokens.TTL(auth.RoleParticipant))
	voiceToken, err := s.IssueVoiceToken(jr.SessionID, exp)
	if err != nil {
		return store.JoinRequest{}, nil, err
	}
	return jr, newVoiceInfo(s.cfg, voiceToken, exp), nil
}

func (s *Service) Deny(ctx context.Context, hostSessionID, requestID uuid.UUID) (store.JoinRequest, error) {
	jr, err := s.store.GetJoinRequest(ctx, requestID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.JoinRequest{}, ErrNotFound
		}
		return store.JoinRequest{}, err
	}
	if jr.Status != "pending" {
		return store.JoinRequest{}, fmt.Errorf("request not pending")
	}
	if err := s.store.DenyJoinRequest(ctx, requestID, hostSessionID); err != nil {
		return store.JoinRequest{}, err
	}
	if err := s.store.SetSessionRoleStatus(ctx, jr.SessionID, string(auth.RolePending), "denied"); err != nil {
		return store.JoinRequest{}, err
	}
	_ = s.store.RevokeSession(ctx, jr.SessionID)
	_ = s.store.InsertAudit(ctx, "join.denied", &hostSessionID, &jr.SessionID, []byte(`{}`))
	jr.Status = "denied"
	return jr, nil
}

func (s *Service) CreateInvite(ctx context.Context, hostSessionID uuid.UUID, maxUses, expiresInSeconds int, note string) (map[string]any, error) {
	if maxUses < 1 || maxUses > 10 {
		maxUses = 1
	}
	if expiresInSeconds < 60 || expiresInSeconds > 3600 {
		expiresInSeconds = 900
	}
	code, err := randomToken(12)
	if err != nil {
		return nil, err
	}
	inviteID := uuid.New()
	exp := time.Now().UTC().Add(time.Duration(expiresInSeconds) * time.Second)
	if err := s.store.CreateInvite(ctx, store.Invite{InviteID: inviteID, CodeHash: hashInvite(code), RoomName: s.cfg.RoomName, CreatedBySessionID: hostSessionID, ExpiresAt: exp, MaxUses: maxUses}); err != nil {
		return nil, err
	}
	_ = s.store.InsertAudit(ctx, "invite.created", &hostSessionID, nil, []byte(`{}`))
	return map[string]any{"invite": map[string]any{"invite_id": inviteID, "invite_code": "INV-" + strings.ToUpper(code), "expires_at": exp, "max_uses": maxUses, "uses": 0, "note": note}}, nil
}

func (s *Service) ParseToken(token string) (*auth.Claims, error) {
	return s.tokens.Parse(token)
}

func (s *Service) RoomInfo() RoomInfo {
	return RoomInfo{Name: s.cfg.RoomName, MaxParticipants: s.cfg.MaxParticipants}
}

func (s *Service) Tokens() *auth.TokenManager { return s.tokens }
func (s *Service) Config() config.Config      { return s.cfg }
func (s *Service) Store() *store.Store        { return s.store }

func (s *Service) IssueVoiceToken(sessionID uuid.UUID, exp time.Time) (string, error) {
	tok, err := randomToken(24)
	if err != nil {
		return "", err
	}
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	s.voice[tok] = voiceCredential{SessionID: sessionID, ExpiresAt: exp}
	return tok, nil
}

func (s *Service) ValidateVoiceToken(token string, sessionID uuid.UUID) bool {
	s.voiceMu.Lock()
	defer s.voiceMu.Unlock()
	cred, ok := s.voice[token]
	if !ok {
		return false
	}
	if time.Now().After(cred.ExpiresAt) || cred.SessionID != sessionID {
		delete(s.voice, token)
		return false
	}
	return true
}

func (s *Service) AuthorizeVoice(ctx context.Context, sessionID uuid.UUID, token string) (voice.Session, error) {
	if !s.ValidateVoiceToken(token, sessionID) {
		return voice.Session{}, ErrUnauthorized
	}
	var roomName, displayName, role, status string
	err := s.store.DB().QueryRowContext(ctx, `SELECT room_name, display_name, role, status FROM sessions WHERE session_id=$1 AND revoked_at IS NULL AND expires_at > NOW()`, sessionID).Scan(&roomName, &displayName, &role, &status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return voice.Session{}, ErrUnauthorized
		}
		return voice.Session{}, err
	}
	if status != "active" || (role != string(auth.RoleHost) && role != string(auth.RoleParticipant)) {
		return voice.Session{}, ErrUnauthorized
	}
	return voice.Session{SessionID: sessionID, RoomName: roomName, DisplayName: displayName, Role: role}, nil
}

func newVoiceInfo(cfg config.Config, token string, exp time.Time) *VoiceInfo {
	return &VoiceInfo{UDPPort: cfg.VoiceUDPPort, Token: token, TokenExpiresAt: exp.UTC().Format(time.RFC3339), Codec: "opus", SampleRateHz: 48000, Channels: 1, FrameMS: 20}
}
func hashInvite(code string) string {
	code = strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(code), "INV-"))
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
