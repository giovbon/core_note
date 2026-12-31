-- Trigram candidates make substring title suggestions independent of
-- the total note count. The shared key table keeps rowid deletes indexed.
CREATE VIRTUAL TABLE note_title_fts USING fts5(
    note_id UNINDEXED,
    title,
    tokenize = 'trigram case_sensitive 0'
);

-- Supports the empty-query suggestion list without a full sort.
CREATE INDEX idx_notes_active_suggestion_order
    ON notes(is_deleted, length(title), title COLLATE NOCASE, updated_at DESC);

CREATE TRIGGER note_title_fts_insert AFTER INSERT ON notes BEGIN
    INSERT INTO note_fts_keys(note_id) VALUES(new.id)
    ON CONFLICT(note_id) DO NOTHING;
    INSERT INTO note_title_fts(rowid, note_id, title)
    SELECT k.fts_rowid, n.id, n.title
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.id AND n.is_deleted = 0;
END;

CREATE TRIGGER note_title_fts_update AFTER UPDATE OF title, is_deleted ON notes BEGIN
    INSERT INTO note_fts_keys(note_id) VALUES(new.id)
    ON CONFLICT(note_id) DO NOTHING;
    DELETE FROM note_title_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.id);
    INSERT INTO note_title_fts(rowid, note_id, title)
    SELECT k.fts_rowid, n.id, n.title
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.id AND n.is_deleted = 0;
END;

-- Combine both FTS cleanups before dropping the shared mapping row.
DROP TRIGGER IF EXISTS notes_fts_delete;
CREATE TRIGGER notes_fts_delete AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.id);
    DELETE FROM note_title_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.id);
    DELETE FROM note_fts_keys WHERE note_id = old.id;
END;

INSERT INTO note_title_fts(rowid, note_id, title)
SELECT k.fts_rowid, n.id, n.title
FROM notes n
JOIN note_fts_keys k ON k.note_id = n.id
WHERE n.is_deleted = 0;
