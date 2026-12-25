-- У пользователей после унификации Kittee users колонка created_at могла быть NULL
-- и не иметь DEFAULT (новые регистрации Kittee Plus получали NULL, профиль падал).
BEGIN;

UPDATE users
SET created_at = COALESCE(updated_at, now())
WHERE created_at IS NULL;

ALTER TABLE users
    ALTER COLUMN created_at SET DEFAULT now();

ALTER TABLE users
    ALTER COLUMN created_at SET NOT NULL;

COMMIT;
