package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/semantic"
)

func TestSemanticWorkerIdleSettingsDefaultsAndPersistence(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := NewWithBlobDir(db, nil, filepath.Join(t.TempDir(), "blobs"))

	call := func(method, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, "/api/settings", bytes.NewBufferString(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	read := func() appSettings {
		t.Helper()
		recorder := call(http.MethodGet, "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("GET settings: %d %s", recorder.Code, recorder.Body.String())
		}
		var settings appSettings
		if err := json.Unmarshal(recorder.Body.Bytes(), &settings); err != nil {
			t.Fatal(err)
		}
		return settings
	}

	defaults := read()
	if defaults.MaxAttachmentMiB != 16 || defaults.MaxRelatedNotes != 6 || defaults.RelatedScoreFloorPercent != 30 || defaults.TextNoteFontSize != 16 || !defaults.UnloadSemanticWorkerWhenIdle {
		t.Fatalf("default settings = %#v, want 16 MiB, 6 related notes, 30%% absolute similarity floor, 16 px note text and idle unload enabled", defaults)
	}

	// Older clients that only send maxAttachmentMiB must keep the default.
	recorder := call(http.MethodPut, `{"maxAttachmentMiB":8}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save attachment limit: %d %s", recorder.Code, recorder.Body.String())
	}
	saved := read()
	if saved.MaxAttachmentMiB != 8 || saved.MaxRelatedNotes != 6 || saved.TextNoteFontSize != 16 || !saved.UnloadSemanticWorkerWhenIdle {
		t.Fatalf("partial update changed other defaults: %#v", saved)
	}

	recorder = call(http.MethodPut, `{"maxAttachmentMiB":8,"maxRelatedNotes":12}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save related notes limit: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := read().MaxRelatedNotes; got != 12 {
		t.Fatalf("related notes limit = %d, want 12", got)
	}
	recorder = call(http.MethodPut, `{"maxAttachmentMiB":8,"relatedScoreFloorPercent":45}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save absolute similarity floor: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := read().RelatedScoreFloorPercent; got != 45 {
		t.Fatalf("absolute similarity floor = %d, want 45", got)
	}
	for _, invalid := range []string{
		`{"maxAttachmentMiB":8,"relatedScoreFloorPercent":-1}`,
		`{"maxAttachmentMiB":8,"relatedScoreFloorPercent":101}`,
		`{"maxAttachmentMiB":8,"relatedScoreFloorPercent":45.5}`,
	} {
		if recorder = call(http.MethodPut, invalid); recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid absolute similarity floor %s: %d", invalid, recorder.Code)
		}
	}
	for _, invalid := range []string{`{"maxAttachmentMiB":8,"maxRelatedNotes":2}`, `{"maxAttachmentMiB":8,"maxRelatedNotes":16}`} {
		if recorder = call(http.MethodPut, invalid); recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid related notes setting %s: %d", invalid, recorder.Code)
		}
	}

	recorder = call(http.MethodPut, `{"maxAttachmentMiB":8,"textNoteFontSize":20}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save text note font size: %d %s", recorder.Code, recorder.Body.String())
	}
	if got := read().TextNoteFontSize; got != 20 {
		t.Fatalf("text note font size = %d, want 20", got)
	}
	for _, invalid := range []string{`{"maxAttachmentMiB":8,"textNoteFontSize":11}`, `{"maxAttachmentMiB":8,"textNoteFontSize":29}`, `{"maxAttachmentMiB":8,"textNoteFontSize":16.5}`} {
		if recorder = call(http.MethodPut, invalid); recorder.Code != http.StatusBadRequest {
			t.Fatalf("invalid text note font size setting %s: %d", invalid, recorder.Code)
		}
	}

	recorder = call(http.MethodPut, `{"maxAttachmentMiB":8,"unloadSemanticWorkerWhenIdle":false}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("disable idle unload: %d %s", recorder.Code, recorder.Body.String())
	}
	disabled := read()
	if disabled.MaxAttachmentMiB != 8 || disabled.UnloadSemanticWorkerWhenIdle {
		t.Fatalf("disabled settings = %#v", disabled)
	}

	// A later partial update must preserve the explicit false value.
	recorder = call(http.MethodPut, `{"maxAttachmentMiB":9}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save after disabling idle unload: %d %s", recorder.Code, recorder.Body.String())
	}
	after := read()
	if after.MaxAttachmentMiB != 9 || after.TextNoteFontSize != 20 || after.UnloadSemanticWorkerWhenIdle {
		t.Fatalf("settings lost values after partial update: %#v", after)
	}
	var stored int
	if err := db.QueryRow(`SELECT value FROM app_settings WHERE key = ?`, semantic.SettingUnloadWorkerWhenIdle).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("stored idle unload flag = %d, want 0", stored)
	}

	if recorder = call(http.MethodPut, `{}`); recorder.Code != http.StatusBadRequest {
		t.Fatalf("missing attachment limit status = %d, want 400", recorder.Code)
	}
}
