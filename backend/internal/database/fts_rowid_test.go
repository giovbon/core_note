package database

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFTSRowIDMappingTracksNoteAndAttachmentChanges(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fts-rowids.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	const timestamp = "2026-12-31T12:00:00Z"
	insertNote := func(id, title, content string) {
		t.Helper()
		_, err := db.Exec(`
			INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
			VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)
		`, id, title, content, timestamp, timestamp)
		if err != nil {
			t.Fatalf("insert note %s: %v", id, err)
		}
	}
	insertNote("fts-note-a", "First title", "old searchable body")
	insertNote("fts-note-b", "Second title", "second searchable body")

	var originalRowID int64
	if err := db.QueryRow(`SELECT fts_rowid FROM note_fts_keys WHERE note_id = ?`, "fts-note-a").Scan(&originalRowID); err != nil {
		t.Fatalf("read stable FTS rowid: %v", err)
	}

	readFTS := func(noteID string) (int64, string) {
		t.Helper()
		var rowID int64
		var content string
		if err := db.QueryRow(`SELECT rowid, content FROM notes_fts WHERE note_id = ?`, noteID).Scan(&rowID, &content); err != nil {
			t.Fatalf("read FTS row for %s: %v", noteID, err)
		}
		return rowID, content
	}
	rowID, content := readFTS("fts-note-a")
	if rowID != originalRowID || !strings.Contains(content, "old searchable body") {
		t.Fatalf("initial FTS row = (%d, %q), want rowid %d and original body", rowID, content, originalRowID)
	}

	if _, err := db.Exec(`UPDATE notes SET title = ?, content = ?, updated_at = ? WHERE id = ?`,
		"Updated title", "new searchable body", timestamp, "fts-note-a"); err != nil {
		t.Fatalf("update note: %v", err)
	}
	rowID, content = readFTS("fts-note-a")
	if rowID != originalRowID || !strings.Contains(content, "new searchable body") || strings.Contains(content, "old searchable body") {
		t.Fatalf("updated FTS row = (%d, %q), stable rowid %d and only new body expected", rowID, content, originalRowID)
	}

	const blobHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := db.Exec(`INSERT INTO blobs(sha256, size, media_type, created_at) VALUES(?, 1, 'text/plain', ?)`, blobHash, timestamp); err != nil {
		t.Fatalf("insert attachment blob: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_attachments(id, note_id, blob_sha256, file_name, created_at, parent_id)
		VALUES('fts-attachment', 'fts-note-a', ?, 'unique-report-name.txt', ?, 'fts-note-a')
	`, blobHash, timestamp); err != nil {
		t.Fatalf("insert attachment: %v", err)
	}
	_, content = readFTS("fts-note-a")
	if !strings.Contains(content, "unique-report-name.txt") {
		t.Fatalf("attachment filename missing from FTS content: %q", content)
	}

	if _, err := db.Exec(`UPDATE note_attachments SET file_name = ? WHERE id = ?`, "renamed-report.txt", "fts-attachment"); err != nil {
		t.Fatalf("rename attachment: %v", err)
	}
	_, content = readFTS("fts-note-a")
	if !strings.Contains(content, "renamed-report.txt") || strings.Contains(content, "unique-report-name.txt") {
		t.Fatalf("renamed attachment FTS content = %q", content)
	}

	if _, err := db.Exec(`UPDATE note_attachments SET is_inline = 1 WHERE id = ?`, "fts-attachment"); err != nil {
		t.Fatalf("mark attachment inline: %v", err)
	}
	_, content = readFTS("fts-note-a")
	if strings.Contains(content, "renamed-report.txt") {
		t.Fatalf("inline attachment should not be searchable: %q", content)
	}

	if _, err := db.Exec(`UPDATE note_attachments SET is_inline = 0, note_id = ?, parent_id = ? WHERE id = ?`,
		"fts-note-b", "fts-note-b", "fts-attachment"); err != nil {
		t.Fatalf("move attachment owner: %v", err)
	}
	_, content = readFTS("fts-note-a")
	if strings.Contains(content, "renamed-report.txt") {
		t.Fatalf("old owner still contains moved attachment: %q", content)
	}
	_, content = readFTS("fts-note-b")
	if !strings.Contains(content, "renamed-report.txt") {
		t.Fatalf("new owner is missing moved attachment: %q", content)
	}

	if _, err := db.Exec(`DELETE FROM note_attachments WHERE id = ?`, "fts-attachment"); err != nil {
		t.Fatalf("delete attachment: %v", err)
	}
	_, content = readFTS("fts-note-b")
	if strings.Contains(content, "renamed-report.txt") {
		t.Fatalf("deleted attachment remains searchable: %q", content)
	}

	if _, err := db.Exec(`UPDATE notes SET is_deleted = 1 WHERE id = ?`, "fts-note-b"); err != nil {
		t.Fatalf("soft-delete note: %v", err)
	}
	var titleMatches int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_title_fts WHERE note_title_fts MATCH ?`, `"Second"`).Scan(&titleMatches); err != nil {
		t.Fatalf("query title FTS after soft-delete: %v", err)
	}
	if titleMatches != 0 {
		t.Fatalf("soft-deleted title matches = %d, want 0", titleMatches)
	}
	if _, err := db.Exec(`UPDATE notes SET is_deleted = 0 WHERE id = ?`, "fts-note-b"); err != nil {
		t.Fatalf("restore note: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_title_fts WHERE note_title_fts MATCH ?`, `"Second"`).Scan(&titleMatches); err != nil {
		t.Fatalf("query title FTS after restore: %v", err)
	}
	if titleMatches != 1 {
		t.Fatalf("restored title matches = %d, want 1", titleMatches)
	}

	if _, err := db.Exec(`DELETE FROM notes WHERE id = ?`, "fts-note-a"); err != nil {
		t.Fatalf("delete note: %v", err)
	}
	var mappingCount, lexicalCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_fts_keys WHERE note_id = ?`, "fts-note-a").Scan(&mappingCount); err != nil {
		t.Fatalf("count deleted note mapping: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE note_id = ?`, "fts-note-a").Scan(&lexicalCount); err != nil {
		t.Fatalf("count deleted note FTS rows: %v", err)
	}
	if mappingCount != 0 || lexicalCount != 0 {
		t.Fatalf("deleted note left mapping=%d FTS rows=%d", mappingCount, lexicalCount)
	}

	var orphaned int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM note_fts_keys k
		LEFT JOIN notes n ON n.id = k.note_id
		WHERE n.id IS NULL
	`).Scan(&orphaned); err != nil {
		t.Fatalf("count orphaned FTS keys: %v", err)
	}
	if orphaned != 0 {
		t.Fatalf("orphaned FTS keys = %d, want 0", orphaned)
	}
}
