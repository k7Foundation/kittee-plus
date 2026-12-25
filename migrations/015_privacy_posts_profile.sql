-- Расширенные настройки конфиденциальности: видимость постов и тип профиля.
BEGIN;

ALTER TABLE privacy_settings
    ADD COLUMN IF NOT EXISTS who_can_view_posts TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_view_posts IN ('all', 'friends', 'friends_of_friends'));

ALTER TABLE privacy_settings
    ADD COLUMN IF NOT EXISTS profile_type TEXT NOT NULL DEFAULT 'public'
        CHECK (profile_type IN ('public', 'private'));

COMMENT ON COLUMN privacy_settings.who_can_view_posts IS 'Кто видит посты: all, friends, friends_of_friends';
COMMENT ON COLUMN privacy_settings.profile_type IS 'Тип профиля: public (открытый), private (закрытый — только друзья)';

COMMIT;
