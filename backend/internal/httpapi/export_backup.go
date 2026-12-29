package httpapi

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type archiveMode string

const (
	archiveBackup archiveMode = "backup"
	archiveExport archiveMode = "export"
)

type archiveFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type archiveManifest struct {
	Format        string        `json:"format"`
	Version       int           `json:"version"`
	CreatedAt     string        `json:"createdAt"`
	DatabaseFile  string        `json:"databaseFile,omitempty"`
	DataFile      string        `json:"dataFile,omitempty"`
	BlobDirectory string        `json:"blobDirectory"`
	Files         []archiveFile `json:"files"`
}

type archiveBlob struct {
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	MediaType string `json:"mediaType"`
	CreatedAt string `json:"createdAt"`
}

type portableNote struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Type            string          `json:"type"`
	MIME            string          `json:"mime"`
	Content         string          `json:"content"`
	Document        json.RawMessage `json:"document,omitempty"`
	DocumentVersion int             `json:"documentVersion"`
	IsDeleted       bool            `json:"isDeleted"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

type portableBranch struct {
	ID        string  `json:"id"`
	ParentID  *string `json:"parentId"`
	ChildID   string  `json:"childId"`
	Position  int64   `json:"position"`
	CreatedAt string  `json:"createdAt"`
}

type portableAttachment struct {
	ID         string  `json:"id"`
	NoteID     string  `json:"noteId"`
	ParentID   *string `json:"parentId"`
	BlobSHA256 string  `json:"blobSha256"`
	FileName   string  `json:"fileName"`
	CreatedAt  string  `json:"createdAt"`
}

type portableExport struct {
	Format      string               `json:"format"`
	Version     int                  `json:"version"`
	ExportedAt  string               `json:"exportedAt"`
	Notes       []portableNote       `json:"notes"`
	Branches    []portableBranch     `json:"branches"`
	Attributes  []Attribute          `json:"attributes"`
	Attachments []portableAttachment `json:"attachments"`
	Blobs       []archiveBlob        `json:"blobs"`
}

type archiveSource struct {
	path   string
	source string
	size   int64
	sha256 string
}

func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	s.downloadArchive(w, r, archiveBackup)
}

func (s *Server) downloadExport(w http.ResponseWriter, r *http.Request) {
	s.downloadArchive(w, r, archiveExport)
}

func (s *Server) downloadArchive(w http.ResponseWriter, r *http.Request, mode archiveMode) {
	archivePath, fileName, tempDir, err := s.buildArchive(r.Context(), mode)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusInternalServerError, "archive_failed", "Could not create the requested archive")
		return
	}
	defer os.RemoveAll(tempDir)

	file, err := os.Open(archivePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "archive_failed", "Could not open the generated archive")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "archive_failed", "Could not inspect the generated archive")
		return
	}

	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})
	if disposition == "" {
		disposition = "attachment"
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, fileName, info.ModTime(), file)
}

type archiveSnapshot struct {
	mode         archiveMode
	createdAt    time.Time
	tempDir      string
	snapshotDir  string
	databasePath string
	portable     portableExport
	blobs        []archiveBlob
	blobFiles    map[string]string
}

func (snapshot *archiveSnapshot) cleanup() {
	if snapshot == nil {
		return
	}
	snapshot.cleanupBlobSnapshot()
	if snapshot.tempDir != "" {
		os.RemoveAll(snapshot.tempDir)
		snapshot.tempDir = ""
	}
}

func (snapshot *archiveSnapshot) cleanupBlobSnapshot() {
	if snapshot == nil || snapshot.snapshotDir == "" {
		return
	}
	os.RemoveAll(snapshot.snapshotDir)
	snapshot.snapshotDir = ""
}

// createArchiveSnapshot captures a consistent view of the SQLite metadata and
// the content-addressed blob files. The blob lock is held only while the
// database snapshot is created and blobs are hard-linked (or copied, when the
// filesystem cannot link) into a staging directory. Hashing and ZIP compression
// run later in writeArchive without blocking uploads or deletions.
func (s *Server) createArchiveSnapshot(ctx context.Context, mode archiveMode) (*archiveSnapshot, error) {
	tempDir, err := os.MkdirTemp("", "notes-core-archive-*")
	if err != nil {
		return nil, fmt.Errorf("create archive workspace: %w", err)
	}
	snapshot := &archiveSnapshot{
		mode:      mode,
		createdAt: time.Now().UTC(),
		tempDir:   tempDir,
		blobFiles: make(map[string]string),
	}
	succeeded := false
	defer func() {
		if !succeeded {
			snapshot.cleanup()
		}
	}()

	// Uploads, last-reference deletions and Limbo purges also take this lock so
	// the database snapshot and the staged blob files describe the same state.
	s.blobMu.Lock()
	defer s.blobMu.Unlock()

	switch mode {
	case archiveBackup:
		snapshot.databasePath = filepath.Join(tempDir, "database.sqlite")
		// VACUUM INTO creates a standalone, transactionally consistent SQLite
		// snapshot, including committed WAL contents, without copying live WAL files.
		if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", snapshot.databasePath); err != nil {
			return nil, fmt.Errorf("create SQLite snapshot: %w", err)
		}
		blobs, err := s.listArchiveBlobs(ctx)
		if err != nil {
			return nil, fmt.Errorf("list blobs: %w", err)
		}
		snapshot.blobs = blobs
	case archiveExport:
		exported, err := s.loadPortableExport(ctx, snapshot.createdAt.Format(time.RFC3339Nano))
		if err != nil {
			return nil, fmt.Errorf("read portable export: %w", err)
		}
		snapshot.portable = exported
		snapshot.blobs = exported.Blobs
	default:
		return nil, fmt.Errorf("unknown archive mode %q", mode)
	}

	if len(snapshot.blobs) == 0 {
		succeeded = true
		return snapshot, nil
	}
	if err := os.MkdirAll(s.blobDir, 0o700); err != nil {
		return nil, fmt.Errorf("prepare blob snapshot directory: %w", err)
	}
	snapshot.snapshotDir, err = os.MkdirTemp(s.blobDir, ".archive-*")
	if err != nil {
		return nil, fmt.Errorf("create blob snapshot directory: %w", err)
	}
	for _, blob := range snapshot.blobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sourcePath := blobStoragePath(s.blobDir, blob.SHA256)
		if sourcePath == "" {
			return nil, fmt.Errorf("invalid blob hash %q", blob.SHA256)
		}
		destinationPath := filepath.Join(snapshot.snapshotDir, blob.SHA256)
		if err := linkOrCopyFile(sourcePath, destinationPath); err != nil {
			return nil, fmt.Errorf("snapshot blob %s: %w", blob.SHA256, err)
		}
		snapshot.blobFiles[blob.SHA256] = destinationPath
	}
	succeeded = true
	return snapshot, nil
}

func linkOrCopyFile(sourcePath, destinationPath string) error {
	// The staging directory lives inside blobDir, so hard-linking is normally
	// O(1) and preserves the old inode even if the original path is deleted.
	if err := os.Link(sourcePath, destinationPath); err == nil {
		return nil
	}
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	destination, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if copyErr != nil {
		os.Remove(destinationPath)
		return copyErr
	}
	if closeErr != nil {
		os.Remove(destinationPath)
		return closeErr
	}
	return nil
}

func (s *Server) writeArchive(ctx context.Context, snapshot *archiveSnapshot) (archivePath, fileName string, err error) {
	entries := make([]archiveSource, 0, len(snapshot.blobs)+1)
	switch snapshot.mode {
	case archiveBackup:
		entry, err := describeArchiveFile(snapshot.databasePath, "database.sqlite")
		if err != nil {
			return "", "", fmt.Errorf("inspect SQLite snapshot: %w", err)
		}
		entries = append(entries, entry)
	case archiveExport:
		entries, err = writeMarkdownExport(snapshot.tempDir, snapshot.portable)
		if err != nil {
			return "", "", fmt.Errorf("write Markdown export: %w", err)
		}
	default:
		return "", "", fmt.Errorf("unknown archive mode %q", snapshot.mode)
	}

	for _, blob := range snapshot.blobs {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		sourcePath := snapshot.blobFiles[blob.SHA256]
		if sourcePath == "" {
			return "", "", fmt.Errorf("missing snapshot for blob %s", blob.SHA256)
		}
		entryPath := filepath.ToSlash(filepath.Join("blobs", blob.SHA256[:2], blob.SHA256))
		entry, err := describeArchiveFile(sourcePath, entryPath)
		if err != nil {
			return "", "", fmt.Errorf("inspect blob %s: %w", blob.SHA256, err)
		}
		if entry.size != blob.Size || entry.sha256 != blob.SHA256 {
			return "", "", fmt.Errorf("blob %s does not match its recorded size or SHA-256", blob.SHA256)
		}
		entries = append(entries, entry)
	}

	manifest := archiveManifest{
		Format:        "notes-core-" + string(snapshot.mode),
		Version:       1,
		CreatedAt:     snapshot.createdAt.Format(time.RFC3339Nano),
		BlobDirectory: "blobs/",
		Files:         make([]archiveFile, 0, len(entries)),
	}
	if snapshot.mode == archiveBackup {
		manifest.DatabaseFile = "database.sqlite"
	} else {
		manifest.DataFile = "notes/"
	}
	for _, entry := range entries {
		manifest.Files = append(manifest.Files, archiveFile{
			Path: entry.path, Size: entry.size, SHA256: entry.sha256,
		})
	}

	archivePath = filepath.Join(snapshot.tempDir, "archive.zip")
	archiveFileHandle, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", fmt.Errorf("create ZIP file: %w", err)
	}
	zipWriter := zip.NewWriter(archiveFileHandle)

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err == nil {
		var writer io.Writer
		writer, err = zipWriter.CreateHeader(&zip.FileHeader{
			Name: "manifest.json", Method: zip.Deflate, Modified: snapshot.createdAt,
		})
		if err == nil {
			_, err = writer.Write(manifestBytes)
		}
	}
	if err == nil {
		for _, entry := range entries {
			if err = ctx.Err(); err != nil {
				break
			}
			if err = appendArchiveFile(ctx, zipWriter, entry); err != nil {
				break
			}
		}
	}
	zipErr := zipWriter.Close()
	if err == nil {
		err = zipErr
	}
	if err == nil {
		err = archiveFileHandle.Sync()
	}
	closeErr := archiveFileHandle.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return "", "", fmt.Errorf("write ZIP archive: %w", err)
	}

	stamp := snapshot.createdAt.Format("20060102T150405Z")
	fileName = fmt.Sprintf("notes-core-%s-%s.zip", snapshot.mode, stamp)
	return archivePath, fileName, nil
}

func (s *Server) buildArchive(ctx context.Context, mode archiveMode) (archivePath, fileName, tempDir string, err error) {
	snapshot, err := s.createArchiveSnapshot(ctx, mode)
	if err != nil {
		return "", "", "", err
	}
	archivePath, fileName, err = s.writeArchive(ctx, snapshot)
	if err != nil {
		snapshot.cleanup()
		return "", "", "", err
	}
	snapshot.cleanupBlobSnapshot()
	return archivePath, fileName, snapshot.tempDir, nil
}

func (s *Server) listArchiveBlobs(ctx context.Context) ([]archiveBlob, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT sha256, size, media_type, created_at
		FROM blobs
		ORDER BY sha256
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]archiveBlob, 0)
	for rows.Next() {
		var item archiveBlob
		if err := rows.Scan(&item.SHA256, &item.Size, &item.MediaType, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Server) loadPortableExport(ctx context.Context, exportedAt string) (portableExport, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return portableExport{}, err
	}
	defer tx.Rollback()

	result := portableExport{
		Format:      "notes-core-export",
		Version:     1,
		ExportedAt:  exportedAt,
		Notes:       make([]portableNote, 0),
		Branches:    make([]portableBranch, 0),
		Attributes:  make([]Attribute, 0),
		Attachments: make([]portableAttachment, 0),
		Blobs:       make([]archiveBlob, 0),
	}

	noteRows, err := tx.QueryContext(ctx, `
		SELECT id, title, type, mime, content, document_json, document_version,
		       is_deleted, created_at, updated_at
		FROM notes
		ORDER BY id
	`)
	if err != nil {
		return portableExport{}, err
	}
	for noteRows.Next() {
		var item portableNote
		var document sql.NullString
		var deleted int
		if err := noteRows.Scan(
			&item.ID, &item.Title, &item.Type, &item.MIME, &item.Content,
			&document, &item.DocumentVersion, &deleted, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			noteRows.Close()
			return portableExport{}, err
		}
		if document.Valid {
			item.Document = json.RawMessage(document.String)
		}
		item.IsDeleted = deleted != 0
		result.Notes = append(result.Notes, item)
	}
	if err := noteRows.Err(); err != nil {
		noteRows.Close()
		return portableExport{}, err
	}
	if err := noteRows.Close(); err != nil {
		return portableExport{}, err
	}

	branchRows, err := tx.QueryContext(ctx, `
		SELECT id, parent_id, child_id, position, created_at
		FROM branches
		ORDER BY COALESCE(parent_id, ''), position, child_id
	`)
	if err != nil {
		return portableExport{}, err
	}
	for branchRows.Next() {
		var item portableBranch
		var parentID sql.NullString
		if err := branchRows.Scan(&item.ID, &parentID, &item.ChildID, &item.Position, &item.CreatedAt); err != nil {
			branchRows.Close()
			return portableExport{}, err
		}
		if parentID.Valid {
			item.ParentID = &parentID.String
		}
		result.Branches = append(result.Branches, item)
	}
	if err := branchRows.Err(); err != nil {
		branchRows.Close()
		return portableExport{}, err
	}
	if err := branchRows.Close(); err != nil {
		return portableExport{}, err
	}

	attributeRows, err := tx.QueryContext(ctx, `
		SELECT id, note_id, kind, name, value, is_inheritable, position, created_at, updated_at
		FROM attributes
		ORDER BY note_id, position, id
	`)
	if err != nil {
		return portableExport{}, err
	}
	for attributeRows.Next() {
		var item Attribute
		var inheritable int
		if err := attributeRows.Scan(
			&item.ID, &item.NoteID, &item.Kind, &item.Name, &item.Value,
			&inheritable, &item.Position, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			attributeRows.Close()
			return portableExport{}, err
		}
		item.IsInheritable = inheritable != 0
		result.Attributes = append(result.Attributes, item)
	}
	if err := attributeRows.Err(); err != nil {
		attributeRows.Close()
		return portableExport{}, err
	}
	if err := attributeRows.Close(); err != nil {
		return portableExport{}, err
	}

	attachmentRows, err := tx.QueryContext(ctx, `
		SELECT id, note_id, parent_id, blob_sha256, file_name, created_at
		FROM note_attachments
		ORDER BY note_id, created_at, id
	`)
	if err != nil {
		return portableExport{}, err
	}
	for attachmentRows.Next() {
		var item portableAttachment
		var parentID sql.NullString
		if err := attachmentRows.Scan(&item.ID, &item.NoteID, &parentID, &item.BlobSHA256, &item.FileName, &item.CreatedAt); err != nil {
			attachmentRows.Close()
			return portableExport{}, err
		}
		if parentID.Valid {
			value := parentID.String
			item.ParentID = &value
		}
		result.Attachments = append(result.Attachments, item)
	}
	if err := attachmentRows.Err(); err != nil {
		attachmentRows.Close()
		return portableExport{}, err
	}
	if err := attachmentRows.Close(); err != nil {
		return portableExport{}, err
	}

	blobRows, err := tx.QueryContext(ctx, `
		SELECT sha256, size, media_type, created_at
		FROM blobs
		ORDER BY sha256
	`)
	if err != nil {
		return portableExport{}, err
	}
	for blobRows.Next() {
		var item archiveBlob
		if err := blobRows.Scan(&item.SHA256, &item.Size, &item.MediaType, &item.CreatedAt); err != nil {
			blobRows.Close()
			return portableExport{}, err
		}
		result.Blobs = append(result.Blobs, item)
	}
	if err := blobRows.Err(); err != nil {
		blobRows.Close()
		return portableExport{}, err
	}
	if err := blobRows.Close(); err != nil {
		return portableExport{}, err
	}

	if err := tx.Commit(); err != nil {
		return portableExport{}, err
	}
	return result, nil
}

func describeArchiveFile(sourcePath, archivePath string) (archiveSource, error) {
	file, err := os.Open(sourcePath)
	if err != nil {
		return archiveSource{}, err
	}
	defer file.Close()

	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return archiveSource{}, err
	}
	return archiveSource{
		path: archivePath, source: sourcePath, size: size, sha256: hex.EncodeToString(hash.Sum(nil)),
	}, nil
}

func appendArchiveFile(ctx context.Context, writer *zip.Writer, entry archiveSource) error {
	file, err := os.Open(entry.source)
	if err != nil {
		return err
	}
	defer file.Close()

	header := &zip.FileHeader{
		Name: entry.path, Method: zip.Store, Modified: time.Now().UTC(),
	}
	header.SetMode(0o600)
	target, err := writer.CreateHeader(header)
	if err != nil {
		return err
	}
	if err := copyWithContext(ctx, target, file); err != nil {
		return err
	}
	return nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) error {
	buffer := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := src.Read(buffer)
		if n > 0 {
			if _, writeErr := dst.Write(buffer[:n]); writeErr != nil {
				return writeErr
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func (s *Server) validateArchiveBlob(hash string) error {
	if blobStoragePath(s.blobDir, hash) == "" {
		return errors.New("invalid blob path")
	}
	return nil
}
