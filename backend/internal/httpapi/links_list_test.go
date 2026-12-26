package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestOutgoingLinksAreDistinctAndOmitMissingTargets(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "outgoing-links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})

	first := createTestNote(t, handler, "Primeiro destino", nil)
	second := createTestNote(t, handler, "Segundo destino", nil)
	deleted := createTestNote(t, handler, "Removido", nil)
	document := map[string]any{
		"type": "doc",
		"content": []any{map[string]any{
			"type": "paragraph",
			"content": []any{
				map[string]any{"type": "text", "text": "Primeiro destino", "marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": first.ID}}}},
				map[string]any{"type": "text", "text": " de novo ", "marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": first.ID}}}},
				map[string]any{"type": "text", "text": "Segundo destino", "marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": second.ID}}}},
				map[string]any{"type": "text", "text": " Removido", "marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": deleted.ID}}}},
			},
		}},
	}
	source := doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Fonte", "type": "text", "document": document,
	})
	if source.Code != http.StatusCreated {
		t.Fatalf("create source status = %d; body = %s", source.Code, source.Body.String())
	}
	var sourceNote Note
	if err := json.Unmarshal(source.Body.Bytes(), &sourceNote); err != nil {
		t.Fatal(err)
	}
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+deleted.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete target status = %d; body = %s", response.Code, response.Body.String())
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+sourceNote.ID+"/links", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("outgoing links status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []SearchResult
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("outgoing links length = %d, want 2: %#v", len(items), items)
	}
	if items[0].NoteID != first.ID || items[0].Title != "Primeiro destino" || items[0].Type != "text" || items[0].UpdatedAt == "" {
		t.Fatalf("first outgoing link = %#v", items[0])
	}
	if items[1].NoteID != second.ID || items[1].Title != "Segundo destino" {
		t.Fatalf("second outgoing link = %#v", items[1])
	}
	if got := response.Header().Get("X-Total-Count"); got != "2" {
		t.Fatalf("X-Total-Count = %q, want 2", got)
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/invalid/links", nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid note id status = %d, want 400", response.Code)
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/0123456789abcdef0123456789abcdef/links", nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing note links status = %d, want 404", response.Code)
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+sourceNote.ID+"/links?limit=1&offset=1", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("paginated links status = %d; body = %s", response.Code, response.Body.String())
	}
	var page []SearchResult
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].NoteID != second.ID {
		t.Fatalf("paginated links = %#v, want second target", page)
	}
	if response.Header().Get("X-Has-More") != "false" {
		t.Fatalf("paginated links X-Has-More = %q, want false", response.Header().Get("X-Has-More"))
	}
}
