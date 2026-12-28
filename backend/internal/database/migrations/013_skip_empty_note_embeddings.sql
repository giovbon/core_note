CREATE TABLE note_embedding_skips (
    note_id         TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE,
    note_updated_at TEXT NOT NULL
);

-- Remove embeddings generated from empty notes by older versions.
DELETE FROM note_embeddings
WHERE note_id IN (
    SELECT id FROM notes WHERE trim(content, char(9, 10, 13, 32)) = ''
);
