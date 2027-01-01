package semantic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const (
	testEmbeddingDimensions = 256
	testModelRevision       = "0123456789abcdef0123456789abcdef01234567"
)

func TestVectorEncodingRoundTrip(t *testing.T) {
	expected := []float32{1, -0.5, 0, 0.125}
	actual, ok := DecodeVector(EncodeVector(expected), len(expected))
	if !ok {
		t.Fatal("DecodeVector rejected a valid vector")
	}
	for index := range expected {
		if actual[index] != expected[index] {
			t.Fatalf("value %d = %v, want %v", index, actual[index], expected[index])
		}
	}
	if _, ok := DecodeVector(EncodeVector(expected), len(expected)+1); ok {
		t.Fatal("DecodeVector accepted a mismatched dimension")
	}
}

func TestCosineSimilarity(t *testing.T) {
	tests := []struct {
		name string
		a, b []float32
		want float64
	}{
		{"same direction", []float32{1, 0}, []float32{2, 0}, 1},
		{"orthogonal", []float32{1, 0}, []float32{0, 1}, 0},
		{"opposite", []float32{1, 0}, []float32{-1, 0}, -1},
		{"zero vector", []float32{0, 0}, []float32{1, 0}, 0},
		{"different dimensions", []float32{1}, []float32{1, 2}, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := CosineSimilarity(test.a, test.b)
			if math.Abs(got-test.want) > 1e-9 {
				t.Fatalf("CosineSimilarity() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestEmbeddingTextPrioritizesNoteTitle(t *testing.T) {
	text := embeddingText(noteSnapshot{
		Title: "Docker volumes", Type: "text",
		Content: "Volumes persist data outside the container.",
	})
	want := "Docker volumes\n\nVolumes persist data outside the container."
	if text != want {
		t.Fatalf("unexpected embedding text: %q", text)
	}
}

func TestEmbeddingTextIncludesLocalLabels(t *testing.T) {
	text := embeddingText(noteSnapshot{
		Title: "Containers", Type: "text", Content: "Docker isolates processes.",
		Attributes: []NoteAttribute{
			{Name: "assunto", Value: "infraestrutura"},
			{Name: "status", Value: "ativo"},
		},
	})
	want := "Containers\n- assunto: infraestrutura\n- status: ativo\n\nDocker isolates processes."
	if text != want {
		t.Fatalf("unexpected embedding text: %q", text)
	}
	if !HasMeaningfulContent("text", " ", []NoteAttribute{{Name: "assunto", Value: "infraestrutura"}}) {
		t.Fatal("a note with a descriptive label must be indexable")
	}
}

func TestEmbeddingTextBoundsMetadataWithoutDroppingBody(t *testing.T) {
	attributes := make([]NoteAttribute, 10)
	for index := range attributes {
		attributes[index] = NoteAttribute{Name: "tag", Value: strings.Repeat("x", 500)}
	}
	text := embeddingText(noteSnapshot{
		Title: "Nota", Type: "text", Content: "O corpo deve continuar presente.",
		Attributes: attributes,
	})
	if len(text) > maxInputBytes {
		t.Fatalf("embedding input has %d bytes, limit is %d", len(text), maxInputBytes)
	}
	if !strings.Contains(text, "O corpo deve continuar presente.") {
		t.Fatal("large metadata crowded the note body out of the embedding input")
	}
}

func TestEmbeddingTextStripsCapturedFrontmatterAndPageNoise(t *testing.T) {
	longParagraph := strings.Repeat("texto relevante sobre clima e previsão do tempo. ", 40)
	content := "---\ntitle: \"Notícia\"\nsource: \"https://example.com/noticia\"\ncaptured_at: \"2026-12-30T03:00:00Z\"\n---\n\n" +
		"Legenda da foto — Foto: Agência/Divulgação\n\n" +
		"![Imagem](https://example.com/foto.jpg)\n\n" +
		"[Adicionar](https://example.com/adicionar)\n\n" +
		"Fonte: https://example.com/noticia\n\n" +
		"**Resumo** da [matéria](https://example.com/noticia). " + longParagraph
	text := embeddingText(noteSnapshot{Title: "Ciclone no Sul", Type: "text", Content: content})
	for _, forbidden := range []string{"---", "captured_at", "source:", "foto.jpg", "Foto:", "Adicionar", "Fonte:", "https://", "[", "](", "**"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("embedding text contains %q: %q", forbidden, text)
		}
	}
	if !strings.HasPrefix(text, "Ciclone no Sul\n\nResumo da matéria.") {
		t.Fatalf("embedding text did not keep title and lead: %q", text)
	}
	if len(text) > len("Ciclone no Sul")+2+maxEmbeddingBodyBytes {
		t.Fatalf("embedding text has %d bytes, want compact body <= %d", len(text), maxEmbeddingBodyBytes)
	}
}

func TestStructuredTextSkipsPresentationFields(t *testing.T) {
	got := noteBody("mindmap", `{"nodeData":{"topic":"Docker","id":"node-1","children":[{"topic":"Volumes"}]},"style":"dark"}`)
	if got != "Docker\nVolumes" {
		t.Fatalf("unexpected text: %q", got)
	}
}

func TestStructuredNoteExtraction(t *testing.T) {
	tests := []struct {
		kind, content, want string
	}{
		{"drawing", `{"elements":[{"type":"rectangle","x":42},{"type":"text","text":"Olá"},{"type":"text","text":"deleted","isDeleted":true}],"files":{"x":"base64"}}`, "Olá"},
		{"spreadsheet", `{"columns":[{"field":"c1","title":"Preço"},{"field":"c2","title":"Item"}],"rows":[{"c1":12,"c2":"Livro","other":"ignore"}]}`, "Preço\nItem\n12\nLivro"},
		{"drawing", `{"elements":[],"appState":{"color":"red"}}`, ""},
		{"mindmap", "invalid json", ""},
		{"unknown", `{"text":"ignore"}`, ""},
	}
	for _, test := range tests {
		if got := noteBody(test.kind, test.content); got != test.want {
			t.Errorf("%s: got %q, want %q", test.kind, got, test.want)
		}
	}
}

func TestHasMeaningfulContent(t *testing.T) {
	tests := []struct {
		name     string
		noteType string
		content  string
		want     bool
	}{
		{"text with body", "text", "Corpo da nota", true},
		{"text with whitespace only", "text", " \n\t ", false},
		{"code with body", "code", "fmt.Println()", true},
		{"code empty", "code", "", false},
		{"empty drawing", "drawing", `{"elements":[],"appState":{},"files":{}}`, false},
		{"drawing with text", "drawing", `{"elements":[{"type":"rectangle","text":"caixa"}]}`, true},
		{"empty spreadsheet", "spreadsheet", `{"columns":[],"rows":[]}`, false},
		{"mind map with topic", "mindmap", `{"nodeData":{"topic":"Mapa"}}`, true},
		{"invalid structured json", "drawing", "não é json", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := HasMeaningfulContent(test.noteType, test.content); got != test.want {
				t.Fatalf("HasMeaningfulContent(%q, %q) = %v, want %v", test.noteType, test.content, got, test.want)
			}
		})
	}
}

func TestProcessBatchSkipsEmptyNotesWithoutCallingWorker(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "indexer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE notes (
			id TEXT PRIMARY KEY, title TEXT NOT NULL, type TEXT NOT NULL,
			content TEXT NOT NULL, updated_at TEXT NOT NULL, is_deleted INTEGER NOT NULL
		)`,
		`CREATE TABLE note_embeddings (
			note_id TEXT PRIMARY KEY, model_id TEXT NOT NULL, dimensions INTEGER NOT NULL,
			vector BLOB NOT NULL, note_updated_at TEXT NOT NULL, embedded_at TEXT NOT NULL
		)`,
		`CREATE TABLE note_embedding_skips (
			note_id TEXT PRIMARY KEY, note_updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE attributes (
			id TEXT PRIMARY KEY, note_id TEXT NOT NULL,
			name TEXT NOT NULL, value TEXT NOT NULL, position INTEGER NOT NULL DEFAULT 0
		)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`
		INSERT INTO notes(id, title, type, content, updated_at, is_deleted)
		VALUES('empty', '12', 'text', '  ', '2025-01-02', 0)
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
		VALUES('empty', ?, ?, ?, '2025-01-01', '2025-01-01')
	`, ModelID, testEmbeddingDimensions, EncodeVector(make([]float32, testEmbeddingDimensions))); err != nil {
		t.Fatal(err)
	}

	indexer := &Indexer{db: db, workerPath: "/nonexistent/worker"}
	notes, err := indexer.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "empty" {
		t.Fatalf("pending notes = %#v, want the stale empty note", notes)
	}
	if err := indexer.processBatch(notes); err != nil {
		t.Fatalf("process empty batch: %v", err)
	}

	var embeddings int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_embeddings WHERE note_id = 'empty'`).Scan(&embeddings); err != nil {
		t.Fatal(err)
	}
	if embeddings != 0 {
		t.Fatalf("empty note embeddings = %d, want 0", embeddings)
	}
	var skippedAt string
	if err := db.QueryRow(`SELECT note_updated_at FROM note_embedding_skips WHERE note_id = 'empty'`).Scan(&skippedAt); err != nil {
		t.Fatal(err)
	}
	if skippedAt != "2025-01-02" {
		t.Fatalf("skip updated_at = %q, want 2025-01-02", skippedAt)
	}
	notes, err = indexer.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 0 {
		t.Fatalf("pending notes after skip = %#v, want none", notes)
	}

	// Editing the note must make it eligible for indexing again.
	if _, err := db.Exec(`UPDATE notes SET content = 'agora tem corpo', updated_at = '2025-01-03' WHERE id = 'empty'`); err != nil {
		t.Fatal(err)
	}
	notes, err = indexer.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0].ID != "empty" {
		t.Fatalf("pending notes after edit = %#v, want the updated note", notes)
	}

	// A label change also invalidates the previous semantic snapshot.
	if _, err := db.Exec(`INSERT INTO attributes(id, note_id, name, value, position)
		VALUES('label-1', 'empty', 'assunto', 'infraestrutura', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE notes SET updated_at = '2025-01-04' WHERE id = 'empty'`); err != nil {
		t.Fatal(err)
	}
	notes, err = indexer.pendingBatch()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || len(notes[0].Attributes) != 1 ||
		notes[0].Attributes[0] != (NoteAttribute{Name: "assunto", Value: "infraestrutura"}) {
		t.Fatalf("pending note labels = %#v, want the local semantic label", notes)
	}
}

func workerResponseJSON(t *testing.T, response workerResponse) []byte {
	t.Helper()
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestParseWorkerResponseOrdersAndNormalizesVectors(t *testing.T) {
	items := []workerInput{{ID: "a", Text: "first"}, {ID: "b", Text: "second"}}
	response := workerResponse{
		ModelID: ModelID, ModelRevision: testModelRevision, Dimensions: 2,
		Items: []workerOutput{
			{ID: "b", Embedding: []float32{3, 4}},
			{ID: "a", Embedding: []float32{1, 0}},
		},
	}
	parsed, err := parseWorkerResponse(workerResponseJSON(t, response), items, true)
	if err != nil {
		t.Fatalf("parse valid response: %v", err)
	}
	if parsed.dimensions != 2 || len(parsed.vectors) != 2 {
		t.Fatalf("parsed response = %#v", parsed)
	}
	if parsed.vectors[0][0] != 1 || parsed.vectors[1][0] != 0.6 || parsed.vectors[1][1] != 0.8 {
		t.Fatalf("ordered normalized vectors = %v, want [[1 0] [0.6 0.8]]", parsed.vectors)
	}

	zeroResponse := workerResponse{
		ModelID: ModelID, ModelRevision: testModelRevision, Dimensions: 2,
		Items: []workerOutput{{ID: "a", Embedding: []float32{0, 0}}, {ID: "b", Embedding: []float32{1, 0}}},
	}
	if _, err := parseWorkerResponse(workerResponseJSON(t, zeroResponse), items, false); err != nil {
		t.Fatalf("query embedding should accept a finite zero vector before caller normalization: %v", err)
	}
	if _, err := parseWorkerResponse(workerResponseJSON(t, zeroResponse), items, true); err == nil {
		t.Fatal("batch normalization accepted a zero vector")
	}
}

func TestParseWorkerResponseRejectsInvalidPayloads(t *testing.T) {
	items := []workerInput{{ID: "a", Text: "first"}, {ID: "b", Text: "second"}}
	valid := workerResponse{
		ModelID: ModelID, ModelRevision: testModelRevision, Dimensions: 2,
		Items: []workerOutput{{ID: "a", Embedding: []float32{1, 0}}, {ID: "b", Embedding: []float32{0, 1}}},
	}
	withMutation := func(mutate func(*workerResponse)) workerResponse {
		response := valid
		response.Items = append([]workerOutput(nil), valid.Items...)
		mutate(&response)
		return response
	}
	tests := []struct {
		name      string
		payload   []byte
		normalize bool
	}{
		{"malformed json", []byte("{"), false},
		{"wrong model", workerResponseJSON(t, withMutation(func(r *workerResponse) { r.ModelID = "other" })), false},
		{"no dimensions", workerResponseJSON(t, withMutation(func(r *workerResponse) { r.Dimensions = 0 })), false},
		{"wrong count", workerResponseJSON(t, withMutation(func(r *workerResponse) { r.Items = r.Items[:1] })), false},
		{"wrong item dimensions", workerResponseJSON(t, withMutation(func(r *workerResponse) { r.Items[0].Embedding = []float32{1} })), false},
		{"missing id", workerResponseJSON(t, withMutation(func(r *workerResponse) { r.Items[1].ID = "missing" })), false},
		{"non-finite or out-of-range query value", []byte(strings.Replace(string(workerResponseJSON(t, valid)), `"embedding":[1,0]`, `"embedding":[1e999,0]`, 1)), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := parseWorkerResponse(test.payload, items, test.normalize)
			if err == nil {
				t.Fatal("parseWorkerResponse accepted an invalid payload")
			}
			var invalid *invalidWorkerResponseError
			if !errors.As(err, &invalid) {
				t.Fatalf("error = %T %v, want invalidWorkerResponseError", err, err)
			}
		})
	}
}

func TestDebouncedBatchKeepsInitialIndexingImmediate(t *testing.T) {
	indexer := &Indexer{}
	now := time.Date(2026, time.December, 29, 12, 0, 0, 0, time.UTC)
	indexer.markNoteChangedAt("edited", now.Add(-500*time.Millisecond))

	notes := []noteSnapshot{
		{ID: "new", Title: "Nova nota"},
		{ID: "edited", Title: "Nota alterada"},
	}
	ready, wait := indexer.debouncedBatch(notes, now)
	if len(ready) != 1 || ready[0].ID != "new" {
		t.Fatalf("ready notes = %#v, want only the new note", ready)
	}
	if wait != time.Second {
		t.Fatalf("debounce wait = %s, want 1s", wait)
	}

	ready, wait = indexer.debouncedBatch([]noteSnapshot{{ID: "edited", Title: "Nota alterada"}}, now.Add(time.Second))
	if len(ready) != 1 || ready[0].ID != "edited" {
		t.Fatalf("ready notes after quiet window = %#v, want the edited note", ready)
	}
	if !ready[0].DebounceAt.Equal(now.Add(-500 * time.Millisecond)) {
		t.Fatalf("debounce generation = %s, want the first edit timestamp", ready[0].DebounceAt)
	}
	if wait != 0 {
		t.Fatalf("remaining wait = %s, want 0", wait)
	}
}

func TestDebouncedBatchResetsQuietPeriodAfterEachSave(t *testing.T) {
	indexer := &Indexer{}
	firstEdit := time.Date(2026, time.December, 29, 12, 0, 0, 0, time.UTC)
	secondEdit := firstEdit.Add(time.Second)
	indexer.markNoteChangedAt("note-a", firstEdit)
	indexer.markNoteChangedAt("note-a", secondEdit)

	notes := []noteSnapshot{{ID: "note-a"}}
	ready, wait := indexer.debouncedBatch(notes, secondEdit.Add(time.Second))
	if len(ready) != 0 {
		t.Fatalf("note became ready too early: %#v", ready)
	}
	if wait != 500*time.Millisecond {
		t.Fatalf("remaining quiet period = %s, want 500ms", wait)
	}

	ready, wait = indexer.debouncedBatch(notes, secondEdit.Add(indexingDebounceWindow))
	if len(ready) != 1 || ready[0].ID != "note-a" {
		t.Fatalf("note did not become ready after the quiet period: %#v", ready)
	}
	if wait != 0 {
		t.Fatalf("remaining wait = %s, want 0", wait)
	}
}

func TestFinishDebouncedBatchPreservesConcurrentSave(t *testing.T) {
	indexer := &Indexer{}
	firstEdit := time.Date(2026, time.December, 29, 12, 0, 0, 0, time.UTC)
	indexer.markNoteChangedAt("note-a", firstEdit)

	ready, _ := indexer.debouncedBatch([]noteSnapshot{{ID: "note-a"}}, firstEdit.Add(indexingDebounceWindow))
	if len(ready) != 1 {
		t.Fatalf("ready notes = %#v, want note-a", ready)
	}

	secondEdit := firstEdit.Add(2 * time.Second)
	indexer.markNoteChangedAt("note-a", secondEdit)
	indexer.finishDebouncedBatch(ready)

	ready, wait := indexer.debouncedBatch([]noteSnapshot{{ID: "note-a"}}, secondEdit.Add(time.Second))
	if len(ready) != 0 {
		t.Fatalf("concurrent save was cleared: %#v", ready)
	}
	if wait != 500*time.Millisecond {
		t.Fatalf("remaining quiet period = %s, want 500ms", wait)
	}
}
