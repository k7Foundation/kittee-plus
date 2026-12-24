-- Настройки конфиденциальности пользователей.
BEGIN;

CREATE TABLE IF NOT EXISTS privacy_settings (
    user_id                BIGINT PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    who_can_message_first  TEXT NOT NULL DEFAULT 'request'
        CHECK (who_can_message_first IN ('all', 'request', 'nobody')),
    who_can_friend_request TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_friend_request IN ('all', 'friends_of_friends', 'nobody')),
    who_can_comment        TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_comment IN ('all', 'friends', 'nobody')),
    updated_at             TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE privacy_settings IS 'Настройки конфиденциальности пользователя';
COMMENT ON COLUMN privacy_settings.who_can_message_first IS 'Кто может написать первым: all, request, nobody';
COMMENT ON COLUMN privacy_settings.who_can_friend_request IS 'Кто может добавить в друзья первым: all, friends_of_friends, nobody';
COMMENT ON COLUMN privacy_settings.who_can_comment IS 'Кто может комментировать посты: all, friends, nobody';

COMMIT;
