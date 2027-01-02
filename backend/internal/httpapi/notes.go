package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"example.com/notes-core/backend/internal/notetext"
)

type Note struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Type            string          `json:"type"`
	MIME            string          `json:"mime"`
	Content         string          `json:"content"`
	CodeLanguage    string          `json:"codeLanguage,omitempty"`
	Document        json.RawMessage `json:"document,omitempty"`
	DocumentVersion int             `json:"documentVersion"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

const maxNoteContentBytes = 4 << 20

type createNoteRequest struct {
	Title    string          `json:"title"`
	Type     string          `json:"type"`
	Content  string          `json:"content"`
	Document json.RawMessage `json:"document"`
	ParentID *string         `json:"parentId"`
	Tags     []string        `json:"tags"`
}

type updateNoteRequest struct {
	Title             *string         `json:"title"`
	Type              *string         `json:"type"`
	Content           *string         `json:"content"`
	Document          json.RawMessage `json:"document"`
	ExpectedUpdatedAt *string         `json:"expectedUpdatedAt"`
}

func (s *Server) getNote(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var note Note
	var documentJSON sql.NullString
	err := s.db.QueryRowContext(r.Context(), `
		SELECT n.id, n.title, n.type, n.mime, n.content, COALESCE(code_settings.language, ''),
		       n.document_json, n.document_version, n.created_at, n.updated_at
		FROM notes n
		LEFT JOIN note_code_settings code_settings ON code_settings.note_id = n.id
		WHERE n.id = ? AND n.is_deleted = 0`, id,
	).Scan(&note.ID, &note.Title, &note.Type, &note.MIME, &note.Content, &note.CodeLanguage, &documentJSON, &note.DocumentVersion, &note.CreatedAt, &note.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note")
		return
	}
	if documentJSON.Valid {
		note.Document = json.RawMessage(documentJSON.String)
	}
	writeJSON(w, http.StatusOK, note)
}

func (s *Server) createNote(w http.ResponseWriter, r *http.Request) {
	var req createNoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	var documentJSON any
	var document json.RawMessage
	if len(req.Document) > 0 {
		if req.Content != "" {
			writeError(w, http.StatusBadRequest, "ambiguous_note_content", "Send either content or document, not both")
			return
		}
		validated, projection, err := validateAndProjectDocument(req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_document", err.Error())
			return
		}
		document = validated
		documentJSON = string(validated)
		req.Content = projection
	}
	if len(req.Content) > maxNoteContentBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "note_content_too_large", "Note content exceeds the 4 MiB limit")
		return
	}
	if req.ParentID != nil && *req.ParentID == "" {
		req.ParentID = nil
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		req.Title = "Untitled"
	}
	if req.Type == "" {
		req.Type = "text"
	}
	if len(req.Title) > 500 {
		writeError(w, http.StatusBadRequest, "invalid_note", "Title is too long")
		return
	}
	if !validNoteType(req.Type) {
		writeError(w, http.StatusBadRequest, "invalid_type", "Invalid note type")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	id, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate note ID")
		return
	}
	branchID, err := newID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "id_error", "Could not generate branch ID")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start transaction")
		return
	}
	defer tx.Rollback()

	if req.ParentID != nil && *req.ParentID != "" {
		var active int
		if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, *req.ParentID).Scan(&active); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				writeError(w, http.StatusNotFound, "parent_not_found", "Parent note not found")
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not validate parent note")
			}
			return
		}
	}

	var searchContent any
	if req.Type != "text" && req.Type != "code" {
		searchContent = notetext.Extract(req.Type, req.Content)
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO notes(id, title, type, mime, content, document_json, document_version, search_content, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, req.Title, req.Type, defaultMIME(req.Type), req.Content, documentJSON, currentDocumentVersion, searchContent, now, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not create note")
		return
	}
	position, err := nextPosition(r.Context(), tx, req.ParentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not order note")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `
		INSERT INTO branches(id, parent_id, child_id, position, created_at)
		VALUES(?, ?, ?, ?, ?)`, branchID, nullableParent(req.ParentID), id, position, now); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not add note to tree")
		return
	}
	// Save tags atomically with the note and branch.
	if len(req.Tags) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_tags", "Too many tags")
		return
	}
	seen := make(map[string]bool)
	for _, raw := range req.Tags {
		tag := strings.TrimSpace(raw)
		if !validAttributeValues(tag, "") {
			writeError(w, http.StatusBadRequest, "invalid_attribute", "Invalid tag")
			return
		}
		key := strings.ToLower(tag)
		if seen[key] {
			continue
		}
		seen[key] = true
		tagID, err := newID()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "id_error", "Could not generate tag ID")
			return
		}
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO attributes(id,note_id,name,value,is_inheritable,position,created_at,updated_at) VALUES(?,?,?,'',0,?,?,?)`, tagID, id, tag, len(seen)-1, now, now); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not save tags")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save note")
		return
	}
	s.indexer.Wake()

	note := Note{ID: id, Title: req.Title, Type: req.Type, MIME: defaultMIME(req.Type), Content: req.Content, Document: document, DocumentVersion: currentDocumentVersion, CreatedAt: now, UpdatedAt: now}
	writeJSON(w, http.StatusCreated, note)
}

type noteUpdateHTTPError struct {
	status  int
	code    string
	message string
}

func (e *noteUpdateHTTPError) Error() string {
	return e.message
}

type noteUpdateAttempt struct {
	retry         bool
	linkedNoteIDs []string
}

// updateNoteAttempt runs one optimistic update attempt with a transaction
// scoped to the call. The caller may retry when retry is true because another
// writer changed the note between the version read and the conditional UPDATE.
func (s *Server) updateNoteAttempt(
	ctx context.Context,
	id string,
	hasExpected bool,
	expectedTime time.Time,
	expectedRaw string,
	sets []string,
	args []any,
	updatedTitle string,
	hasTitle bool,
	updatedType *string,
	updatedContent *string,
) (noteUpdateAttempt, error) {
	var storedUpdatedAt, storedType, storedContent string
	var storedSearchContent sql.NullString
	var loadErr error
	switch {
	case updatedContent != nil:
		// Autosave already carries the replacement body; do not read the old
		// body (which may be several MiB) just to refresh its search projection.
		loadErr = s.db.QueryRowContext(ctx, `
			SELECT updated_at, type, search_content
			FROM notes WHERE id = ? AND is_deleted = 0
		`, id).Scan(&storedUpdatedAt, &storedType, &storedSearchContent)
	case updatedType != nil:
		// Changing only the type needs the current content for extraction.
		loadErr = s.db.QueryRowContext(ctx, `
			SELECT updated_at, type, content, search_content
			FROM notes WHERE id = ? AND is_deleted = 0
		`, id).Scan(&storedUpdatedAt, &storedType, &storedContent, &storedSearchContent)
	default:
		// Title-only edits need only the optimistic-lock version.
		loadErr = s.db.QueryRowContext(ctx,
			`SELECT updated_at FROM notes WHERE id = ? AND is_deleted = 0`, id,
		).Scan(&storedUpdatedAt)
	}
	if loadErr != nil {
		if errors.Is(loadErr, sql.ErrNoRows) {
			return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusNotFound, "note_not_found", "Note not found"}
		}
		return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not load note version"}
	}
	storedTime, storedTimeErr := time.Parse(time.RFC3339Nano, storedUpdatedAt)
	if hasExpected {
		matches := storedTimeErr == nil && storedTime.Equal(expectedTime)
		if storedTimeErr != nil {
			matches = storedUpdatedAt == expectedRaw
		}
		if !matches {
			return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusConflict, "note_conflict", "A nota foi alterada em outro lugar. Recarregue a versão mais recente antes de salvar."}
		}
	}

	updatedAt := time.Now().UTC()
	if storedTimeErr == nil && !updatedAt.After(storedTime) {
		updatedAt = storedTime.Add(time.Nanosecond)
	}
	if hasExpected && !updatedAt.After(expectedTime) {
		updatedAt = expectedTime.Add(time.Nanosecond)
	}

	updateSets := append([]string(nil), sets...)
	updateArgs := append([]any(nil), args...)

	// Keep the extracted text in the main UPDATE so the FTS trigger rebuilds
	// its row only once during autosave.
	if updatedType != nil || updatedContent != nil {
		finalType := storedType
		if updatedType != nil {
			finalType = *updatedType
		}
		finalContent := storedContent
		if updatedContent != nil {
			finalContent = *updatedContent
		}

		if finalType == "text" || finalType == "code" {
			if storedSearchContent.Valid {
				updateSets = append(updateSets, "search_content = NULL")
			}
		} else {
			extracted := notetext.Extract(finalType, finalContent)
			if !storedSearchContent.Valid || storedSearchContent.String != extracted {
				updateSets = append(updateSets, "search_content = ?")
				updateArgs = append(updateArgs, extracted)
			}
		}
	}

	updateSets = append(updateSets, "updated_at = ?")
	updateArgs = append(updateArgs, updatedAt.Format(time.RFC3339Nano), id, storedUpdatedAt)
	query := "UPDATE notes SET " + strings.Join(updateSets, ", ") + " WHERE id = ? AND is_deleted = 0 AND updated_at = ?"

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not start note update transaction"}
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx, query, updateArgs...)
	if err != nil {
		return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not update note"}
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not verify note update"}
	}
	if rows == 0 {
		if hasExpected {
			var exists int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0", id).Scan(&exists)
			if errors.Is(err, sql.ErrNoRows) {
				return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusNotFound, "note_not_found", "Note not found"}
			}
			if err != nil {
				return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not verify note version"}
			}
			return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusConflict, "note_conflict", "A nota foi alterada em outro lugar. Recarregue a versão mais recente antes de salvar."}
		}
		// Another writer changed or removed the note between the version
		// read and this update. Retry so updated_at stays monotonic even
		// for updates without an explicit version token.
		return noteUpdateAttempt{retry: true}, nil
	}

	var linkedNoteIDs []string
	if hasTitle {
		var linkErr error
		linkedNoteIDs, linkErr = s.updateLinksToNote(ctx, tx, id, updatedTitle)
		if linkErr != nil {
			return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not update links to the renamed note"}
		}
	}
	if err := tx.Commit(); err != nil {
		return noteUpdateAttempt{}, &noteUpdateHTTPError{http.StatusInternalServerError, "database_error", "Could not save note update"}
	}
	return noteUpdateAttempt{linkedNoteIDs: linkedNoteIDs}, nil
}

func (s *Server) updateNote(w http.ResponseWriter, r *http.Request) {
	var req updateNoteRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	sets := make([]string, 0, 3)
	args := make([]any, 0, 5)
	updatedTitle := ""
	hasTitle := false
	updatedType := req.Type
	var updatedContent *string
	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		if title == "" || len(title) > 500 {
			writeError(w, http.StatusBadRequest, "invalid_title", "Title must contain between 1 and 500 characters")
			return
		}
		sets = append(sets, "title = ?")
		args = append(args, title)
		updatedTitle = title
		hasTitle = true
	}
	if req.Type != nil {
		if !validNoteType(*req.Type) {
			writeError(w, http.StatusBadRequest, "invalid_type", "Invalid note type")
			return
		}
		sets = append(sets, "type = ?", "mime = ?")
		args = append(args, *req.Type, defaultMIME(*req.Type))
	}
	if len(req.Document) > 0 {
		if req.Content != nil {
			writeError(w, http.StatusBadRequest, "ambiguous_note_content", "Send either content or document, not both")
			return
		}
		validated, projection, err := validateAndProjectDocument(req.Document)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_document", err.Error())
			return
		}
		updatedContent = &projection
		sets = append(sets, "content = ?", "document_json = ?", "document_version = ?")
		args = append(args, projection, string(validated), currentDocumentVersion)
	} else if req.Content != nil {
		if len(*req.Content) > maxNoteContentBytes {
			writeError(w, http.StatusRequestEntityTooLarge, "note_content_too_large", "Note content exceeds the 4 MiB limit")
			return
		}
		updatedContent = req.Content
		sets = append(sets, "content = ?", "document_json = NULL", "document_version = ?")
		args = append(args, *req.Content, currentDocumentVersion)
	}
	if len(sets) == 0 {
		writeError(w, http.StatusBadRequest, "empty_update", "No fields supplied for update")
		return
	}
	var expectedTime time.Time
	hasExpected := req.ExpectedUpdatedAt != nil
	expectedRaw := ""
	if hasExpected {
		expectedRaw = strings.TrimSpace(*req.ExpectedUpdatedAt)
		if expectedRaw == "" {
			writeError(w, http.StatusBadRequest, "invalid_version", "expectedUpdatedAt cannot be empty")
			return
		}
		previous, parseErr := time.Parse(time.RFC3339Nano, expectedRaw)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_version", "expectedUpdatedAt must be an RFC3339 timestamp")
			return
		}
		expectedTime = previous
	}
	const maxUpdateAttempts = 5
	for attempt := 0; attempt < maxUpdateAttempts; attempt++ {
		result, err := s.updateNoteAttempt(
			r.Context(), id, hasExpected, expectedTime, expectedRaw,
			sets, args, updatedTitle, hasTitle, updatedType, updatedContent,
		)
		if err != nil {
			if updateErr, ok := err.(*noteUpdateHTTPError); ok {
				writeError(w, updateErr.status, updateErr.code, updateErr.message)
			} else {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not update note")
			}
			return
		}
		if result.retry {
			continue
		}
		s.indexer.WakeNote(id)
		for _, linkedNoteID := range result.linkedNoteIDs {
			s.indexer.WakeNote(linkedNoteID)
		}
		s.getNote(w, r)
		return
	}
	writeError(w, http.StatusConflict, "note_conflict", "A nota foi alterada simultaneamente. Tente novamente.")
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start note deletion transaction")
		return
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load note")
		}
		return
	}

	// Deleting a note cascades to all active descendants. Branches are kept so
	// the Limbo view can display the original hierarchy and restore it later.
	rows, err := tx.QueryContext(r.Context(), `
		WITH RECURSIVE subtree(id) AS (
			SELECT ?
			UNION
			SELECT b.child_id
			FROM branches b
			JOIN subtree s ON b.parent_id = s.id
			JOIN notes n ON n.id = b.child_id AND n.is_deleted = 0
		)
		SELECT id FROM subtree
	`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load note hierarchy")
		return
	}
	ids := make([]string, 0)
	for rows.Next() {
		var childID string
		if err := rows.Scan(&childID); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read note hierarchy")
			return
		}
		ids = append(ids, childID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading note hierarchy")
		return
	}
	rows.Close()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, batch := range stringBatches(ids) {
		placeholders := notesPlaceholders(len(batch))
		batchArgs := make([]any, 0, len(batch)+1)
		batchArgs = append(batchArgs, now)
		for _, childID := range batch {
			batchArgs = append(batchArgs, childID)
		}
		if _, err := tx.ExecContext(r.Context(), `
			UPDATE notes SET is_deleted = 1, deleted_at = ? WHERE id IN (`+placeholders+`) AND is_deleted = 0
		`, batchArgs...); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not move note to Limbo")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save note deletion")
		return
	}
	if s.indexer != nil {
		s.indexer.ForgetNotes(ids)
		s.indexer.Wake()
	}
	w.WriteHeader(http.StatusNoContent)
}

func nextPosition(ctx context.Context, tx *sql.Tx, parentID *string) (int64, error) {
	var position int64
	if parentID == nil || *parentID == "" {
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM branches WHERE parent_id IS NULL`).Scan(&position)
		return position, err
	}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM branches WHERE parent_id = ?`, *parentID).Scan(&position)
	return position, err
}

func nullableParent(parentID *string) any {
	if parentID == nil || *parentID == "" {
		return nil
	}
	return *parentID
}

func defaultMIME(noteType string) string {
	switch noteType {
	case "drawing", "spreadsheet":
		return "application/json"
	case "code":
		return "text/plain"
	case "file":
		return "application/octet-stream"
	default:
		return "text/plain"
	}
}

func validNoteType(noteType string) bool {
	switch noteType {
	case "text", "code", "drawing", "spreadsheet", "mindmap", "file":
		return true
	default:
		return false
	}
}

const sqlIDBatchSize = 400

func stringBatches(values []string) [][]string {
	if len(values) == 0 {
		return nil
	}
	batches := make([][]string, 0, (len(values)+sqlIDBatchSize-1)/sqlIDBatchSize)
	for start := 0; start < len(values); start += sqlIDBatchSize {
		end := start + sqlIDBatchSize
		if end > len(values) {
			end = len(values)
		}
		batches = append(batches, values[start:end])
	}
	return batches
}
