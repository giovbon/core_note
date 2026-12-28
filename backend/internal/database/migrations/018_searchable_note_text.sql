-- Search must index user-authored text, not structured editor payloads such as
-- the JSON of a drawing. Structured note types store their extracted text here;
-- plain text and code notes continue to be indexed from content directly.
ALTER TABLE notes ADD COLUMN search_content TEXT;

DROP TRIGGER IF EXISTS notes_fts_insert;
DROP TRIGGER IF EXISTS notes_fts_update;
DROP TRIGGER IF EXISTS notes_fts_delete;

CREATE TRIGGER notes_fts_insert AFTER INSERT ON notes BEGIN
    INSERT INTO notes_fts(note_id, title, content)
    VALUES (
        new.id,
        new.title,
        CASE
            WHEN new.type IN ('text', 'code') THEN new.content
            ELSE COALESCE(new.search_content, '')
        END
    );
END;

CREATE TRIGGER notes_fts_update AFTER UPDATE OF title, content, type, search_content ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
    INSERT INTO notes_fts(note_id, title, content)
    VALUES (
        new.id,
        new.title,
        CASE
            WHEN new.type IN ('text', 'code') THEN new.content
            ELSE COALESCE(new.search_content, '')
        END
    );
END;

CREATE TRIGGER notes_fts_delete AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
END;

DELETE FROM notes_fts;
INSERT INTO notes_fts(note_id, title, content)
SELECT id, title,
       CASE
           WHEN type IN ('text', 'code') THEN content
           ELSE COALESCE(search_content, '')
       END
FROM notes;
