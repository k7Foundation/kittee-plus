-- Флаг KV (оригинальный пользователь Kittee Videos, аккаунт прошёл миграции).
-- Применяется на официальном инстансе; в базовой схеме нового инстанса колонки kv нет.
BEGIN;

ALTER TABLE users ADD COLUMN IF NOT EXISTS kv BOOLEAN NOT NULL DEFAULT false;

COMMENT ON COLUMN users.kv IS 'Оригинальный пользователь Kittee Videos; аккаунт прошёл миграции';

COMMIT;
