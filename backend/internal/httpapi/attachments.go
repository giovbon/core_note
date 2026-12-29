package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxAttachmentBytes        int64 = defaultAttachmentMiB << 20
	attachmentMultipartMemory       = 1 << 20
)

type Attachment struct {
	ID        string  `json:"id"`
	NoteID    string  `json:"noteId"`
	ParentID  *string `json:"parentId"`
	SHA256    string  `json:"sha256"`
	FileName  string  `json:"fileName"`
	MediaType string  `json:"mediaType"`
	Size      int64   `json:"size"`
	CreatedAt string  `json:"createdAt"`
	Position  int64   `json:"-"`
}

func (s *Server) listAttachments(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	var exists int
	if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	s.listAttachmentsForParent(w, r, &noteID)
}

// listAttachmentsByParent lists the attachments placed directly under a note
// or at the notebook root when parentId is omitted/empty.
func (s *Server) listAttachmentsByParent(w http.ResponseWriter, r *http.Request) {
	parentID := strings.TrimSpace(r.URL.Query().Get("parentId"))
	var parent *string
	if parentID != "" {
		var exists int
		if err := s.db.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, parentID).Scan(&exists); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "note_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
		parent = &parentID
	}
	s.listAttachmentsForParent(w, r, parent)
}

func nullableAttachmentParent(parentID *string) any {
	if parentID == nil {
		return nil
	}
	return *parentID
}

func compactAttachmentPositions(ctx context.Context, tx *sql.Tx, parentID *string, isInline int) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM note_attachments
		WHERE parent_id IS ? AND is_inline = ?
		ORDER BY position, created_at, id
	`, nullableAttachmentParent(parentID), isInline)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for position, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE note_attachments SET position = ? WHERE id = ?`, position, id); err != nil {
			return err
		}
	}
	return nil
}

func placeAttachmentAt(ctx context.Context, tx *sql.Tx, parentID *string, isInline int, movingAttachmentID string, requested *int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT id FROM note_attachments
		WHERE parent_id IS ? AND is_inline = ? AND id <> ?
		ORDER BY position, created_at, id
	`, nullableAttachmentParent(parentID), isInline, movingAttachmentID)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	position := int64(len(ids))
	if requested != nil {
		position = *requested
		if position > int64(len(ids)) {
			position = int64(len(ids))
		}
	}
	ordered := make([]string, 0, len(ids)+1)
	ordered = append(ordered, ids[:position]...)
	ordered = append(ordered, movingAttachmentID)
	ordered = append(ordered, ids[position:]...)
	for index, id := range ordered {
		if _, err := tx.ExecContext(ctx, `UPDATE note_attachments SET position = ? WHERE id = ?`, index, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) listAttachmentsForParent(w http.ResponseWriter, r *http.Request, parentID *string) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `
		SELECT COUNT(*) FROM note_attachments a
		JOIN notes owner ON owner.id = a.note_id AND owner.is_deleted = 0
		WHERE a.parent_id IS ? AND a.is_inline = 0
	`, nullableAttachmentParent(parentID)).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count attachments")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.position
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		JOIN notes owner ON owner.id = a.note_id AND owner.is_deleted = 0
		WHERE a.parent_id IS ? AND a.is_inline = 0
		ORDER BY a.position, a.created_at, a.id
		LIMIT ? OFFSET ?
	`, nullableAttachmentParent(parentID), page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachments")
		return
	}
	defer rows.Close()
	items := make([]Attachment, 0)
	for rows.Next() {
		var item Attachment
		var parent sql.NullString
		if err := rows.Scan(&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName, &item.MediaType, &item.Size, &item.CreatedAt, &item.Position); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read attachments")
			return
		}
		if parent.Valid {
			value := parent.String
			item.ParentID = &value
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading attachments")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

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

type moveAttachmentRequest struct {
	ParentID json.RawMessage `json:"parentId"`
	Position *int64          `json:"position"`
	FileName *string         `json:"fileName"`
}

// moveAttachment repositions and/or renames an attachment. A note target also
// transfers ownership (note_id); null places it at the notebook root while
// keeping its last owning note as origin metadata.
func (s *Server) moveAttachment(w http.ResponseWriter, r *http.Request) {
	var req moveAttachmentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	hasParent := len(req.ParentID) > 0
	hasFileName := req.FileName != nil
	if !hasParent && !hasFileName {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required; use null for the root")
		return
	}
	if !hasParent && req.Position != nil {
		writeError(w, http.StatusBadRequest, "missing_parent", "parentId is required when position is provided")
		return
	}
	var newFileName string
	if hasFileName {
		name, err := safeAttachmentFileName(*req.FileName)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_filename", err.Error())
			return
		}
		newFileName = name
	}
	var newParentID *string
	if hasParent && strings.TrimSpace(string(req.ParentID)) != "null" {
		var value string
		if err := json.Unmarshal(req.ParentID, &value); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_parent", "parentId must be a string or null")
			return
		}
		if value != "" {
			newParentID = &value
		}
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "invalid_position", "position must be zero or greater")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	attachmentID := r.PathValue("id")
	var ownerNoteID string
	var oldParent sql.NullString
	var isInline int
	if err := tx.QueryRowContext(r.Context(), `SELECT note_id, parent_id, is_inline FROM note_attachments WHERE id = ?`, attachmentID).Scan(&ownerNoteID, &oldParent, &isInline); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		}
		return
	}
	if hasFileName {
		if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET file_name = ? WHERE id = ?`, newFileName, attachmentID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not rename attachment")
			return
		}
	}
	if hasParent {
		var oldParentID *string
		if oldParent.Valid {
			value := oldParent.String
			oldParentID = &value
		}
		parentChanged := !sameNullableID(oldParentID, newParentID)

		if newParentID != nil {
			var active int
			if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *newParentID).Scan(&active); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
				} else {
					writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
				}
				return
			}
			if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = ?, note_id = ? WHERE id = ?`, *newParentID, *newParentID, attachmentID); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
				return
			}
		} else {
			if _, err := tx.ExecContext(r.Context(), `UPDATE note_attachments SET parent_id = NULL WHERE id = ?`, attachmentID); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not move attachment")
				return
			}
		}
		if parentChanged {
			if err := compactAttachmentPositions(r.Context(), tx, oldParentID, isInline); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not reorder previous attachments")
				return
			}
		}
		if parentChanged || req.Position != nil {
			if err := placeAttachmentAt(r.Context(), tx, newParentID, isInline, attachmentID, req.Position); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not order attachment")
				return
			}
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment changes")
		return
	}

	var item Attachment
	var parent sql.NullString
	err = s.db.QueryRowContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.position
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		WHERE a.id = ?
	`, attachmentID).Scan(
		&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName,
		&item.MediaType, &item.Size, &item.CreatedAt, &item.Position,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not reload moved attachment")
		return
	}
	if parent.Valid {
		value := parent.String
		item.ParentID = &value
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	var item Attachment
	var parent sql.NullString
	var isInline bool
	err := s.db.QueryRowContext(r.Context(), `
		SELECT a.id, a.note_id, a.parent_id, a.blob_sha256, a.file_name, b.media_type, b.size, a.created_at, a.is_inline
		FROM note_attachments a
		JOIN blobs b ON b.sha256 = a.blob_sha256
		JOIN notes owner ON owner.id = a.note_id AND owner.is_deleted = 0
		LEFT JOIN notes p ON p.id = a.parent_id
		WHERE a.id = ? AND (a.parent_id IS NULL OR (p.id IS NOT NULL AND p.is_deleted = 0))
	`, r.PathValue("id")).Scan(
		&item.ID, &item.NoteID, &parent, &item.SHA256, &item.FileName,
		&item.MediaType, &item.Size, &item.CreatedAt, &isInline,
	)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		return
	}
	if parent.Valid {
		value := parent.String
		item.ParentID = &value
	}
	filePath := blobStoragePath(s.blobDir, item.SHA256)
	if filePath == "" {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Invalid blob hash")
		return
	}
	file, err := os.Open(filePath)
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "blob_missing", "Stored attachment content is missing")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "blob_storage_error", "Could not open attachment")
		return
	}
	defer file.Close()
	var disposition string
	inline := r.URL.Query().Get("inline") == "1" || r.URL.Query().Get("inline") == "true"
	if (inline && item.MediaType == "application/pdf") || (inline && isInline && strings.HasPrefix(item.MediaType, "image/")) {
		disposition = mime.FormatMediaType("inline", map[string]string{"filename": item.FileName})
		if disposition == "" {
			disposition = "inline"
		}
		// The global middleware blocks framing; PDF previews are same-origin
		// and need to be embeddable in the attachment viewer.
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
	} else {
		disposition = mime.FormatMediaType("attachment", map[string]string{"filename": item.FileName})
		if disposition == "" {
			disposition = "attachment"
		}
	}
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", item.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	modifiedAt, _ := time.Parse(time.RFC3339Nano, item.CreatedAt)
	http.ServeContent(w, r, item.FileName, modifiedAt, file)
}

func (s *Server) deleteAttachment(w http.ResponseWriter, r *http.Request) {
	s.blobMu.Lock()
	defer s.blobMu.Unlock()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attachment transaction")
		return
	}
	defer tx.Rollback()
	attachmentID := r.PathValue("id")
	var hashHex string
	var parent sql.NullString
	var isInline int
	if err := tx.QueryRowContext(r.Context(), `SELECT blob_sha256, parent_id, is_inline FROM note_attachments WHERE id = ?`, attachmentID).Scan(&hashHex, &parent, &isInline); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attachment_not_found", "Attachment not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attachment")
		}
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM note_attachments WHERE id = ?`, attachmentID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not remove attachment reference")
		return
	}
	var deletedParentID *string
	if parent.Valid {
		value := parent.String
		deletedParentID = &value
	}
	if err := compactAttachmentPositions(r.Context(), tx, deletedParentID, isInline); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not reorder remaining attachments")
		return
	}
	var references int64
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hashHex).Scan(&references); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count blob references")
		return
	}
	if references == 0 {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM blobs WHERE sha256 = ?`, hashHex); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not remove unreferenced blob metadata")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attachment removal")
		return
	}
	if references == 0 {
		if filePath := blobStoragePath(s.blobDir, hashHex); filePath != "" {
			if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Error("remove unreferenced blob file", "sha256", hashHex, "error", err)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func safeAttachmentFileName(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return "", errors.New("File name is required")
	}
	if len(name) > 255 {
		return "", errors.New("File name must not exceed 255 bytes")
	}
	return name, nil
}

func blobStoragePath(root, hashHex string) string {
	if len(hashHex) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(hashHex); err != nil {
		return ""
	}
	return filepath.Join(root, hashHex[:2], hashHex)
}

// installBlobFile atomically publishes a synced temporary file under its
// content-addressed destination. An existing file is reused only when its
// size and SHA-256 match; a mismatched file is replaced.
func installBlobFile(tempPath, destination, expectedHash string, expectedSize int64) (bool, error) {
	if err := os.Link(tempPath, destination); err == nil {
		return true, nil
	}
	matches, exists, err := existingBlobMatches(destination, expectedHash, expectedSize)
	if err != nil {
		return false, err
	}
	if exists && matches {
		return false, nil
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return false, err
	}
	if exists {
		slog.Warn("replaced blob file whose content did not match its hash", "sha256", expectedHash)
		return false, nil
	}
	return true, nil
}

func existingBlobMatches(destination, expectedHash string, expectedSize int64) (matches, exists bool, err error) {
	info, err := os.Stat(destination)
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if info.IsDir() {
		return false, true, errors.New("blob destination is a directory")
	}
	if info.Size() != expectedSize {
		return false, true, nil
	}
	file, err := os.Open(destination)
	if err != nil {
		return false, true, err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false, true, err
	}
	return hex.EncodeToString(hash.Sum(nil)) == expectedHash, true, nil
}
