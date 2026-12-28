-- Embedding input now includes local labels, so rebuild every vector.
DELETE FROM note_embeddings;
DELETE FROM note_embedding_skips;
