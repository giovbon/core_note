package semantic

import "example.com/notes-core/backend/internal/notetext"

// ExtractNoteBody exposes the same type-aware text projection used by embeddings.
func ExtractNoteBody(noteType, content string) string {
	return extractNoteBody(noteType, content)
}

// extractNoteBody selects user-authored text, not editor state or binary data.
func extractNoteBody(noteType, content string) string {
	return notetext.Extract(noteType, content)
}
