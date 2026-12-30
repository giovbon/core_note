package httpapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

const testEmbeddingDimensions = 256

func createNoteWithContent(t *testing.T, handler http.Handler, title, content string) Note {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"title": title, "type": "text", "content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create note %q status = %d; body = %s", title, response.Code, response.Body.String())
	}
	var note Note
	if err := json.Unmarshal(response.Body.Bytes(), &note); err != nil {
		t.Fatalf("decode created note: %v", err)
	}
	return note
}

func insertTestEmbedding(t *testing.T, db *sql.DB, note Note, vector []float32) {
	t.Helper()
	var currentUpdatedAt string
	if err := db.QueryRow("SELECT updated_at FROM notes WHERE id = ?", note.ID).Scan(&currentUpdatedAt); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES(?, ?, ?, ?, ?, ?)
	`, note.ID, semantic.ModelID, testEmbeddingDimensions, semantic.EncodeVector(vector), currentUpdatedAt, note.CreatedAt)
	if err != nil {
		t.Fatal(err)
	}
}

func TestNoteRecommendationsUsesNearestNotesAndTheirLabels(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Docker Compose", nil)
	nearest := createTestNote(t, handler, "Persistent Docker volumes", nil)
	farther := createTestNote(t, handler, "Linux networking", nil)

	currentVector := make([]float32, testEmbeddingDimensions)
	nearestVector := make([]float32, testEmbeddingDimensions)
	fartherVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	nearestVector[0], nearestVector[1] = 0.9, 0.1
	// Weakly positive similarity, like the unrelated notes returned by the
	// embedding model. It must not appear as related nor leak its labels into
	// the suggestions.
	fartherVector[0], fartherVector[2] = 0.2, 1

	for _, item := range []struct {
		noteID string
		name   string
		value  string
	}{
		{nearest.ID, "docker", ""},
		{nearest.ID, "infraestrutura", "containers"},
		{farther.ID, "linux", ""},
	} {
		response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+item.noteID+"/attributes", map[string]any{
			"name": item.name, "value": item.value,
		})
		if response.Code != http.StatusCreated {
			t.Fatalf("create tag %q: status %d, body %s", item.name, response.Code, response.Body.String())
		}
	}

	for _, item := range []struct {
		note Note
		vec  []float32
	}{
		{current, currentVector},
		{nearest, nearestVector},
		{farther, fartherVector},
	} {
		insertTestEmbedding(t, db, item.note, item.vec)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ready" || result.IndexedNotes != 3 {
		t.Fatalf("unexpected recommendation status/count: %#v", result)
	}
	if len(result.RelatedNotes) != 1 || result.RelatedNotes[0].NoteID != nearest.ID {
		t.Fatalf("related notes = %#v, want only the nearest note", result.RelatedNotes)
	}
	if len(result.SuggestedTags) != 2 || result.SuggestedTags[0].Name != "docker" {
		t.Fatalf("suggested tags = %#v, want only labels from the nearest notes", result.SuggestedTags)
	}
	for _, tag := range result.SuggestedTags {
		if tag.Name == "linux" {
			t.Fatalf("suggested tags = %#v, weak match labels must not be suggested", result.SuggestedTags)
		}
	}
}

func TestNoteRecommendationsRespectsConfiguredLimit(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-limit.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Main topic", nil)
	currentVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	insertTestEmbedding(t, db, current, currentVector)

	for index := 0; index < 5; index++ {
		note := createTestNote(t, handler, fmt.Sprintf("Related %d", index), nil)
		vector := make([]float32, testEmbeddingDimensions)
		vector[0], vector[1] = 0.99-float32(index)*0.001, 0.1
		insertTestEmbedding(t, db, note, vector)
	}
	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "maxRelatedNotes": 3,
	}); response.Code != http.StatusOK {
		t.Fatalf("save settings: %d %s", response.Code, response.Body.String())
	}
	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.RelatedNotes) != 3 {
		t.Fatalf("related notes count = %d, want 3", len(result.RelatedNotes))
	}
}

func TestNoteRecommendationsUsesConfiguredSimilarityPercent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-similarity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Main topic", nil)
	strong := createTestNote(t, handler, "Strong related topic", nil)
	weak := createTestNote(t, handler, "Weaker related topic", nil)

	currentVector := make([]float32, testEmbeddingDimensions)
	strongVector := make([]float32, testEmbeddingDimensions)
	weakVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	strongVector[0], strongVector[1] = 0.9, 0.1
	weakVector[0], weakVector[1] = 0.8, 0.6
	for _, item := range []struct {
		note Note
		vec  []float32
	}{
		{current, currentVector},
		{strong, strongVector},
		{weak, weakVector},
	} {
		insertTestEmbedding(t, db, item.note, item.vec)
	}

	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "relatedMinScorePercent": 90,
	}); response.Code != http.StatusOK {
		t.Fatalf("save similarity setting: %d %s", response.Code, response.Body.String())
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.RelatedNotes) != 1 || result.RelatedNotes[0].NoteID != strong.ID {
		t.Fatalf("related notes = %#v, want only the strongest match with 90%% cutoff", result.RelatedNotes)
	}
}

func TestNoteRecommendationsUsesConfiguredAbsoluteSimilarityFloor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-floor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Topic", nil)
	strong := createTestNote(t, handler, "Strong related", nil)
	weak := createTestNote(t, handler, "Weak related", nil)
	currentVector := make([]float32, testEmbeddingDimensions)
	strongVector := make([]float32, testEmbeddingDimensions)
	weakVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	strongVector[0], strongVector[1] = 0.9, 0.4358899
	weakVector[0], weakVector[1] = 0.4, 0.9165151
	for _, item := range []struct {
		note Note
		vec  []float32
	}{{current, currentVector}, {strong, strongVector}, {weak, weakVector}} {
		insertTestEmbedding(t, db, item.note, item.vec)
	}

	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "relatedMinScorePercent": 30, "relatedScoreFloorPercent": 30,
	}); response.Code != http.StatusOK {
		t.Fatalf("save low floor: %d %s", response.Code, response.Body.String())
	}
	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	var result NoteRecommendations
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("recommendations with 30%% floor: %d %s", response.Code, response.Body.String())
	}
	if len(result.RelatedNotes) != 2 {
		t.Fatalf("30%% floor returned %d notes, want both matches", len(result.RelatedNotes))
	}

	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "relatedMinScorePercent": 30, "relatedScoreFloorPercent": 50,
	}); response.Code != http.StatusOK {
		t.Fatalf("raise absolute floor: %d %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
		t.Fatalf("recommendations with 50%% floor: %d %s", response.Code, response.Body.String())
	}
	if len(result.RelatedNotes) != 1 || result.RelatedNotes[0].NoteID != strong.ID {
		t.Fatalf("50%% floor related notes = %#v, want only strong match", result.RelatedNotes)
	}
}

func TestNoteRecommendationsReportsUnavailableWithoutWorkerOrEmbedding(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-unavailable.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	note := createTestNote(t, handler, "No embedding", nil)

	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+note.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "unavailable" {
		t.Fatalf("status = %q, want unavailable", result.Status)
	}
}

func TestNoteRecommendationsExcludeEmptyAndWeakMatches(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-filtered.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Docker Compose", nil)
	nearest := createTestNote(t, handler, "Docker volumes", nil)
	empty := createNoteWithContent(t, handler, "Docker Compose vazio", "")
	weak := createTestNote(t, handler, "Outro assunto", nil)

	currentVector := make([]float32, testEmbeddingDimensions)
	nearestVector := make([]float32, testEmbeddingDimensions)
	emptyVector := make([]float32, testEmbeddingDimensions)
	weakVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	nearestVector[0], nearestVector[1] = 0.9, 0.1
	// Stale embeddings from an old version must be ignored even when the
	// similarity is perfect.
	emptyVector[0] = 1
	// Weakly similar, below the relative cutoff for the nearest match.
	weakVector[0], weakVector[2] = 0.3, 1

	for _, item := range []struct {
		note Note
		vec  []float32
	}{
		{current, currentVector},
		{nearest, nearestVector},
		{empty, emptyVector},
		{weak, weakVector},
	} {
		insertTestEmbedding(t, db, item.note, item.vec)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ready" || result.IndexedNotes != 3 {
		t.Fatalf("unexpected recommendation status/count: %#v", result)
	}
	if len(result.RelatedNotes) != 1 || result.RelatedNotes[0].NoteID != nearest.ID {
		t.Fatalf("related notes = %#v, want only the nearest non-empty note", result.RelatedNotes)
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+empty.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("empty note recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ready" || len(result.RelatedNotes) != 0 || len(result.SuggestedTags) != 0 {
		t.Fatalf("empty note recommendations = %#v, want ready with no results", result)
	}
}

func TestNoteRecommendationsIgnoreWeakBestMatch(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "recommendations-weak.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	current := createTestNote(t, handler, "Docker Compose", nil)
	other := createTestNote(t, handler, "Outro assunto", nil)
	currentVector := make([]float32, testEmbeddingDimensions)
	otherVector := make([]float32, testEmbeddingDimensions)
	currentVector[0] = 1
	// Above the old 0.2 floor, but below the calibrated Pititinga floor.
	otherVector[0], otherVector[1] = 0.25, 0.968
	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+other.ID+"/attributes", map[string]any{
		"name": "assunto-fraco", "value": "",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create weak-match tag: status %d, body %s", response.Code, response.Body.String())
	}
	insertTestEmbedding(t, db, current, currentVector)
	insertTestEmbedding(t, db, other, otherVector)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+current.ID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations status = %d, body = %s", response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ready" || len(result.RelatedNotes) != 0 {
		t.Fatalf("related notes = %#v, want none for a weak best match", result.RelatedNotes)
	}
	if len(result.SuggestedTags) != 0 {
		t.Fatalf("suggested tags = %#v, want none for a weak best match", result.SuggestedTags)
	}
}
