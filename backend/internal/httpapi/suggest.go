package httpapi

import (
	"database/sql"
	"net/http"
	"strings"
	"unicode/utf8"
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

	from := " FROM notes n"
	countWhere := " WHERE n.is_deleted = 0 AND LOWER(n.title) LIKE ? ESCAPE '\\'"
	countArgs := []any{contains}
	listWhere := countWhere
	listArgs := []any{contains}
	orderBy := " ORDER BY CASE WHEN LOWER(n.title) LIKE ? ESCAPE '\\' THEN 0 ELSE 1 END, " +
		"LENGTH(n.title), n.title COLLATE NOCASE, n.updated_at DESC"
	if query == "" {
		// Every active title matches the empty substring. Keep the order
		// aligned with idx_notes_active_suggestion_order.
		orderBy = " ORDER BY LENGTH(n.title), n.title COLLATE NOCASE, n.updated_at DESC"
	} else if phrase, ok := titleTrigramPhrase(query); ok {
		from = " FROM note_title_fts JOIN notes n ON n.id = note_title_fts.note_id"
		countWhere = " WHERE note_title_fts MATCH ? AND n.is_deleted = 0 AND LOWER(n.title) LIKE ? ESCAPE '\\'"
		countArgs = []any{phrase, contains}
		listWhere = countWhere
		listArgs = []any{phrase, contains}
	}

	if query != "" {
		listArgs = append(listArgs, prefix)
	}
	countQuery := "SELECT COUNT(*)" + from + countWhere
	listQuery := "SELECT n.id, n.title, n.type" + from + listWhere + orderBy + " LIMIT ? OFFSET ?"
	items, total, ok := queryPage(w, r, s.db,
		countQuery, countArgs,
		listQuery, append(listArgs, page.Limit, page.Offset),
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

 
// titleTrigramPhrase returns a quoted FTS5 phrase for literal substring
// matching. Trigram indexes require at least three Unicode code points.
// titleTrigramPhrase returns a quoted FTS5 phrase for literal substring
// matching. Trigram indexes require at least three Unicode code points.
func titleTrigramPhrase(query string) (string, bool) {
	if !utf8.ValidString(query) || strings.IndexByte(query, 0) >= 0 || utf8.RuneCountInString(query) < 3 {
		return "", false
	}
	quoted := strings.ReplaceAll(query, `"`, `""`)
	return `"` + quoted + `"`, true
}
