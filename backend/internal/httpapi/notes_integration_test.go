package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestNotesBranchesAndCycleProtection(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	static := fs.FS(fstestMapFS())
	handler := New(db, static)

	rootA := createTestNote(t, handler, "Alpha", nil)
	rootB := createTestNote(t, handler, "Beta", nil)
	child := createTestNote(t, handler, "Child", &rootA.ID)

	// The same note may be placed under a second parent without duplicating it.
	body, _ := json.Marshal(map[string]any{"parentId": rootB.ID, "childId": child.ID})
	request := httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated && response.Code != http.StatusOK {
		t.Fatalf("create second parent status = %d, body = %s", response.Code, response.Body.String())
	}

	// Child -> Alpha would close the existing Alpha -> Child path.
	body, _ = json.Marshal(map[string]any{"parentId": child.ID, "childId": rootA.ID})
	request = httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("cycle branch status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}
}

func createTestNote(t *testing.T, handler http.Handler, title string, parentID *string) Note {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"title": title, "type": "text", "content": "content for " + title, "parentId": parentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/notes", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create note %q status = %d; body = %s", title, response.Code, response.Body.String())
	}
	var note Note
	if err := json.Unmarshal(response.Body.Bytes(), &note); err != nil {
		t.Fatalf("decode created note: %v", err)
	}
	return note
}

// The API integration test does not serve frontend assets, but it supplies an
// empty FS to exercise the same handler construction used by the real app.
func fstestMapFS() fstest.MapFS {
	return fstest.MapFS{}
}

func TestDeleteBranchRemovesOnlyOneLocationAndCompactsOrder(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "delete-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	parentA := createTestNote(t, handler, "Parent A", nil)
	parentB := createTestNote(t, handler, "Parent B", nil)
	child := createTestNote(t, handler, "Shared child", &parentA.ID)
	sibling := createTestNote(t, handler, "Sibling", &parentA.ID)

	body, _ := json.Marshal(map[string]any{"parentId": parentB.ID, "childId": child.ID})
	request := httptest.NewRequest(http.MethodPost, "/api/branches", bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create second location status = %d; body = %s", response.Code, response.Body.String())
	}

	// A note with more than one branch is a clone and the tree marks every
	// location with isCloned so the UI only offers unlinking for clones.
	assertTreeItemCloned := func(parentID string, want bool) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/tree?parentId="+parentID, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("tree status = %d; body = %s", response.Code, response.Body.String())
		}
		var items []TreeItem
		if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.NoteID == child.ID {
				if item.IsCloned != want {
					t.Fatalf("isCloned for %s under %s = %v, want %v", child.ID, parentID, item.IsCloned, want)
				}
				return
			}
		}
		t.Fatalf("child %s not found under parent %s: %#v", child.ID, parentID, items)
	}
	assertTreeItemCloned(parentA.ID, true)
	assertTreeItemCloned(parentB.ID, true)

	var branchID string
	if err := db.QueryRow(`SELECT id FROM branches WHERE parent_id = ? AND child_id = ?`, parentA.ID, child.ID).Scan(&branchID); err != nil {
		t.Fatalf("find branch to remove: %v", err)
	}
	request = httptest.NewRequest(http.MethodDelete, "/api/branches/"+branchID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete branch status = %d; body = %s", response.Code, response.Body.String())
	}

	var remainingLocations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE child_id = ?`, child.ID).Scan(&remainingLocations); err != nil {
		t.Fatalf("count remaining locations: %v", err)
	}
	if remainingLocations != 1 {
		t.Fatalf("remaining locations = %d, want 1", remainingLocations)
	}
	var remainingParent string
	if err := db.QueryRow(`SELECT parent_id FROM branches WHERE child_id = ?`, child.ID).Scan(&remainingParent); err != nil {
		t.Fatalf("load remaining location: %v", err)
	}
	if remainingParent != parentB.ID {
		t.Fatalf("remaining parent = %q, want %q", remainingParent, parentB.ID)
	}
	assertTreeItemCloned(parentB.ID, false)

	var siblingPosition int64
	if err := db.QueryRow(`SELECT position FROM branches WHERE parent_id = ? AND child_id = ?`, parentA.ID, sibling.ID).Scan(&siblingPosition); err != nil {
		t.Fatalf("load sibling position: %v", err)
	}
	if siblingPosition != 0 {
		t.Fatalf("sibling position = %d, want 0 after compaction", siblingPosition)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/"+child.ID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("shared note status after unlink = %d; body = %s", response.Code, response.Body.String())
	}
}

func TestDeleteBranchRejectsLastLocation(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "last-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Keep me reachable", nil)

	var branchID string
	if err := db.QueryRow(`SELECT id FROM branches WHERE child_id = ?`, note.ID).Scan(&branchID); err != nil {
		t.Fatalf("find note branch: %v", err)
	}
	request := httptest.NewRequest(http.MethodDelete, "/api/branches/"+branchID, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("delete last branch status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}

	var locations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE child_id = ?`, note.ID).Scan(&locations); err != nil {
		t.Fatalf("count note locations: %v", err)
	}
	if locations != 1 {
		t.Fatalf("locations after rejected unlink = %d, want 1", locations)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("note should remain accessible, got status %d", response.Code)
	}
}

func TestDeleteNotePermanentlyRemovesRelatedData(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "permanent-delete.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)

	parent := createTestNote(t, handler, "Excluir para sempre", nil)
	child := createTestNote(t, handler, "Filha preservada", &parent.ID)
	createInheritedTestAttribute(t, handler, parent.ID, "label", "status", "draft", false)
	if response := doJSONRequest(t, handler, http.MethodPut, "/api/notes/"+parent.ID+"/view", map[string]string{"view": "list"}); response.Code != http.StatusOK {
		t.Fatalf("set view status = %d; body = %s", response.Code, response.Body.String())
	}
	uploaded := uploadAttachmentForTest(t, handler, parent.ID, "anexo.txt", []byte("conteudo permanente"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	blobPath := blobStoragePath(blobDir, attachment.SHA256)

	response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+parent.ID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete note status = %d; body = %s", response.Code, response.Body.String())
	}

	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+parent.ID, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("deleted note status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+parent.ID, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
	for _, target := range []string{"/api/trash", "/api/notes/" + parent.ID + "/restore"} {
		response = doJSONRequest(t, handler, http.MethodGet, target, nil)
		if target == "/api/notes/"+parent.ID+"/restore" {
			response = doJSONRequest(t, handler, http.MethodPost, target, nil)
		}
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404; body = %s", target, response.Code, response.Body.String())
		}
	}
	for _, table := range []string{"notes", "attributes", "note_attachments", "blobs", "note_views"} {
		column := "note_id"
		if table == "notes" {
			column = "id"
		}
		if table == "blobs" {
			column = "sha256"
		}
		value := parent.ID
		if table == "blobs" {
			value = attachment.SHA256
		}
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE "+column+" = ?", value).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s rows after permanent delete = %d, want 0", table, count)
		}
	}
	var branches int
	if err := db.QueryRow(`SELECT COUNT(*) FROM branches WHERE parent_id = ? OR child_id = ?`, parent.ID, parent.ID).Scan(&branches); err != nil {
		t.Fatal(err)
	}
	if branches != 0 {
		t.Fatalf("branches referencing deleted note = %d, want 0", branches)
	}
	var ftsMatches int
	if err := db.QueryRow(`SELECT COUNT(*) FROM notes_fts WHERE note_id = ?`, parent.ID).Scan(&ftsMatches); err != nil {
		t.Fatal(err)
	}
	if ftsMatches != 0 {
		t.Fatalf("FTS rows for deleted note = %d, want 0", ftsMatches)
	}
	if _, err := os.Stat(blobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blob file after permanent delete: err = %v, want not exist", err)
	}

	// The child note survives and is promoted to the root when its only
	// parent branch is removed with the deleted note.
	response = doJSONRequest(t, handler, http.MethodGet, "/api/tree", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tree status = %d; body = %s", response.Code, response.Body.String())
	}
	var roots []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &roots); err != nil {
		t.Fatal(err)
	}
	foundChild := false
	for _, item := range roots {
		if item.NoteID == child.ID {
			foundChild = true
		}
		if item.NoteID == parent.ID {
			t.Fatalf("deleted note still present in tree: %#v", item)
		}
	}
	if !foundChild {
		t.Fatalf("child note was not promoted to root: %#v", roots)
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/search?q=permanente", nil)
	if response.Code != http.StatusOK || len(decodeJSONArray(t, response)) != 0 {
		t.Fatalf("search after permanent delete = %d %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/notes/suggest?q=Excluir", nil)
	if response.Code != http.StatusOK || len(decodeJSONArray(t, response)) != 0 {
		t.Fatalf("suggest after permanent delete = %d %s", response.Code, response.Body.String())
	}
}

func TestDeleteNoteKeepsSharedBlobUntilLastReference(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "shared-blob.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)
	first := createTestNote(t, handler, "First", nil)
	second := createTestNote(t, handler, "Second", nil)
	content := []byte("shared blob content")
	for _, note := range []Note{first, second} {
		response := uploadAttachmentForTest(t, handler, note.ID, "shared.txt", content)
		if response.Code != http.StatusCreated {
			t.Fatalf("upload to %s status = %d; body = %s", note.Title, response.Code, response.Body.String())
		}
	}
	var attachment Attachment
	if err := json.Unmarshal(uploadAttachmentForTest(t, handler, first.ID, "duplicate.txt", content).Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	blobPath := blobStoragePath(blobDir, attachment.SHA256)

	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+first.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete first status = %d; body = %s", response.Code, response.Body.String())
	}
	var blobCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, attachment.SHA256).Scan(&blobCount); err != nil {
		t.Fatal(err)
	}
	if blobCount != 1 {
		t.Fatalf("shared blob rows after first delete = %d, want 1", blobCount)
	}
	if _, err := os.Stat(blobPath); err != nil {
		t.Fatalf("shared blob file after first delete: %v", err)
	}
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+second.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete second status = %d; body = %s", response.Code, response.Body.String())
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, attachment.SHA256).Scan(&blobCount); err != nil {
		t.Fatal(err)
	}
	if blobCount != 0 {
		t.Fatalf("blob rows after last delete = %d, want 0", blobCount)
	}
	if _, err := os.Stat(blobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blob file after last delete: err = %v, want not exist", err)
	}
}

func TestUpdateNotePersistsTitleAndContent(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "update-note.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Before", nil)

	body, err := json.Marshal(map[string]string{
		"title":   "After",
		"content": "This content must persist.",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("update status = %d; body = %s", response.Code, response.Body.String())
	}

	var updated Note
	if err := json.Unmarshal(response.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated note: %v", err)
	}
	if updated.Title != "After" || updated.Content != "This content must persist." {
		t.Fatalf("updated note = %#v; title/content were not persisted", updated)
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	if getResponse.Code != http.StatusOK {
		t.Fatalf("get after update status = %d; body = %s", getResponse.Code, getResponse.Body.String())
	}
	var loaded Note
	if err := json.Unmarshal(getResponse.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode loaded note: %v", err)
	}
	if loaded.Title != "After" || loaded.Content != "This content must persist." {
		t.Fatalf("reloaded note = %#v; persisted values differ", loaded)
	}
}

func TestUpdateNoteRejectsStaleVersion(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "note-version.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	note := createTestNote(t, handler, "Original", nil)

	sendUpdate := func(title, content, expected string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{
			"title": title, "content": content, "expectedUpdatedAt": expected,
		})
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPatch, "/api/notes/"+note.ID, bytes.NewReader(body))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	first := sendUpdate("First version", "First content", note.UpdatedAt)
	if first.Code != http.StatusOK {
		t.Fatalf("first update status = %d; body = %s", first.Code, first.Body.String())
	}
	var updated Note
	if err := json.Unmarshal(first.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode first update: %v", err)
	}
	if updated.UpdatedAt == note.UpdatedAt {
		t.Fatal("successful update must advance updatedAt so stale versions can be detected")
	}

	stale := sendUpdate("Stale overwrite", "This must not replace the first version", note.UpdatedAt)
	if stale.Code != http.StatusConflict {
		t.Fatalf("stale update status = %d, want %d; body = %s", stale.Code, http.StatusConflict, stale.Body.String())
	}

	getRequest := httptest.NewRequest(http.MethodGet, "/api/notes/"+note.ID, nil)
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, getRequest)
	var persisted Note
	if getResponse.Code != http.StatusOK {
		t.Fatalf("get after conflict status = %d; body = %s", getResponse.Code, getResponse.Body.String())
	}
	if err := json.Unmarshal(getResponse.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("decode persisted note: %v", err)
	}
	if persisted.Title != "First version" || persisted.Content != "First content" {
		t.Fatalf("stale update overwrote saved data: %#v", persisted)
	}

	retry := sendUpdate("Resolved version", "Explicitly saved after refreshing the version", updated.UpdatedAt)
	if retry.Code != http.StatusOK {
		t.Fatalf("update using current version status = %d; body = %s", retry.Code, retry.Body.String())
	}
}

func TestUpdateBranchMovesAndReordersWithoutCycles(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "move-branch.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	handler := New(db, fstest.MapFS{})
	parentA := createTestNote(t, handler, "Parent A", nil)
	parentB := createTestNote(t, handler, "Parent B", nil)
	child := createTestNote(t, handler, "Child", &parentA.ID)
	createTestNote(t, handler, "Existing child", &parentB.ID)

	var branchID string
	if err := db.QueryRow(
		`SELECT id FROM branches WHERE parent_id = ? AND child_id = ?`,
		parentA.ID, child.ID,
	).Scan(&branchID); err != nil {
		t.Fatalf("find child branch: %v", err)
	}

	body, err := json.Marshal(map[string]any{"parentId": parentB.ID, "position": 0})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPatch, "/api/branches/"+branchID, bytes.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("move branch status = %d; body = %s", response.Code, response.Body.String())
	}

	var movedParent string
	var movedPosition int64
	if err := db.QueryRow(`SELECT parent_id, position FROM branches WHERE id = ?`, branchID).Scan(&movedParent, &movedPosition); err != nil {
		t.Fatalf("load moved branch: %v", err)
	}
	if movedParent != parentB.ID || movedPosition != 0 {
		t.Fatalf("moved branch parent/position = %q/%d, want %q/0", movedParent, movedPosition, parentB.ID)
	}

	// Moving Parent B under Child would close Parent B -> Child -> Parent B.
	var parentBRootBranch string
	if err := db.QueryRow(
		`SELECT id FROM branches WHERE parent_id IS NULL AND child_id = ?`,
		parentB.ID,
	).Scan(&parentBRootBranch); err != nil {
		t.Fatalf("find root branch for Parent B: %v", err)
	}
	body, _ = json.Marshal(map[string]any{"parentId": child.ID, "position": 0})
	request = httptest.NewRequest(http.MethodPatch, "/api/branches/"+parentBRootBranch, bytes.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("cycle move status = %d, want %d; body = %s", response.Code, http.StatusConflict, response.Body.String())
	}
}
