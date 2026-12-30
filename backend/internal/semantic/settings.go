package semantic

import (
	"database/sql"
	"os"
	"strings"
)

// SettingUnloadWorkerWhenIdle controls whether the Rust worker is stopped
// after an idle period to release the loaded model from memory.
const (
	SettingUnloadWorkerWhenIdle = "unload_semantic_worker_when_idle"
	defaultModelID              = "altomar-br/pititinga-1"
	defaultSparseModelID        = "altomar-br/ambore-1"
)

// ModelID is resolved once at process startup. The worker inherits the same
// environment, so the backend and encoder always agree on the active model.
var (
	ModelID       = modelIDFromEnvironment(os.Getenv("EMBEDDING_MODEL"))
	SparseModelID = modelIDFromEnvironmentWithDefault(os.Getenv("SPARSE_RETRIEVAL_MODEL"), defaultSparseModelID)
)

func modelIDFromEnvironment(value string) string {
	return modelIDFromEnvironmentWithDefault(value, defaultModelID)
}

func modelIDFromEnvironmentWithDefault(value, fallback string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return fallback
}

// BoolSetting reads a boolean setting stored in app_settings. Missing rows or
// unavailable tables fall back to the provided default so minimal test schemas
// and first-run databases keep the documented behavior.
func BoolSetting(db *sql.DB, key string, fallback bool) bool {
	if db == nil {
		return fallback
	}
	var value int
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, key).Scan(&value); err != nil {
		return fallback
	}
	return value != 0
}

func (i *Indexer) unloadWorkerWhenIdle() bool {
	if i == nil || i.db == nil {
		return true
	}
	return BoolSetting(i.db, SettingUnloadWorkerWhenIdle, true)
}
