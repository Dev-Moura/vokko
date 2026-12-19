BEGIN;

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS sessions (
    session_id UUID PRIMARY KEY,
    room_name TEXT NOT NULL,
    display_name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('host', 'pending', 'participant')),
    status TEXT NOT NULL CHECK (status IN ('active', 'pending_approval', 'denied', 'left', 'kicked', 'expired')),
    client_version TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_sessions_status_expires_at ON sessions (status, expires_at);
CREATE INDEX IF NOT EXISTS idx_sessions_room_status ON sessions (room_name, status);

CREATE TABLE IF NOT EXISTS join_requests (
    join_request_id UUID PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES sessions(session_id) ON DELETE CASCADE,
    room_name TEXT NOT NULL,
    display_name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending', 'approved', 'denied', 'cancelled', 'expired')),
    invite_id UUID NULL,
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    decided_at TIMESTAMPTZ NULL,
    decided_by_session_id UUID NULL REFERENCES sessions(session_id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_join_requests_status_requested_at ON join_requests (status, requested_at DESC);
CREATE INDEX IF NOT EXISTS idx_join_requests_session_id ON join_requests (session_id);

CREATE TABLE IF NOT EXISTS invites (
    invite_id UUID PRIMARY KEY,
    code_hash TEXT NOT NULL UNIQUE,
    room_name TEXT NOT NULL,
    created_by_session_id UUID NOT NULL REFERENCES sessions(session_id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    max_uses INT NOT NULL CHECK (max_uses >= 1),
    uses_count INT NOT NULL DEFAULT 0 CHECK (uses_count >= 0 AND uses_count <= max_uses),
    revoked_at TIMESTAMPTZ NULL,
    note TEXT NULL
);

CREATE INDEX IF NOT EXISTS idx_invites_expires_at ON invites (expires_at);
CREATE INDEX IF NOT EXISTS idx_invites_room_name ON invites (room_name);

CREATE TABLE IF NOT EXISTS audit_events (
    audit_event_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ts TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    event_type TEXT NOT NULL,
    actor_session_id UUID NULL REFERENCES sessions(session_id) ON DELETE SET NULL,
    target_session_id UUID NULL REFERENCES sessions(session_id) ON DELETE SET NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_audit_events_ts_desc ON audit_events (ts DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_type_ts ON audit_events (event_type, ts DESC);

COMMIT;
