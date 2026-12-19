package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrNotFound = errors.New("not found")

type Session struct {
	SessionID     uuid.UUID
	RoomName      string
	DisplayName   string
	Role          string
	Status        string
	ClientVersion string
	CreatedAt     time.Time
	ExpiresAt     time.Time
}

type JoinRequest struct {
	JoinRequestID      uuid.UUID
	SessionID          uuid.UUID
	RoomName           string
	DisplayName        string
	Status             string
	InviteID           *uuid.UUID
	RequestedAt        time.Time
	DecidedAt          *time.Time
	DecidedBySessionID *uuid.UUID
}

type Invite struct {
	InviteID           uuid.UUID
	CodeHash           string
	RoomName           string
	CreatedBySessionID uuid.UUID
	ExpiresAt          time.Time
	MaxUses            int
	UsesCount          int
	RevokedAt          *time.Time
}

func (s *Store) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (session_id, room_name, display_name, role, status, client_version, created_at, expires_at, last_seen_at)
		VALUES ($1,$2,$3,$4,$5,$6,NOW(),$7,NOW())
	`, sess.SessionID, sess.RoomName, sess.DisplayName, sess.Role, sess.Status, sess.ClientVersion, sess.ExpiresAt)
	return err
}

func (s *Store) CountActiveParticipants(ctx context.Context, room string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM sessions
		WHERE room_name=$1 AND role IN ('host','participant') AND status='active' AND revoked_at IS NULL AND expires_at > NOW()
	`, room).Scan(&n)
	return n, err
}

func (s *Store) ActiveDisplayNameExists(ctx context.Context, room, displayName string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM sessions
			WHERE room_name=$1 AND lower(display_name)=lower($2)
			  AND status IN ('active','pending_approval') AND revoked_at IS NULL AND expires_at > NOW()
		)
	`, room, displayName).Scan(&exists)
	return exists, err
}

func (s *Store) CreateJoinRequest(ctx context.Context, jr JoinRequest) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO join_requests (join_request_id, session_id, room_name, display_name, status, invite_id, requested_at)
		VALUES ($1,$2,$3,$4,$5,$6,NOW())
	`, jr.JoinRequestID, jr.SessionID, jr.RoomName, jr.DisplayName, jr.Status, jr.InviteID)
	return err
}

func (s *Store) GetJoinRequest(ctx context.Context, id uuid.UUID) (JoinRequest, error) {
	var jr JoinRequest
	var inviteID sql.NullString
	var decidedAt sql.NullTime
	var decidedBy sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT join_request_id, session_id, room_name, display_name, status, invite_id, requested_at, decided_at, decided_by_session_id
		FROM join_requests WHERE join_request_id=$1
	`, id).Scan(&jr.JoinRequestID, &jr.SessionID, &jr.RoomName, &jr.DisplayName, &jr.Status, &inviteID, &jr.RequestedAt, &decidedAt, &decidedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return JoinRequest{}, ErrNotFound
	}
	if err != nil {
		return JoinRequest{}, err
	}
	if inviteID.Valid {
		v := uuid.MustParse(inviteID.String)
		jr.InviteID = &v
	}
	if decidedAt.Valid {
		t := decidedAt.Time
		jr.DecidedAt = &t
	}
	if decidedBy.Valid {
		v := uuid.MustParse(decidedBy.String)
		jr.DecidedBySessionID = &v
	}
	return jr, nil
}

func (s *Store) ListPendingJoinRequests(ctx context.Context, room string) ([]JoinRequest, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT join_request_id, session_id, room_name, display_name, status, invite_id, requested_at, decided_at, decided_by_session_id
		FROM join_requests WHERE room_name=$1 AND status='pending' ORDER BY requested_at ASC
	`, room)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JoinRequest
	for rows.Next() {
		var jr JoinRequest
		var inviteID sql.NullString
		var decidedAt sql.NullTime
		var decidedBy sql.NullString
		if err := rows.Scan(&jr.JoinRequestID, &jr.SessionID, &jr.RoomName, &jr.DisplayName, &jr.Status, &inviteID, &jr.RequestedAt, &decidedAt, &decidedBy); err != nil {
			return nil, err
		}
		if inviteID.Valid {
			v := uuid.MustParse(inviteID.String)
			jr.InviteID = &v
		}
		out = append(out, jr)
	}
	return out, rows.Err()
}

func (s *Store) ApproveJoinRequest(ctx context.Context, requestID, hostSessionID uuid.UUID) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE join_requests SET status='approved', decided_at=NOW(), decided_by_session_id=$2
		WHERE join_request_id=$1 AND status='pending'
	`, requestID, hostSessionID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DenyJoinRequest(ctx context.Context, requestID, hostSessionID uuid.UUID) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE join_requests SET status='denied', decided_at=NOW(), decided_by_session_id=$2
		WHERE join_request_id=$1 AND status='pending'
	`, requestID, hostSessionID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetSessionRoleStatus(ctx context.Context, sessionID uuid.UUID, role, status string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET role=$2, status=$3 WHERE session_id=$1`, sessionID, role, status)
	return err
}

func (s *Store) RevokeSession(ctx context.Context, sessionID uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE sessions SET revoked_at=NOW(), status='expired' WHERE session_id=$1`, sessionID)
	return err
}

func (s *Store) CreateInvite(ctx context.Context, inv Invite) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO invites (invite_id, code_hash, room_name, created_by_session_id, expires_at, max_uses, uses_count)
		VALUES ($1,$2,$3,$4,$5,$6,0)
	`, inv.InviteID, inv.CodeHash, inv.RoomName, inv.CreatedBySessionID, inv.ExpiresAt, inv.MaxUses)
	return err
}

func (s *Store) FindInviteByHash(ctx context.Context, codeHash string) (Invite, error) {
	var inv Invite
	var revokedAt sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		SELECT invite_id, code_hash, room_name, created_by_session_id, expires_at, max_uses, uses_count, revoked_at
		FROM invites WHERE code_hash=$1
	`, codeHash).Scan(&inv.InviteID, &inv.CodeHash, &inv.RoomName, &inv.CreatedBySessionID, &inv.ExpiresAt, &inv.MaxUses, &inv.UsesCount, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Invite{}, ErrNotFound
	}
	if err != nil {
		return Invite{}, err
	}
	if revokedAt.Valid {
		t := revokedAt.Time
		inv.RevokedAt = &t
	}
	return inv, nil
}

func (s *Store) ConsumeInviteUse(ctx context.Context, inviteID uuid.UUID) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE invites SET uses_count = uses_count + 1
		WHERE invite_id=$1 AND revoked_at IS NULL AND expires_at > NOW() AND uses_count < max_uses
	`, inviteID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) InsertAudit(ctx context.Context, eventType string, actor, target *uuid.UUID, metadata []byte) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_events (event_type, actor_session_id, target_session_id, metadata)
		VALUES ($1,$2,$3,$4)
	`, eventType, actor, target, metadata)
	return err
}
