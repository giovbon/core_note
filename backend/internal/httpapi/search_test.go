package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestFTSMatchQueryQuotesPlainTerms(t *testing.T) {
	got := ftsMatchQuery(`notes "core"`)
	want := `"notes" AND """core"""`
	if got != want {
		t.Fatalf("ftsMatchQuery() = %q, want %q", got, want)
	}
}

func TestFTSMatchQueryEmpty(t *testing.T) {
	if got := ftsMatchQuery("  \n\t "); got != "" {
		t.Fatalf("ftsMatchQuery(empty) = %q, want empty", got)
	}
}

func TestSearchIndexesOnlyTextInsideDrawingNotes(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "search-drawing.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})

	drawing := `{"elements":[{"type":"text","text":"giovaninos","originalText":"giovaninos","fontFamily":"5","isDeleted":false},{"type":"text","text":"apagado","isDeleted":true}],"appState":{"viewBackgroundColor":"#ffffff"}}`
	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Novo desenho", "type": "drawing", "content": drawing,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create drawing status = %d; body = %s", response.Code, response.Body.String())
	}
	var note Note
	if err := json.Unmarshal(response.Body.Bytes(), &note); err != nil {
		t.Fatal(err)
	}

	search := func(query string) []SearchResult {
		t.Helper()
		response := doJSONRequest(t, handler, http.MethodGet, "/api/search?q="+url.QueryEscape(query), nil)
		if response.Code != http.StatusOK {
			t.Fatalf("search %q status = %d; body = %s", query, response.Code, response.Body.String())
		}
		var results []SearchResult
		if err := json.Unmarshal(response.Body.Bytes(), &results); err != nil {
			t.Fatalf("decode search %q: %v", query, err)
		}
		return results
	}

	for _, query := range []string{"originalText", "fontFamily", "appState", "apagado"} {
		if results := search(query); len(results) != 0 {
			t.Fatalf("search %q returned drawing metadata: %#v", query, results)
		}
	}
	results := search("giovaninos")
	if len(results) != 1 || results[0].NoteID != note.ID {
		t.Fatalf("search text inside drawing = %#v, want %s", results, note.ID)
	}
	if strings.Contains(results[0].Snippet, "originalText") || strings.Contains(results[0].Snippet, "fontFamily") {
		t.Fatalf("snippet leaked drawing JSON: %q", results[0].Snippet)
	}
	if !strings.Contains(results[0].Snippet, "giovaninos") {
		t.Fatalf("snippet = %q, want drawing text", results[0].Snippet)
	}
	titleResults := search("title:Novo")
	if len(titleResults) != 1 || strings.Contains(titleResults[0].Snippet, "originalText") {
		t.Fatalf("title-filtered drawing snippet = %#v, want extracted text only", titleResults)
	}

	hybridResponse := doJSONRequest(t, handler, http.MethodGet, "/api/search/hybrid?q="+url.QueryEscape("originalText"), nil)
	if hybridResponse.Code != http.StatusOK {
		t.Fatalf("hybrid search status = %d; body = %s", hybridResponse.Code, hybridResponse.Body.String())
	}
	var hybrid HybridSearchResponse
	if err := json.Unmarshal(hybridResponse.Body.Bytes(), &hybrid); err != nil {
		t.Fatal(err)
	}
	if hybrid.Total != 0 {
		t.Fatalf("hybrid search matched drawing metadata: %#v", hybrid.Results)
	}
	hybridResponse = doJSONRequest(t, handler, http.MethodGet, "/api/search/hybrid?q="+url.QueryEscape("giovaninos"), nil)
	if hybridResponse.Code != http.StatusOK {
		t.Fatalf("hybrid search status = %d; body = %s", hybridResponse.Code, hybridResponse.Body.String())
	}
	if err := json.Unmarshal(hybridResponse.Body.Bytes(), &hybrid); err != nil {
		t.Fatal(err)
	}
	if hybrid.Total != 1 || hybrid.Results[0].NoteID != note.ID {
		t.Fatalf("hybrid search text inside drawing = %#v, want %s", hybrid.Results, note.ID)
	}
	if strings.Contains(hybrid.Results[0].Snippet, "originalText") || !strings.Contains(hybrid.Results[0].Snippet, "giovaninos") {
		t.Fatalf("hybrid snippet = %q, want only drawing text", hybrid.Results[0].Snippet)
	}

	updatedDrawing := `{"elements":[{"type":"text","text":"novo texto","originalText":"novo texto","fontFamily":"5"}]}`
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/notes/"+note.ID, map[string]any{"content": updatedDrawing})
	if response.Code != http.StatusOK {
		t.Fatalf("update drawing status = %d; body = %s", response.Code, response.Body.String())
	}
	if results := search("giovaninos"); len(results) != 0 {
		t.Fatalf("stale drawing text still searchable: %#v", results)
	}
	if results := search("novo"); len(results) != 1 || results[0].NoteID != note.ID {
		t.Fatalf("updated drawing text search = %#v, want %s", results, note.ID)
	}
}

func TestSearchOperatorsFilterByTitleLabelParentAndSubtree(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "search-operators.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})

	root := createTestNote(t, handler, "Projeto Principal", nil)
	child := createTestNote(t, handler, "Rascunho Filho", &root.ID)
	grandchild := createTestNote(t, handler, "Neto", &child.ID)
	other := createTestNote(t, handler, "Outro projeto", nil)
	createInheritedTestAttribute(t, handler, child.ID, "status", "draft", false)
	createInheritedTestAttribute(t, handler, grandchild.ID, "status", "draft", false)
	createInheritedTestAttribute(t, handler, other.ID, "status", "done", false)

	search := func(query string) []SearchResult {
		t.Helper()
		response := doJSONRequest(t, handler, http.MethodGet, "/api/search?q="+url.QueryEscape(query), nil)
		if response.Code != http.StatusOK {
			t.Fatalf("search %q status = %d; body = %s", query, response.Code, response.Body.String())
		}
		var results []SearchResult
		if err := json.Unmarshal(response.Body.Bytes(), &results); err != nil {
			t.Fatalf("decode search %q: %v", query, err)
		}
		return results
	}
	ids := func(results []SearchResult) []string {
		got := make([]string, 0, len(results))
		for _, item := range results {
			got = append(got, item.NoteID)
		}
		sort.Strings(got)
		return got
	}
	assertIDs := func(query string, want ...string) {
		t.Helper()
		sort.Strings(want)
		if got := ids(search(query)); !slices.Equal(got, want) {
			t.Fatalf("search %q returned %v, want %v", query, got, want)
		}
	}

	assertIDs("title:projeto", root.ID, other.ID)
	assertIDs(`title:"projeto principal"`, root.ID)
	assertIDs("label:status=draft", child.ID, grandchild.ID)
	assertIDs("label:status", child.ID, grandchild.ID, other.ID)
	assertIDs("label:status=draft title:rascunho", child.ID)
	assertIDs("parent:"+root.ID, child.ID)
	assertIDs("in:"+root.ID, root.ID, child.ID, grandchild.ID)
	assertIDs("in:"+child.ID, child.ID, grandchild.ID)
	assertIDs("label:status=draft Neto", grandchild.ID)
	assertIDs("title:' OR 1=1 --")
	assertIDs("unknown:value")

	for _, query := range []string{"title:", "label:=", "parent:not-an-id", "in:not-an-id"} {
		response := doJSONRequest(t, handler, http.MethodGet, "/api/search?q="+url.QueryEscape(query), nil)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("search %q status = %d, want 400; body = %s", query, response.Code, response.Body.String())
		}
		payload := decodeJSONObject(t, response)
		errorBody := payload["error"].(map[string]any)
		if errorBody["code"] != "invalid_search" {
			t.Fatalf("search %q error code = %v, want invalid_search", query, errorBody["code"])
		}
	}
}

func TestSearchLabelFilterIncludesInheritedTagsAndSupportsLocalOnly(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "search-inherited-labels.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})

	root := createTestNote(t, handler, "Project root", nil)
	child := createTestNote(t, handler, "Project child", &root.ID)
	grandchild := createTestNote(t, handler, "Project grandchild", &child.ID)
	other := createTestNote(t, handler, "Other root", nil)
	createTestNote(t, handler, "Unrelated", nil)

	createInheritedTestAttribute(t, handler, root.ID, "project", "alpha", true)
	createInheritedTestAttribute(t, handler, root.ID, "private", "no", false)
	createInheritedTestAttribute(t, handler, other.ID, "project", "alpha", false)

	searchIDs := func(path string, hybrid bool) []string {
		t.Helper()
		response := doJSONRequest(t, handler, http.MethodGet, path, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d; body = %s", path, response.Code, response.Body.String())
		}
		var results []SearchResult
		if hybrid {
			var payload HybridSearchResponse
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatalf("decode %s: %v", path, err)
			}
			for _, item := range payload.Results {
				results = append(results, SearchResult{NoteID: item.NoteID})
			}
		} else if err := json.Unmarshal(response.Body.Bytes(), &results); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		ids := make([]string, 0, len(results))
		for _, item := range results {
			ids = append(ids, item.NoteID)
		}
		sort.Strings(ids)
		return ids
	}
	assertIDs := func(query string, want ...string) {
		t.Helper()
		sort.Strings(want)
		if got := searchIDs("/api/search?q="+url.QueryEscape(query), false); !slices.Equal(got, want) {
			t.Fatalf("search %q returned %v, want %v", query, got, want)
		}
		if got := searchIDs("/api/search/hybrid?q="+url.QueryEscape(query), true); !slices.Equal(got, want) {
			t.Fatalf("hybrid search %q returned %v, want %v", query, got, want)
		}
	}

	assertIDs("label:project=alpha", root.ID, child.ID, grandchild.ID, other.ID)
	assertIDs("local-label:project=alpha", root.ID, other.ID)
	assertIDs("label:project", root.ID, child.ID, grandchild.ID, other.ID)
	assertIDs("local-label:project", root.ID, other.ID)
	assertIDs("label:private=no", root.ID)
	if got := searchIDs("/api/search?q="+url.QueryEscape("label:project=alpha title:grandchild"), false); !slices.Equal(got, []string{grandchild.ID}) {
		t.Fatalf("combined inherited filter = %v, want %v", got, []string{grandchild.ID})
	}
}

func TestSearchDatabaseFailureReturnsServerError(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "search-db-error.db"))
	if err != nil {
		t.Fatal(err)
	}
	handler := NewWithBlobDir(db, fstest.MapFS{}, filepath.Join(t.TempDir(), "blobs"))
	if err := handler.Close(context.Background()); err != nil {
		t.Fatalf("close handler: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	response := doJSONRequest(t, handler, http.MethodGet, "/api/search?q=needle", nil)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("search with closed database status = %d, want 500; body = %s", response.Code, response.Body.String())
	}
	payload := decodeJSONObject(t, response)
	errorBody := payload["error"].(map[string]any)
	if errorBody["code"] != "database_error" {
		t.Fatalf("search database error code = %v, want database_error", errorBody["code"])
	}
}


func TestSearchIndexesAttachmentFileNamesAcrossLifecycle(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "attachment-search.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, fstest.MapFS{}, filepath.Join(root, "blobs"))
	first := createTestNote(t, handler, "Primeira nota", nil)
	second := createTestNote(t, handler, "Segunda nota", nil)

	uploaded := uploadAttachmentForTest(t, handler, first.ID, "Guia-Observabilidade-Attachtitlezxq.pdf", []byte("binary contents must not be indexed"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload attachment: status = %d, body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}

	searchIDs := func(term string, hybrid bool) []string {
		t.Helper()
		endpoint := "/api/search?q=" + url.QueryEscape(term)
		if hybrid {
			endpoint = "/api/search/hybrid?q=" + url.QueryEscape(term)
		}
		response := doJSONRequest(t, handler, http.MethodGet, endpoint, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("search %q (hybrid=%v): status = %d, body = %s", term, hybrid, response.Code, response.Body.String())
		}
		if hybrid {
			var result HybridSearchResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Results) > 0 && (len(result.Results[0].Highlights) == 0 || !strings.Contains(strings.ToLower(result.Results[0].Snippet), strings.ToLower(term))) {
				t.Fatalf("hybrid attachment snippet = %#v, want highlighted filename term %q", result.Results[0], term)
			}
			ids := make([]string, 0, len(result.Results))
			for _, item := range result.Results {
				ids = append(ids, item.NoteID)
			}
			sort.Strings(ids)
			return ids
		}
		var result []SearchResult
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(result))
		for _, item := range result {
			ids = append(ids, item.NoteID)
		}
		sort.Strings(ids)
		return ids
	}
	assertMatches := func(term string, hybrid bool, want ...string) {
		t.Helper()
		sort.Strings(want)
		if got := searchIDs(term, hybrid); !slices.Equal(got, want) {
			t.Fatalf("search %q (hybrid=%v) returned %v, want %v", term, hybrid, got, want)
		}
	}

	for _, hybrid := range []bool{false, true} {
		assertMatches("attachtitlezxq", hybrid, first.ID)
	}

	renamed := doJSONRequest(t, handler, http.MethodPatch, "/api/attachments/"+attachment.ID, map[string]any{
		"fileName": "Manual-Infraestrutura-Renamedzxq.pdf",
	})
	if renamed.Code != http.StatusOK {
		t.Fatalf("rename attachment: status = %d, body = %s", renamed.Code, renamed.Body.String())
	}
	for _, hybrid := range []bool{false, true} {
		assertMatches("attachtitlezxq", hybrid)
		assertMatches("renamedzxq", hybrid, first.ID)
	}

	moved := doJSONRequest(t, handler, http.MethodPatch, "/api/attachments/"+attachment.ID, map[string]any{
		"parentId": second.ID,
	})
	if moved.Code != http.StatusOK {
		t.Fatalf("move attachment: status = %d, body = %s", moved.Code, moved.Body.String())
	}
	for _, hybrid := range []bool{false, true} {
		assertMatches("renamedzxq", hybrid, second.ID)
	}

	// Inline images do not appear in the file panel and should not pollute
	// full-text results with implementation-oriented asset filenames.
	if _, err := db.Exec("UPDATE note_attachments SET is_inline = 1 WHERE id = ?", attachment.ID); err != nil {
		t.Fatal(err)
	}
	for _, hybrid := range []bool{false, true} {
		assertMatches("renamedzxq", hybrid)
	}

	if _, err := db.Exec("UPDATE note_attachments SET is_inline = 0 WHERE id = ?", attachment.ID); err != nil {
		t.Fatal(err)
	}
	deleted := doJSONRequest(t, handler, http.MethodDelete, "/api/attachments/"+attachment.ID, nil)
	if deleted.Code != http.StatusNoContent {
		t.Fatalf("delete attachment: status = %d, body = %s", deleted.Code, deleted.Body.String())
	}
	for _, hybrid := range []bool{false, true} {
		assertMatches("renamedzxq", hybrid)
	}
}
