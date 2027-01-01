package semantic

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

const testModelRevisionOverride = "abcdef0123456789abcdef0123456789abcdef01"

func TestModelRevisionValidationAndKey(t *testing.T) {
	if !IsValidModelRevision(testModelRevision) {
		t.Fatal("expected fixture revision to be valid")
	}
	for _, invalid := range []string{"main", "1234", testModelRevision + "0", "g" + testModelRevision[1:]} {
		if IsValidModelRevision(invalid) {
			t.Errorf("revision %q should be rejected", invalid)
		}
	}
	if got := ModelKey("owner/model", testModelRevision); got != "owner/model@"+testModelRevision {
		t.Fatalf("model key = %q", got)
	}
	if got := ModelKey("owner/model", ""); got != "owner/model" {
		t.Fatalf("unresolved model key = %q", got)
	}
}

func TestActiveModelIDUsesPersistedRevisionAndExplicitOverride(t *testing.T) {
	t.Setenv(modelRevisionEnvironment, "")
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "model-revision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctx := context.Background()
	if _, err := db.Exec(`
		CREATE TABLE semantic_model_state (
			model_id TEXT PRIMARY KEY,
			revision TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)
	`); err != nil {
		t.Fatal(err)
	}
	if got := ActiveModelID(ctx, db); got != ModelID {
		t.Fatalf("model key before revision resolution = %q, want %q", got, ModelID)
	}
	persisted, err := persistModelRevision(ctx, db, testModelRevision)
	if err != nil {
		t.Fatalf("persist model revision: %v", err)
	}
	if !persisted {
		t.Fatal("model revision was not persisted")
	}
	if got, want := ActiveModelID(ctx, db), ModelKey(ModelID, testModelRevision); got != want {
		t.Fatalf("active model key = %q, want %q", got, want)
	}

	t.Setenv(modelRevisionEnvironment, testModelRevisionOverride)
	if got, want := ActiveModelID(ctx, db), ModelKey(ModelID, testModelRevisionOverride); got != want {
		t.Fatalf("explicit revision key = %q, want %q", got, want)
	}
}

func TestPersistModelRevisionRejectsInvalidSHA(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "invalid-model-revision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE semantic_model_state (
			model_id TEXT PRIMARY KEY,
			revision TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := persistModelRevision(context.Background(), db, "main"); err == nil {
		t.Fatal("expected a branch name to be rejected")
	}
}
