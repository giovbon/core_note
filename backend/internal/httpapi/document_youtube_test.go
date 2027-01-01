package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestValidateAndProjectDocumentWithYouTubeVideoAndTimestamp(t *testing.T) {
	raw := []byte("{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"Goroutines começam aqui [3:06].\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":186}}]}]}]}")
	document, projection, err := validateAndProjectDocument(raw)
	if err != nil {
		t.Fatalf("validate YouTube video document: %v", err)
	}
	if projection != "Goroutines começam aqui [3:06]." {
		t.Fatalf("projection = %q", projection)
	}
	if currentDocumentVersion != 5 {
		t.Fatalf("document version = %d, want 5", currentDocumentVersion)
	}
	if len(document) == 0 {
		t.Fatal("validated document is empty")
	}
}

func TestValidateAndProjectDocumentRejectsInvalidYouTubeBlocksAndTimestamps(t *testing.T) {
	tests := []struct{ name, document string }{
		{"invalid block id", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"bad\",\"videoId\":\"dQw4w9WgXcQ\"}}]}"},
		{"invalid YouTube id", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"not-a-video!\"}}]}"},
		{"unknown video attribute", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\",\"src\":\"javascript:alert(1)\"}}]}"},
		{"video node in inline position", "{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}}]}]}"},
		{"timestamp before video", "{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":186}}]}]}]}"},
		{"timestamp references another block", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\",\"seconds\":186}}]}]}]}"},
		{"negative timestamp", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":-1}}]}]}]}"},
		{"fractional timestamp", "{\"type\":\"doc\",\"content\":[{\"type\":\"youtubeVideo\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"videoId\":\"dQw4w9WgXcQ\"}},{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"[3:06]\",\"marks\":[{\"type\":\"videoTimestamp\",\"attrs\":{\"blockId\":\"0123456789abcdef0123456789abcdef\",\"seconds\":3.5}}]}]}]}"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := validateAndProjectDocument([]byte(test.document)); err == nil {
				t.Fatal("expected invalid document to be rejected")
			}
		})
	}
}

// Video blocks live in the document; their watch position is persisted separately.
func TestYouTubeVideoDocumentPersistsThroughNotesAPI(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "youtube-document.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, nil)
	note := createTestNote(t, handler, "Aula de Go", nil)
	blockID := "0123456789abcdef0123456789abcdef"
	document := map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type":  "youtubeVideo",
				"attrs": map[string]any{"blockId": blockID, "videoId": "dQw4w9WgXcQ"},
			},
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{
						"type": "text",
						"text": "Goroutines começam aqui [3:06].",
						"marks": []any{
							map[string]any{
								"type":  "videoTimestamp",
								"attrs": map[string]any{"blockId": blockID, "seconds": 186},
							},
						},
					},
				},
			},
		},
	}
	response := doJSONRequest(t, handler, http.MethodPatch, "/api/notes/"+note.ID, map[string]any{
		"document":          document,
		"expectedUpdatedAt": note.UpdatedAt,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("save YouTube video document status = %d; body = %s", response.Code, response.Body.String())
	}

	var saved Note
	if err := json.Unmarshal(response.Body.Bytes(), &saved); err != nil {
		t.Fatalf("decode saved video note: %v", err)
	}
	if saved.DocumentVersion != 5 || len(saved.Document) == 0 {
		t.Fatalf("saved document/version = %s / %d, want version 5", saved.Document, saved.DocumentVersion)
	}
	if saved.Content != "Goroutines começam aqui [3:06]." {
		t.Fatalf("saved text projection = %q", saved.Content)
	}

	search := doJSONRequest(t, handler, http.MethodGet, "/api/search?q=Goroutines", nil)
	if search.Code != http.StatusOK || !bytes.Contains(search.Body.Bytes(), []byte(note.ID)) {
		t.Fatalf("FTS did not find video-note text projection: status=%d body=%s", search.Code, search.Body.String())
	}
}
