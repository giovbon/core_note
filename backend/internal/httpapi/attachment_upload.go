package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *Server) uploadAttachment(w http.ResponseWriter, r *http.Request) {
	limitMiB, err := s.attachmentLimitMiB(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment limit")
		return
	}
	maxAttachmentBytes := limitMiB << 20
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentBytes+(1<<20))
	if err := r.ParseMultipartForm(attachmentMultipartMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) || strings.Contains(strings.ToLower(err.Error()), "request body too large") {
			writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the configured size limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_multipart", "Expected multipart data with one file field named 'file'")
		}
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	usage := strings.TrimSpace(r.FormValue("usage"))
	if usage != "" && usage != "inline" {
		writeError(w, http.StatusBadRequest, "invalid_attachment_usage", "usage must be inline when provided")
		return
	}
	isInline := usage == "inline"
	files := r.MultipartForm.File["file"]
	if len(files) != 1 {
		writeError(w, http.StatusBadRequest, "invalid_attachment", "Exactly one file field named 'file' is required")
		return
	}
	if files[0].Size > maxAttachmentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the configured size limit")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_attachment", "Could not read uploaded file")
		return
	}
	defer file.Close()
	fileName, err := safeAttachmentFileName(header.Filename)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_filename", err.Error())
		return
	}

	if err := os.MkdirAll(s.blobDir, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create blob storage directory")
		return
	}
	temp, err := os.CreateTemp(s.blobDir, ".upload-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create temporary upload")
		return
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(file, maxAttachmentBytes+1))
	if err != nil {
		temp.Close()
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not store uploaded file")
		return
	}
	if size > maxAttachmentBytes {
		temp.Close()
		writeError(w, http.StatusRequestEntityTooLarge, "attachment_too_large", "Attachment exceeds the configured size limit")
		return
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not sync uploaded file")
		return
	}
	if err := temp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not finish uploaded file")
		return
	}

	probeFile, err := os.Open(tempPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not inspect uploaded file")
		return
	}
	probe := make([]byte, 512)
	n, _ := probeFile.Read(probe)
	probeFile.Close()
	mediaType := http.DetectContentType(probe[:n])
	if isInline && mediaType != "image/png" && mediaType != "image/jpeg" && mediaType != "image/gif" && mediaType != "image/webp" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_inline_image", "Inline images must be PNG, JPEG, GIF or WebP")
		return
	}

	hashHex := hex.EncodeToString(hash.Sum(nil))
	finalPath := blobStoragePath(s.blobDir, hashHex)
	if finalPath == "" {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Invalid content hash")
		return
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not create blob directory")
		return
	}

	// Serializes blob installation and last-reference deletion in this process.
	// The upload body has already been written and synced to a temporary file,
	// so the lock only covers the metadata update and atomic installation.
	s.blobMu.Lock()
	defer s.blobMu.Unlock()

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attachment transaction")
		return
	}
	defer tx.Rollback()
	noteID := r.PathValue("id")
	var exists int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	createdBlob, err := installBlobFile(tempPath, finalPath, hashHex, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not install content-addressed blob")
		return
	}
	committed := false
	defer func() {
		if createdBlob && !committed {
			if err := os.Remove(finalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Error("remove uncommitted blob", "sha256", hashHex, "error", err)
			}
		}
	}()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `
		INSERT OR IGNORE INTO blobs(sha256, size, media_type, created_at) VALUES(?, ?, ?, ?)
	`, hashHex, size, mediaType, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not register blob")
		return
	}
	var storedSize int64
	if err := tx.QueryRowContext(r.Context(), `SELECT size FROM blobs WHERE sha256 = ?`, hashHex).Scan(&storedSize); err != nil || storedSize != size {
		writeError(w, http.StatusInternalServerError, "database_error", "Blob metadata does not match its content hash")
		return
	}
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate attachment ID")
		return
	}
	var attachmentPosition int64
	if err := tx.QueryRowContext(r.Context(), `
		SELECT COALESCE(MAX(position) + 1, 0) FROM note_attachments WHERE parent_id = ? AND is_inline = ?
	`, noteID, isInline).Scan(&attachmentPosition); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order attachment")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO note_attachments(id, note_id, parent_id, blob_sha256, file_name, created_at, is_inline, position) VALUES(?, ?, ?, ?, ?, ?, ?, ?)
	`, id, noteID, noteID, hashHex, fileName, now, isInline, attachmentPosition); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not attach file to note")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment")
		return
	}
	committed = true
	parentID := noteID
	writeJSON(w, http.StatusCreated, Attachment{
		ID: id, NoteID: noteID, ParentID: &parentID, SHA256: hashHex, FileName: fileName,
		MediaType: mediaType, Size: size, CreatedAt: now, Position: attachmentPosition,
	})
}
