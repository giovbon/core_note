-- Soft-deleted notes remain in the Limbo with their original hierarchy until
-- the retention period expires. Legacy rows marked as deleted receive a
-- timestamp so they expire according to their last update.
ALTER TABLE notes ADD COLUMN deleted_at TEXT;

UPDATE notes SET deleted_at = updated_at WHERE is_deleted = 1 AND deleted_at IS NULL;

CREATE INDEX idx_notes_limbo ON notes(is_deleted, deleted_at);
