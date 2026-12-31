-- Kittee Plus — базовый SQL для нового инстанса.
-- Создаёт всю схему БД с нуля. Флаг kv (Kittee Videos) намеренно отсутствует:
-- он относится только к официальному инстансу и добавляется миграцией 012_kv_flag.sql.
--
-- Применение:
--   psql -h 127.0.0.1 -p 5432 -U postgres -d kitteeplus -f schema.sql

BEGIN;

CREATE EXTENSION IF NOT EXISTS citext;

-- ---------------------------------------------------------------- users

CREATE TABLE IF NOT EXISTS users (
    id                   BIGSERIAL PRIMARY KEY,
    email                CITEXT UNIQUE,
    login                CITEXT NOT NULL UNIQUE,
    "desc"               TEXT,
    displayusername      TEXT,
    password_hash        TEXT,
    email_verified       BOOLEAN NOT NULL DEFAULT FALSE,
    verification_token   TEXT,
    verification_sent_at TIMESTAMPTZ,
    verification_code_hash TEXT,
    verification_code_sent_at TIMESTAMPTZ,
    verification_code_attempts INTEGER NOT NULL DEFAULT 0,
    is_active            BOOLEAN NOT NULL DEFAULT TRUE,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at        TIMESTAMPTZ,
    avatar_url           TEXT DEFAULT '/assets/noavatar.png',
    banner_url           TEXT NOT NULL DEFAULT '/assets/standartbanner.png',
    is_bot               BOOLEAN NOT NULL DEFAULT FALSE,
    bot_kind             TEXT,
    bot_owner_id         BIGINT REFERENCES users (id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS users_verification_token_idx
    ON users (verification_token) WHERE verification_token IS NOT NULL;

CREATE OR REPLACE FUNCTION set_users_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS users_set_updated_at ON users;
CREATE TRIGGER users_set_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_users_updated_at();

COMMENT ON TABLE users IS 'Kittee Plus users';
COMMENT ON COLUMN users.password_hash IS 'Password hash (PBKDF2), never plaintext';
COMMENT ON COLUMN users.is_bot IS 'Бот (MCP или обычный): без email и пароля, вход только по токену';
COMMENT ON COLUMN users.bot_kind IS 'Вид бота: mcp или regular';

-- ------------------------------------------------------------- advcusers

CREATE TABLE IF NOT EXISTS advcusers (
    user_id              BIGINT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    is_admin             BOOLEAN NOT NULL DEFAULT false,
    is_moder             BOOLEAN NOT NULL DEFAULT false,
    have_advanced_banner BOOLEAN NOT NULL DEFAULT false,
    banner               TEXT,
    is_banned            BOOLEAN NOT NULL DEFAULT false,
    banned_reason        TEXT,
    banned_to            TIMESTAMPTZ,
    banned_from          TIMESTAMPTZ,
    verifica             BOOLEAN NOT NULL DEFAULT false,
    maxed_verifica       BOOLEAN NOT NULL DEFAULT false,
    kittee_account       BOOLEAN NOT NULL DEFAULT false,
    muted                BOOLEAN NOT NULL DEFAULT false,
    muted_until          TIMESTAMPTZ,
    muted_reason         TEXT,
    govno                BOOLEAN NOT NULL DEFAULT false,
    need_to_verify_email BOOLEAN NOT NULL DEFAULT false,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE OR REPLACE FUNCTION create_advcusers_for_user() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO advcusers (user_id) VALUES (NEW.id)
    ON CONFLICT (user_id) DO NOTHING;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS users_create_advcusers ON users;
CREATE TRIGGER users_create_advcusers
    AFTER INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION create_advcusers_for_user();

COMMENT ON TABLE advcusers IS 'Kittee Plus per-user flags and parameters';
COMMENT ON COLUMN advcusers.verifica IS 'Галочка верификации';
COMMENT ON COLUMN advcusers.maxed_verifica IS 'Максимально верифицированный (появляется изредка)';
COMMENT ON COLUMN advcusers.govno IS 'Эта херня специально ломает пользователю API';

-- ---------------------------------------------------------------- posts

CREATE TABLE IF NOT EXISTS posts (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    ai_generated BOOLEAN NOT NULL DEFAULT FALSE,
    markdown_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    hidden       BOOLEAN NOT NULL DEFAULT FALSE,
    hidden_reason TEXT,
    hidden_at    TIMESTAMPTZ,
    hidden_by    BIGINT REFERENCES users (id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS posts_user_id_idx ON posts (user_id);
CREATE INDEX IF NOT EXISTS posts_user_created_idx ON posts (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS posts_created_at_idx ON posts (created_at DESC);

DROP TRIGGER IF EXISTS posts_set_updated_at ON posts;
CREATE TRIGGER posts_set_updated_at
    BEFORE UPDATE ON posts
    FOR EACH ROW EXECUTE FUNCTION set_users_updated_at();

COMMENT ON TABLE posts IS 'Kittee Plus posts';
COMMENT ON COLUMN posts.user_id IS 'Author, references users(id)';

-- --------------------------------------------------------- post images

CREATE TABLE IF NOT EXISTS post_images (
    id          BIGSERIAL PRIMARY KEY,
    post_id     BIGINT REFERENCES posts (id) ON DELETE CASCADE,
    path        TEXT NOT NULL,
    thumb_path  TEXT,
    mime_type   TEXT NOT NULL,
    width       INTEGER NOT NULL,
    height      INTEGER NOT NULL,
    size_bytes  BIGINT NOT NULL,
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    uploader_id BIGINT REFERENCES users (id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS post_images_post_id_idx ON post_images (post_id, position);

COMMENT ON TABLE post_images IS 'Kittee Plus post attachments';
COMMENT ON COLUMN post_images.path IS 'Path relative to uploads directory';
COMMENT ON COLUMN post_images.thumb_path IS 'Path to generated thumbnail, if any';

-- ------------------------------------------------------------- sessions

CREATE TABLE IF NOT EXISTS sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (now() + interval '30 days')
);

CREATE INDEX IF NOT EXISTS sessions_user_id_idx ON sessions (user_id);

COMMENT ON TABLE sessions IS 'Kittee Plus auth sessions (SHA-256 of the raw token)';

-- -------------------------------------------------------------- social

CREATE TABLE IF NOT EXISTS post_likes (
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id    BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);
CREATE INDEX IF NOT EXISTS post_likes_post_idx ON post_likes (post_id);

CREATE TABLE IF NOT EXISTS post_views (
    user_id   BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id   BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS user_interests (
    user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    keyword TEXT NOT NULL,
    weight  REAL NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, keyword)
);

-- ----------------------------------------------------------- community

CREATE TABLE IF NOT EXISTS followers (
    follower_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    followed_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (follower_id, followed_id)
);
CREATE INDEX IF NOT EXISTS followers_followed_idx ON followers (followed_id);

CREATE TABLE IF NOT EXISTS comments (
    id         BIGSERIAL PRIMARY KEY,
    post_id    BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body       TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS comments_post_idx ON comments (post_id, created_at);

CREATE TABLE IF NOT EXISTS friendships (
    user_id   BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    friend_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status    TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, friend_id)
);

CREATE TABLE IF NOT EXISTS conversations (
    id          BIGSERIAL PRIMARY KEY,
    type        TEXT NOT NULL CHECK (type IN ('direct', 'group')),
    name        TEXT,
    description TEXT,
    banner_url  TEXT NOT NULL DEFAULT '/assets/standartbanner.png',
    created_by  BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS conversation_members (
    conversation_id BIGINT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    user_id         BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role            TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('owner', 'member')),
    joined_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (conversation_id, user_id)
);

CREATE INDEX IF NOT EXISTS conversation_members_user_idx
    ON conversation_members (user_id, conversation_id);

CREATE TABLE IF NOT EXISTS messages (
    id              BIGSERIAL PRIMARY KEY,
    conversation_id BIGINT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
    sender_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    body            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS messages_conversation_idx ON messages (conversation_id, created_at);

ALTER TABLE posts ADD COLUMN IF NOT EXISTS group_id BIGINT REFERENCES conversations (id) ON DELETE SET NULL;

-- -------------------------------------------------------- notifications

CREATE TABLE IF NOT EXISTS notifications (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    actor_id   BIGINT REFERENCES users (id) ON DELETE SET NULL,
    type       TEXT NOT NULL,
    template   TEXT NOT NULL DEFAULT '',
    params     JSONB NOT NULL DEFAULT '{}'::jsonb,
    post_id    BIGINT REFERENCES posts (id) ON DELETE CASCADE,
    comment_id BIGINT REFERENCES comments (id) ON DELETE CASCADE,
    message    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    read_at    TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS notifications_user_idx ON notifications (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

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


-- --------------------------------------------------- mcp tokens / reports

CREATE TABLE IF NOT EXISTS mcp_tokens (
    id           BIGSERIAL PRIMARY KEY,
    user_id      BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT 'mcp',
    token_hash   TEXT NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ,
    revoked_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS mcp_tokens_user_idx ON mcp_tokens (user_id);
CREATE INDEX IF NOT EXISTS mcp_tokens_active_idx ON mcp_tokens (token_hash) WHERE revoked_at IS NULL;

CREATE TABLE IF NOT EXISTS reports (
    id          BIGSERIAL PRIMARY KEY,
    reporter_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    target_type TEXT NOT NULL CHECK (target_type IN ('post', 'comment', 'user', 'message')),
    target_id   BIGINT NOT NULL,
    reason      TEXT NOT NULL,
    details     TEXT,
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'reviewed', 'dismissed', 'actioned')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed_at TIMESTAMPTZ,
    reviewed_by BIGINT REFERENCES users (id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS reports_reporter_idx ON reports (reporter_id, created_at DESC);
CREATE INDEX IF NOT EXISTS reports_target_idx ON reports (target_type, target_id);
CREATE INDEX IF NOT EXISTS reports_open_idx ON reports (created_at DESC) WHERE status = 'open';


-- --------------------------------------------------------- privacy

CREATE TABLE IF NOT EXISTS privacy_settings (
    user_id                BIGINT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    who_can_message_first  TEXT NOT NULL DEFAULT 'request'
        CHECK (who_can_message_first IN ('all', 'request', 'nobody')),
    who_can_friend_request TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_friend_request IN ('all', 'friends_of_friends', 'nobody')),
    who_can_comment        TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_comment IN ('all', 'friends', 'nobody')),
    who_can_view_posts     TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_view_posts IN ('all', 'friends', 'friends_of_friends')),
    who_can_see_subscriptions TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_see_subscriptions IN ('all', 'friends', 'friends_of_friends', 'nobody')),
    who_can_see_subscribers   TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_see_subscribers IN ('all', 'friends', 'friends_of_friends', 'nobody')),
    profile_type           TEXT NOT NULL DEFAULT 'public'
        CHECK (profile_type IN ('public', 'private')),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE privacy_settings IS 'Настройки конфиденциальности пользователя';
COMMENT ON COLUMN privacy_settings.who_can_message_first IS 'Кто может написать первым: all, request, nobody';
COMMENT ON COLUMN privacy_settings.who_can_friend_request IS 'Кто может добавить в друзья первым: all, friends_of_friends, nobody';
COMMENT ON COLUMN privacy_settings.who_can_comment IS 'Кто может комментировать посты: all, friends, nobody';
COMMENT ON COLUMN privacy_settings.who_can_view_posts IS 'Кто видит посты: all, friends, friends_of_friends';
COMMENT ON COLUMN privacy_settings.who_can_see_subscriptions IS 'Кто видит список моих подписок: all, friends, friends_of_friends, nobody';
COMMENT ON COLUMN privacy_settings.who_can_see_subscribers IS 'Кто видит список моих подписчиков: all, friends, friends_of_friends, nobody';
COMMENT ON COLUMN privacy_settings.profile_type IS 'Тип профиля: public (открытый), private (закрытый — только друзья)';

COMMIT;
