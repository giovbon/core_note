-- Attachments can be reordered among the siblings of the same note/root.
ALTER TABLE note_attachments ADD COLUMN position INTEGER NOT NULL DEFAULT 0;

UPDATE note_attachments
SET position = (
    SELECT COUNT(*)
    FROM note_attachments earlier
    WHERE earlier.parent_id IS note_attachments.parent_id
      AND earlier.is_inline = note_attachments.is_inline
      AND (
        earlier.created_at < note_attachments.created_at
        OR (earlier.created_at = note_attachments.created_at AND earlier.id < note_attachments.id)
      )
);

CREATE INDEX idx_note_attachments_parent_position
    ON note_attachments(parent_id, is_inline, position, id);
