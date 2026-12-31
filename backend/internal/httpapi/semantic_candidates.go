
package httpapi

import (
    "context"
    "database/sql"
    "sort"
    "strings"
)

type encodedEmbeddingQueryer interface {
    QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// meaningfulSemanticNoteSQL mirrors semantic.HasMeaningfulContent using the
// indexed text projection and local labels, so callers need not load note bodies.
const meaningfulSemanticNoteSQL = `(
    CASE
        WHEN n.type IN ('text', 'code') THEN length(trim(n.content))
        ELSE length(trim(COALESCE(n.search_content, '')))
    END > 0
    OR EXISTS (
        SELECT 1 FROM attributes a
        WHERE a.note_id = n.id
          AND (trim(a.name) <> '' OR trim(a.value) <> '')
    )
)`

// scanEncodedEmbeddingRows visits each eligible vector while its RawBytes view
// is valid. The callback must score or copy the bytes before it returns.
func scanEncodedEmbeddingRows(
    ctx context.Context,
    db encodedEmbeddingQueryer,
    query string,
    args []any,
    visit func(noteID, title string, vector []byte) error,
) error {
    rows, err := db.QueryContext(ctx, query, args...)
    if err != nil {
        return err
    }
    defer rows.Close()

    for rows.Next() {
        var noteID, title string
        var vector sql.RawBytes
        if err := rows.Scan(&noteID, &title, &vector); err != nil {
            return err
        }
        if err := visit(noteID, title, vector); err != nil {
            return err
        }
    }
    if err := rows.Err(); err != nil {
        return err
    }
    return rows.Close()
}

// insertScoredRelatedNote retains only the best limit candidates. Equal scores
// preserve the existing title-based order and stable order for identical titles.
func insertScoredRelatedNote(items []scoredRelatedNote, candidate scoredRelatedNote, limit int) []scoredRelatedNote {
    if limit <= 0 {
        return items
    }
    index := sort.Search(len(items), func(index int) bool {
        other := items[index]
        if candidate.score != other.score {
            return candidate.score > other.score
        }
        return candidate.normalizedTitle < other.normalizedTitle
    })
    if index >= limit {
        return items
    }
    if len(items) < limit {
        items = append(items, scoredRelatedNote{})
    }
    copy(items[index+1:], items[index:len(items)-1])
    items[index] = candidate
    return items
}

func normalizedSuggestionTitle(title string) string {
    return strings.ToLower(title)
}
