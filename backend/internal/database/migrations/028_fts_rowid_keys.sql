-- Give each note a stable FTS rowid. note_id remains in the virtual table
-- for existing joins, but all maintenance deletes use the integer rowid.
-- The mapping is cleaned up explicitly after note/attachment triggers run.
CREATE TABLE note_fts_keys (
    fts_rowid INTEGER PRIMARY KEY AUTOINCREMENT,
    note_id   TEXT NOT NULL UNIQUE
);

DROP TRIGGER IF EXISTS notes_fts_insert;
DROP TRIGGER IF EXISTS notes_fts_update;
DROP TRIGGER IF EXISTS notes_fts_delete;
DROP TRIGGER IF EXISTS note_attachments_fts_insert;
DROP TRIGGER IF EXISTS note_attachments_fts_update;
DROP TRIGGER IF EXISTS note_attachments_fts_owner_update;
DROP TRIGGER IF EXISTS note_attachments_fts_delete;

INSERT INTO note_fts_keys(note_id)
SELECT id FROM notes ORDER BY id;

DELETE FROM notes_fts;
INSERT INTO notes_fts(rowid, note_id, title, content)
SELECT k.fts_rowid, n.id, n.title,
       trim(
           (CASE
               WHEN n.type IN ('text', 'code') THEN n.content
               ELSE COALESCE(n.search_content, '')
           END)
           || char(10)
           || COALESCE((
               SELECT group_concat(a.file_name, char(10))
               FROM note_attachments a
               WHERE a.note_id = n.id AND a.is_inline = 0
           ), '')
       )
FROM notes n
JOIN note_fts_keys k ON k.note_id = n.id;

CREATE TRIGGER notes_fts_insert AFTER INSERT ON notes BEGIN
    INSERT INTO note_fts_keys(note_id) VALUES(new.id)
    ON CONFLICT(note_id) DO NOTHING;
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.id;
END;

CREATE TRIGGER notes_fts_update AFTER UPDATE OF title, content, type, search_content ON notes BEGIN
    INSERT INTO note_fts_keys(note_id) VALUES(new.id)
    ON CONFLICT(note_id) DO NOTHING;
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.id;
END;

CREATE TRIGGER notes_fts_delete AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.id);
    DELETE FROM note_fts_keys WHERE note_id = old.id;
END;

CREATE TRIGGER note_attachments_fts_insert AFTER INSERT ON note_attachments BEGIN
    INSERT OR IGNORE INTO note_fts_keys(note_id)
    SELECT id FROM notes WHERE id = new.note_id;
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = new.note_id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.note_id;
END;

CREATE TRIGGER note_attachments_fts_update AFTER UPDATE OF file_name, is_inline ON note_attachments BEGIN
    INSERT OR IGNORE INTO note_fts_keys(note_id)
    SELECT id FROM notes WHERE id = new.note_id;
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = new.note_id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.note_id;
END;

CREATE TRIGGER note_attachments_fts_owner_update AFTER UPDATE OF note_id ON note_attachments
WHEN old.note_id <> new.note_id BEGIN
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.note_id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = old.note_id;

    INSERT INTO note_fts_keys(note_id) VALUES(new.note_id)
    ON CONFLICT(note_id) DO NOTHING;
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = new.note_id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = new.note_id;
END;

CREATE TRIGGER note_attachments_fts_delete AFTER DELETE ON note_attachments BEGIN
    DELETE FROM notes_fts
    WHERE rowid = (SELECT fts_rowid FROM note_fts_keys WHERE note_id = old.note_id);
    INSERT INTO notes_fts(rowid, note_id, title, content)
    SELECT k.fts_rowid, n.id, n.title,
           trim(
               (CASE
                   WHEN n.type IN ('text', 'code') THEN n.content
                   ELSE COALESCE(n.search_content, '')
               END)
               || char(10)
               || COALESCE((
                   SELECT group_concat(a.file_name, char(10))
                   FROM note_attachments a
                   WHERE a.note_id = n.id AND a.is_inline = 0
               ), '')
           )
    FROM notes n
    JOIN note_fts_keys k ON k.note_id = n.id
    WHERE n.id = old.note_id;
END;
