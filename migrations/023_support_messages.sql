-- Обращения пользователей к администраторам и апелляции на бан.
BEGIN;

CREATE TABLE IF NOT EXISTS support_messages (
    id             BIGSERIAL PRIMARY KEY,
    user_id        BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('contact', 'ban_appeal')),
    body           TEXT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('open', 'in_review', 'resolved', 'rejected')),
    admin_reply    TEXT,
    admin_reply_at TIMESTAMPTZ,
    resolved_by    BIGINT REFERENCES users (id) ON DELETE SET NULL,
    resolved_at    TIMESTAMPTZ,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS support_messages_user_idx ON support_messages (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS support_messages_status_idx ON support_messages (status, created_at DESC);

COMMENT ON TABLE support_messages IS 'Обращения пользователей к администраторам и апелляции на бан';
COMMENT ON COLUMN support_messages.kind IS 'contact или ban_appeal';
COMMENT ON COLUMN support_messages.status IS 'open, in_review, resolved, rejected';

COMMIT;
