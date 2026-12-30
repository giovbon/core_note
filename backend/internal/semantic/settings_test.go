package semantic

import (
	"path/filepath"
	"testing"
	"time"
)

func TestModelIDFromEnvironment(t *testing.T) {
	if got := modelIDFromEnvironment(""); got != "altomar-br/pititinga-1" {
		t.Fatalf("default model ID = %q", got)
	}
	if got := modelIDFromEnvironment("  owner/model  "); got != "owner/model" {
		t.Fatalf("configured model ID = %q", got)
	}
}

func TestBoolSettingDefaultsAndValues(t *testing.T) {
	// Missing app_settings table (minimal test schemas) keeps the default.
	withoutTable := openIndexerTestDB(t)
	if !BoolSetting(withoutTable, SettingUnloadWorkerWhenIdle, true) {
		t.Fatal("missing table should fall back to true")
	}
	if BoolSetting(nil, SettingUnloadWorkerWhenIdle, false) {
		t.Fatal("nil database should fall back to false")
	}

	db := openIndexerTestDB(t)
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if !BoolSetting(db, SettingUnloadWorkerWhenIdle, true) {
		t.Fatal("missing setting should fall back to true")
	}
	if BoolSetting(db, SettingUnloadWorkerWhenIdle, false) {
		t.Fatal("missing setting should fall back to false")
	}
	if _, err := db.Exec(`INSERT INTO app_settings(key, value) VALUES(?, ?)`, SettingUnloadWorkerWhenIdle, 0); err != nil {
		t.Fatal(err)
	}
	if BoolSetting(db, SettingUnloadWorkerWhenIdle, true) {
		t.Fatal("stored false setting was not respected")
	}
	if _, err := db.Exec(`UPDATE app_settings SET value = 1 WHERE key = ?`, SettingUnloadWorkerWhenIdle); err != nil {
		t.Fatal(err)
	}
	if !BoolSetting(db, SettingUnloadWorkerWhenIdle, false) {
		t.Fatal("stored true setting was not respected")
	}
}

func TestIndexerIdleUnloadDefaultsOnAndCanBeDisabled(t *testing.T) {
	db := openIndexerTestDB(t)
	if _, err := db.Exec(`CREATE TABLE app_settings (key TEXT PRIMARY KEY, value INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	note := noteSnapshot{ID: "note-a", Title: "Nota A", Type: "text", Content: "corpo", UpdatedAt: "2025-01-01"}
	insertIndexerNote(t, db, note)
	logPath := filepath.Join(t.TempDir(), "worker.log")
	indexer := &Indexer{
		db:             db,
		workerPath:     fakeWorkerScript(t, map[string]string{"FAKE_WORKER_LOG": logPath}),
		requestTimeout: 5 * time.Second,
		idleTimeout:    50 * time.Millisecond,
	}
	t.Cleanup(indexer.disposeWorker)

	if err := indexer.processBatch([]noteSnapshot{note}); err != nil {
		t.Fatal(err)
	}
	if indexer.worker == nil {
		t.Fatal("worker was not started")
	}
	if wait := indexer.nextIdleWait(indexer.lastWorkerUse); wait <= 0 || wait > 50*time.Millisecond {
		t.Fatalf("idle wait with fresh worker = %s, want <= idle timeout", wait)
	}
	// Before the idle timeout the worker must stay alive.
	if wait := indexer.nextIdleWait(indexer.lastWorkerUse.Add(25 * time.Millisecond)); wait != 25*time.Millisecond {
		t.Fatalf("idle wait before timeout = %s, want 25ms", wait)
	}
	if indexer.worker == nil {
		t.Fatal("worker was disposed before the idle timeout")
	}
	if wait := indexer.nextIdleWait(indexer.lastWorkerUse.Add(51 * time.Millisecond)); wait != idlePollInterval {
		t.Fatalf("idle wait after unloading = %s, want %s", wait, idlePollInterval)
	}
	if indexer.worker != nil {
		t.Fatal("idle worker was not disposed by default")
	}

	// A new semantic query transparently reloads the idle worker. Reprocessing
	// the same note should not force a redundant re-embedding after the dense
	// and sparse snapshots are already current.
	if _, err := indexer.EmbedTexts([]string{"consulta de teste"}); err != nil {
		t.Fatalf("semantic query after idle unload: %v", err)
	}
	entries := logEntries(t, logPath)
	if starts := countLogPrefix(entries, "start "); starts != 2 {
		t.Fatalf("worker starts after idle reload = %d, want 2; log = %v", starts, entries)
	}

	// Disabling idle unload keeps the model process resident.
	if _, err := db.Exec(`INSERT INTO app_settings(key, value) VALUES(?, 0)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, SettingUnloadWorkerWhenIdle); err != nil {
		t.Fatal(err)
	}
	if wait := indexer.nextIdleWait(indexer.lastWorkerUse.Add(time.Hour)); wait != idlePollInterval {
		t.Fatalf("idle wait with unloading disabled = %s, want %s", wait, idlePollInterval)
	}
	if indexer.worker == nil {
		t.Fatal("worker was disposed while idle unload was disabled")
	}
}
