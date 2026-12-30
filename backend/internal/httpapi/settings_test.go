package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestAttachmentSettings(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	call := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/settings", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	rec := call(http.MethodGet, "")
	var settings appSettings
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil || settings.MaxAttachmentMiB != 16 {
		t.Fatalf("default: %d %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{`{"maxAttachmentMiB":0}`, `{"maxAttachmentMiB":1025}`, `{"maxAttachmentMiB":1.5}`} {
		if rec := call(http.MethodPut, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid %s: %d", body, rec.Code)
		}
	}
	if rec := call(http.MethodPut, `{"maxAttachmentMiB":1}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "")
	if json.Unmarshal(rec.Body.Bytes(), &settings) != nil || settings.MaxAttachmentMiB != 1 {
		t.Fatalf("persisted: %s", rec.Body.String())
	}
	note := createTestNote(t, handler, "Settings test", nil)
	if rec := uploadAttachmentForTest(t, handler, note.ID, "ok.txt", bytes.Repeat([]byte("a"), 1<<20)); rec.Code != http.StatusCreated {
		t.Fatalf("at limit: %d %s", rec.Code, rec.Body.String())
	}
	if rec := uploadAttachmentForTest(t, handler, note.ID, "large.txt", bytes.Repeat([]byte("a"), (1<<20)+1)); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over limit: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRelatedSimilaritySettings(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	call := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/settings", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := call(http.MethodGet, "")
	var settings appSettings
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("load defaults: %d %s", rec.Code, rec.Body.String())
	}
	if settings.RelatedMinScorePercent != defaultRelatedMinScorePercent {
		t.Fatalf("default related similarity = %d, want %d", settings.RelatedMinScorePercent, defaultRelatedMinScorePercent)
	}
	if settings.RelatedScoreFloorPercent != defaultRelatedScoreFloorPercent {
		t.Fatalf("default absolute similarity floor = %d, want %d", settings.RelatedScoreFloorPercent, defaultRelatedScoreFloorPercent)
	}

	for _, body := range []string{
		`{"maxAttachmentMiB":16,"relatedMinScorePercent":29}`,
		`{"maxAttachmentMiB":16,"relatedMinScorePercent":101}`,
		`{"maxAttachmentMiB":16,"relatedMinScorePercent":70.5}`,
	} {
		if rec := call(http.MethodPut, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid related similarity %s: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	if rec := call(http.MethodPut, `{"maxAttachmentMiB":16,"relatedMinScorePercent":85}`); rec.Code != http.StatusOK {
		t.Fatalf("save related similarity: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("reload related similarity: %d %s", rec.Code, rec.Body.String())
	}
	if settings.RelatedMinScorePercent != 85 {
		t.Fatalf("persisted related similarity = %d, want 85", settings.RelatedMinScorePercent)
	}
}

func TestHybridSearchSemanticFloorSettings(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	call := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/settings", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	var settings appSettings
	rec := call(http.MethodGet, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("load default hybrid floor: %d %s", rec.Code, rec.Body.String())
	}
	if settings.HybridSearchSemanticFloorPercent != 20 {
		t.Fatalf("default hybrid floor = %d, want 20", settings.HybridSearchSemanticFloorPercent)
	}

	for _, body := range []string{
		`{"maxAttachmentMiB":16,"hybridSearchSemanticFloorPercent":-1}`,
		`{"maxAttachmentMiB":16,"hybridSearchSemanticFloorPercent":101}`,
		`{"maxAttachmentMiB":16,"hybridSearchSemanticFloorPercent":20.5}`,
	} {
		if rec := call(http.MethodPut, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid hybrid floor %s: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	if rec := call(http.MethodPut, `{"maxAttachmentMiB":16,"hybridSearchSemanticFloorPercent":35}`); rec.Code != http.StatusOK {
		t.Fatalf("save hybrid floor: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("reload hybrid floor: %d %s", rec.Code, rec.Body.String())
	}
	if settings.HybridSearchSemanticFloorPercent != 35 {
		t.Fatalf("persisted hybrid floor = %d, want 35", settings.HybridSearchSemanticFloorPercent)
	}
}

func TestRelatedScoreFloorSettings(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "notes.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))
	call := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/settings", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	var settings appSettings
	rec := call(http.MethodGet, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("load default floor: %d %s", rec.Code, rec.Body.String())
	}
	if settings.RelatedScoreFloorPercent != 30 {
		t.Fatalf("default floor = %d, want 30", settings.RelatedScoreFloorPercent)
	}

	for _, body := range []string{
		`{"maxAttachmentMiB":16,"relatedScoreFloorPercent":-1}`,
		`{"maxAttachmentMiB":16,"relatedScoreFloorPercent":101}`,
		`{"maxAttachmentMiB":16,"relatedScoreFloorPercent":30.5}`,
	} {
		if rec := call(http.MethodPut, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid floor %s: %d %s", body, rec.Code, rec.Body.String())
		}
	}

	if rec := call(http.MethodPut, `{"maxAttachmentMiB":16,"relatedScoreFloorPercent":55}`); rec.Code != http.StatusOK {
		t.Fatalf("save floor: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(http.MethodGet, "")
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &settings) != nil {
		t.Fatalf("reload floor: %d %s", rec.Code, rec.Body.String())
	}
	if settings.RelatedScoreFloorPercent != 55 {
		t.Fatalf("persisted floor = %d, want 55", settings.RelatedScoreFloorPercent)
	}
}
