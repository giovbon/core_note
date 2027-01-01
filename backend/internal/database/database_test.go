package database

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestOpenAppliesSchemaAndFTSTriggers(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "notes.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('test-note', 'Initial title', 'text', 'text/plain', 'searchable sample', 'now', 'now')
	`)
	if err != nil {
		t.Fatalf("insert note: %v", err)
	}

	var found string
	if err := db.QueryRowContext(ctx, `SELECT note_id FROM notes_fts WHERE notes_fts MATCH 'searchable'`).Scan(&found); err != nil {
		t.Fatalf("FTS query after insert: %v", err)
	}
	if found != "test-note" {
		t.Fatalf("FTS found note %q, want test-note", found)
	}

	_, err = db.ExecContext(ctx, `UPDATE notes SET title = 'Updated title' WHERE id = 'test-note'`)
	if err != nil {
		t.Fatalf("update note: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes_fts WHERE notes_fts MATCH 'Initial'`).Scan(&count); err != nil {
		t.Fatalf("FTS old-title query: %v", err)
	}
	if count != 0 {
		t.Fatalf("old title still indexed, count = %d", count)
	}
}

func TestNotesFTSTriggersMatchCanonicalSearchDocument(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "fts-trigger-parity.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	canonical := func(noteID string) string {
		t.Helper()
		var content string
		if err := db.QueryRowContext(ctx, `
			SELECT trim(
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
			WHERE n.id = ?
		`, noteID).Scan(&content); err != nil {
			t.Fatalf("canonical FTS document for %s: %v", noteID, err)
		}
		return content
	}
	assertSynced := func(stage, noteID string) {
		t.Helper()
		var indexed string
		if err := db.QueryRowContext(ctx, `SELECT content FROM notes_fts WHERE note_id = ?`, noteID).Scan(&indexed); err != nil {
			t.Fatalf("%s: read FTS row for %s: %v", stage, noteID, err)
		}
		if want := canonical(noteID); indexed != want {
			t.Fatalf("%s: FTS content for %s = %q, want %q", stage, noteID, indexed, want)
		}
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO notes(id, title, type, mime, content, search_content, created_at, updated_at)
		VALUES
			('note-1', 'Primeira', 'text', 'text/plain', 'corpo um', '', 'now', 'now'),
			('note-2', 'Segunda', 'drawing', 'application/json', '{"elements":[]}', 'desenho extraido', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert notes: %v", err)
	}
	assertSynced("insert note", "note-1")
	assertSynced("insert drawing", "note-2")

	blobSHA := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := db.ExecContext(ctx, `
		INSERT INTO blobs(sha256, size, media_type, created_at)
		VALUES(?, 1, 'application/pdf', 'now')
	`, blobSHA); err != nil {
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at)
		VALUES('att-1', 'note-1', 'note-1', ?, 'manualzz.pdf', 'now')
	`, blobSHA); err != nil {
		t.Fatalf("insert attachment: %v", err)
	}
	assertSynced("insert attachment", "note-1")

	if _, err := db.ExecContext(ctx, `UPDATE note_attachments SET file_name = 'guiarenamed.pdf' WHERE id = 'att-1'`); err != nil {
		t.Fatalf("rename attachment: %v", err)
	}
	assertSynced("rename attachment", "note-1")

	if _, err := db.ExecContext(ctx, `UPDATE note_attachments SET note_id = 'note-2', parent_id = 'note-2' WHERE id = 'att-1'`); err != nil {
		t.Fatalf("move attachment owner: %v", err)
	}
	assertSynced("move attachment old owner", "note-1")
	assertSynced("move attachment new owner", "note-2")

	if _, err := db.ExecContext(ctx, `UPDATE note_attachments SET is_inline = 1 WHERE id = 'att-1'`); err != nil {
		t.Fatalf("mark attachment inline: %v", err)
	}
	assertSynced("inline attachment", "note-2")
	if _, err := db.ExecContext(ctx, `UPDATE note_attachments SET is_inline = 0 WHERE id = 'att-1'`); err != nil {
		t.Fatalf("restore attachment to file list: %v", err)
	}
	assertSynced("non-inline attachment", "note-2")

	if _, err := db.ExecContext(ctx, `UPDATE notes SET title = 'Titulo novo', content = 'corpo novo' WHERE id = 'note-1'`); err != nil {
		t.Fatalf("update note: %v", err)
	}
	assertSynced("update note", "note-1")

	if _, err := db.ExecContext(ctx, `DELETE FROM note_attachments WHERE id = 'att-1'`); err != nil {
		t.Fatalf("delete attachment: %v", err)
	}
	assertSynced("delete attachment", "note-2")

	if _, err := db.ExecContext(ctx, `DELETE FROM notes WHERE id = 'note-2'`); err != nil {
		t.Fatalf("delete note: %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes_fts WHERE note_id = 'note-2'`).Scan(&count); err != nil {
		t.Fatalf("count deleted note FTS rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("deleted note FTS rows = %d, want 0", count)
	}
}

func TestOpenConfiguresEveryPooledConnection(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "pooled-pragmas.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	if got := db.Stats().MaxOpenConnections; got != sqliteMaxOpenConnections {
		t.Fatalf("MaxOpenConnections = %d, want %d", got, sqliteMaxOpenConnections)
	}

	ctx := context.Background()
	connections := make([]*sql.Conn, sqliteMaxOpenConnections)
	for i := range connections {
		connections[i], err = db.Conn(ctx)
		if err != nil {
			t.Fatalf("open pooled connection %d: %v", i, err)
		}
		defer connections[i].Close()
	}

	for i, conn := range connections {
		t.Run(fmt.Sprintf("connection-%d", i+1), func(t *testing.T) {
			checkPragmaInt(t, ctx, conn, "foreign_keys", 1)
			checkPragmaInt(t, ctx, conn, "synchronous", 1)
			checkPragmaInt(t, ctx, conn, "busy_timeout", 5000)
			checkPragmaInt(t, ctx, conn, "temp_store", 2)

			var journalMode string
			if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
				t.Fatalf("read journal_mode: %v", err)
			}
			if journalMode != "wal" {
				t.Fatalf("journal_mode = %q, want wal", journalMode)
			}
		})
	}
}

func checkPragmaInt(t *testing.T, ctx context.Context, conn *sql.Conn, name string, want int) {
	t.Helper()
	var got int
	if err := conn.QueryRowContext(ctx, "PRAGMA "+name).Scan(&got); err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if got != want {
		t.Fatalf("%s = %d, want %d", name, got, want)
	}
}

func TestOpenHandlesConcurrentWrites(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "concurrent-writes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	const workers = 4
	const writesPerWorker = 25
	ctx := context.Background()
	var wg sync.WaitGroup
	errors := make(chan error, workers*writesPerWorker)

	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := 0; item < writesPerWorker; item++ {
				id := fmt.Sprintf("worker-%d-note-%d", worker, item)
				_, err := db.ExecContext(ctx, `
					INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
					VALUES(?, ?, 'text', 'text/plain', '', 'now', 'now')
				`, id, id)
				if err != nil {
					errors <- fmt.Errorf("insert %s: %w", id, err)
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}

	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM notes").Scan(&count); err != nil {
		t.Fatalf("count inserted notes: %v", err)
	}
	want := workers * writesPerWorker
	if count != want {
		t.Fatalf("inserted note count = %d, want %d", count, want)
	}
}

func TestRebuildAttachmentFTSMigrationRepairsExistingIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fts-rebuild.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('legacy-attachment-note', 'Nota com anexo', 'text', 'text/plain', 'corpo da nota', 'now', 'now')
	`); err != nil {
		db.Close()
		t.Fatalf("insert note: %v", err)
	}
	const blobSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, err := db.Exec(`
		INSERT INTO blobs(sha256, size, media_type, created_at)
		VALUES(?, 1, 'application/pdf', 'now')
	`, blobSHA); err != nil {
		db.Close()
		t.Fatalf("insert blob: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at)
		VALUES('legacy-attachment', 'legacy-attachment-note', 'legacy-attachment-note', ?, 'Relatorio_Gatuna_Anexo987.pdf', 'now')
	`, blobSHA); err != nil {
		db.Close()
		t.Fatalf("insert attachment: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM notes_fts WHERE note_id = 'legacy-attachment-note'`); err != nil {
		db.Close()
		t.Fatalf("remove stale FTS row: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = 'migrations/031_rebuild_attachment_fts.sql'`); err != nil {
		db.Close()
		t.Fatalf("rewind rebuild migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close old database: %v", err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen and rebuild database: %v", err)
	}
	defer db.Close()
	var noteID string
	if err := db.QueryRow(`
		SELECT note_id FROM notes_fts WHERE notes_fts MATCH ?
	`, `"Gatuna"`).Scan(&noteID); err != nil {
		t.Fatalf("search attachment filename after migration: %v", err)
	}
	if noteID != "legacy-attachment-note" {
		t.Fatalf("attachment filename search returned %q, want legacy-attachment-note", noteID)
	}
}

func TestHybridSearchFloorMigrationResetsOnlyLegacyDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hybrid-floor-migration.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO app_settings(key, value)
		VALUES('hybrid_search_semantic_floor_percent', 20)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`); err != nil {
		db.Close()
		t.Fatalf("persist legacy default: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO app_settings(key, value)
		VALUES('custom_test_setting', 35)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`); err != nil {
		db.Close()
		t.Fatalf("persist custom setting: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = 'migrations/032_default_hybrid_search_floor_zero.sql'`); err != nil {
		db.Close()
		t.Fatalf("rewind settings migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close old database: %v", err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen and migrate database: %v", err)
	}
	defer db.Close()
	var floor, custom int64
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = 'hybrid_search_semantic_floor_percent'`).Scan(&floor); err != nil {
		t.Fatalf("read migrated hybrid floor: %v", err)
	}
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = 'custom_test_setting'`).Scan(&custom); err != nil {
		t.Fatalf("read custom setting: %v", err)
	}
	if floor != 0 || custom != 35 {
		t.Fatalf("migrated settings = floor %d, custom %d; want 0 and 35", floor, custom)
	}
}
