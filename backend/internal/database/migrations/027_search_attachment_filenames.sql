-- Include user-visible attachment filenames in the owning note's lexical
-- search document. File bytes are never read or indexed; inline images are
-- excluded because they are content assets rather than file-panel attachments.

DROP TRIGGER IF EXISTS notes_fts_insert;
DROP TRIGGER IF EXISTS notes_fts_update;
DROP TRIGGER IF EXISTS notes_fts_delete;

CREATE TRIGGER notes_fts_insert AFTER INSERT ON notes BEGIN
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = new.id;
END;

CREATE TRIGGER notes_fts_update AFTER UPDATE OF title, content, type, search_content ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = new.id;
END;

CREATE TRIGGER notes_fts_delete AFTER DELETE ON notes BEGIN
    DELETE FROM notes_fts WHERE note_id = old.id;
END;

-- Rebuild an owner's FTS row when an attachment is added or removed from
-- the file list by renaming it or toggling its inline status.
CREATE TRIGGER note_attachments_fts_insert AFTER INSERT ON note_attachments BEGIN
    DELETE FROM notes_fts WHERE note_id = new.note_id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = new.note_id;
END;

CREATE TRIGGER note_attachments_fts_update AFTER UPDATE OF file_name, is_inline ON note_attachments BEGIN
    DELETE FROM notes_fts WHERE note_id = new.note_id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = new.note_id;
END;

-- Moving an attachment changes its searchable owner. Refresh both notes.
CREATE TRIGGER note_attachments_fts_owner_update AFTER UPDATE OF note_id ON note_attachments
WHEN old.note_id <> new.note_id BEGIN
    DELETE FROM notes_fts WHERE note_id = old.note_id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = old.note_id;

    DELETE FROM notes_fts WHERE note_id = new.note_id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = new.note_id;
END;

CREATE TRIGGER note_attachments_fts_delete AFTER DELETE ON note_attachments BEGIN
    DELETE FROM notes_fts WHERE note_id = old.note_id;
    INSERT INTO notes_fts(note_id, title, content)
    SELECT n.id, n.title,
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
    WHERE n.id = old.note_id;
END;

-- Existing attachments become searchable immediately after this migration.
DELETE FROM notes_fts;
INSERT INTO notes_fts(note_id, title, content)
SELECT n.id, n.title,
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
FROM notes n;
