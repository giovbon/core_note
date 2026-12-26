package httpapi

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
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
	createInheritedTestAttribute(t, handler, child.ID, "label", "status", "draft", false)
	createInheritedTestAttribute(t, handler, grandchild.ID, "label", "status", "draft", false)
	createInheritedTestAttribute(t, handler, other.ID, "label", "status", "done", false)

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
