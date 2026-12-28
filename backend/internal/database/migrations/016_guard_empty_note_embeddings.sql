-- Semantic vectors are meaningful only for notes with searchable body text
-- or descriptive local labels. Remove legacy invalid vectors and enforce the
-- invariant for future writes (including concurrent or test-created rows).
DELETE FROM note_embeddings
WHERE note_id IN (
    SELECT n.id
    FROM notes n
    WHERE n.is_deleted = 0
      AND trim(COALESCE(n.content, '')) = ''
      AND NOT EXISTS (
          SELECT 1
          FROM attributes a
          WHERE a.note_id = n.id
            AND a.kind = 'label'
            AND (trim(a.name) <> '' OR trim(a.value) <> '')
      )
);

CREATE TRIGGER note_embeddings_require_content_insert
BEFORE INSERT ON note_embeddings
WHEN NOT EXISTS (
    SELECT 1
    FROM notes n
    WHERE n.id = NEW.note_id
      AND n.is_deleted = 0
      AND (
          trim(COALESCE(n.content, '')) <> ''
          OR EXISTS (
              SELECT 1
              FROM attributes a
              WHERE a.note_id = n.id
                AND a.kind = 'label'
                AND (trim(a.name) <> '' OR trim(a.value) <> '')
          )
      )
)
BEGIN
    SELECT RAISE(IGNORE);
END;

CREATE TRIGGER note_embeddings_require_content_update
BEFORE UPDATE OF note_id, model_id, dimensions, vector, note_updated_at ON note_embeddings
WHEN NOT EXISTS (
    SELECT 1
    FROM notes n
    WHERE n.id = NEW.note_id
      AND n.is_deleted = 0
      AND (
          trim(COALESCE(n.content, '')) <> ''
          OR EXISTS (
              SELECT 1
              FROM attributes a
              WHERE a.note_id = n.id
                AND a.kind = 'label'
                AND (trim(a.name) <> '' OR trim(a.value) <> '')
          )
      )
)
BEGIN
    SELECT RAISE(IGNORE);
END;
