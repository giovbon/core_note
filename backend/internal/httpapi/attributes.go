package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	sqlite "modernc.org/sqlite"
)

const (
	maxAttributeNameBytes  = 200
	maxAttributeValueBytes = 4000
)

type Attribute struct {
	ID            string `json:"id"`
	NoteID        string `json:"noteId"`
	Name          string `json:"name"`
	Value         string `json:"value"`
	IsInheritable bool   `json:"isInheritable"`
	Position      int64  `json:"position"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type InheritedAttribute struct {
	Attribute
	SourceNoteTitle string `json:"sourceNoteTitle"`
}

type createAttributeRequest struct {
	Name          string `json:"name"`
	Value         string `json:"value"`
	IsInheritable bool   `json:"isInheritable"`
}

type updateAttributeRequest struct {
	Name          *string `json:"name"`
	Value         *string `json:"value"`
	IsInheritable *bool   `json:"isInheritable"`
	Position      *int64  `json:"position"`
}

func (s *Server) listAttributes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	noteID := r.PathValue("id")
	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM attributes WHERE note_id = ?`, noteID).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count attributes")
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, note_id, name, value, is_inheritable, position, created_at, updated_at
		FROM attributes
		WHERE note_id = ?
		ORDER BY position, name
		LIMIT ? OFFSET ?
	`, noteID, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load attributes")
		return
	}
	defer rows.Close()
	items := make([]Attribute, 0)
	for rows.Next() {
		var item Attribute
		var inheritable int
		if err := rows.Scan(&item.ID, &item.NoteID, &item.Name, &item.Value, &inheritable, &item.Position, &item.CreatedAt, &item.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read attributes")
			return
		}
		item.IsInheritable = inheritable != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading attributes")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

const inheritedAttributesCTE = `WITH RECURSIVE ancestors(note_id) AS (
	SELECT b.parent_id
	FROM branches b
	JOIN notes parent ON parent.id = b.parent_id AND parent.is_deleted = 0
	WHERE b.child_id = ? AND b.parent_id IS NOT NULL
	UNION
	SELECT b.parent_id
	FROM branches b
	JOIN ancestors a ON a.note_id = b.child_id
	JOIN notes child ON child.id = b.child_id AND child.is_deleted = 0
	JOIN notes parent ON parent.id = b.parent_id AND parent.is_deleted = 0
	WHERE b.parent_id IS NOT NULL
)`

func (s *Server) listInheritedAttributes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}

	noteID := r.PathValue("id")
	var exists int
	if err := s.db.QueryRowContext(r.Context(),
		`SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID,
	).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}

	countQuery := inheritedAttributesCTE + `
		SELECT COUNT(*)
		FROM attributes a
		JOIN ancestors ancestor ON ancestor.note_id = a.note_id
		JOIN notes source ON source.id = a.note_id AND source.is_deleted = 0
		WHERE a.is_inheritable = 1
	`
	var total int64
	if err := s.db.QueryRowContext(r.Context(), countQuery, noteID).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not count inherited attributes")
		return
	}

	listQuery := inheritedAttributesCTE + `
		SELECT a.id, a.note_id, a.name, a.value, a.is_inheritable,
		       a.position, a.created_at, a.updated_at, source.title
		FROM attributes a
		JOIN ancestors ancestor ON ancestor.note_id = a.note_id
		JOIN notes source ON source.id = a.note_id AND source.is_deleted = 0
		WHERE a.is_inheritable = 1
		ORDER BY source.title COLLATE NOCASE, a.position, a.name COLLATE NOCASE, a.id
		LIMIT ? OFFSET ?
	`
	rows, err := s.db.QueryContext(r.Context(), listQuery, noteID, page.Limit, page.Offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load inherited attributes")
		return
	}
	defer rows.Close()

	items := make([]InheritedAttribute, 0)
	for rows.Next() {
		var item InheritedAttribute
		var inheritable int
		if err := rows.Scan(
			&item.ID, &item.NoteID, &item.Name, &item.Value,
			&inheritable, &item.Position, &item.CreatedAt, &item.UpdatedAt,
			&item.SourceNoteTitle,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read inherited attributes")
			return
		}
		item.IsInheritable = inheritable != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading inherited attributes")
		return
	}

	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) createAttribute(w http.ResponseWriter, r *http.Request) {
	var req createAttributeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Value = strings.TrimSpace(req.Value)
	if !validAttributeValues(req.Name, req.Value) {
		writeError(w, http.StatusBadRequest, "invalid_attribute", "Attribute name or value is invalid")
		return
	}

	noteID := r.PathValue("id")
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attribute transaction")
		return
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, noteID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not validate note")
		}
		return
	}
	duplicate, err := duplicateTagExists(r.Context(), tx, noteID, req.Name, req.Value, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not validate attribute")
		return
	}
	if duplicate {
		writeError(w, http.StatusConflict, "attribute_exists", "Esta tag já existe nesta nota.")
		return
	}
	var position int64
	if err := tx.QueryRowContext(r.Context(),
		`SELECT COALESCE(MAX(position) + 1, 0) FROM attributes WHERE note_id = ?`, noteID,
	).Scan(&position); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order attribute")
		return
	}
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate attribute ID")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(r.Context(), `
		INSERT INTO attributes(id, note_id, name, value, is_inheritable, position, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		id, noteID, req.Name, req.Value, boolInt(req.IsInheritable), position, now, now)
	if err != nil {
		if isUniqueConstraintError(err) {
			writeError(w, http.StatusConflict, "attribute_exists", "Esta tag já existe nesta nota.")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not create attribute")
		}
		return
	}
	// updated_at is also the semantic-index version. Touch it whenever a
	// local tag changes so the note's embedding is rebuilt with its new metadata.
	if _, err := tx.ExecContext(r.Context(), `UPDATE notes SET updated_at = ? WHERE id = ?`, now, noteID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not update note metadata timestamp")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attribute")
		return
	}
	s.indexer.WakeNote(noteID)
	writeJSON(w, http.StatusCreated, Attribute{
		ID: id, NoteID: noteID, Name: req.Name, Value: req.Value,
		IsInheritable: req.IsInheritable, Position: position, CreatedAt: now, UpdatedAt: now,
	})
}

func (s *Server) updateAttribute(w http.ResponseWriter, r *http.Request) {
	var req updateAttributeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Name == nil && req.Value == nil && req.IsInheritable == nil && req.Position == nil {
		writeError(w, http.StatusBadRequest, "invalid_attribute", "At least one of name, value, isInheritable or position is required")
		return
	}
	if req.Position != nil && *req.Position < 0 {
		writeError(w, http.StatusBadRequest, "invalid_attribute", "position must be zero or greater")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attribute transaction")
		return
	}
	defer tx.Rollback()

	attributeID := r.PathValue("id")
	var item Attribute
	var inheritable int
	if err := tx.QueryRowContext(r.Context(), `
		SELECT id, note_id, name, value, is_inheritable, position, created_at, updated_at
		FROM attributes
		WHERE id = ?
	`, attributeID).Scan(
		&item.ID, &item.NoteID, &item.Name, &item.Value, &inheritable,
		&item.Position, &item.CreatedAt, &item.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attribute_not_found", "Attribute not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attribute")
		}
		return
	}
	item.IsInheritable = inheritable != 0

	oldName, oldValue := item.Name, item.Value
	if req.Name != nil {
		item.Name = strings.TrimSpace(*req.Name)
	}
	if req.Value != nil {
		item.Value = strings.TrimSpace(*req.Value)
	}
	if !validAttributeValues(item.Name, item.Value) {
		writeError(w, http.StatusBadRequest, "invalid_attribute", "Attribute name or value is invalid")
		return
	}
	if req.IsInheritable != nil {
		item.IsInheritable = *req.IsInheritable
	}
	if req.Position != nil {
		item.Position = *req.Position
	}

	duplicate, err := duplicateTagExists(r.Context(), tx, item.NoteID, item.Name, item.Value, item.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not validate attribute")
		return
	}
	if duplicate {
		writeError(w, http.StatusConflict, "attribute_exists", "Esta tag já existe nesta nota.")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(r.Context(), `
		UPDATE attributes
		SET name = ?, value = ?, is_inheritable = ?, position = ?, updated_at = ?
		WHERE id = ?
	`, item.Name, item.Value, boolInt(item.IsInheritable), item.Position, now, attributeID)
	if err != nil {
		if isUniqueConstraintError(err) {
			writeError(w, http.StatusConflict, "attribute_exists", "Esta tag já existe nesta nota.")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not update attribute")
		}
		return
	}
	item.UpdatedAt = now

	contentChanged := item.Name != oldName || item.Value != oldValue
	if contentChanged {
		if _, err := tx.ExecContext(r.Context(), `UPDATE notes SET updated_at = ? WHERE id = ?`, now, item.NoteID); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not update note metadata timestamp")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attribute")
		return
	}
	if contentChanged {
		s.indexer.WakeNote(item.NoteID)
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) deleteAttribute(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start attribute transaction")
		return
	}
	defer tx.Rollback()

	var noteID string
	if err := tx.QueryRowContext(r.Context(), `SELECT note_id FROM attributes WHERE id = ?`, r.PathValue("id")).Scan(&noteID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "attribute_not_found", "Attribute not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load attribute")
		}
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM attributes WHERE id = ?`, r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not remove attribute")
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(r.Context(), `UPDATE notes SET updated_at = ? WHERE id = ?`, now, noteID); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not update note metadata timestamp")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save attribute removal")
		return
	}
	s.indexer.Wake()
	w.WriteHeader(http.StatusNoContent)
}

func validAttributeValues(name, value string) bool {
	return name != "" && len(name) <= maxAttributeNameBytes && len(value) <= maxAttributeValueBytes
}

func normalizeTagPart(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func duplicateTagExists(ctx context.Context, tx *sql.Tx, noteID, name, value, excludeID string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, name, value FROM attributes WHERE note_id = ?`, noteID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	wantName := normalizeTagPart(name)
	wantValue := normalizeTagPart(value)
	for rows.Next() {
		var id, existingName, existingValue string
		if err := rows.Scan(&id, &existingName, &existingValue); err != nil {
			return false, err
		}
		if id == excludeID {
			continue
		}
		if normalizeTagPart(existingName) == wantName && normalizeTagPart(existingValue) == wantValue {
			return true, nil
		}
	}
	return false, rows.Err()
}

func isUniqueConstraintError(err error) bool {
	const sqliteConstraintUnique = 2067
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqliteConstraintUnique
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
