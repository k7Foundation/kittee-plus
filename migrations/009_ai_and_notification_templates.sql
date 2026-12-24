-- Метка ИИ-постов и шаблонные уведомления.
BEGIN;

ALTER TABLE posts ADD COLUMN IF NOT EXISTS ai_generated BOOLEAN NOT NULL DEFAULT false;

ALTER TABLE notifications ADD COLUMN IF NOT EXISTS template TEXT NOT NULL DEFAULT '';
ALTER TABLE notifications ADD COLUMN IF NOT EXISTS params JSONB NOT NULL DEFAULT '{}'::jsonb;

COMMENT ON COLUMN posts.ai_generated IS 'Пост сгенерирован ИИ (например, создан через MCP)';
COMMENT ON COLUMN notifications.template IS 'Ключ шаблона уведомления для локализации на клиенте: like_post, like_photos, comment_post, follow_user';
COMMENT ON COLUMN notifications.params IS 'Плейсхолдеры шаблона уведомления: actor, preview';

COMMIT;
