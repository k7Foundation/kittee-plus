-- Единая база пользователей Kittee / Kittee Plus: kittee.users — главная таблица.
-- Все пользователи Kittee автоматически становятся пользователями Kittee Plus;
-- legacy users_kp переносятся в users и все внешние ключи переключаются на users.
BEGIN;

-- 1) Совместимые колонки для регистрации/верификации Kittee Plus.
ALTER TABLE users ADD COLUMN IF NOT EXISTS email CITEXT UNIQUE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN IF NOT EXISTS verification_token TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS verification_sent_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS displayusername TEXT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS banner_url TEXT NOT NULL DEFAULT '/assets/banner10k.png';
ALTER TABLE users ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE users ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT now();

CREATE INDEX IF NOT EXISTS users_verification_token_idx
    ON users (verification_token) WHERE verification_token IS NOT NULL;

UPDATE users SET
    email_verified = COALESCE(verified, kv, false),
    displayusername = COALESCE(displayusername, name, username),
    is_active = (deleted_at IS NULL);

-- 2) Карта legacy users_kp -> users (по @username; остальные переносятся).
CREATE TEMP TABLE kp_map (kp_id BIGINT PRIMARY KEY, kittee_id BIGINT NOT NULL) ON COMMIT DROP;

INSERT INTO kp_map (kp_id, kittee_id)
SELECT kp.id, u.id
FROM users_kp kp
JOIN users u ON lower(u.username) = lower('@' || kp.login);

INSERT INTO users (username, name, displayusername, password, email, email_verified,
                   verified, banned, banned_reason, is_admin, created_at, updated_at, is_active, banner_url)
SELECT '@' || kp.login, COALESCE(kp.displayusername, kp.login), kp.displayusername,
       kp.password_hash, kp.email, kp.email_verified, kp.email_verified,
       COALESCE(a.is_banned, false), a.banned_reason, COALESCE(a.is_admin, false),
       kp.created_at, kp.updated_at, kp.is_active, COALESCE(kp.banner_url, '/assets/banner10k.png')
FROM users_kp kp
LEFT JOIN advcusers a ON a.user_id = kp.id
WHERE NOT EXISTS (SELECT 1 FROM kp_map m WHERE m.kp_id = kp.id)
ON CONFLICT (username) DO NOTHING;

INSERT INTO kp_map (kp_id, kittee_id)
SELECT kp.id, u.id FROM users_kp kp
JOIN users u ON lower(u.username) = lower('@' || kp.login)
WHERE NOT EXISTS (SELECT 1 FROM kp_map m WHERE m.kp_id = kp.id);

-- 3) Сессии: инвалидируем старые (могли ссылаться на users_kp).
TRUNCATE sessions;

-- 4) Снимаем старые FK на users_kp перед переносом идентификаторов.
CREATE TEMP TABLE fk_backup (rel TEXT, col TEXT, ondel TEXT) ON COMMIT DROP;
DO $$
DECLARE
    rel TEXT; con TEXT; col TEXT; ondel TEXT;
BEGIN
    FOR rel, con, col, ondel IN
        SELECT conrelid::regclass::text, conname, a.attname,
               CASE WHEN confupdtype = 'c' THEN 'CASCADE' ELSE 'SET NULL' END
        FROM pg_constraint c
        JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
        WHERE c.contype = 'f' AND c.confrelid = 'public.users_kp'::regclass
    LOOP
        INSERT INTO fk_backup VALUES (rel, col, ondel);
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', rel, con);
    END LOOP;
END $$;

-- 5) Переносим все ссылки на legacy-пользователей в users.id.
UPDATE advcusers a SET user_id = m.kittee_id FROM kp_map m WHERE a.user_id = m.kp_id;
DELETE FROM advcusers a USING advcusers b
 WHERE a.user_id = b.user_id AND a.ctid > b.ctid;
UPDATE posts p SET user_id = m.kittee_id FROM kp_map m WHERE p.user_id = m.kp_id;
UPDATE post_images pi SET uploader_id = m.kittee_id FROM kp_map m WHERE pi.uploader_id = m.kp_id;
UPDATE post_likes pl SET user_id = m.kittee_id FROM kp_map m WHERE pl.user_id = m.kp_id;
UPDATE post_views pv SET user_id = m.kittee_id FROM kp_map m WHERE pv.user_id = m.kp_id;
UPDATE user_interests ui SET user_id = m.kittee_id FROM kp_map m WHERE ui.user_id = m.kp_id;
UPDATE comments c SET user_id = m.kittee_id FROM kp_map m WHERE c.user_id = m.kp_id;
UPDATE followers f SET follower_id = m.kittee_id FROM kp_map m WHERE f.follower_id = m.kp_id;
UPDATE followers f SET followed_id = m.kittee_id FROM kp_map m WHERE f.followed_id = m.kp_id;
UPDATE friendships fr SET user_id = m.kittee_id FROM kp_map m WHERE fr.user_id = m.kp_id;
UPDATE friendships fr SET friend_id = m.kittee_id FROM kp_map m WHERE fr.friend_id = m.kp_id;
UPDATE conversations cv SET created_by = m.kittee_id FROM kp_map m WHERE cv.created_by = m.kp_id;
UPDATE conversation_members cm SET user_id = m.kittee_id FROM kp_map m WHERE cm.user_id = m.kp_id;
UPDATE messages_kp msg SET sender_id = m.kittee_id FROM kp_map m WHERE msg.sender_id = m.kp_id;

-- 6) Новые FK на users(id).
DO $$
DECLARE
    r RECORD;
BEGIN
    FOR r IN SELECT rel, col, ondel FROM fk_backup LOOP
        EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I FOREIGN KEY (%I) REFERENCES users(id) ON DELETE %s',
                       r.rel, 'fk_' || replace(r.rel, '.', '_') || '_' || r.col || '_users', r.col, r.ondel);
    END LOOP;
END $$;

COMMIT;
