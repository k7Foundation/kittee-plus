BEGIN;

CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE IF NOT EXISTS users (
    id                  BIGSERIAL PRIMARY KEY,
    email               CITEXT NOT NULL UNIQUE,
    login               CITEXT NOT NULL UNIQUE,
    "desc"              TEXT,
    displayusername     TEXT,
    password_hash       TEXT NOT NULL,
    email_verified      BOOLEAN NOT NULL DEFAULT FALSE,
    verification_token  TEXT,
    verification_sent_at TIMESTAMPTZ,
    is_active           BOOLEAN NOT NULL DEFAULT TRUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at       TIMESTAMPTZ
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
COMMENT ON COLUMN users.password_hash IS 'Password hash (PBKDF2/bcrypt), never plaintext';

COMMIT;
