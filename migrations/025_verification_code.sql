-- 6-значный код подтверждения почты (в дополнение к ссылке с token).
-- В БД хранится только хэш кода; срок жизни и число попыток — на стороне приложения.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS verification_code_hash TEXT,
    ADD COLUMN IF NOT EXISTS verification_code_sent_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS verification_code_attempts INTEGER NOT NULL DEFAULT 0;
