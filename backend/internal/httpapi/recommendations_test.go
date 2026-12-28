package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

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

	currentVector := make([]float32, semantic.Dimensions)
	nearestVector := make([]float32, semantic.Dimensions)
	fartherVector := make([]float32, semantic.Dimensions)
	currentVector[0] = 1
	nearestVector[0], nearestVector[1] = 0.9, 0.1
	// Weakly positive similarity, like the unrelated notes returned by the
	// embedding model. Its labels must not leak into the suggestions.
	fartherVector[0], fartherVector[2] = 0.2, 1

	for _, item := range []struct {
		note Note
		vec  []float32
	}{
		{current, currentVector},
		{nearest, nearestVector},
		{farther, fartherVector},
	} {
		_, err := db.Exec(`
			INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
			VALUES(?, ?, ?, ?, ?, ?)
		`, item.note.ID, semantic.ModelID, semantic.Dimensions, semantic.EncodeVector(item.vec), item.note.UpdatedAt, item.note.CreatedAt)
		if err != nil {
			t.Fatal(err)
		}
	}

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
	if len(result.RelatedNotes) != 2 || result.RelatedNotes[0].NoteID != nearest.ID {
		t.Fatalf("related notes = %#v, want nearest note first", result.RelatedNotes)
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
