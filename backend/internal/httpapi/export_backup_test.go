package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func readArchiveEntry(t *testing.T, archive *zip.Reader, name string) []byte {
	t.Helper()
	for _, file := range archive.File {
		if file.Name != name {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("open archive entry %q: %v", name, err)
		}
		defer reader.Close()
		content, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("read archive entry %q: %v", name, err)
		}
		return content
	}
	t.Fatalf("archive entry %q not found", name)
	return nil
}

func getArchiveForTest(t *testing.T, handler http.Handler, endpoint string) (*zip.Reader, *httptest.ResponseRecorder) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, endpoint, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d; body = %s", endpoint, response.Code, response.Body.String())
	}
	if response.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("GET %s content type = %q, want application/zip", endpoint, response.Header().Get("Content-Type"))
	}
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatalf("open ZIP from %s: %v", endpoint, err)
	}
	return archive, response
}

func TestBackupArchiveContainsRestorableDatabaseAndBlobs(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "notes.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Backup me", nil)
	content := []byte("backup attachment content")
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "backup.txt", content)
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	archive, response := getArchiveForTest(t, handler, "/api/backup")
	if response.Header().Get("Content-Disposition") == "" {
		t.Fatal("backup response must set Content-Disposition")
	}
	manifestBytes := readArchiveEntry(t, archive, "manifest.json")
	var manifest archiveManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode backup manifest: %v", err)
	}
	if manifest.Format != "notes-core-backup" || manifest.Version != 1 || manifest.DatabaseFile != "database.sqlite" {
		t.Fatalf("unexpected backup manifest: %#v", manifest)
	}
	if len(manifest.Files) != 2 {
		t.Fatalf("backup manifest file count = %d, want database + one blob", len(manifest.Files))
	}

	databaseBytes := readArchiveEntry(t, archive, "database.sqlite")
	restoredPath := filepath.Join(t.TempDir(), "restored.sqlite")
	if err := os.WriteFile(restoredPath, databaseBytes, 0o600); err != nil {
		t.Fatalf("write restored SQLite snapshot: %v", err)
	}
	restoredDB, err := database.Open(restoredPath)
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer restoredDB.Close()

	var restoredTitle string
	if err := restoredDB.QueryRow(`SELECT title FROM notes WHERE id = ?`, note.ID).Scan(&restoredTitle); err != nil {
		t.Fatalf("read note from restored snapshot: %v", err)
	}
	if restoredTitle != "Backup me" {
		t.Fatalf("restored title = %q, want Backup me", restoredTitle)
	}
	var restoredReferences int
	if err := restoredDB.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, attachment.ID).Scan(&restoredReferences); err != nil {
		t.Fatalf("read attachment reference from restored snapshot: %v", err)
	}
	if restoredReferences != 1 {
		t.Fatalf("restored attachment references = %d, want 1", restoredReferences)
	}

	blobPath := "blobs/" + attachment.SHA256[:2] + "/" + attachment.SHA256
	blobBytes := readArchiveEntry(t, archive, blobPath)
	if !bytes.Equal(blobBytes, content) {
		t.Fatalf("restored blob = %q, want %q", blobBytes, content)
	}
}

func TestPortableExportIncludesMarkdownNotesAndAttachments(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	parent := createTestNote(t, handler, "Parent", nil)
	child := createTestNote(t, handler, "Exported child", &parent.ID)
	createInheritedTestAttribute(t, handler, parent.ID, "label", "project", "export", true)

	uploaded := uploadAttachmentForTest(t, handler, child.ID, "data.txt", []byte("portable data"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	archive, _ := getArchiveForTest(t, handler, "/api/export")
	manifestBytes := readArchiveEntry(t, archive, "manifest.json")
	var manifest archiveManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode export manifest: %v", err)
	}
	if manifest.Format != "notes-core-export" || manifest.Version != 1 || manifest.DataFile != "notes/" {
		t.Fatalf("unexpected export manifest: %#v", manifest)
	}
	if len(manifest.Files) != 3 {
		t.Fatalf("export manifest file count = %d, want 2 notes + 1 blob", len(manifest.Files))
	}

	markdownByPath := make(map[string]string)
	for _, file := range manifest.Files {
		if !strings.HasPrefix(file.Path, "notes/") {
			continue
		}
		markdownByPath[file.Path] = string(readArchiveEntry(t, archive, file.Path))
	}
	if len(markdownByPath) != 2 {
		t.Fatalf("exported markdown notes = %d, want 2", len(markdownByPath))
	}
	blobPath := "blobs/" + attachment.SHA256[:2] + "/" + attachment.SHA256
	noteLink := "[data.txt](<../" + blobPath + ">)"
	foundParent, foundChild := false, false
	for _, content := range markdownByPath {
		if strings.HasPrefix(content, "# Parent\n") {
			foundParent = true
		}
		if strings.HasPrefix(content, "# Exported child\n") {
			foundChild = true
			if !strings.Contains(content, noteLink) {
				t.Fatalf("exported child markdown missing attachment link %q: %q", noteLink, content)
			}
		}
	}
	if !foundParent || !foundChild {
		t.Fatalf("exported markdown notes missing parent or child: %#v", markdownByPath)
	}
	if got := readArchiveEntry(t, archive, blobPath); string(got) != "portable data" {
		t.Fatalf("exported blob data = %q", got)
	}
}

func TestArchiveFailsWhenReferencedBlobIsMissing(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Missing blob", nil)
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "missing.bin", []byte("content"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(blobStoragePath(blobDir, attachment.SHA256)); err != nil {
		t.Fatalf("remove blob for test: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/backup", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("backup with missing blob status = %d, want 500; body = %s", response.Code, response.Body.String())
	}
	if !bytes.Contains(response.Body.Bytes(), []byte("archive_failed")) {
		t.Fatalf("missing blob response does not explain archive failure: %s", response.Body.String())
	}
}

func TestArchiveSnapshotReleasesBlobLockAndIgnoresLaterChanges(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	note := createTestNote(t, handler, "Snapshot me", nil)
	content := []byte("snapshot attachment content")
	uploaded := uploadAttachmentForTest(t, handler, note.ID, "snapshot.txt", content)
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatalf("decode attachment: %v", err)
	}

	ctx := context.Background()
	snapshot, err := handler.server.createArchiveSnapshot(ctx, archiveBackup)
	if err != nil {
		t.Fatalf("create archive snapshot: %v", err)
	}
	defer snapshot.cleanup()
	if snapshot.snapshotDir == "" {
		t.Fatal("expected a blob snapshot directory when the archive contains blobs")
	}
	if _, err := os.Stat(snapshot.blobFiles[attachment.SHA256]); err != nil {
		t.Fatalf("snapshot blob file missing: %v", err)
	}

	// The blob lock must be released before hashing and ZIP compression so
	// uploads and deletions are not blocked while a large archive is written.
	if !handler.server.blobMu.TryLock() {
		t.Fatal("archive snapshot still holds blobMu after capture")
	}
	handler.server.blobMu.Unlock()

	// Deleting the live attachment after the snapshot must not corrupt or
	// invalidate the already captured archive contents.
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/attachments/"+attachment.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("delete attachment status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}
	if _, err := os.Stat(blobStoragePath(blobDir, attachment.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("live blob should be removed after delete, stat error = %v", err)
	}

	// Uploads committed after the snapshot must not leak into it.
	after := uploadAttachmentForTest(t, handler, note.ID, "after.txt", []byte("uploaded after snapshot"))
	if after.Code != http.StatusCreated {
		t.Fatalf("upload after snapshot status = %d; body = %s", after.Code, after.Body.String())
	}
	var afterAttachment Attachment
	if err := json.Unmarshal(after.Body.Bytes(), &afterAttachment); err != nil {
		t.Fatalf("decode upload after snapshot: %v", err)
	}

	archivePath, fileName, err := handler.server.writeArchive(ctx, snapshot)
	if err != nil {
		t.Fatalf("write archive from snapshot: %v", err)
	}
	if !strings.HasPrefix(fileName, "notes-core-backup-") || !strings.HasSuffix(fileName, ".zip") {
		t.Fatalf("unexpected archive file name %q", fileName)
	}

	archiveFile, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatalf("open archive written from snapshot: %v", err)
	}
	archive := &archiveFile.Reader
	manifestBytes := readArchiveEntry(t, archive, "manifest.json")
	var manifest archiveManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode snapshot manifest: %v", err)
	}
	if len(manifest.Files) != 2 {
		t.Fatalf("snapshot manifest file count = %d, want database + original blob", len(manifest.Files))
	}
	blobPath := "blobs/" + attachment.SHA256[:2] + "/" + attachment.SHA256
	if got := readArchiveEntry(t, archive, blobPath); !bytes.Equal(got, content) {
		t.Fatalf("snapshot blob = %q, want %q", got, content)
	}
	afterPath := "blobs/" + afterAttachment.SHA256[:2] + "/" + afterAttachment.SHA256
	for _, file := range archive.File {
		if file.Name == afterPath {
			t.Fatal("upload committed after snapshot leaked into the archive")
		}
	}

	databaseBytes := readArchiveEntry(t, archive, "database.sqlite")
	restoredPath := filepath.Join(t.TempDir(), "snapshot.sqlite")
	if err := os.WriteFile(restoredPath, databaseBytes, 0o600); err != nil {
		t.Fatalf("write restored SQLite snapshot: %v", err)
	}
	restoredDB, err := database.Open(restoredPath)
	if err != nil {
		t.Fatalf("open restored snapshot: %v", err)
	}
	defer restoredDB.Close()
	var restoredReferences int
	if err := restoredDB.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE id = ?`, attachment.ID).Scan(&restoredReferences); err != nil {
		t.Fatalf("read attachment from restored snapshot: %v", err)
	}
	if restoredReferences != 1 {
		t.Fatalf("restored attachment references = %d, want 1", restoredReferences)
	}
	if err := archiveFile.Close(); err != nil {
		t.Fatalf("close archive: %v", err)
	}

	workspace := snapshot.tempDir
	staging := snapshot.snapshotDir
	snapshot.cleanup()
	for _, path := range []string{workspace, staging} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("snapshot cleanup left %s behind (stat error = %v)", path, err)
		}
	}
}

func TestPortableExportOmitsLimboAttachmentsAndTheirBlobs(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	defer func() {
		if err := handler.Close(context.Background()); err != nil {
			t.Errorf("close handler: %v", err)
		}
	}()

	active := createTestNote(t, handler, "Active note", nil)
	limbo := createTestNote(t, handler, "Limbo note", nil)
	activeUpload := uploadAttachmentForTest(t, handler, active.ID, "active.txt", []byte("active attachment"))
	limboUpload := uploadAttachmentForTest(t, handler, limbo.ID, "limbo.txt", []byte("limbo-only attachment"))
	if activeUpload.Code != http.StatusCreated || limboUpload.Code != http.StatusCreated {
		t.Fatalf("upload status active=%d limbo=%d", activeUpload.Code, limboUpload.Code)
	}
	var activeAttachment, limboAttachment Attachment
	if err := json.Unmarshal(activeUpload.Body.Bytes(), &activeAttachment); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(limboUpload.Body.Bytes(), &limboAttachment); err != nil {
		t.Fatal(err)
	}
	deleteRequest := httptest.NewRequest(http.MethodDelete, "/api/notes/"+limbo.ID, nil)
	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, deleteRequest)
	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf("move note to Limbo status = %d; body = %s", deleteResponse.Code, deleteResponse.Body.String())
	}

	archive, _ := getArchiveForTest(t, handler, "/api/export")
	var manifest archiveManifest
	if err := json.Unmarshal(readArchiveEntry(t, archive, "manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	activeBlobPath := "blobs/" + activeAttachment.SHA256[:2] + "/" + activeAttachment.SHA256
	limboBlobPath := "blobs/" + limboAttachment.SHA256[:2] + "/" + limboAttachment.SHA256
	foundActive, foundLimbo := false, false
	for _, file := range manifest.Files {
		if file.Path == activeBlobPath {
			foundActive = true
		}
		if file.Path == limboBlobPath {
			foundLimbo = true
		}
	}
	if !foundActive {
		t.Fatal("portable export omitted an active note's attachment")
	}
	if foundLimbo {
		t.Fatal("portable export included a blob belonging only to a Limbo note")
	}

	// The restorable backup is intentionally complete: unlike the portable
	// Markdown export, it must keep deleted/Limbo notes and their blob data.
	backup, _ := getArchiveForTest(t, handler, "/api/backup")
	if got := readArchiveEntry(t, backup, limboBlobPath); len(got) == 0 {
		t.Fatal("complete backup omitted the Limbo note's blob")
	}
}
