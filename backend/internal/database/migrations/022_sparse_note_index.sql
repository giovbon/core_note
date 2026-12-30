-- Experimental inverted index for Ambore-style sparse document representations.
-- Sparse terms are stored independently from dense note embeddings.
CREATE TABLE note_sparse_documents (
    note_id          TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE,
    model_id         TEXT NOT NULL,
    vocabulary_size  INTEGER NOT NULL CHECK (vocabulary_size > 0),
    note_updated_at  TEXT NOT NULL,
    indexed_at       TEXT NOT NULL
);

CREATE INDEX idx_note_sparse_documents_model
    ON note_sparse_documents(model_id, note_updated_at);

CREATE TABLE note_sparse_terms (
    note_id  TEXT NOT NULL REFERENCES note_sparse_documents(note_id) ON DELETE CASCADE,
    term_id  INTEGER NOT NULL CHECK (term_id >= 0),
    weight   REAL NOT NULL CHECK (weight > 0),
    PRIMARY KEY(note_id, term_id)
);

CREATE INDEX idx_note_sparse_terms_term_note
    ON note_sparse_terms(term_id, note_id);
