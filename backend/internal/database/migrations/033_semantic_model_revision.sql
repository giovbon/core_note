-- Pin every persisted embedding to the immutable Hub commit that produced it.
CREATE TABLE semantic_model_state (
    model_id   TEXT PRIMARY KEY,
    revision   TEXT NOT NULL CHECK(length(revision) = 40),
    updated_at TEXT NOT NULL
);

-- Existing vectors came from a floating reference. Their exact source commit
-- is unknowable, so isolate them and re-embed from the original note content.
UPDATE note_embeddings
SET model_id = model_id || '@legacy-unpinned'
WHERE instr(model_id, '@') = 0;
