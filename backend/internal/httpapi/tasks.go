package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxTaskMarkers       = 20
	maxTaskMarkerRunes   = 32
	maxTaskExcerptRunes  = 200
	taskExcerptLeftRunes = 70
)

type TaskItem struct {
	NoteID     string `json:"noteId"`
	NoteTitle  string `json:"noteTitle"`
	NoteType   string `json:"noteType"`
	Marker     string `json:"marker"`
	Occurrence int    `json:"occurrence"`
	Excerpt    string `json:"excerpt"`
	UpdatedAt  string `json:"updatedAt"`
}

type taskMatch struct {
	offset     int
	marker     string
	occurrence int
}

func normalizeTaskMarker(raw string) (string, error) {
	marker := strings.ToUpper(strings.TrimSpace(raw))
	if marker == "" {
		return "", errInvalidTaskMarker
	}
	runes := []rune(marker)
	if len(runes) > maxTaskMarkerRunes {
		return "", errInvalidTaskMarker
	}
	for _, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return "", errInvalidTaskMarker
		}
	}
	return marker, nil
}

type taskMarkerError string

func (e taskMarkerError) Error() string { return string(e) }

const errInvalidTaskMarker = taskMarkerError("Task markers must be 1 to 32 letters, digits, hyphens or underscores")

func normalizeTaskMarkers(raw []string) ([]string, error) {
	if len(raw) > maxTaskMarkers {
		return nil, taskMarkerError("At most 20 task markers are supported")
	}
	normalized := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		marker, err := normalizeTaskMarker(item)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[marker]; exists {
			continue
		}
		seen[marker] = struct{}{}
		normalized = append(normalized, marker)
	}
	return normalized, nil
}

func loadTaskMarkers(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT marker FROM task_markers ORDER BY position, marker`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	markers := make([]string, 0)
	for rows.Next() {
		var marker string
		if err := rows.Scan(&marker); err != nil {
			return nil, err
		}
		markers = append(markers, marker)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return markers, nil
}

func isMarkerWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func markerHasBoundary(content string, offset int) bool {
	if offset == 0 {
		return true
	}
	previous, _ := utf8.DecodeLastRuneInString(content[:offset])
	return !isMarkerWordRune(previous)
}

// findTaskMatches locates literal uppercase marker words followed by a colon.
// Markers must not be embedded inside a larger word (for example SUBTODO:).
func findTaskMatches(content string, markers []string) []taskMatch {
	matches := make([]taskMatch, 0)
	for _, marker := range markers {
		needle := marker + ":"
		occurrence := 0
		searchFrom := 0
		for searchFrom <= len(content) {
			relative := strings.Index(content[searchFrom:], needle)
			if relative < 0 {
				break
			}
			offset := searchFrom + relative
			if markerHasBoundary(content, offset) {
				matches = append(matches, taskMatch{offset: offset, marker: marker, occurrence: occurrence})
				occurrence++
			}
			searchFrom = offset + len(needle)
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		return matches[i].offset < matches[j].offset
	})
	return matches
}

func taskExcerpt(content string, matchStart, matchEnd int) string {
	lineStart := strings.LastIndexByte(content[:matchStart], '\n') + 1
	lineEndRelative := strings.IndexByte(content[matchEnd:], '\n')
	lineEnd := len(content)
	if lineEndRelative >= 0 {
		lineEnd = matchEnd + lineEndRelative
	}
	line := content[lineStart:lineEnd]
	runes := []rune(line)
	if len(runes) <= maxTaskExcerptRunes {
		return strings.TrimSpace(line)
	}
	// Keep the marker visible even in very long lines.
	markerRunes := utf8.RuneCountInString(line[:matchStart-lineStart])
	windowStart := markerRunes - taskExcerptLeftRunes
	if windowStart < 0 {
		windowStart = 0
	}
	windowEnd := windowStart + maxTaskExcerptRunes
	if windowEnd > len(runes) {
		windowEnd = len(runes)
		windowStart = windowEnd - maxTaskExcerptRunes
	}
	excerpt := strings.TrimSpace(string(runes[windowStart:windowEnd]))
	if windowStart > 0 {
		excerpt = "…" + excerpt
	}
	if windowEnd < len(runes) {
		excerpt += "…"
	}
	return excerpt
}

func (s *Server) tasks(w http.ResponseWriter, r *http.Request) {
	markers, err := loadTaskMarkers(r.Context(), s.db)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load task markers")
		return
	}
	if len(markers) == 0 {
		writeJSON(w, http.StatusOK, []TaskItem{})
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id, title, type, content, updated_at
		FROM notes
		WHERE is_deleted = 0 AND type IN ('text', 'code')
		ORDER BY updated_at DESC, title COLLATE NOCASE, id
	`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load notes for tasks")
		return
	}
	defer rows.Close()

	items := make([]TaskItem, 0)
	for rows.Next() {
		var noteID, title, noteType, content, updatedAt string
		if err := rows.Scan(&noteID, &title, &noteType, &content, &updatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not read notes for tasks")
			return
		}
		for _, match := range findTaskMatches(content, markers) {
			matchEnd := match.offset + len(match.marker) + 1
			items = append(items, TaskItem{
				NoteID:     noteID,
				NoteTitle:  title,
				NoteType:   noteType,
				Marker:     match.marker,
				Occurrence: match.occurrence,
				Excerpt:    taskExcerpt(content, match.offset, matchEnd),
				UpdatedAt:  updatedAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not finish loading tasks")
		return
	}
	writeJSON(w, http.StatusOK, items)
}
