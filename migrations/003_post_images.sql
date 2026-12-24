BEGIN;

CREATE TABLE IF NOT EXISTS post_images (
    id         BIGSERIAL PRIMARY KEY,
    post_id    BIGINT NOT NULL REFERENCES posts (id) ON DELETE CASCADE,
    path       TEXT NOT NULL,
    thumb_path TEXT,
    mime_type  TEXT NOT NULL,
    width      INTEGER NOT NULL,
    height     INTEGER NOT NULL,
    size_bytes BIGINT NOT NULL,
    position   INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS post_images_post_id_idx ON post_images (post_id, position);

COMMENT ON TABLE post_images IS 'Kittee Plus post attachments';
COMMENT ON COLUMN post_images.path IS 'Path relative to /var/www/kitteeplus/uploads';
COMMENT ON COLUMN post_images.thumb_path IS 'Path to generated thumbnail, if any';

COMMIT;
