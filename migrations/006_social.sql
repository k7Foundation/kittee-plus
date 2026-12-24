BEGIN;

ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url TEXT;

ALTER TABLE post_images ADD COLUMN IF NOT EXISTS uploader_id BIGINT REFERENCES users (id) ON DELETE CASCADE;
ALTER TABLE post_images ALTER COLUMN post_id DROP NOT NULL;

CREATE TABLE IF NOT EXISTS post_likes (
    user_id    BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id    BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);
CREATE INDEX IF NOT EXISTS post_likes_post_idx ON post_likes (post_id);

CREATE TABLE IF NOT EXISTS post_views (
    user_id   BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    post_id   BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    viewed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, post_id)
);

CREATE TABLE IF NOT EXISTS user_interests (
    user_id BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    keyword TEXT NOT NULL,
    weight  REAL NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, keyword)
);

COMMIT;
