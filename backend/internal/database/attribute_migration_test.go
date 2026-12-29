package database

import (
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"
)

func TestLabelsOnlyMigrationPreservesLegacyRelationsAsTags(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "legacy-relations.db"))
	if err != nil {
		t.Fatalf("open SQLite: %v", err)
	}
	defer db.Close()

	legacyMigrations := []string{
		"migrations/001_initial.sql",
		"migrations/002_document_storage.sql",
		"migrations/003_attachment_blobs.sql",
		"migrations/004_attachment_parent.sql",
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("create migration ledger: %v", err)
	}
	for _, name := range legacyMigrations {
		contents, err := fs.ReadFile(migrationFiles, name)
		if err != nil {
			t.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := db.Exec(string(contents)); err != nil {
			t.Fatalf("apply migration %s: %v", name, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES(?, 'now')`, name); err != nil {
			t.Fatalf("record migration %s: %v", name, err)
		}
	}

	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('legacy-note', 'Legacy', 'text', 'text/plain', '', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert legacy note: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
		VALUES('legacy-rel', 'legacy-note', 'relation', 'related', 'other', 1, 0, 'now', 'now')
	`); err != nil {
		t.Fatalf("insert legacy relation: %v", err)
	}

	if err := migrate(db, migrationFiles); err != nil {
		t.Fatalf("apply pending migrations: %v", err)
	}

	var name, value string
	var inheritable int
	if err := db.QueryRow(`SELECT name, value, is_inheritable FROM attributes WHERE id = 'legacy-rel'`).Scan(&name, &value, &inheritable); err != nil {
		t.Fatalf("read migrated attribute: %v", err)
	}
	if name != "related" || value != "other" || inheritable != 1 {
		t.Fatalf("migrated attribute = %q/%q/%d, want related/other/1", name, value, inheritable)
	}
	var kindColumns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('attributes') WHERE name = 'kind'`).Scan(&kindColumns); err != nil {
		t.Fatalf("inspect attributes schema: %v", err)
	}
	if kindColumns != 0 {
		t.Fatalf("attributes still has kind column")
	}
}

func TestTagsMigrationDeduplicatesAndEnforcesUniqueness(t *testing.T) {
	names := migrationNames(t)
	db := openAtMigrationVersion(t, names, 20)
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES('note-1', 'Note', 'text', 'text/plain', '', 'now', 'now')
	`); err != nil {
		t.Fatalf("insert note: %v", err)
	}
	for _, statement := range []string{
		`INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
		 VALUES('tag-1', 'note-1', 'label', 'Tags', 'Go', 0, 0, 'now', 'now')`,
		`INSERT INTO attributes(id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at)
		 VALUES('tag-2', 'note-1', 'label', ' tags ', 'go', 1, 1, 'now', 'now')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("insert duplicate attribute: %v", err)
		}
	}
	if err := migrate(db, migrationFiles); err != nil {
		t.Fatalf("apply pending migrations: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM attributes`).Scan(&count); err != nil {
		t.Fatalf("count attributes: %v", err)
	}
	if count != 1 {
		t.Fatalf("deduplicated attributes = %d, want 1", count)
	}
	if _, err := db.Exec(`
		INSERT INTO attributes(id, note_id, name, value, is_inheritable, position, created_at, updated_at)
		VALUES('tag-3', 'note-1', 'TAGS', 'GO', 0, 2, 'now', 'now')
	`); err == nil {
		t.Fatal("unique tag constraint allowed a case-insensitive duplicate")
	}
}
