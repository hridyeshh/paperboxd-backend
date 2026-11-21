DROP TABLE IF EXISTS message_media;
DELETE FROM message_attachments WHERE kind IN ('photo', 'video', 'gif', 'sticker');
ALTER TABLE message_attachments DROP CONSTRAINT IF EXISTS message_attachments_kind_check;
ALTER TABLE message_attachments ADD CONSTRAINT message_attachments_kind_check
    CHECK (kind IN ('book', 'list', 'thought', 'profile', 'fusion'));
