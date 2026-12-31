package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing/fstest"

	"path/filepath"
	"testing"
	"net/url"

	"example.com/notes-core/backend/internal/database"
)

func TestSuggestNotesFiltersByTitleAndPrefersPrefix(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})
	createTestNote(t, handler, "Receitas de bolo", nil)
	createTestNote(t, handler, "Bolo de cenoura", nil)
	createTestNote(t, handler, "Outra nota", nil)

	request := httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q=bolo", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("suggestions = %#v, want two matching notes", items)
	}
	if items[0].Title != "Bolo de cenoura" {
		t.Fatalf("first suggestion = %q, want prefix match first", items[0].Title)
	}

	// Empty query lists notes so completion opens with a useful starting list.
	request = httptest.NewRequest(http.MethodGet, "/api/notes/suggest", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("empty suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var all []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &all); err != nil {
		t.Fatalf("decode empty suggestions: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("empty query suggestions = %d, want 3", len(all))
	}
}

func TestSuggestNotesEscapesWildcardsAndValidatesLimit(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest-wildcards.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})
	createTestNote(t, handler, "100% pronto", nil)
	createTestNote(t, handler, "Outra coisa", nil)

	request := httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q="+"%25", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("wildcard suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []NoteSuggestion
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode suggestions: %v", err)
	}
	if len(items) != 1 || items[0].Title != "100% pronto" {
		t.Fatalf("literal %% suggestions = %#v, want only the matching note", items)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/suggest?limit=0", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status = %d, want 400", response.Code)
	}
}


func TestSuggestNotesTrigramHandlesQuotesAndNoteLifecycle(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "suggest-trigram.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, `A quote "inside" and 100% ready`, nil)

	search := func(query string) []NoteSuggestion {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/notes/suggest?q="+url.QueryEscape(query), nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("suggest status = %d; body = %s", response.Code, response.Body.String())
		}
		var items []NoteSuggestion
		if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
			t.Fatalf("decode suggestions: %v", err)
		}
		return items
	}

	items := search(`inside" and`)
	if len(items) != 1 || items[0].NoteID != note.ID {
		t.Fatalf("quoted trigram suggestions = %#v, want the matching note", items)
	}
	items = search("100%")
	if len(items) != 1 || items[0].NoteID != note.ID {
		t.Fatalf("literal percent trigram suggestions = %#v, want the matching note", items)
	}

	if _, err := db.Exec(`UPDATE notes SET title = ? WHERE id = ?`, `Renamed "heading" forever`, note.ID); err != nil {
		t.Fatalf("update title: %v", err)
	}
	if got := search(`inside" and`); len(got) != 0 {
		t.Fatalf("old title still matched after update: %#v", got)
	}
	items = search(`"heading" for`)
	if len(items) != 1 || items[0].NoteID != note.ID {
		t.Fatalf("updated title suggestions = %#v", items)
	}

	if _, err := db.Exec(`UPDATE notes SET is_deleted = 1 WHERE id = ?`, note.ID); err != nil {
		t.Fatalf("soft-delete note: %v", err)
	}
	if got := search(`"heading" for`); len(got) != 0 {
		t.Fatalf("soft-deleted title still matched: %#v", got)
	}
	if _, err := db.Exec(`UPDATE notes SET is_deleted = 0 WHERE id = ?`, note.ID); err != nil {
		t.Fatalf("restore note: %v", err)
	}
	if got := search(`"heading" for`); len(got) != 1 {
		t.Fatalf("restored title suggestions = %#v, want one result", got)
	}
}

func TestTitleTrigramPhraseRequiresThreeValidCodePoints(t *testing.T) {
	if _, ok := titleTrigramPhrase("ab"); ok {
		t.Fatal("two-character query should use the fallback path")
	}
	if phrase, ok := titleTrigramPhrase("café"); !ok || phrase != `"café"` {
		t.Fatalf("trigram phrase = %q, %v", phrase, ok)
	}
	if phrase, ok := titleTrigramPhrase(`a"bc`); !ok || phrase != `"a""bc"` {
		t.Fatalf("quoted trigram phrase = %q, %v", phrase, ok)
	}
	if _, ok := titleTrigramPhrase(string([]byte{0xff, 0xfe, 0xfd})); ok {
		t.Fatal("invalid UTF-8 query should use the fallback path")
	}
}
