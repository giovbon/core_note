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
    if err != nil { t.Fatal(err) }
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
