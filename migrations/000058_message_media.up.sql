-- Messages v1.1: photos, videos, GIFs and stickers ride as attachments.
-- See docs/MESSAGES.md.
--
-- Photos and videos are uploaded first (POST /messages/media), which stores
-- the Cloudinary result here and hands the client an id. The send then
-- attaches that id, so the server still builds every snapshot and a client
-- can only attach media it uploaded itself. GIFs and stickers are GIPHY ids,
-- looked up at send time; they need no row.

ALTER TABLE message_attachments DROP CONSTRAINT IF EXISTS message_attachments_kind_check;
ALTER TABLE message_attachments ADD CONSTRAINT message_attachments_kind_check
    CHECK (kind IN ('book', 'list', 'thought', 'profile', 'fusion', 'photo', 'video', 'gif', 'sticker'));

-- ponytail: uploads that are never sent stay here and on Cloudinary. Sweep
-- rows older than a day with no attachment when storage starts to matter.
CREATE TABLE IF NOT EXISTS message_media (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('photo', 'video')),
    url         text NOT NULL,
    poster_url  text NOT NULL DEFAULT '',
    width       int NOT NULL DEFAULT 0,
    height      int NOT NULL DEFAULT 0,
    duration_ms int NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_message_media_user ON message_media(user_id, created_at DESC);
