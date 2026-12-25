-- Кто может видеть списки подписок и подписчиков.
BEGIN;

ALTER TABLE privacy_settings
    ADD COLUMN IF NOT EXISTS who_can_see_subscriptions TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_see_subscriptions IN ('all', 'friends', 'friends_of_friends', 'nobody'));

ALTER TABLE privacy_settings
    ADD COLUMN IF NOT EXISTS who_can_see_subscribers TEXT NOT NULL DEFAULT 'all'
        CHECK (who_can_see_subscribers IN ('all', 'friends', 'friends_of_friends', 'nobody'));

COMMENT ON COLUMN privacy_settings.who_can_see_subscriptions
    IS 'Кто видит список моих подписок: all, friends, friends_of_friends, nobody';
COMMENT ON COLUMN privacy_settings.who_can_see_subscribers
    IS 'Кто видит список моих подписчиков: all, friends, friends_of_friends, nobody';

COMMIT;
