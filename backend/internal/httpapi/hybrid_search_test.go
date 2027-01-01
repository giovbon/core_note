package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

func TestHybridSearchReturnsTextResultsWhenWorkerUnavailable(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-search.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	note := createTestNote(t, handler, "Distributed tracing overview", nil)
	response := doJSONRequest(t, handler, http.MethodGet, "/api/search/hybrid?q=distributed", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("hybrid search status = %d, body = %s", response.Code, response.Body.String())
	}

	var result HybridSearchResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.SemanticStatus != "unavailable" {
		t.Fatalf("semantic status = %q, want unavailable without worker", result.SemanticStatus)
	}
	if result.Total != 1 || len(result.Results) != 1 {
		t.Fatalf("hybrid results = %#v, want one lexical match", result)
	}
	if result.Results[0].NoteID != note.ID || result.Results[0].MatchType != "text" {
		t.Fatalf("result = %#v, want the text match", result.Results[0])
	}
	if len(result.Results[0].Highlights) == 0 || result.Results[0].Highlights[0].Kind != "text" {
		t.Fatalf("highlights = %#v, want a lexical highlight", result.Results[0].Highlights)
	}
}

func TestHybridSearchAppliesExistingStructuredFilters(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-search-filter.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	matching := createTestNote(t, handler, "Distributed architecture", nil)
	other := createTestNote(t, handler, "Distributed systems", nil)
	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+matching.ID+"/attributes", map[string]any{
		"name": "topic", "value": "architecture",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create filter label: status = %d, body = %s", response.Code, response.Body.String())
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/search/hybrid?q=title:Distributed+label:topic=architecture+distributed", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("hybrid search status = %d, body = %s", response.Code, response.Body.String())
	}
	var result HybridSearchResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Results) != 1 || result.Results[0].NoteID != matching.ID {
		t.Fatalf("filtered results = %#v, want only %s (exclude %s)", result, matching.ID, other.ID)
	}
}

func TestHybridSearchWeightSettingsAreComplementary(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-search-settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	response := doJSONRequest(t, handler, http.MethodGet, "/api/settings", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("get settings: status = %d, body = %s", response.Code, response.Body.String())
	}
	var settings appSettings
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.SearchTextWeight != 60 || settings.SearchSemanticWeight != 40 {
		t.Fatalf("default weights = %d/%d, want 60/40", settings.SearchTextWeight, settings.SearchSemanticWeight)
	}

	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "searchTextWeight": 25,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("save text weight: status = %d, body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.SearchTextWeight != 25 || settings.SearchSemanticWeight != 75 {
		t.Fatalf("complementary weights = %d/%d, want 25/75", settings.SearchTextWeight, settings.SearchSemanticWeight)
	}

	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "searchTextWeight": 20, "searchSemanticWeight": 20,
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("reject inconsistent weights: status = %d, body = %s", response.Code, response.Body.String())
	}
}

func TestHybridSearchSemanticOnlyReturnsMatchingNoteWithoutWordHighlights(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-search-semantic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const noteID = "semantic-match"
	const updatedAt = "2026-12-29T00:00:00Z"
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, mime, content, created_at, updated_at)
		VALUES(?, 'Distributed storage design', 'text', 'text/plain', 'Architecture for reliable distributed storage.', ?, ?)
	`, noteID, updatedAt, updatedAt); err != nil {
		t.Fatal(err)
	}
	vector := make([]float32, testEmbeddingDimensions)
	vector[0] = 1
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES(?, ?, ?, ?, ?, ?)
	`, noteID, semantic.ModelID, testEmbeddingDimensions, semantic.EncodeVector(vector), updatedAt, updatedAt); err != nil {
		t.Fatal(err)
	}

	parsed, err := parseSearchQuery("quantum")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/search/hybrid?q=quantum", nil)
	server := &Server{db: db}
	results, err := server.hybridSearchCandidates(request, parsed, appSettings{
		SearchTextWeight: 60, SearchSemanticWeight: 40, HybridSearchSemanticFloorPercent: 20,
	}, vector, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("results = %#v, want the semantically matching note", results)
	}
	if results[0].NoteID != noteID || results[0].MatchType != "semantic" {
		t.Fatalf("result = %#v, want semantic match %q", results[0], noteID)
	}
	if len(results[0].Highlights) != 0 {
		t.Fatalf("semantic-only result highlights = %#v, want no word highlights", results[0].Highlights)
	}
}

func TestHybridSearchUsesConfiguredAbsoluteSemanticFloor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-search-semantic-floor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	strong := createNoteWithContent(t, handler, "Semantic candidate above floor", "Conteúdo semântico suficientemente descritivo.")
	weak := createNoteWithContent(t, handler, "Semantic candidate near floor", "Outro conteúdo semântico suficientemente descritivo.")

	query := make([]float32, testEmbeddingDimensions)
	query[0] = 1
	makeVector := func(score, other float32) []float32 {
		vector := make([]float32, testEmbeddingDimensions)
		vector[0], vector[1] = score, other
		normalized, ok := semantic.NormalizeVector(vector)
		if !ok {
			t.Fatal("normalize candidate vector")
		}
		return normalized
	}
	insertTestEmbedding(t, db, strong, makeVector(0.25, 0.9682458))
	insertTestEmbedding(t, db, weak, makeVector(0.15, 0.9886860))

	parsed, err := parseSearchQuery("quantum")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/search/hybrid?q=quantum", nil)
	settings := appSettings{
		SearchTextWeight: 0, SearchSemanticWeight: 100,
		HybridSearchSemanticFloorPercent: 0,
	}
	results, err := handler.server.hybridSearchCandidates(request, parsed, settings, query, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].NoteID != strong.ID || results[1].NoteID != weak.ID {
		t.Fatalf("0%% hybrid floor results = %#v, want both semantic candidates in score order", results)
	}

	settings.HybridSearchSemanticFloorPercent = 20
	results, err = handler.server.hybridSearchCandidates(request, parsed, settings, query, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].NoteID != strong.ID {
		t.Fatalf("20%% hybrid floor results = %#v, want only score 0.25 candidate", results)
	}

	settings.HybridSearchSemanticFloorPercent = 30
	results, err = handler.server.hybridSearchCandidates(request, parsed, settings, query, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("30%% hybrid floor results = %#v, want no candidates", results)
	}
}

func TestHybridCandidateLimitExpandsForDeepPagination(t *testing.T) {
	if got := hybridCandidateLimitForPage(pagination{Limit: 50, Offset: 0}); got != hybridCandidateLimit {
		t.Fatalf("first-page candidate limit = %d, want %d", got, hybridCandidateLimit)
	}
	if got := hybridCandidateLimitForPage(pagination{Limit: 50, Offset: 1000}); got != 1150 {
		t.Fatalf("deep-page candidate limit = %d, want 1150", got)
	}
	if got := hybridCandidateLimitForPage(pagination{Limit: 500, Offset: 100000}); got != hybridMaxCandidateLimit {
		t.Fatalf("capped candidate limit = %d, want %d", got, hybridMaxCandidateLimit)
	}
}
