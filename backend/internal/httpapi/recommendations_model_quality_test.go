package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

// This integration test deliberately runs the configured, real Model2Vec
// worker. Synthetic-vector tests cover ranking logic; this fixture guards
// against a model/configuration change that makes unrelated topics neighbors.
func TestNoteRecommendationsSemanticQuality(t *testing.T) {
	workerPath := strings.TrimSpace(os.Getenv("NOTES_EMBEDDING_WORKER"))
	if workerPath == "" {
		t.Skip("set NOTES_EMBEDDING_WORKER to run the real-model semantic quality test")
	}
	if _, err := os.Stat(workerPath); err != nil {
		t.Fatalf("semantic worker %q is not available: %v", workerPath, err)
	}

	db, err := database.Open(filepath.Join(t.TempDir(), "semantic-quality.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	handler, err := NewWithOptions(
		db,
		nil,
		filepath.Join(t.TempDir(), "blobs"),
		"",
		ServerOptions{EmbeddingWorkerPath: workerPath},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := handler.Close(ctx); err != nil {
			t.Errorf("close semantic test handler: %v", err)
		}
	}()

	// Regression fixture: the two HVAC notes are relevant to the first query;
	// the Model2Vec/Pititinga notes are hard negatives, not related notes.
	hvac := createNoteWithContent(t, handler, "Ar-condicionado não está gelando",
		"O aparelho split liga e ventila, mas não resfria o ambiente. Investigar filtro de ar, serpentina, evaporadora e condensadora, pressão do fluido refrigerante, vazamentos, compressor e termostato. Registrar sintomas e manutenção necessária.")
	hvacMaintenance := createNoteWithContent(t, handler, "Manutenção de ar-condicionado split",
		"A manutenção preventiva de climatização inclui limpar filtros, higienizar evaporadora e condensadora, desobstruir o dreno e verificar serpentinas, vazamento de gás refrigerante, pressão do sistema, compressor e termostato para recuperar a capacidade de refrigeração.")
	hvacDiagnosis := createNoteWithContent(t, handler, "Diagnóstico de falhas em climatização",
		"Quando o ar-condicionado não gela, verificar o fluxo de ar, filtro obstruído, troca térmica, carga de fluido refrigerante, vazamento, funcionamento do compressor e sensores de temperatura.")

	embeddings := createNoteWithContent(t, handler, "Embeddings semânticos com Model2Vec",
		"O sistema transforma o título, as tags e o conteúdo de cada nota em vetores numéricos densos. A similaridade de cosseno compara os embeddings para encontrar documentos semanticamente próximos e recomendar notas relacionadas.")
	quantization := createNoteWithContent(t, handler, "Pesos INT8 do modelo Pititinga",
		"O worker Model2Vec quantiza os pesos do modelo Pititinga em INT8 durante a carga. Os embeddings normalizados das notas são persistidos separadamente em FP16 no SQLite.")

	noteIDs := []string{hvac.ID, hvacMaintenance.ID, hvacDiagnosis.ID, embeddings.ID, quantization.ID}
	waitForModelEmbeddings(t, db, handler.server.indexer, len(noteIDs))

	hvacResult := fetchNoteRecommendations(t, handler, hvac.ID)
	assertRelatedSet(t, "ar-condicionado", hvacResult.RelatedNotes,
		[]string{hvacMaintenance.ID},
		[]string{embeddings.ID, quantization.ID},
		db, hvac.ID, []Note{hvacMaintenance, hvacDiagnosis, embeddings, quantization},
	)

	embeddingResult := fetchNoteRecommendations(t, handler, embeddings.ID)
	assertRelatedSet(t, "embeddings", embeddingResult.RelatedNotes,
		[]string{quantization.ID},
		[]string{hvac.ID, hvacMaintenance.ID, hvacDiagnosis.ID},
		db, embeddings.ID, []Note{hvac, hvacMaintenance, hvacDiagnosis, quantization},
	)

	assertFloat16RealModelRankingFidelity(t, handler.server.indexer)
}

func waitForModelEmbeddings(t *testing.T, db *sql.DB, indexer *semantic.Indexer, expected int) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Minute)
	for {
		var count int
		modelID := semantic.ActiveModelID(context.Background(), db)
		err := db.QueryRow(`
			SELECT COUNT(*)
			FROM note_embeddings e
			JOIN notes n ON n.id = e.note_id
			WHERE e.model_id = ? AND e.note_updated_at = n.updated_at
		`, modelID).Scan(&count)
		if err != nil {
			t.Fatalf("count indexed notes: %v", err)
		}
		if count == expected {
			return
		}
		if time.Now().After(deadline) {
			lastError := ""
			if indexer != nil {
				lastError = indexer.LastError()
			}
			t.Fatalf("timed out waiting for real-model embeddings: indexed %d/%d notes; model=%q; worker error=%q",
				count, expected, semantic.ActiveModelID(context.Background(), db), lastError)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func fetchNoteRecommendations(t *testing.T, handler http.Handler, noteID string) NoteRecommendations {
	t.Helper()
	response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+noteID+"/recommendations", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("recommendations for %s: status %d, body %s", noteID, response.Code, response.Body.String())
	}
	var result NoteRecommendations
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode recommendations for %s: %v", noteID, err)
	}
	if result.Status != "ready" {
		t.Fatalf("recommendations for %s status = %q, want ready", noteID, result.Status)
	}
	return result
}

func assertRelatedSet(
	t *testing.T,
	queryName string,
	related []RelatedNote,
	requiredIDs []string,
	forbiddenIDs []string,
	db *sql.DB,
	queryID string,
	candidates []Note,
) {
	t.Helper()
	modelID := semantic.ActiveModelID(context.Background(), db)
	found := make(map[string]bool, len(related))
	for _, item := range related {
		found[item.NoteID] = true
	}
	for _, id := range requiredIDs {
		if !found[id] {
			t.Errorf("%s query omitted expected related note %s; returned=%#v; model=%q; cosine scores=%s",
				queryName, id, related, modelID, semanticScoreReport(t, db, queryID, candidates))
		}
	}
	for _, id := range forbiddenIDs {
		if found[id] {
			t.Errorf("%s query returned cross-topic note %s; returned=%#v; model=%q; cosine scores=%s",
				queryName, id, related, modelID, semanticScoreReport(t, db, queryID, candidates))
		}
	}
}

func semanticScoreReport(t *testing.T, db *sql.DB, queryID string, candidates []Note) string {
	t.Helper()
	modelID := semantic.ActiveModelID(context.Background(), db)
	var dimensions int
	var blob []byte
	if err := db.QueryRow(
		"SELECT dimensions, vector FROM note_embeddings WHERE note_id = ? AND model_id = ?",
		queryID, modelID,
	).Scan(&dimensions, &blob); err != nil {
		t.Fatalf("load query embedding for diagnostics: %v", err)
	}
	query, ok := semantic.DecodeVector(blob, dimensions)
	if !ok {
		t.Fatalf("decode query embedding for diagnostics")
	}
	scores := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		var candidateDimensions int
		var candidateBlob []byte
		if err := db.QueryRow(
			"SELECT dimensions, vector FROM note_embeddings WHERE note_id = ? AND model_id = ?",
			candidate.ID, modelID,
		).Scan(&candidateDimensions, &candidateBlob); err != nil {
			t.Fatalf("load candidate embedding %s: %v", candidate.ID, err)
		}
		vector, valid := semantic.DecodeVector(candidateBlob, candidateDimensions)
		if !valid {
			t.Fatalf("decode candidate embedding %s", candidate.ID)
		}
		scores = append(scores, fmt.Sprintf("%q=%.4f", candidate.Title, semantic.CosineSimilarity(query, vector)))
	}
	return strings.Join(scores, ", ")
}
