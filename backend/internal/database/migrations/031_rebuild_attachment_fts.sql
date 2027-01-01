-- Rebuild the full-text index for existing databases as well as fresh installs.
-- This repairs stale/missing filename rows left by earlier FTS trigger versions.
DELETE FROM notes_fts;
DELETE FROM note_fts_keys;

INSERT INTO note_fts_keys(note_id)
SELECT id FROM notes ORDER BY id;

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
