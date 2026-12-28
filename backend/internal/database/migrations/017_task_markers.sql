-- User-defined uppercase marker words (for example TODO) that turn matching
-- occurrences followed by a colon into task entries in the sidebar.
CREATE TABLE task_markers (
    marker   TEXT PRIMARY KEY,
    position INTEGER NOT NULL DEFAULT 0
);

INSERT INTO task_markers(marker, position) VALUES ('TODO', 0);
