package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

func TestCaptureSuggestionsEndpointUnavailableWithoutWorker(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-unavailable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	response := doJSONRequest(t, handler, http.MethodPost, "/api/web/capture/suggestions", map[string]any{
		"title": "Artigo", "content": "# Conteúdo",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("capture suggestions status = %d, body = %s", response.Code, response.Body.String())
	}
	var result CaptureSuggestions
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "unavailable" || len(result.Destinations) != 0 || len(result.SuggestedTags) != 0 {
		t.Fatalf("suggestions = %#v, want unavailable with empty lists", result)
	}
}

func TestCaptureSuggestionsValidatesContent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-validation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	response := doJSONRequest(t, handler, http.MethodPost, "/api/web/capture/suggestions", map[string]any{
		"title": "Artigo", "content": "   ",
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("empty content status = %d, want 400; body = %s", response.Code, response.Body.String())
	}
}

func TestCaptureSuggestionsRankFoldersAndTagsFromNearestNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-suggestions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	studies := createTestNote(t, handler, "Estudos", nil)
	goFolder := createTestNote(t, handler, "Go", &studies.ID)
	similar := createTestNote(t, handler, "Concorrência em Go", &goFolder.ID)

	infra := createTestNote(t, handler, "Infra", nil)
	weak := createTestNote(t, handler, "Outro assunto", &infra.ID)

	journal := createTestNote(t, handler, "jornal", nil)
	year := createTestNote(t, handler, "2026", &journal.ID)
	month := createTestNote(t, handler, "12", &year.ID)
	day := createTestNote(t, handler, "29", &month.ID)
	journalNote := createTestNote(t, handler, "Captura anterior", &day.ID)

	for _, item := range []struct {
		noteID string
		name   string
		value  string
	}{
		{similar.ID, "golang", ""},
		{similar.ID, "backend", "go"},
		{weak.ID, "ruido", ""},
	} {
		response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+item.noteID+"/attributes", map[string]any{
			"name": item.name, "value": item.value,
		})
		if response.Code != http.StatusCreated {
			t.Fatalf("create tag %q: status %d, body %s", item.name, response.Code, response.Body.String())
		}
	}

	similarVector := make([]float32, semantic.Dimensions)
	similarVector[0], similarVector[1] = 0.9, 0.1
	journalVector := make([]float32, semantic.Dimensions)
	journalVector[0], journalVector[1] = 0.92, 0.08
	weakVector := make([]float32, semantic.Dimensions)
	weakVector[0], weakVector[2] = 0.2, 1
	for _, item := range []struct {
		note Note
		vec  []float32
	}{
		{similar, similarVector},
		{journalNote, journalVector},
		{weak, weakVector},
	} {
		insertTestEmbedding(t, db, item.note, item.vec)
	}

	query := make([]float32, semantic.Dimensions)
	query[0] = 1
	server := handler.server
	destinations, tags, err := server.captureSuggestionsForVector(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 2 {
		t.Fatalf("destinations = %#v, want Go and its ancestor", destinations)
	}
	destination := destinations[0]
	if destination.NoteID != goFolder.ID || destination.Title != "Go" || destination.NoteCount != 1 {
		t.Fatalf("destination = %#v, want Go folder with one similar note", destination)
	}
	if len(destination.Path) != 2 || destination.Path[0] != "Estudos" || destination.Path[1] != "Go" {
		t.Fatalf("destination path = %#v, want [Estudos Go]", destination.Path)
	}

	if len(tags) != 2 {
		t.Fatalf("tags = %#v, want golang and backend:go", tags)
	}
	gotTags := map[string]bool{}
	for _, tag := range tags {
		gotTags[tag.Name+":"+tag.Value] = true
	}
	if !gotTags["golang:"] || !gotTags["backend:go"] {
		t.Fatalf("tags = %#v, want tags from the nearest note", tags)
	}
	for _, tag := range tags {
		if tag.Name == "ruido" {
			t.Fatalf("tags = %#v, weak matches must not leak", tags)
		}
	}
}
