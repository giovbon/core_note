package database

import (
	"path/filepath"
	"testing"
)

func TestOpenConfiguresBoundedMemoryMappedReads(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "mmap.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var mmapSize int64
	if err := db.QueryRow("PRAGMA mmap_size").Scan(&mmapSize); err != nil {
		t.Fatalf("read mmap_size: %v", err)
	}
	if mmapSize != sqliteMmapSizeBytes {
		t.Fatalf("mmap_size = %d, want configured cap %d", mmapSize, sqliteMmapSizeBytes)
	}
}
