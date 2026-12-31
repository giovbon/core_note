-- Semantic scans constrain candidates by model and vector dimension,
-- then check that the stored vector still matches the note revision.
DROP INDEX IF EXISTS idx_note_embeddings_model;
CREATE INDEX idx_note_embeddings_model_dimensions_freshness
    ON note_embeddings(model_id, dimensions, note_updated_at, note_id);
