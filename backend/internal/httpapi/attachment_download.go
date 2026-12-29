package httpapi

import (
	"database/sql"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
)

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
