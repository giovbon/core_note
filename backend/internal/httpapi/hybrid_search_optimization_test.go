package httpapi

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

func TestSemanticCandidateRawAdmissionMatchesStableTieBreak(t *testing.T) {
	existing := []semanticSearchCandidate{{
		result: HybridSearchResult{NoteID: "z-id", Title: "Beta"},
		score:  0.7,
	}}
	cases := []struct {
		name   string
		score  float64
		title  string
		noteID string
		want   bool
	}{
		{name: "higher score", score: 0.8, title: "Zulu", noteID: "x", want: true},
		{name: "lower score", score: 0.6, title: "Alpha", noteID: "a", want: false},
		{name: "earlier folded title", score: 0.7, title: "ALPHA", noteID: "z", want: true},
		{name: "later folded title", score: 0.7, title: "zulu", noteID: "a", want: false},
		{name: "same title lower ID", score: 0.7, title: "beta", noteID: "a", want: true},
		{name: "same title higher ID", score: 0.7, title: "BETA", noteID: "zz", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := semanticCandidateWouldEnterTopK(tc.score, []byte(tc.title), []byte(tc.noteID), existing, 1)
			if got != tc.want {
				t.Fatalf("candidate admission = %v, want %v", got, tc.want)
			}
		})
	}
	if !semanticCandidateWouldEnterTopK(0, []byte("any"), []byte("id"), nil, 1) {
		t.Fatal("candidate should enter a heap that has not reached its limit")
	}
}

func TestSemanticCandidateTieBreakUsesCaseInsensitiveTitleThenID(t *testing.T) {
	candidates := []semanticSearchCandidate{
		{result: HybridSearchResult{NoteID: "z-id", Title: "zulu"}, score: 0.7},
		{result: HybridSearchResult{NoteID: "b-id", Title: "alpha"}, score: 0.7},
		{result: HybridSearchResult{NoteID: "a-id", Title: "ALPHA"}, score: 0.7},
	}
	if !semanticCandidateBetter(candidates[2], candidates[1]) {
		t.Fatal("same folded title must use note ID as the tie-breaker")
	}
	if !semanticCandidateBetter(candidates[1], candidates[0]) {
		t.Fatal("equal scores must use case-insensitive title ordering")
	}
	if semanticCandidateBetter(candidates[0], candidates[1]) {
		t.Fatal("later title must not outrank earlier title at equal score")
	}
}

func TestHybridSemanticCandidatesKeepsOnlyBestThousand(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "hybrid-semantic-topk.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	noteStmt, err := tx.Prepare("INSERT INTO notes(id, title, type, mime, content, created_at, updated_at) VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)")
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	defer noteStmt.Close()
	embeddingStmt, err := tx.Prepare("INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at) VALUES(?, ?, ?, ?, ?, ?)")
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	defer embeddingStmt.Close()

	const updatedAt = "2026-12-29T00:00:00Z"
	queryVector := make([]float32, testEmbeddingDimensions)
	queryVector[0] = 1
	// This empty, unlabelled note has the strongest possible vector but must
	// remain excluded, as it is by the previous semantic candidate path.
	emptyVector := semantic.EncodeVector(queryVector)
	if _, err := noteStmt.Exec("empty-note", "AAAA empty", "   ", updatedAt, updatedAt); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if _, err := embeddingStmt.Exec("empty-note", semantic.ModelID, testEmbeddingDimensions, emptyVector, updatedAt, updatedAt); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}

	const total = hybridCandidateLimit + 5
	for index := 0; index < total; index++ {
		id := fmt.Sprintf("topk-%04d", index)
		title := fmt.Sprintf("Note %04d", index)
		content := "Body of " + title
		vector := make([]float32, testEmbeddingDimensions)
		vector[0] = 1
		vector[1] = float32(index+1) / 1000
		normalizedVector, ok := semantic.NormalizeVector(vector)
		if !ok {
			_ = tx.Rollback()
			t.Fatalf("normalize vector %d", index)
		}
		if _, err := noteStmt.Exec(id, title, content, updatedAt, updatedAt); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert note %d: %v", index, err)
		}
		if _, err := embeddingStmt.Exec(id, semantic.ModelID, testEmbeddingDimensions, semantic.EncodeVector(normalizedVector), updatedAt, updatedAt); err != nil {
			_ = tx.Rollback()
			t.Fatalf("insert embedding %d: %v", index, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest("GET", "/api/search/hybrid?q=needle", nil)
	server := &Server{db: db}
	candidates, err := server.hybridSemanticCandidates(request, "", []string{"n.is_deleted = 0"}, nil, queryVector, defaultHybridSearchSemanticFloorPercent, hybridCandidateLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != hybridCandidateLimit {
		t.Fatalf("candidate count = %d, want %d", len(candidates), hybridCandidateLimit)
	}
	if candidates[0].result.NoteID != "topk-0000" {
		t.Fatalf("first candidate = %q, want topk-0000", candidates[0].result.NoteID)
	}
	if candidates[len(candidates)-1].result.NoteID != "topk-0999" {
		t.Fatalf("last candidate = %q, want topk-0999", candidates[len(candidates)-1].result.NoteID)
	}
	if candidates[0].result.Snippet != "Body of Note 0000" {
		t.Fatalf("first snippet = %q, want hydrated note body", candidates[0].result.Snippet)
	}
}
