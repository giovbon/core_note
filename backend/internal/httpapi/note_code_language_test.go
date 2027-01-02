package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func doCodeLanguageJSONRequest(t *testing.T, handler http.Handler, method, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var body []byte
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		body = encoded
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestCodeLanguagePreferencePersistsPerNote(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "code-language.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	handler := New(db, fstest.MapFS{})

	created := doCodeLanguageJSONRequest(t, handler, http.MethodPost, "/api/notes", map[string]any{
		"title":    "script.js",
		"type":     "code",
		"content":  "const answer = 42;",
		"parentId": nil,
	})
	if created.Code != http.StatusCreated {
		t.Fatalf("create code note status = %d; body = %s", created.Code, created.Body.String())
	}
	var note Note
	if err := json.Unmarshal(created.Body.Bytes(), &note); err != nil {
		t.Fatalf("decode code note: %v", err)
	}

	saved := doCodeLanguageJSONRequest(t, handler, http.MethodPut, "/api/notes/"+note.ID+"/code-language", map[string]string{
		"language": "python",
	})
	if saved.Code != http.StatusOK {
		t.Fatalf("save code language status = %d; body = %s", saved.Code, saved.Body.String())
	}

	reloaded := doCodeLanguageJSONRequest(t, handler, http.MethodGet, "/api/notes/"+note.ID, nil)
	if reloaded.Code != http.StatusOK {
		t.Fatalf("reload code note status = %d; body = %s", reloaded.Code, reloaded.Body.String())
	}
	var persisted Note
	if err := json.Unmarshal(reloaded.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("decode reloaded note: %v", err)
	}
	if persisted.CodeLanguage != "python" {
		t.Fatalf("persisted language = %q, want python", persisted.CodeLanguage)
	}
	if persisted.Content != "const answer = 42;" {
		t.Fatalf("code content changed after setting language: %q", persisted.Content)
	}

	invalid := doCodeLanguageJSONRequest(t, handler, http.MethodPut, "/api/notes/"+note.ID+"/code-language", map[string]string{
		"language": "ruby",
	})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("unsupported language status = %d, want 400; body = %s", invalid.Code, invalid.Body.String())
	}

	textNote := createTestNote(t, handler, "Texto comum", nil)
	wrongType := doCodeLanguageJSONRequest(t, handler, http.MethodPut, "/api/notes/"+textNote.ID+"/code-language", map[string]string{
		"language": "python",
	})
	if wrongType.Code != http.StatusBadRequest {
		t.Fatalf("text note language status = %d, want 400; body = %s", wrongType.Code, wrongType.Body.String())
	}

	missing := doCodeLanguageJSONRequest(t, handler, http.MethodPut, "/api/notes/missing/code-language", map[string]string{
		"language": "python",
	})
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing note language status = %d, want 404; body = %s", missing.Code, missing.Body.String())
	}
}
