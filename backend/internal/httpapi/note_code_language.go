package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
)

type codeLanguageRequest struct {
	Language string `json:"language"`
}

func validCodeLanguage(language string) bool {
	switch language {
	case "plain", "markdown", "javascript", "typescript", "python", "go", "json", "html", "css", "sql", "yaml":
		return true
	default:
		return false
	}
}

func (s *Server) setCodeLanguage(w http.ResponseWriter, r *http.Request) {
	var input codeLanguageRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	if !validCodeLanguage(input.Language) {
		writeError(w, http.StatusBadRequest, "invalid_code_language", "Unsupported code language")
		return
	}

	result, err := s.db.ExecContext(r.Context(), `
		INSERT INTO note_code_settings(note_id, language)
		SELECT id, ? FROM notes
		WHERE id = ? AND type = 'code' AND is_deleted = 0
		ON CONFLICT(note_id) DO UPDATE SET language = excluded.language
	`, input.Language, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save code language")
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not verify code language")
		return
	}
	if affected == 0 {
		var noteType string
		err := s.db.QueryRowContext(r.Context(), `
			SELECT type FROM notes WHERE id = ? AND is_deleted = 0
		`, r.PathValue("id")).Scan(&noteType)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not verify note")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_note_type", "Code language can only be set on code notes")
		return
	}

	writeJSON(w, http.StatusOK, input)
}
