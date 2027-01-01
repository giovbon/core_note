package database

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestSemanticModelRevisionMigrationIsolatesUnpinnedEmbeddings(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "semantic-model-revision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Exec(`
		CREATE TABLE note_embeddings (
			note_id TEXT PRIMARY KEY,
			model_id TEXT NOT NULL
		)
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id)
		VALUES
			('legacy', 'altomar-br/pititinga-1'),
			('already-pinned', 'altomar-br/pititinga-1@0123456789abcdef0123456789abcdef01234567')
	`); err != nil {
		t.Fatal(err)
	}

	migration, err := migrationFiles.ReadFile("migrations/033_semantic_model_revision.sql")
	if err != nil {
		t.Fatalf("read semantic model revision migration: %v", err)
	}
	if _, err := db.Exec(string(migration)); err != nil {
		t.Fatalf("apply semantic model revision migration: %v", err)
	}

	var legacyModelID, pinnedModelID string
	if err := db.QueryRow("SELECT model_id FROM note_embeddings WHERE note_id = 'legacy'").Scan(&legacyModelID); err != nil {
		t.Fatal(err)
	}
	if want := "altomar-br/pititinga-1@legacy-unpinned"; legacyModelID != want {
		t.Fatalf("legacy embedding model_id = %q, want %q", legacyModelID, want)
	}
	if err := db.QueryRow("SELECT model_id FROM note_embeddings WHERE note_id = 'already-pinned'").Scan(&pinnedModelID); err != nil {
		t.Fatal(err)
	}
	if want := "altomar-br/pititinga-1@0123456789abcdef0123456789abcdef01234567"; pinnedModelID != want {
		t.Fatalf("pinned embedding model_id = %q, want %q", pinnedModelID, want)
	}

	var tableCount int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name = 'semantic_model_state'
	`).Scan(&tableCount); err != nil {
		t.Fatal(err)
	}
	if tableCount != 1 {
		t.Fatalf("semantic_model_state table count = %d, want 1", tableCount)
	}
}
