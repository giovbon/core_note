package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestAttributeUpdateAndUniqueness(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "attribute-update.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, nil)
	note := createTestNote(t, handler, "Tag note", nil)

	first := createInheritedTestAttribute(t, handler, note.ID, "Tags", "Go", false)
	second := createInheritedTestAttribute(t, handler, note.ID, "status", "draft", false)
	if first.Position != 0 || second.Position != 1 {
		t.Fatalf("created positions = %d/%d, want 0/1", first.Position, second.Position)
	}

	response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+note.ID+"/attributes", map[string]any{
		"name": " tags ", "value": "go",
	})
	if response.Code != http.StatusConflict {
		t.Fatalf("duplicate attribute status = %d, want 409; body = %s", response.Code, response.Body.String())
	}
	if code := decodeJSONObject(t, response)["error"].(map[string]any)["code"]; code != "attribute_exists" {
		t.Fatalf("duplicate attribute error code = %v, want attribute_exists", code)
	}

	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+second.ID, map[string]any{
		"name": "state", "value": "review", "isInheritable": true, "position": 5,
	})
	if response.Code != http.StatusOK {
		t.Fatalf("update attribute status = %d; body = %s", response.Code, response.Body.String())
	}
	var updated Attribute
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated attribute: %v", err)
	}
	if updated.Name != "state" || updated.Value != "review" || !updated.IsInheritable || updated.Position != 5 {
		t.Fatalf("updated attribute = %#v", updated)
	}

	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+second.ID, map[string]any{
		"name": "tags", "value": "GO",
	})
	if response.Code != http.StatusConflict {
		t.Fatalf("conflicting attribute update status = %d, want 409; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+second.ID, map[string]any{
		"name": "   ",
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("empty attribute name update status = %d, want 400; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/missing", map[string]any{
		"value": "x",
	})
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing attribute update status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/attributes/"+second.ID, map[string]any{})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("empty attribute patch status = %d, want 400; body = %s", response.Code, response.Body.String())
	}
}
