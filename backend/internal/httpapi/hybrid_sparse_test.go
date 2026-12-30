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

func TestHybridSparseCandidatesRanksByWeightedTermOverlap(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "sparse-search.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	first := createTestNote(t, handler, "Armazenamento persistente em containers", nil)
	second := createTestNote(t, handler, "Containers isolados", nil)
	updatedAt := func(id string) string {
		t.Helper()
		var value string
		if err := db.QueryRow(`SELECT updated_at FROM notes WHERE id = ?`, id).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	for _, note := range []Note{first, second} {
		if _, err := db.Exec(`
			INSERT INTO note_sparse_documents(note_id, model_id, vocabulary_size, note_updated_at, indexed_at)
			VALUES(?, ?, 32768, ?, ?)
		`, note.ID, semantic.SparseModelID, updatedAt(note.ID), updatedAt(note.ID)); err != nil {
			t.Fatal(err)
		}
	}
	for _, term := range []struct {
		noteID string
		termID int
		weight float64
	}{
		{first.ID, 17, 2.0},
		{first.ID, 42, 0.5},
		{second.ID, 17, 0.25},
	} {
		if _, err := db.Exec(`
			INSERT INTO note_sparse_terms(note_id, term_id, weight) VALUES(?, ?, ?)
		`, term.noteID, term.termID, term.weight); err != nil {
			t.Fatal(err)
		}
	}

	parsed, err := parseSearchQuery(`title:"containers"`)
	if err != nil {
		t.Fatal(err)
	}
	prefix, filters, args := buildSearchFilterClauses(parsed)
	request := httptest.NewRequest(http.MethodGet, "/api/search/hybrid/experiment?q=containers", nil)
	server := &Server{db: db}
	results, err := server.hybridSparseCandidates(request, prefix, filters, args,
		[]semantic.SparseTerm{{ID: 17, Weight: 1.0}}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("sparse results = %#v, want two notes", results)
	}
	if results[0].NoteID != first.ID || results[1].NoteID != second.ID {
		t.Fatalf("sparse ranking = [%s, %s], want [%s, %s]", results[0].NoteID, results[1].NoteID, first.ID, second.ID)
	}
	if results[0].MatchType != "sparse" || results[0].Snippet == "" {
		t.Fatalf("sparse result metadata = %#v", results[0])
	}
}

func TestHybridSearchExperimentReportsModelsAndIndexProgress(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "sparse-experiment.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	note := createTestNote(t, handler, "Pesquisa de containers", nil)

	var updatedAt string
	if err := db.QueryRow(`SELECT updated_at FROM notes WHERE id = ?`, note.ID).Scan(&updatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_sparse_documents(note_id, model_id, vocabulary_size, note_updated_at, indexed_at)
		VALUES(?, ?, 32768, ?, ?)
	`, note.ID, semantic.SparseModelID, updatedAt, updatedAt); err != nil {
		t.Fatal(err)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/search/hybrid/experiment?q=containers", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("experiment status = %d, body = %s", response.Code, response.Body.String())
	}
	var result HybridSearchExperimentResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.DenseModel != semantic.ModelID || result.SparseModel != semantic.SparseModelID {
		t.Fatalf("experiment models = %q / %q", result.DenseModel, result.SparseModel)
	}
	if result.DenseStatus != "unavailable" || result.SparseStatus != "unavailable" {
		t.Fatalf("model statuses = %q / %q without worker, want unavailable", result.DenseStatus, result.SparseStatus)
	}
	if result.IndexedSparse != 1 || result.PendingSparse != 0 {
		t.Fatalf("sparse index counts = %d indexed, %d pending", result.IndexedSparse, result.PendingSparse)
	}
	if result.TextOnly.Total == 0 || result.Baseline.Total == 0 || result.SparseOnly.Total == 0 || result.Triple.Total == 0 {
		t.Fatalf("experiment result sets are empty: %#v", result)
	}
	if result.Timings.TextSearchMS < 0 || result.Timings.DenseSearchMS < 0 || result.Timings.SparseSearchMS < 0 {
		t.Fatalf("experiment timings contain negative values: %#v", result.Timings)
	}
}
