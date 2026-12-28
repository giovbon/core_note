package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestTaskMarkerSettingsDefaultsAndValidation(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "tasks-settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))

	response := doJSONRequest(t, handler, http.MethodGet, "/api/settings", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("get settings status = %d; body = %s", response.Code, response.Body.String())
	}
	var settings appSettings
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.TaskMarkers, []string{"TODO"}) {
		t.Fatalf("default task markers = %#v, want [TODO]", settings.TaskMarkers)
	}

	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16,
		"taskMarkers":      []string{"todo", " FIXME ", "TODO", "revisar-1"},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("save task markers status = %d; body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	want := []string{"TODO", "FIXME", "REVISAR-1"}
	if !slices.Equal(settings.TaskMarkers, want) {
		t.Fatalf("saved task markers = %#v, want %#v", settings.TaskMarkers, want)
	}

	// Partial updates must preserve the saved marker list.
	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{"maxAttachmentMiB": 8})
	if response.Code != http.StatusOK {
		t.Fatalf("partial settings update status = %d; body = %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.TaskMarkers, want) {
		t.Fatalf("task markers after partial update = %#v, want %#v", settings.TaskMarkers, want)
	}

	for _, invalid := range []map[string]any{
		{"maxAttachmentMiB": 16, "taskMarkers": []string{""}},
		{"maxAttachmentMiB": 16, "taskMarkers": []string{"TODO:now"}},
		{"maxAttachmentMiB": 16, "taskMarkers": []string{"duas palavras"}},
		{"maxAttachmentMiB": 16, "taskMarkers": []string{"123456789012345678901234567890123"}},
	} {
		response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", invalid)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid markers %#v status = %d, want 400; body = %s", invalid, response.Code, response.Body.String())
		}
	}
}

func TestTasksFindsConfiguredMarkerOccurrencesInActiveTextNotes(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "tasks.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(root, "blobs"))

	create := func(payload map[string]any) string {
		t.Helper()
		response := doJSONRequest(t, handler, http.MethodPost, "/api/notes", payload)
		if response.Code != http.StatusCreated {
			t.Fatalf("create note status = %d; body = %s", response.Code, response.Body.String())
		}
		return decodeJSONObject(t, response)["id"].(string)
	}

	textID := create(map[string]any{
		"title": "Planejamento", "type": "text",
		"content": "Primeira linha\nTODO: comprar pão\nOutra linha com TODO: segundo item\nSUBTODO: ignorar\ntodo: minúsculo",
	})
	codeID := create(map[string]any{
		"title": "Snippet", "type": "code",
		"content": "// TODO: refatorar\nconst value = 1",
	})
	drawingID := create(map[string]any{
		"title": "Desenho", "type": "drawing",
		"content": `{"elements":[{"text":"TODO: dentro do desenho"}]}`,
	})
	deletedID := create(map[string]any{
		"title": "Excluída", "type": "text",
		"content": "TODO: não deve aparecer",
	})
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+deletedID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", response.Code, response.Body.String())
	}
	richID := create(map[string]any{
		"title": "Rica", "type": "text",
		"document": map[string]any{
			"type": "doc",
			"content": []any{map[string]any{
				"type":    "paragraph",
				"content": []any{map[string]any{"type": "text", "text": "TODO: tarefa rica"}},
			}},
		},
	})

	response := doJSONRequest(t, handler, http.MethodGet, "/api/tasks", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tasks status = %d; body = %s", response.Code, response.Body.String())
	}
	var items []TaskItem
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode tasks: %v", err)
	}
	rawItems := decodeJSONArray(t, response)
	if len(rawItems) == 0 {
		t.Fatal("tasks response is empty")
	}
	assertJSONKeys(t, "task item", rawItems[0], "noteId", "noteTitle", "noteType", "marker", "occurrence", "excerpt", "updatedAt")
	byNote := make(map[string][]TaskItem)
	for _, item := range items {
		byNote[item.NoteID] = append(byNote[item.NoteID], item)
	}
	if len(byNote[drawingID]) != 0 || len(byNote[deletedID]) != 0 {
		t.Fatalf("tasks included drawing/deleted notes: %#v", byNote)
	}
	if got := byNote[textID]; len(got) != 2 {
		t.Fatalf("text note tasks = %#v, want 2 occurrences", got)
	} else {
		if got[0].Occurrence != 0 || got[1].Occurrence != 1 || got[0].Marker != "TODO" {
			t.Fatalf("text note task occurrences = %#v", got)
		}
		if got[0].Excerpt != "TODO: comprar pão" || got[1].Excerpt != "Outra linha com TODO: segundo item" {
			t.Fatalf("text note excerpts = %#v", got)
		}
		if got[0].NoteTitle != "Planejamento" || got[0].NoteType != "text" {
			t.Fatalf("task metadata = %#v", got[0])
		}
	}
	if got := byNote[codeID]; len(got) != 1 || got[0].Excerpt != "// TODO: refatorar" {
		t.Fatalf("code note tasks = %#v", got)
	}
	if got := byNote[richID]; len(got) != 1 || got[0].Excerpt != "TODO: tarefa rica" {
		t.Fatalf("rich note tasks = %#v", got)
	}

	// Custom markers take effect immediately and are also normalized.
	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16,
		"taskMarkers":      []string{"TODO", "fixme"},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("save markers status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodPatch, "/api/notes/"+textID, map[string]any{
		"content":           "TODO: primeiro\nFIXME: corrigir",
		"expectedUpdatedAt": decodeJSONObject(t, doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+textID, nil))["updatedAt"],
	})
	if response.Code != http.StatusOK {
		t.Fatalf("update note status = %d; body = %s", response.Code, response.Body.String())
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/tasks", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tasks status = %d; body = %s", response.Code, response.Body.String())
	}
	items = nil
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	markers := make([]string, 0)
	for _, item := range items {
		if item.NoteID == textID {
			markers = append(markers, item.Marker)
		}
	}
	if !slices.Equal(markers, []string{"TODO", "FIXME"}) {
		t.Fatalf("custom marker results for note = %#v, want [TODO FIXME]", markers)
	}

	// Emptying the marker list disables task scanning without error.
	response = doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16,
		"taskMarkers":      []string{},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("clear markers status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/tasks", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tasks status = %d; body = %s", response.Code, response.Body.String())
	}
	if body := decodeJSONArray(t, response); len(body) != 0 {
		t.Fatalf("tasks with no markers = %#v, want empty", body)
	}
}
