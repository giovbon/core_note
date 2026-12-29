-- Store unit-normalized vectors for dot-product cosine scoring.
-- The normal indexer regenerates stale rows; note content remains untouched.
UPDATE note_embeddings SET note_updated_at = '';
