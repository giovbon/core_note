-- Attributes are now simply tags: name, optional value and inheritance flag.
-- Rebuild the table to drop the legacy kind column and enforce one local tag
-- per note/name/value (case-insensitive, trimming surrounding whitespace).
CREATE TABLE attributes_new (
    id             TEXT PRIMARY KEY,
    note_id        TEXT NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
    name           TEXT NOT NULL,
    value          TEXT NOT NULL DEFAULT '',
    is_inheritable INTEGER NOT NULL DEFAULT 0 CHECK (is_inheritable IN (0, 1)),
    position       INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);

-- Keep one row when legacy data contains duplicate tags, preferring the
-- inheritable variant and then the oldest row.
INSERT INTO attributes_new(id, note_id, name, value, is_inheritable, position, created_at, updated_at)
SELECT a.id, a.note_id, a.name, a.value, a.is_inheritable, a.position, a.created_at, a.updated_at
FROM attributes a
WHERE a.rowid = (
    SELECT b.rowid
    FROM attributes b
    WHERE b.note_id = a.note_id
      AND lower(trim(b.name)) = lower(trim(a.name))
      AND lower(trim(b.value)) = lower(trim(a.value))
    ORDER BY b.is_inheritable DESC, b.rowid ASC
    LIMIT 1
);

DROP TABLE attributes;
ALTER TABLE attributes_new RENAME TO attributes;

CREATE INDEX idx_attributes_note_position ON attributes(note_id, position, name);
CREATE INDEX idx_attributes_name_value ON attributes(name, value);
CREATE UNIQUE INDEX idx_attributes_note_unique ON attributes(note_id, lower(trim(name)), lower(trim(value)));
