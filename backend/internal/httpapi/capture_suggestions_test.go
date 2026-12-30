package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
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

	similarVector := make([]float32, testEmbeddingDimensions)
	similarVector[0], similarVector[1] = 0.9, 0.1
	journalVector := make([]float32, testEmbeddingDimensions)
	journalVector[0], journalVector[1] = 0.92, 0.08
	weakVector := make([]float32, testEmbeddingDimensions)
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

	query := make([]float32, testEmbeddingDimensions)
	query[0] = 1
	server := handler.server
	destinations, tags, err := server.captureSuggestionsForVector(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 3 {
		t.Fatalf("destinations = %#v, want Go, its ancestor and the relevant journal day folder", destinations)
	}
	var goDestination, dayDestination *CaptureDestination
	for i := range destinations {
		switch destinations[i].NoteID {
		case goFolder.ID:
			goDestination = &destinations[i]
		case day.ID:
			dayDestination = &destinations[i]
		}
	}
	if goDestination == nil || goDestination.Title != "Go" || goDestination.NoteCount != 1 {
		t.Fatalf("destinations = %#v, want Go folder with one similar note", destinations)
	}
	if len(goDestination.Path) != 2 || goDestination.Path[0] != "Estudos" || goDestination.Path[1] != "Go" {
		t.Fatalf("Go destination path = %#v, want [Estudos Go]", goDestination.Path)
	}
	if dayDestination == nil || dayDestination.NoteCount != 1 {
		t.Fatalf("destinations = %#v, want direct parent day folder for the similar journal note", destinations)
	}
	if len(dayDestination.Path) != 4 || dayDestination.Path[0] != "jornal" ||
		dayDestination.Path[1] != "2026" || dayDestination.Path[2] != "12" || dayDestination.Path[3] != "29" {
		t.Fatalf("day destination path = %#v, want [jornal 2026 12 29]", dayDestination.Path)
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

func TestCaptureSuggestionsUsesConfiguredRelatedSimilarityPercent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-similarity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	strongFolder := createTestNote(t, handler, "Strong destination", nil)
	strong := createTestNote(t, handler, "Strong related note", &strongFolder.ID)
	weakFolder := createTestNote(t, handler, "Weak destination", nil)
	weak := createTestNote(t, handler, "Weaker related note", &weakFolder.ID)
	for _, note := range []Note{strong, weak} {
		if _, err := db.Exec("UPDATE notes SET content = ? WHERE id = ?", "Conteúdo suficientemente descritivo para indexação semântica.", note.ID); err != nil {
			t.Fatal(err)
		}
	}

	strongVector := make([]float32, testEmbeddingDimensions)
	weakVector := make([]float32, testEmbeddingDimensions)
	query := make([]float32, testEmbeddingDimensions)
	query[0] = 1
	strongVector[0], strongVector[1] = 0.9, 0.1
	weakVector[0], weakVector[1] = 0.8, 0.6
	insertTestEmbedding(t, db, strong, strongVector)
	insertTestEmbedding(t, db, weak, weakVector)

	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "relatedMinScorePercent": 90,
	}); response.Code != http.StatusOK {
		t.Fatalf("save similarity setting: %d %s", response.Code, response.Body.String())
	}

	destinations, _, err := handler.server.captureSuggestionsForVector(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 1 || destinations[0].NoteID != strongFolder.ID {
		t.Fatalf("capture destinations = %#v, want only the strongest destination with 90%% cutoff", destinations)
	}
}

func TestCaptureSuggestionsUsesConfiguredAbsoluteSimilarityFloor(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-floor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	strongFolder := createTestNote(t, handler, "Strong folder", nil)
	strong := createTestNote(t, handler, "Strong note", &strongFolder.ID)
	weakFolder := createTestNote(t, handler, "Weak folder", nil)
	weak := createTestNote(t, handler, "Weak note", &weakFolder.ID)
	for _, note := range []Note{strong, weak} {
		if _, err := db.Exec("UPDATE notes SET content = ? WHERE id = ?", "Conteúdo suficientemente descritivo para indexação semântica.", note.ID); err != nil {
			t.Fatal(err)
		}
	}

	query := make([]float32, testEmbeddingDimensions)
	strongVector := make([]float32, testEmbeddingDimensions)
	weakVector := make([]float32, testEmbeddingDimensions)
	query[0] = 1
	strongVector[0], strongVector[1] = 0.9, 0.4358899
	weakVector[0], weakVector[1] = 0.4, 0.9165151
	insertTestEmbedding(t, db, strong, strongVector)
	insertTestEmbedding(t, db, weak, weakVector)

	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "relatedMinScorePercent": 30, "relatedScoreFloorPercent": 50,
	}); response.Code != http.StatusOK {
		t.Fatalf("save floor: %d %s", response.Code, response.Body.String())
	}

	destinations, _, err := handler.server.captureSuggestionsForVector(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 1 || destinations[0].NoteID != strongFolder.ID {
		t.Fatalf("destinations = %#v, want only strong folder with 50%% floor", destinations)
	}
}

func TestCaptureSuggestionsRankByBestMatchInsteadOfSummingWeakMatches(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-destination-ranking.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	noisyFolder := createTestNote(t, handler, "Pasta com vários acertos fracos", nil)
	strongFolder := createTestNote(t, handler, "Pasta com um acerto forte", nil)

	for index := 0; index < 3; index++ {
		child := createTestNote(t, handler, fmt.Sprintf("Nota fraca %d", index), &noisyFolder.ID)
		if _, err := db.Exec("UPDATE notes SET content = ? WHERE id = ?", "Conteúdo suficientemente descritivo para indexação semântica.", child.ID); err != nil {
			t.Fatal(err)
		}
		vector := make([]float32, testEmbeddingDimensions)
		vector[0], vector[1] = 0.5, 0.8660254
		insertTestEmbedding(t, db, child, vector)
	}

	strong := createTestNote(t, handler, "Nota forte", &strongFolder.ID)
	if _, err := db.Exec("UPDATE notes SET content = ? WHERE id = ?", "Conteúdo suficientemente descritivo para indexação semântica.", strong.ID); err != nil {
		t.Fatal(err)
	}
	strongVector := make([]float32, testEmbeddingDimensions)
	strongVector[0], strongVector[1] = 0.7, 0.7141428
	insertTestEmbedding(t, db, strong, strongVector)

	query := make([]float32, testEmbeddingDimensions)
	query[0] = 1
	destinations, _, err := handler.server.captureSuggestionsForVector(context.Background(), query)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 2 {
		t.Fatalf("destinations = %#v, want strong folder first and noisy folder second", destinations)
	}
	if destinations[0].NoteID != strongFolder.ID {
		t.Fatalf("destinations = %#v, want strong single-match folder first (old sum ranking would pick noisy folder)", destinations)
	}
	if destinations[1].NoteID != noisyFolder.ID || destinations[1].NoteCount != 3 {
		t.Fatalf("second destination = %#v, want noisy folder with 3 similar notes", destinations[1])
	}
}

func TestCaptureSuggestionsDoNotRecommendEmptyAncestors(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-empty-ancestors.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	journal := createTestNote(t, handler, "jornal", nil)
	year := createTestNote(t, handler, "2026", &journal.ID)
	month := createTestNote(t, handler, "12", &year.ID)
	mameluco := createTestNote(t, handler, "mameluco", &month.ID)
	related := createTestNote(t, handler, "Artigo relacionado", &mameluco.ID)

	// These are structural containers with no body or descriptive tags. They
	// must not inherit the descendant's score and appear as semantic matches.
	if _, err := db.Exec(`UPDATE notes SET content = '' WHERE id IN (?, ?, ?)`,
		journal.ID, year.ID, month.ID); err != nil {
		t.Fatal(err)
	}

	vector := make([]float32, testEmbeddingDimensions)
	vector[0] = 1
	insertTestEmbedding(t, db, related, vector)

	destinations, _, err := handler.server.captureSuggestionsForVector(context.Background(), vector)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 1 {
		t.Fatalf("destinations = %#v, want only the contentful mameluco note", destinations)
	}
	got := destinations[0]
	if got.NoteID != mameluco.ID || got.Title != "mameluco" {
		t.Fatalf("destination = %#v, want mameluco", got)
	}
	if got.Path[len(got.Path)-1] != "mameluco" {
		t.Fatalf("destination path = %#v, want mameluco as final component", got.Path)
	}
}

func TestIsJournalDatePathRecognizesPartialHierarchyOnly(t *testing.T) {
	tests := []struct {
		name string
		path []string
		want bool
	}{
		{name: "journal root", path: []string{"jornal"}, want: true},
		{name: "year", path: []string{"jornal", "2026"}, want: true},
		{name: "month", path: []string{"jornal", "2026", "12"}, want: true},
		{name: "day", path: []string{"jornal", "2026", "12", "29"}, want: true},
		{name: "note below day folder", path: []string{"jornal", "2026", "12", "29", "Article"}, want: true},
		{name: "topical child", path: []string{"jornal", "2026", "12", "mameluco"}, want: false},
		{name: "non-date folder", path: []string{"jornal", "tecnologia"}, want: false},
		{name: "invalid month", path: []string{"jornal", "2026", "13"}, want: false},
		{name: "case insensitive", path: []string{"JORNAL"}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isJournalDatePath(test.path); got != test.want {
				t.Fatalf("isJournalDatePath(%v) = %v, want %v", test.path, got, test.want)
			}
		})
	}
}

func TestCaptureSuggestionsKeepRelevantEmptyJournalParentHierarchy(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "capture-empty-journal-parent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	defer func() { _ = handler.Close(context.Background()) }()

	journal := createTestNote(t, handler, "jornal", nil)
	year := createTestNote(t, handler, "2026", &journal.ID)
	month := createTestNote(t, handler, "12", &year.ID)
	mameluco := createTestNote(t, handler, "mameluco", &month.ID)

	// The date hierarchy nodes are empty containers. They remain valid filing
	// destinations only when a similar, contentful note is directly inside.
	if _, err := db.Exec(`UPDATE notes SET content = '' WHERE id IN (?, ?, ?)`,
		journal.ID, year.ID, month.ID); err != nil {
		t.Fatal(err)
	}

	vector := make([]float32, testEmbeddingDimensions)
	vector[0] = 1
	insertTestEmbedding(t, db, mameluco, vector)

	destinations, _, err := handler.server.captureSuggestionsForVector(context.Background(), vector)
	if err != nil {
		t.Fatal(err)
	}
	if len(destinations) != 1 {
		t.Fatalf("destinations = %#v, want the immediate parent folder only", destinations)
	}
	got := destinations[0]
	if got.NoteID != month.ID || got.Title != "12" {
		t.Fatalf("destination = %#v, want month folder 12", got)
	}
	wantPath := []string{"jornal", "2026", "12"}
	if len(got.Path) != len(wantPath) {
		t.Fatalf("destination path = %#v, want %v", got.Path, wantPath)
	}
	for i := range wantPath {
		if got.Path[i] != wantPath[i] {
			t.Fatalf("destination path = %#v, want %v", got.Path, wantPath)
		}
	}
	if got.NoteCount != 1 {
		t.Fatalf("destination note count = %d, want one similar note", got.NoteCount)
	}
}
