BEGIN;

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
    govno                BOOLEAN NOT NULL DEFAULT false,
    need_to_verify_email BOOLEAN NOT NULL DEFAULT false,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Автоматически создаём строку параметров для каждого нового пользователя.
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

--_backfill для уже существующих пользователей.
INSERT INTO advcusers (user_id)
SELECT id FROM users
ON CONFLICT (user_id) DO NOTHING;

COMMENT ON TABLE advcusers IS 'Kittee Plus per-user flags and parameters';
COMMENT ON COLUMN advcusers.verifica IS 'Галочка верификации';
COMMENT ON COLUMN advcusers.maxed_verifica IS 'Максимально верифицированный (появляется изредка)';
COMMENT ON COLUMN advcusers.govno IS 'Эта херня специально ломает пользователю API';

COMMIT;
