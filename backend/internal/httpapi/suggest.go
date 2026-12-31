package httpapi

import (
	"database/sql"
	"net/http"
	"strings"
)

const noteSuggestionLimit = 12

type NoteSuggestion struct {
	NoteID string `json:"noteId"`
	Title  string `json:"title"`
	Type   string `json:"type"`
}

// suggestNotes powers wiki-link completion. It matches note titles by
// case-insensitive substring, preferring prefix matches, so typing after "[["
// narrows the list as the user writes.
func (s *Server) suggestNotes(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, noteSuggestionLimit)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > maxSearchQueryBytes {
		writeError(w, http.StatusBadRequest, "search_query_too_long", "Search query must be 256 bytes or fewer")
		return
	}
	escaped := escapeLike(strings.ToLower(query))
	contains := "%" + escaped + "%"
	prefix := escaped + "%"

	countQuery := `
		SELECT COUNT(*) FROM notes
		WHERE is_deleted = 0 AND LOWER(title) LIKE ? ESCAPE '\'
	`
	listQuery := `
		SELECT id, title, type FROM notes
		WHERE is_deleted = 0 AND LOWER(title) LIKE ? ESCAPE '\'
		ORDER BY
			CASE WHEN LOWER(title) LIKE ? ESCAPE '\' THEN 0 ELSE 1 END,
			LENGTH(title),
			LOWER(title) COLLATE NOCASE,
			updated_at DESC
		LIMIT ? OFFSET ?
	`
	items, total, ok := queryPage(w, r, s.db,
		countQuery, []any{contains},
		listQuery, []any{contains, prefix, page.Limit, page.Offset},
		pageQueryMessages{
			count:  "Could not count note suggestions",
			load:   "Could not load note suggestions",
			read:   "Could not read note suggestions",
			finish: "Could not finish note suggestions",
		},
		func(rows *sql.Rows) (NoteSuggestion, error) {
			var item NoteSuggestion
			err := rows.Scan(&item.NoteID, &item.Title, &item.Type)
			return item, err
		},
	)
	if !ok {
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func escapeLike(value string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(value)
}
