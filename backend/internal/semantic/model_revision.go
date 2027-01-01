package semantic

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"
)

const modelRevisionEnvironment = "EMBEDDING_MODEL_REVISION"

// IsValidModelRevision accepts only a full 40-character Hugging Face Git SHA.
// Branch names and tags are never persisted as embedding identities.
func IsValidModelRevision(value string) bool {
	if len(value) != 40 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

// ModelKey distinguishes vectors created by different immutable revisions.
func ModelKey(modelID, revision string) string {
	revision = strings.ToLower(strings.TrimSpace(revision))
	if revision == "" {
		return modelID
	}
	return modelID + "@" + revision
}

func configuredModelRevision() string {
	return strings.ToLower(strings.TrimSpace(os.Getenv(modelRevisionEnvironment)))
}

// StoredModelRevision returns the explicit revision override, if present,
// otherwise the last immutable revision resolved and saved by the worker.
func StoredModelRevision(ctx context.Context, db *sql.DB) string {
	if value := configuredModelRevision(); value != "" {
		return value
	}
	if db == nil {
		return ""
	}
	var revision string
	err := db.QueryRowContext(ctx,
		"SELECT revision FROM semantic_model_state WHERE model_id = ?",
		ModelID,
	).Scan(&revision)
	if err != nil || !IsValidModelRevision(revision) {
		return ""
	}
	return strings.ToLower(revision)
}

// ActiveModelID returns the exact embedding key to use in SQL queries. The
// migration isolates vectors from the old floating model reference.
func ActiveModelID(ctx context.Context, db *sql.DB) string {
	return ModelKey(ModelID, StoredModelRevision(ctx, db))
}

// persistModelRevision saves the resolved SHA. It returns false only for
// small unit-test databases that intentionally do not run app migrations.
func persistModelRevision(ctx context.Context, db *sql.DB, revision string) (bool, error) {
	if db == nil {
		return false, nil
	}
	if !IsValidModelRevision(revision) {
		return false, fmt.Errorf("invalid semantic model revision %q", revision)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO semantic_model_state(model_id, revision, updated_at)
		VALUES(?, ?, ?)
		ON CONFLICT(model_id) DO UPDATE SET
			revision = excluded.revision,
			updated_at = excluded.updated_at
	`, ModelID, strings.ToLower(revision), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "no such table: semantic_model_state") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
