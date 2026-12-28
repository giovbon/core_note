CREATE TABLE note_embeddings (
    note_id         TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE,
    model_id        TEXT NOT NULL,
    dimensions      INTEGER NOT NULL,
    vector          BLOB NOT NULL,
    note_updated_at TEXT NOT NULL,
    embedded_at     TEXT NOT NULL
);

CREATE INDEX idx_note_embeddings_model ON note_embeddings(model_id);
