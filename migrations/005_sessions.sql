BEGIN;

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '30 days')
);

CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions (user_id);

COMMENT ON TABLE sessions IS 'Kittee Plus auth sessions (SHA-256 of the raw token)';

COMMIT;
