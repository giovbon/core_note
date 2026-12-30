package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestOrganizeSuggestionsExcludeSourceSubtreeAndCurrentParent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "organize.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	parent := createTestNote(t, handler, "Atual", nil)
	source := createTestNote(t, handler, "Origem", &parent.ID)
	child := createTestNote(t, handler, "Descendente", &source.ID)
	destination := createTestNote(t, handler, "Destino", nil)
	similar := createTestNote(t, handler, "Semelhante", &destination.ID)
	other := createTestNote(t, handler, "Outra", &parent.ID)
	vector := make([]float32, testEmbeddingDimensions)
	vector[0] = 1
	for _, note := range []Note{source, child, similar, other} {
		insertTestEmbedding(t, db, note, vector)
	}
	var branchID string
	if err := db.QueryRow("SELECT id FROM branches WHERE child_id = ? AND parent_id = ?", source.ID, parent.ID).Scan(&branchID); err != nil {
		t.Fatal(err)
	}
	response := doJSONRequest(t, handler, http.MethodGet, "/api/branches/"+branchID+"/organize", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var result CaptureSuggestions
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "ready" {
		t.Fatalf("status = %s", result.Status)
	}
	found := false
	for _, item := range result.Destinations {
		if item.NoteID == source.ID || item.NoteID == child.ID || item.NoteID == parent.ID {
			t.Fatalf("invalid destination: %#v", item)
		}
		if item.NoteID == destination.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected destination, got %#v", result.Destinations)
	}
}


func TestOrganizeSuggestionsExplainEmptyNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "organize-empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	note := createTestNote(t, handler, "Nova nota", nil)
	if _, err := db.Exec(`UPDATE notes SET content = '' WHERE id = ?`, note.ID); err != nil {
		t.Fatal(err)
	}
	var branchID string
	if err := db.QueryRow("SELECT id FROM branches WHERE child_id = ?", note.ID).Scan(&branchID); err != nil {
		t.Fatal(err)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/branches/"+branchID+"/organize", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var result CaptureSuggestions
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "empty" {
		t.Fatalf("status = %q, want empty", result.Status)
	}
}

func TestOrganizeSuggestionsReportUnavailableWorkerForContentNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "organize-no-worker.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	note := createTestNote(t, handler, "Nota com conteúdo", nil)
	var branchID string
	if err := db.QueryRow("SELECT id FROM branches WHERE child_id = ?", note.ID).Scan(&branchID); err != nil {
		t.Fatal(err)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/branches/"+branchID+"/organize", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var result CaptureSuggestions
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Status != "unavailable" {
		t.Fatalf("status = %q, want unavailable", result.Status)
	}
}
