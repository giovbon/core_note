CREATE TABLE note_code_settings (
    note_id TEXT PRIMARY KEY REFERENCES notes(id) ON DELETE CASCADE,
    language TEXT NOT NULL CHECK (language IN (
        'plain', 'markdown', 'javascript', 'typescript', 'python',
        'go', 'json', 'html', 'css', 'sql', 'yaml'
    ))
);
