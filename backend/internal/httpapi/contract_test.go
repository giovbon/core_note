package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func decodeJSONObject(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &object); err != nil {
		t.Fatalf("decode JSON object: %v; body = %s", err, response.Body.String())
	}
	return object
}

func decodeJSONArray(t *testing.T, response *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var items []map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode JSON array: %v; body = %s", err, response.Body.String())
	}
	return items
}

// assertJSONKeys freezes the serialized field set of a contract object so a
// rename or accidental field removal is caught before it reaches the frontend.
func assertJSONKeys(t *testing.T, label string, object map[string]any, want ...string) {
	t.Helper()
	got := make([]string, 0, len(object))
	for key := range object {
		got = append(got, key)
	}
	sortStrings(got)
	sortStrings(want)
	if !slices.Equal(got, want) {
		t.Fatalf("%s JSON keys = %v, want %v", label, got, want)
	}
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func TestAPIContractResponseShapes(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "contract.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, fstest.MapFS{}, filepath.Join(root, "blobs"))

	noteKeys := []string{"id", "title", "type", "mime", "content", "documentVersion", "createdAt", "updatedAt"}
	richNoteKeys := append(slices.Clone(noteKeys), "document")
	attachmentKeys := []string{"id", "noteId", "parentId", "sha256", "fileName", "mediaType", "size", "createdAt"}
	attributeKeys := []string{"id", "noteId", "name", "value", "isInheritable", "position", "createdAt", "updatedAt"}
	treeItemKeys := []string{"branchId", "noteId", "title", "type", "updatedAt", "hasChildren", "hasAttachments", "isCloned"}
	searchResultKeys := []string{"noteId", "title", "type", "updatedAt", "snippet"}

	// Health and auth status are consumed before the rest of the UI renders.
	response := doJSONRequest(t, handler, http.MethodGet, "/api/health", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("health status = %d; body = %s", response.Code, response.Body.String())
	}
	if body := decodeJSONObject(t, response); body["status"] != "ok" {
		t.Fatalf("health body = %#v", body)
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/auth/status", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("auth status = %d; body = %s", response.Code, response.Body.String())
	}
	assertJSONKeys(t, "auth status", decodeJSONObject(t, response), "authenticated", "enabled")

	// Notes: plain responses omit document, rich responses include it.
	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Contrato Pai", "type": "text", "content": "texto contrato", "parentId": nil,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create parent status = %d; body = %s", response.Code, response.Body.String())
	}
	parent := decodeJSONObject(t, response)
	assertJSONKeys(t, "create note", parent, noteKeys...)
	parentID := parent["id"].(string)

	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Contrato Rico", "type": "text",
		"document": map[string]any{
			"type": "doc",
			"content": []any{
				map[string]any{
					"type":    "paragraph",
					"content": []any{map[string]any{"type": "text", "text": "rico contrato"}},
				},
			},
		},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create rich note status = %d; body = %s", response.Code, response.Body.String())
	}
	assertJSONKeys(t, "create rich note", decodeJSONObject(t, response), richNoteKeys...)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parentID, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("get note status = %d; body = %s", response.Code, response.Body.String())
	}
	assertJSONKeys(t, "get note", decodeJSONObject(t, response), noteKeys...)

	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Contrato Filho", "type": "text", "content": "filho", "parentId": parentID,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create child status = %d; body = %s", response.Code, response.Body.String())
	}
	childID := decodeJSONObject(t, response)["id"].(string)

	// Note view contract.
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parentID+"/view", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("get view status = %d; body = %s", response.Code, response.Body.String())
	}
	assertJSONKeys(t, "get view", decodeJSONObject(t, response), "view")
	response = doJSONRequest(t, handler, http.MethodPut, "/api/notes/"+parentID+"/view", map[string]string{"view": "list"})
	if response.Code != http.StatusOK {
		t.Fatalf("put view status = %d; body = %s", response.Code, response.Body.String())
	}
	assertJSONKeys(t, "put view", decodeJSONObject(t, response), "view")

	// Tree contract: item shape and pagination headers.
	response = doJSONRequest(t, handler, http.MethodGet, "/api/tree?limit=1", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tree status = %d; body = %s", response.Code, response.Body.String())
	}
	for header, want := range map[string]string{
		"X-Total-Count": "2",
		"X-Limit":       "1",
		"X-Offset":      "0",
		"X-Has-More":    "true",
	} {
		if got := response.Header().Get(header); got != want {
			t.Fatalf("tree %s = %q, want %q", header, got, want)
		}
	}
	treeItems := decodeJSONArray(t, response)
	if len(treeItems) != 1 {
		t.Fatalf("tree page length = %d, want 1", len(treeItems))
	}
	assertJSONKeys(t, "tree item", treeItems[0], treeItemKeys...)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/tree?preview=1", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tree preview status = %d; body = %s", response.Code, response.Body.String())
	}
	treeItems = decodeJSONArray(t, response)
	for i, item := range treeItems {
		if _, ok := item["preview"]; !ok {
			t.Fatalf("tree preview item %d has no preview field: %#v", i, item)
		}
		assertJSONKeys(t, "tree preview item", item, append(slices.Clone(treeItemKeys), "preview")...)
	}

	// Attributes and inherited attributes.
	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+parentID+"/attributes", map[string]any{
		"name": "contrato-label", "value": "v", "isInheritable": true,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create attribute status = %d; body = %s", response.Code, response.Body.String())
	}
	createdAttribute := decodeJSONObject(t, response)
	assertJSONKeys(t, "create attribute", createdAttribute, attributeKeys...)
	attributeID := createdAttribute["id"].(string)

	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+attributeID, map[string]any{
		"value": "v2", "isInheritable": false,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("update attribute status = %d; body = %s", response.Code, response.Body.String())
	}
	updatedAttribute := decodeJSONObject(t, response)
	assertJSONKeys(t, "update attribute", updatedAttribute, attributeKeys...)
	if updatedAttribute["value"] != "v2" || updatedAttribute["isInheritable"] != false {
		t.Fatalf("updated attribute = %#v", updatedAttribute)
	}
	// Restore the original shape expected by the inherited attribute check below.
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+attributeID, map[string]any{
		"value": "v", "isInheritable": true,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("restore attribute status = %d; body = %s", response.Code, response.Body.String())
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parentID+"/attributes", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list attributes status = %d; body = %s", response.Code, response.Body.String())
	}
	attributes := decodeJSONArray(t, response)
	if len(attributes) != 1 {
		t.Fatalf("attributes length = %d, want 1", len(attributes))
	}
	assertJSONKeys(t, "list attribute", attributes[0], attributeKeys...)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+childID+"/inherited-attributes", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("inherited attributes status = %d; body = %s", response.Code, response.Body.String())
	}
	inherited := decodeJSONArray(t, response)
	if len(inherited) != 1 {
		t.Fatalf("inherited attributes length = %d, want 1", len(inherited))
	}
	assertJSONKeys(t, "inherited attribute", inherited[0], append(slices.Clone(attributeKeys), "sourceNoteTitle")...)

	// Attachments list/upload shapes.
	upload := uploadAttachmentForTest(t, handler, parentID, "contrato.txt", []byte("contrato"))
	if upload.Code != http.StatusCreated {
		t.Fatalf("upload attachment status = %d; body = %s", upload.Code, upload.Body.String())
	}
	assertJSONKeys(t, "upload attachment", decodeJSONObject(t, upload), attachmentKeys...)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parentID+"/attachments", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list attachments status = %d; body = %s", response.Code, response.Body.String())
	}
	attachments := decodeJSONArray(t, response)
	if len(attachments) != 1 {
		t.Fatalf("attachments length = %d, want 1", len(attachments))
	}
	assertJSONKeys(t, "list attachment", attachments[0], attachmentKeys...)

	// Search, suggest and backlinks all serialize their documented fields.
	response = doJSONRequest(t, handler, http.MethodGet, "/api/search?q=contrato", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("search status = %d; body = %s", response.Code, response.Body.String())
	}
	searchResults := decodeJSONArray(t, response)
	if len(searchResults) == 0 {
		t.Fatal("search returned no results")
	}
	assertJSONKeys(t, "search result", searchResults[0], searchResultKeys...)

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/suggest?q=contrato", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("suggest status = %d; body = %s", response.Code, response.Body.String())
	}
	suggestions := decodeJSONArray(t, response)
	if len(suggestions) == 0 {
		t.Fatal("suggest returned no results")
	}
	assertJSONKeys(t, "suggestion", suggestions[0], "noteId", "title", "type")

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parentID+"/backlinks", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("backlinks status = %d; body = %s", response.Code, response.Body.String())
	}
	if items := decodeJSONArray(t, response); len(items) != 0 {
		t.Fatalf("backlinks initially = %#v, want empty", items)
	}

	// Outgoing links use the same serialized result shape as backlinks.
	response = doJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title": "Contrato com link", "type": "text",
		"document": map[string]any{
			"type": "doc",
			"content": []any{map[string]any{
				"type": "paragraph",
				"content": []any{map[string]any{
					"type": "text", "text": "Contrato Pai",
					"marks": []any{map[string]any{"type": "internalLink", "attrs": map[string]any{"noteId": parentID}}},
				}},
			}},
		},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create linked note status = %d; body = %s", response.Code, response.Body.String())
	}
	linkedID := decodeJSONObject(t, response)["id"].(string)
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+linkedID+"/links", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("outgoing links status = %d; body = %s", response.Code, response.Body.String())
	}
	outgoing := decodeJSONArray(t, response)
	if len(outgoing) != 1 || outgoing[0]["noteId"] != parentID {
		t.Fatalf("outgoing links = %#v, want parent %q", outgoing, parentID)
	}
	assertJSONKeys(t, "outgoing link", outgoing[0], searchResultKeys...)

	// Deleting a note is permanent and the old trash/restore endpoints are gone.
	response = doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+childID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+childID, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("deleted note status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
	for _, target := range []string{"/api/trash", "/api/notes/" + childID + "/restore"} {
		response = doJSONRequest(t, handler, http.MethodGet, target, nil)
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404; body = %s", target, response.Code, response.Body.String())
		}
	}

	// Standard error envelope and request ID correlation.
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/missing", nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing note status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
	envelope := decodeJSONObject(t, response)
	assertJSONKeys(t, "error envelope", envelope, "error")
	errorBody, ok := envelope["error"].(map[string]any)
	if !ok {
		t.Fatalf("error envelope body = %#v", envelope)
	}
	assertJSONKeys(t, "error body", errorBody, "code", "message", "requestId")
	if errorBody["code"] != "note_not_found" {
		t.Fatalf("error code = %v, want note_not_found", errorBody["code"])
	}
	if response.Header().Get("X-Error-Code") != "note_not_found" {
		t.Fatalf("X-Error-Code = %q", response.Header().Get("X-Error-Code"))
	}
	requestID := response.Header().Get("X-Request-ID")
	if requestID == "" || errorBody["requestId"] != requestID {
		t.Fatalf("request ID header=%q body=%v", requestID, errorBody["requestId"])
	}
}
