package semantic

import (
	"bytes"

	"example.com/notes-core/backend/internal/notetext"
)

// ExtractNoteBody exposes the same type-aware text projection used by embeddings.
func ExtractNoteBody(noteType, content string) string {
	return extractNoteBody(noteType, content)
}

// HasExtractableNoteBody checks for user-authored text without converting
// ordinary text/code content into a new string. JSON-backed note types use the
// same type-aware extractor as indexing to preserve their existing semantics.
func HasExtractableNoteBody(noteType string, content []byte) bool {
	if noteType == "text" || noteType == "code" {
		return len(bytes.TrimSpace(content)) > 0
	}
	return extractNoteBody(noteType, string(content)) != ""
}

// extractNoteBody selects user-authored text, not editor state or binary data.
func extractNoteBody(noteType, content string) string {
	return notetext.Extract(noteType, content)
}
