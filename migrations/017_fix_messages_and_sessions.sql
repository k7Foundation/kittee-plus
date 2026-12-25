-- Чаты: на старых инстансах таблица messages осталась в схеме Kittee Talk
-- (chat_id/content), а API ожидает conversation_id/sender_id/body. Приводим её
-- к новой схеме и возвращаем sessions FK на ON DELETE CASCADE / NOT NULL.
BEGIN;

-- sessions: сносим осиротевшие строки и восстанавливаем корректный FK.
DELETE FROM sessions WHERE user_id IS NULL;
DO $$
DECLARE c record;
BEGIN
    FOR c IN SELECT conname FROM pg_constraint
             WHERE contype = 'f' AND conrelid = 'sessions'::regclass
               AND confrelid = 'users'::regclass
    LOOP
        EXECUTE format('ALTER TABLE sessions DROP CONSTRAINT %I', c.conname);
    END LOOP;
END $$;
ALTER TABLE sessions ALTER COLUMN user_id SET NOT NULL;
ALTER TABLE sessions ADD CONSTRAINT fk_sessions_user_id_users
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;

-- messages: если в новой схеме есть messages_kp — переносим данные и меняем местами.
DO $$
DECLARE
    has_conv boolean;
    has_body boolean;
    has_content boolean;
    has_kp boolean;
BEGIN
    SELECT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = 'public' AND table_name = 'messages'
                     AND column_name = 'conversation_id') INTO has_conv;
    SELECT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = 'public' AND table_name = 'messages'
                     AND column_name = 'body') INTO has_body;
    SELECT EXISTS (SELECT 1 FROM information_schema.columns
                   WHERE table_schema = 'public' AND table_name = 'messages'
                     AND column_name = 'content') INTO has_content;
    SELECT EXISTS (SELECT 1 FROM information_schema.tables
                   WHERE table_schema = 'public' AND table_name = 'messages_kp') INTO has_kp;

    IF NOT has_conv AND has_content THEN
        IF NOT has_kp THEN
            CREATE TABLE messages_kp (
                id BIGSERIAL PRIMARY KEY,
                conversation_id BIGINT NOT NULL REFERENCES conversations (id) ON DELETE CASCADE,
                sender_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
                body TEXT NOT NULL,
                created_at TIMESTAMPTZ NOT NULL DEFAULT now()
            );
        END IF;

        INSERT INTO messages_kp (id, conversation_id, sender_id, body, created_at)
        SELECT m.id, m.chat_id, m.sender_id, convert_from(m.content, 'UTF8'), m.created_at
        FROM messages m
        WHERE m.content IS NOT NULL
        ON CONFLICT (id) DO NOTHING;

        ALTER TABLE messages RENAME TO messages_legacy;
        ALTER TABLE messages_kp RENAME TO messages;
        DROP TABLE messages_legacy;
        has_conv := true;
        has_body := true;
    END IF;

    IF NOT has_conv OR NOT has_body THEN
        RAISE EXCEPTION 'messages table has an incompatible schema; run migration 017 manually';
    END IF;
END $$;

-- сообщения удаляются вместе с автором (а не оставляют NULL в NOT NULL колонке)
DO $$
DECLARE c record;
BEGIN
    FOR c IN SELECT conname FROM pg_constraint
             WHERE contype = 'f' AND conrelid = 'messages'::regclass
               AND confrelid = 'users'::regclass
    LOOP
        EXECUTE format('ALTER TABLE messages DROP CONSTRAINT %I', c.conname);
    END LOOP;
END $$;
ALTER TABLE messages ADD CONSTRAINT fk_messages_sender_id_users
    FOREIGN KEY (sender_id) REFERENCES users (id) ON DELETE CASCADE;

CREATE INDEX IF NOT EXISTS messages_conversation_idx ON messages (conversation_id, created_at);

COMMIT;
