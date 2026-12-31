package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
)

func limboItems(t *testing.T, handler http.Handler, parentID string) []TreeItem {
	t.Helper()
	target := "/api/limbo"
	if parentID != "" {
		target += "?parentId=" + parentID
	}
	response := doJSONRequest(t, handler, http.MethodGet, target, nil)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d; body = %s", target, response.Code, response.Body.String())
	}
	var items []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode Limbo items: %v", err)
	}
	return items
}

func TestDeleteNoteMovesSubtreeToLimboAndRestoresHierarchy(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "limbo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)

	root := createTestNote(t, handler, "Raiz excluída", nil)
	child := createTestNote(t, handler, "Filha excluída", &root.ID)
	grandchild := createTestNote(t, handler, "Neta excluída", &child.ID)
	sibling := createTestNote(t, handler, "Irmã ativa", nil)

	response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+root.ID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d; body = %s", response.Code, response.Body.String())
	}
	for _, id := range []string{root.ID, child.ID, grandchild.ID} {
		if response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+id, nil); response.Code != http.StatusNotFound {
			t.Fatalf("deleted note %s status = %d, want 404", id, response.Code)
		}
	}
	active := doJSONRequest(t, handler, http.MethodGet, "/api/tree", nil)
	var activeRoots []TreeItem
	if err := json.Unmarshal(active.Body.Bytes(), &activeRoots); err != nil {
		t.Fatal(err)
	}
	if len(activeRoots) != 1 || activeRoots[0].NoteID != sibling.ID {
		t.Fatalf("active roots = %#v, want only sibling %s", activeRoots, sibling.ID)
	}

	limboRoots := limboItems(t, handler, "")
	if len(limboRoots) != 1 || limboRoots[0].NoteID != root.ID || !limboRoots[0].HasChildren || limboRoots[0].DeletedAt == "" {
		t.Fatalf("Limbo roots = %#v, want deleted root with children and timestamp", limboRoots)
	}
	limboChildren := limboItems(t, handler, root.ID)
	if len(limboChildren) != 1 || limboChildren[0].NoteID != child.ID || !limboChildren[0].HasChildren {
		t.Fatalf("Limbo children = %#v, want deleted child", limboChildren)
	}
	limboGrandchildren := limboItems(t, handler, child.ID)
	if len(limboGrandchildren) != 1 || limboGrandchildren[0].NoteID != grandchild.ID {
		t.Fatalf("Limbo grandchildren = %#v, want deleted grandchild", limboGrandchildren)
	}

	// Restoring the root alone keeps descendants in the Limbo.
	restoreRoot := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+root.ID+"/restore", map[string]any{})
	if restoreRoot.Code != http.StatusOK {
		t.Fatalf("restore root status = %d; body = %s", restoreRoot.Code, restoreRoot.Body.String())
	}
	if response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+root.ID, nil); response.Code != http.StatusOK {
		t.Fatalf("restored root status = %d; body = %s", response.Code, response.Body.String())
	}
	if response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+child.ID, nil); response.Code != http.StatusNotFound {
		t.Fatalf("child should remain deleted after restoring only root: %d", response.Code)
	}

	// Restoring the child with its hierarchy brings the child and grandchild
	// back under the restored root.
	restoreChild := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+child.ID+"/restore", map[string]any{"includeDescendants": true})
	if restoreChild.Code != http.StatusOK {
		t.Fatalf("restore hierarchy status = %d; body = %s", restoreChild.Code, restoreChild.Body.String())
	}
	for _, id := range []string{child.ID, grandchild.ID} {
		if response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+id, nil); response.Code != http.StatusOK {
			t.Fatalf("restored note %s status = %d; body = %s", id, response.Code, response.Body.String())
		}
	}
	children := doJSONRequest(t, handler, http.MethodGet, "/api/tree?parentId="+root.ID, nil)
	var restoredChildren []TreeItem
	if err := json.Unmarshal(children.Body.Bytes(), &restoredChildren); err != nil {
		t.Fatal(err)
	}
	if len(restoredChildren) != 1 || restoredChildren[0].NoteID != child.ID {
		t.Fatalf("restored children under root = %#v, want %s", restoredChildren, child.ID)
	}
	if items := limboItems(t, handler, ""); len(items) != 0 {
		t.Fatalf("Limbo roots after restoring all = %#v, want empty", items)
	}
}

func TestRestoreNoteDetachedFromDeletedParentBecomesVisibleAtRoot(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "limbo-detach.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	parent := createTestNote(t, handler, "Pai", nil)
	child := createTestNote(t, handler, "Filha", &parent.ID)
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+parent.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d; body = %s", response.Code, response.Body.String())
	}
	if response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+child.ID+"/restore", nil); response.Code != http.StatusOK {
		t.Fatalf("restore child status = %d; body = %s", response.Code, response.Body.String())
	}
	response := doJSONRequest(t, handler, http.MethodGet, "/api/tree", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("tree status = %d; body = %s", response.Code, response.Body.String())
	}
	var roots []TreeItem
	if err := json.Unmarshal(response.Body.Bytes(), &roots); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range roots {
		if item.NoteID == child.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("restored child was not promoted to root: %#v", roots)
	}
	if items := limboItems(t, handler, ""); len(items) != 1 || items[0].NoteID != parent.ID {
		t.Fatalf("Limbo should still contain the parent only: %#v", items)
	}
}

func TestLimboRetentionSettingAndExpiredPermanentDeletion(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "limbo-expiry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)

	response := doJSONRequest(t, handler, http.MethodGet, "/api/settings", nil)
	var settings appSettings
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &settings) != nil {
		t.Fatalf("settings load = %d %s", response.Code, response.Body.String())
	}
	if settings.LimboRetentionDays != 7 {
		t.Fatalf("default limboRetentionDays = %d, want 7", settings.LimboRetentionDays)
	}
	for _, invalid := range []any{0, -1, 3651} {
		if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
			"maxAttachmentMiB": 16, "limboRetentionDays": invalid,
		}); response.Code != http.StatusBadRequest {
			t.Fatalf("invalid retention %v status = %d, want 400; body = %s", invalid, response.Code, response.Body.String())
		}
	}
	if response := doJSONRequest(t, handler, http.MethodPut, "/api/settings", map[string]any{
		"maxAttachmentMiB": 16, "limboRetentionDays": 1,
	}); response.Code != http.StatusOK {
		t.Fatalf("save retention status = %d; body = %s", response.Code, response.Body.String())
	}
	response = doJSONRequest(t, handler, http.MethodGet, "/api/settings", nil)
	if err := json.Unmarshal(response.Body.Bytes(), &settings); err != nil || settings.LimboRetentionDays != 1 {
		t.Fatalf("saved settings = %s, err = %v", response.Body.String(), err)
	}

	parent := createTestNote(t, handler, "Expira", nil)
	child := createTestNote(t, handler, "Expira filha", &parent.ID)
	uploaded := uploadAttachmentForTest(t, handler, parent.ID, "limbo.txt", []byte("conteudo no limbo"))
	if uploaded.Code != http.StatusCreated {
		t.Fatalf("upload status = %d; body = %s", uploaded.Code, uploaded.Body.String())
	}
	var attachment Attachment
	if err := json.Unmarshal(uploaded.Body.Bytes(), &attachment); err != nil {
		t.Fatal(err)
	}
	blobPath := blobStoragePath(blobDir, attachment.SHA256)
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+parent.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d; body = %s", response.Code, response.Body.String())
	}

	old := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339Nano)
	if _, err := db.Exec(`UPDATE notes SET deleted_at = ? WHERE id IN (?, ?)`, old, parent.ID, child.ID); err != nil {
		t.Fatal(err)
	}
	if items := limboItems(t, handler, ""); len(items) != 0 {
		t.Fatalf("expired notes still present in Limbo: %#v", items)
	}
	for _, id := range []string{parent.ID, child.ID} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM notes WHERE id = ?`, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("expired note %s still in database", id)
		}
	}
	var blobRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, attachment.SHA256).Scan(&blobRows); err != nil {
		t.Fatal(err)
	}
	if blobRows != 0 {
		t.Fatalf("expired blob metadata count = %d, want 0", blobRows)
	}
	if _, err := os.Stat(blobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired blob file err = %v, want not exist", err)
	}
	if response := doJSONRequest(t, handler, http.MethodPost, "/api/notes/"+parent.ID+"/restore", map[string]any{}); response.Code != http.StatusNotFound {
		t.Fatalf("restore expired note status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
}


func TestPermanentlyDeleteLimboNoteDeletesSubtreeAndOnlyOrphanedBlobs(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(filepath.Join(root, "limbo-permanent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blobDir := filepath.Join(root, "blobs")
	handler := NewWithBlobDir(db, nil, blobDir)

	parent := createTestNote(t, handler, "Pasta capturada", nil)
	child := createTestNote(t, handler, "Texto capturado", &parent.ID)
	grandchild := createTestNote(t, handler, "Imagem capturada", &child.ID)
	sibling := createTestNote(t, handler, "Nota preservada", nil)

	uniqueUpload := uploadAttachmentForTest(t, handler, parent.ID, "somente-da-pasta.txt", []byte("blob exclusivo"))
	if uniqueUpload.Code != http.StatusCreated {
		t.Fatalf("unique upload status = %d; body = %s", uniqueUpload.Code, uniqueUpload.Body.String())
	}
	var unique Attachment
	if err := json.Unmarshal(uniqueUpload.Body.Bytes(), &unique); err != nil {
		t.Fatal(err)
	}

	parentSharedUpload := uploadAttachmentForTest(t, handler, parent.ID, "compartilhado-a.txt", []byte("blob compartilhado"))
	siblingSharedUpload := uploadAttachmentForTest(t, handler, sibling.ID, "compartilhado-b.txt", []byte("blob compartilhado"))
	if parentSharedUpload.Code != http.StatusCreated || siblingSharedUpload.Code != http.StatusCreated {
		t.Fatalf("shared uploads failed: parent=%d sibling=%d", parentSharedUpload.Code, siblingSharedUpload.Code)
	}
	var parentShared, siblingShared Attachment
	if err := json.Unmarshal(parentSharedUpload.Body.Bytes(), &parentShared); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(siblingSharedUpload.Body.Bytes(), &siblingShared); err != nil {
		t.Fatal(err)
	}
	if parentShared.SHA256 != siblingShared.SHA256 {
		t.Fatalf("same content produced different blob hashes: %s != %s", parentShared.SHA256, siblingShared.SHA256)
	}

	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/notes/"+parent.ID, nil); response.Code != http.StatusNoContent {
		t.Fatalf("move subtree to Limbo status = %d; body = %s", response.Code, response.Body.String())
	}

	response := doJSONRequest(t, handler, http.MethodDelete, "/api/limbo/"+parent.ID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("permanent deletion status = %d; body = %s", response.Code, response.Body.String())
	}

	for _, noteID := range []string{parent.ID, child.ID, grandchild.ID} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM notes WHERE id = ?`, noteID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("note %s still exists after permanent deletion", noteID)
		}
	}
	if response := doJSONRequest(t, handler, http.MethodGet, "/api/notes/"+sibling.ID, nil); response.Code != http.StatusOK {
		t.Fatalf("unrelated sibling status = %d; body = %s", response.Code, response.Body.String())
	}
	if roots := limboItems(t, handler, ""); len(roots) != 0 {
		t.Fatalf("Limbo still contains deleted subtree: %#v", roots)
	}

	uniqueBlobPath := blobStoragePath(blobDir, unique.SHA256)
	if _, err := os.Stat(uniqueBlobPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unique blob file err = %v, want not exist", err)
	}
	var uniqueBlobRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE sha256 = ?`, unique.SHA256).Scan(&uniqueBlobRows); err != nil {
		t.Fatal(err)
	}
	if uniqueBlobRows != 0 {
		t.Fatalf("orphan blob metadata count = %d, want 0", uniqueBlobRows)
	}

	sharedBlobPath := blobStoragePath(blobDir, siblingShared.SHA256)
	if _, err := os.Stat(sharedBlobPath); err != nil {
		t.Fatalf("shared blob should remain available to the sibling: %v", err)
	}
	var sharedReferences int
	if err := db.QueryRow(`SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, siblingShared.SHA256).Scan(&sharedReferences); err != nil {
		t.Fatal(err)
	}
	if sharedReferences != 1 {
		t.Fatalf("shared blob references = %d, want 1", sharedReferences)
	}

	// A hard-delete request must not turn an active note into a permanent delete.
	if response := doJSONRequest(t, handler, http.MethodDelete, "/api/limbo/"+sibling.ID, nil); response.Code != http.StatusNotFound {
		t.Fatalf("active note permanent deletion status = %d, want 404; body = %s", response.Code, response.Body.String())
	}
}
