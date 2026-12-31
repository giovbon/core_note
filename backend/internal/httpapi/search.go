package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"unicode"
)

const maxSearchQueryBytes = 256

type SearchResult struct {
	NoteID    string `json:"noteId"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	UpdatedAt string `json:"updatedAt"`
	Snippet   string `json:"snippet"`
}

type searchLabelFilter struct {
	Name     string
	Value    string
	HasValue bool
	Local    bool
}

type parsedSearchQuery struct {
	Terms     []string
	Titles    []string
	Labels    []searchLabelFilter
	ParentIDs []string
	InIDs     []string
}

func (q parsedSearchQuery) empty() bool {
	return len(q.Terms) == 0 && len(q.Titles) == 0 && len(q.Labels) == 0 && len(q.ParentIDs) == 0 && len(q.InIDs) == 0
}

func isSearchOperator(key string) bool {
	switch strings.ToLower(key) {
	case "title", "label", "local-label", "parent", "in":
		return true
	default:
		return false
	}
}

// splitSearchTokens splits on whitespace while keeping quoted values (for
// example title:"nota importante") in a single token. Quotes are syntax and are
// removed from the token text.
func splitSearchTokens(query string) []string {
	tokens := make([]string, 0)
	var current strings.Builder
	inQuotes := false
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, r := range query {
		switch {
		case r == '"':
			inQuotes = !inQuotes
		case unicode.IsSpace(r) && !inQuotes:
			flush()
		default:
			current.WriteRune(r)
		}
	}
	flush()
	return tokens
}

func parseSearchQuery(raw string) (parsedSearchQuery, error) {
	var parsed parsedSearchQuery
	for _, token := range splitSearchTokens(raw) {
		key, value, hasColon := strings.Cut(token, ":")
		if !hasColon || !isSearchOperator(key) {
			parsed.Terms = append(parsed.Terms, token)
			continue
		}
		if value == "" {
			return parsed, fmt.Errorf("%s filter requires a value", strings.ToLower(key))
		}
		switch strings.ToLower(key) {
		case "title":
			parsed.Titles = append(parsed.Titles, value)
		case "label", "local-label":
			name, labelValue, hasValue := strings.Cut(value, "=")
			if name == "" {
				return parsed, fmt.Errorf("label filter requires a label name")
			}
			parsed.Labels = append(parsed.Labels, searchLabelFilter{
				Name: name, Value: labelValue, HasValue: hasValue,
				Local: strings.ToLower(key) == "local-label",
			})
		case "parent":
			if !validNoteID(value) {
				return parsed, fmt.Errorf("parent filter requires a valid note ID")
			}
			parsed.ParentIDs = append(parsed.ParentIDs, value)
		case "in":
			if !validNoteID(value) {
				return parsed, fmt.Errorf("in filter requires a valid note ID")
			}
			parsed.InIDs = append(parsed.InIDs, value)
		}
	}
	return parsed, nil
}

// active_ancestors maps every active note to each of its active ancestors,
// including all paths of notes with multiple parents. It is only included in
// queries that filter by inherited tags.
const searchAncestorsCTE = `WITH RECURSIVE active_ancestors(note_id, ancestor_id) AS (
	SELECT b.child_id, b.parent_id
	FROM branches b
	JOIN notes child ON child.id = b.child_id AND child.is_deleted = 0
	JOIN notes parent ON parent.id = b.parent_id AND parent.is_deleted = 0
	WHERE b.parent_id IS NOT NULL
	UNION
	SELECT aa.note_id, b.parent_id
	FROM active_ancestors aa
	JOIN branches b ON b.child_id = aa.ancestor_id
	JOIN notes child ON child.id = b.child_id AND child.is_deleted = 0
	JOIN notes parent ON parent.id = b.parent_id AND parent.is_deleted = 0
	WHERE b.parent_id IS NOT NULL
) `

// buildSearchFilterClauses builds the structured filters shared by the plain
// and hybrid search endpoints. Tag filters include inherited tags by default;
// local-label restricts the match to tags owned by the note itself.
func buildSearchFilterClauses(parsed parsedSearchQuery) (string, []string, []any) {
	clauses := []string{"n.is_deleted = 0"}
	args := make([]any, 0, len(parsed.Titles)+len(parsed.Labels)*4+len(parsed.ParentIDs)+len(parsed.InIDs))
	usesAncestors := false
	for _, title := range parsed.Titles {
		clauses = append(clauses, `LOWER(n.title) LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(strings.ToLower(title))+"%")
	}
	for _, label := range parsed.Labels {
		if label.Local {
			if label.HasValue {
				clauses = append(clauses, `EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.name = ? AND a.value = ?)`)
				args = append(args, label.Name, label.Value)
			} else {
				clauses = append(clauses, `EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.name = ?)`)
				args = append(args, label.Name)
			}
			continue
		}
		usesAncestors = true
		if label.HasValue {
			clauses = append(clauses, `(EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.name = ? AND a.value = ?)
				OR EXISTS (SELECT 1 FROM active_ancestors aa JOIN attributes a ON a.note_id = aa.ancestor_id AND a.is_inheritable = 1
				           WHERE aa.note_id = n.id AND a.name = ? AND a.value = ?))`)
			args = append(args, label.Name, label.Value, label.Name, label.Value)
		} else {
			clauses = append(clauses, `(EXISTS (SELECT 1 FROM attributes a WHERE a.note_id = n.id AND a.name = ?)
				OR EXISTS (SELECT 1 FROM active_ancestors aa JOIN attributes a ON a.note_id = aa.ancestor_id AND a.is_inheritable = 1
				           WHERE aa.note_id = n.id AND a.name = ?))`)
			args = append(args, label.Name, label.Name)
		}
	}
	for _, parentID := range parsed.ParentIDs {
		clauses = append(clauses, `EXISTS (SELECT 1 FROM branches b WHERE b.child_id = n.id AND b.parent_id = ?)`)
		args = append(args, parentID)
	}
	for _, inID := range parsed.InIDs {
		clauses = append(clauses, `n.id IN (WITH RECURSIVE subtree(id) AS (
			SELECT ? UNION
			SELECT b.child_id FROM branches b JOIN subtree s ON b.parent_id = s.id
		) SELECT id FROM subtree)`)
		args = append(args, inID)
	}
	prefix := ""
	if usesAncestors {
		prefix = searchAncestorsCTE
	}
	return prefix, clauses, args
}

type lexicalSearchQuery struct {
	withPrefix    string
	filterClauses []string
	filterArgs    []any
	match         string
	from          string
	where         string
	args          []any
}

// buildLexicalSearchQuery assembles the FROM/WHERE/args shared by plain and
// hybrid lexical search. Ranking and snippet differences remain with each
// endpoint so their established output stays unchanged.
func buildLexicalSearchQuery(parsed parsedSearchQuery) lexicalSearchQuery {
	match := ftsMatchTerms(parsed.Terms)
	withPrefix, filterClauses, filterArgs := buildSearchFilterClauses(parsed)
	clauses := make([]string, 0, 1+len(filterClauses))
	args := make([]any, 0, 1+len(filterArgs))
	from := " FROM notes n"
	if match != "" {
		from = " FROM notes_fts JOIN notes n ON n.id = notes_fts.note_id"
		clauses = append(clauses, "notes_fts MATCH ?")
		args = append(args, match)
	}
	clauses = append(clauses, filterClauses...)
	args = append(args, filterArgs...)
	return lexicalSearchQuery{
		withPrefix: withPrefix, filterClauses: filterClauses, filterArgs: filterArgs,
		match: match, from: from, where: " WHERE " + strings.Join(clauses, " AND "), args: args,
	}
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, searchPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > maxSearchQueryBytes {
		writeError(w, http.StatusBadRequest, "search_query_too_long", "Search query must be 256 bytes or fewer")
		return
	}
	parsed, err := parseSearchQuery(query)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_search", err.Error())
		return
	}
	if parsed.empty() {
		writePageHeaders(w, page, 0)
		writeJSON(w, http.StatusOK, []SearchResult{})
		return
	}

	spec := buildLexicalSearchQuery(parsed)
	var total int64
	if err := s.db.QueryRowContext(r.Context(), spec.withPrefix+"SELECT COUNT(*)"+spec.from+spec.where, spec.args...).Scan(&total); err != nil {
		slog.Error("search count failed", "error", err)
		writeError(w, http.StatusInternalServerError, "database_error", "Could not execute search")
		return
	}

	snippetExpr := "CASE WHEN n.type IN ('text', 'code') THEN substr(n.content, 1, 200) ELSE substr(COALESCE(n.search_content, ''), 1, 200) END"
	orderBy := "n.updated_at DESC, n.title COLLATE NOCASE, n.id"
	if spec.match != "" {
		snippetExpr = "snippet(notes_fts, 2, '<mark>', '</mark>', ' … ', 16)"
		orderBy = "rank, n.title COLLATE NOCASE, n.id"
	}
	resultArgs := append(append([]any{}, spec.args...), page.Limit, page.Offset)
	rows, err := s.db.QueryContext(r.Context(), spec.withPrefix+`
		SELECT n.id, n.title, n.type, n.updated_at, `+snippetExpr+spec.from+spec.where+`
		ORDER BY `+orderBy+`
		LIMIT ? OFFSET ?
	`, resultArgs...)
	if err != nil {
		slog.Error("search query failed", "error", err)
		writeError(w, http.StatusInternalServerError, "database_error", "Could not execute search")
		return
	}
	defer rows.Close()
	results := make([]SearchResult, 0)
	for rows.Next() {
		var item SearchResult
		if err := rows.Scan(&item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &item.Snippet); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read search results")
			return
		}
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish search")
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, results)
}

func ftsMatchTerms(terms []string) string {
	quoted := make([]string, 0, len(terms))
	for _, term := range terms {
		term = strings.ReplaceAll(term, `"`, `""`)
		if term != "" {
			quoted = append(quoted, `"`+term+`"`)
		}
	}
	return strings.Join(quoted, " AND ")
}

// Quote each whitespace-separated token so ordinary user text is treated as
// terms, not as raw FTS5 syntax. Terms are ANDed to keep initial semantics simple.
func ftsMatchQuery(query string) string {
	return ftsMatchTerms(strings.Fields(query))
}
