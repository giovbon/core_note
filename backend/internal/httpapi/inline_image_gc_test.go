package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
)

func uploadTestInlineImage(t *testing.T, handler http.Handler, noteID, fileName string, content []byte) Attachment {
	t.Helper()
	response := uploadInlineImageForTest(t, handler, noteID, fileName, content)
	if response.Code != http.StatusCreated {
		t.Fatalf("upload inline image %s status = %d; body = %s", fileName, response.Code, response.Body.String())
	}
	var item Attachment
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		t.Fatalf("decode inline image %s: %v", fileName, err)
	}
	return item
}

func setAttachmentCreatedAt(t *testing.T, db *sql.DB, id string, createdAt time.Time) {
	t.Helper()
	if _, err := db.Exec(`UPDATE note_attachments SET created_at = ? WHERE id = ?`, createdAt.Format(time.RFC3339Nano), id); err != nil {
		t.Fatalf("set attachment created_at: %v", err)
	}
}

func pngContent(marker byte) []byte {
	return []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, marker}
}

func TestInlineImageCleanupRespectsRetentionWindow(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Retention", nil)

	now := time.Now().UTC()
	oldImage := uploadTestInlineImage(t, handler, note.ID, "old.png", pngContent(1))
	recentImage := uploadTestInlineImage(t, handler, note.ID, "recent.png", pngContent(2))
	setAttachmentCreatedAt(t, db, oldImage.ID, now.Add(-25*time.Hour))
	setAttachmentCreatedAt(t, db, recentImage.ID, now.Add(-23*time.Hour))

	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, now.Add(-inlineImageRetention))
	if err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want only the expired image", removed)
	}

	var oldCount, recentCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, oldImage.ID).Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 {
		t.Fatalf("expired image count = %d, want 0", oldCount)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, recentImage.ID).Scan(&recentCount); err != nil {
		t.Fatal(err)
	}
	if recentCount != 1 {
		t.Fatalf("recent image count = %d, want 1", recentCount)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, recentImage.SHA256)); err != nil {
		t.Fatalf("recent image blob missing: %v", err)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, oldImage.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("expired image blob should be removed, stat error = %v", err)
	}
}

func TestInlineImageCleanupKeepsBlobSharedWithOtherReferences(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	inlineNote := createTestNote(t, handler, "Inline", nil)
	regularNote := createTestNote(t, handler, "Regular", nil)
	content := pngContent(7)

	inlineImage := uploadTestInlineImage(t, handler, inlineNote.ID, "shared.png", content)
	regularUpload := uploadAttachmentForTest(t, handler, regularNote.ID, "shared.bin", content)
	if regularUpload.Code != http.StatusCreated {
		t.Fatalf("regular upload status = %d; body = %s", regularUpload.Code, regularUpload.Body.String())
	}
	var regularAttachment Attachment
	if err := json.Unmarshal(regularUpload.Body.Bytes(), &regularAttachment); err != nil {
		t.Fatal(err)
	}
	if regularAttachment.SHA256 != inlineImage.SHA256 {
		t.Fatalf("expected shared blob hash, got inline=%s regular=%s", inlineImage.SHA256, regularAttachment.SHA256)
	}

	setAttachmentCreatedAt(t, db, inlineImage.ID, time.Now().UTC().Add(-48*time.Hour))
	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, time.Now().Add(-inlineImageRetention))
	if err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}

	var blobRows, regularRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, inlineImage.SHA256).Scan(&blobRows); err != nil {
		t.Fatal(err)
	}
	if blobRows != 1 {
		t.Fatalf("shared blob metadata count = %d, want 1", blobRows)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, regularAttachment.ID).Scan(&regularRows); err != nil {
		t.Fatal(err)
	}
	if regularRows != 1 {
		t.Fatalf("regular attachment count = %d, want 1", regularRows)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, inlineImage.SHA256)); err != nil {
		t.Fatalf("shared blob file should remain for the regular attachment: %v", err)
	}
}

func TestInlineImageCleanupKeepsBlobSharedWithReferencedInlineImage(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Shared inline", nil)
	content := pngContent(9)

	referenced := uploadTestInlineImage(t, handler, note.ID, "referenced.png", content)
	unused := uploadTestInlineImage(t, handler, note.ID, "unused.png", content)
	if referenced.SHA256 != unused.SHA256 {
		t.Fatalf("expected deduplicated inline blobs, got %s and %s", referenced.SHA256, unused.SHA256)
	}
	document := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"image","attrs":{"attachmentId":"` + referenced.ID + `","alt":"referenced.png"}}]}]}`
	if _, err := db.Exec(`UPDATE notes SET document_json = ? WHERE id = ?`, document, note.ID); err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().Add(-48 * time.Hour)
	setAttachmentCreatedAt(t, db, referenced.ID, old)
	setAttachmentCreatedAt(t, db, unused.ID, old)

	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, time.Now().Add(-inlineImageRetention))
	if err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}

	var referencedCount, unusedCount, blobRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, referenced.ID).Scan(&referencedCount); err != nil {
		t.Fatal(err)
	}
	if referencedCount != 1 {
		t.Fatalf("referenced inline image count = %d, want 1", referencedCount)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, unused.ID).Scan(&unusedCount); err != nil {
		t.Fatal(err)
	}
	if unusedCount != 0 {
		t.Fatalf("unused inline image count = %d, want 0", unusedCount)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, referenced.SHA256).Scan(&blobRows); err != nil {
		t.Fatal(err)
	}
	if blobRows != 1 {
		t.Fatalf("shared inline blob metadata count = %d, want 1", blobRows)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, referenced.SHA256)); err != nil {
		t.Fatalf("shared inline blob file missing: %v", err)
	}
}

func TestInlineImageCleanupRechecksReferencesBeforeDeleting(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Concurrent reference", nil)
	image := uploadTestInlineImage(t, handler, note.ID, "saved-later.png", pngContent(4))

	cutoff := time.Now().UTC().Add(-inlineImageRetention)
	setAttachmentCreatedAt(t, db, image.ID, time.Now().UTC().Add(-25*time.Hour))
	stale, err := findStaleInlineImages(context.Background(), db, cutoff)
	if err != nil {
		t.Fatalf("find stale images: %v", err)
	}
	if len(stale) != 1 || stale[0].id != image.ID {
		t.Fatalf("stale candidates = %#v, want image %s", stale, image.ID)
	}

	// Simulate a document save between the candidate scan and the delete
	// transaction: the image becomes referenced and must be preserved.
	document := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"image","attrs":{"attachmentId":"` + image.ID + `","alt":"saved-later.png"}}]}]}`
	if _, err := db.Exec(`UPDATE notes SET document_json = ? WHERE id = ?`, document, note.ID); err != nil {
		t.Fatal(err)
	}
	removed, err := removeStaleInlineImages(context.Background(), db, blobDir, stale)
	if err != nil {
		t.Fatalf("remove stale images: %v", err)
	}
	if removed != 0 {
		t.Fatalf("removed = %d, want 0 after the image became referenced", removed)
	}

	var attachmentRows, blobRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, image.ID).Scan(&attachmentRows); err != nil {
		t.Fatal(err)
	}
	if attachmentRows != 1 {
		t.Fatalf("newly referenced image count = %d, want 1", attachmentRows)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, image.SHA256).Scan(&blobRows); err != nil {
		t.Fatal(err)
	}
	if blobRows != 1 {
		t.Fatalf("newly referenced blob metadata count = %d, want 1", blobRows)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, image.SHA256)); err != nil {
		t.Fatalf("newly referenced blob file missing: %v", err)
	}
}

func TestInlineImageCleanupFailsClosedWhenAnyDocumentIsMalformed(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	validNote := createTestNote(t, handler, "Valid", nil)
	malformedNote := createTestNote(t, handler, "Malformed", nil)
	image := uploadTestInlineImage(t, handler, validNote.ID, "orphan.png", pngContent(5))
	setAttachmentCreatedAt(t, db, image.ID, time.Now().UTC().Add(-48*time.Hour))
	if _, err := db.Exec(`UPDATE notes SET document_json = ? WHERE id = ?`, "{invalid", malformedNote.ID); err != nil {
		t.Fatal(err)
	}

	removed, err := cleanupUnreferencedInlineImages(context.Background(), db, blobDir, time.Now().Add(-inlineImageRetention))
	if err == nil {
		t.Fatal("expected malformed document to stop cleanup")
	}
	if removed != 0 {
		t.Fatalf("removed = %d, want 0", removed)
	}
	var attachmentRows, blobRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, image.ID).Scan(&attachmentRows); err != nil {
		t.Fatal(err)
	}
	if attachmentRows != 1 {
		t.Fatalf("attachment count after fail-closed cleanup = %d, want 1", attachmentRows)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, image.SHA256).Scan(&blobRows); err != nil {
		t.Fatal(err)
	}
	if blobRows != 1 {
		t.Fatalf("blob metadata count after fail-closed cleanup = %d, want 1", blobRows)
	}
	if _, err := os.Stat(blobStoragePath(blobDir, image.SHA256)); err != nil {
		t.Fatalf("blob file missing after fail-closed cleanup: %v", err)
	}
}
