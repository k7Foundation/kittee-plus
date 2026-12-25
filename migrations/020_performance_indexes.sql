-- Только производительность: без изменений API/поведения, клиенты не затрагиваются.
BEGIN;

CREATE INDEX IF NOT EXISTS posts_user_created_idx
    ON posts (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS conversation_members_user_idx
    ON conversation_members (user_id, conversation_id);

COMMIT;
