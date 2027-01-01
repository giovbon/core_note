package httpapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"example.com/notes-core/backend/internal/database"
)

func TestYouTubeVideoProgressPersistsPerBlock(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "youtube-progress.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := New(db, nil)
	note := createTestNote(t, handler, "Vídeo", nil)
	blockID := "0123456789abcdef0123456789abcdef"
	videoID := "dQw4w9WgXcQ"
	path := "/api/notes/" + note.ID + "/videos/" + blockID + "/progress?videoId=" + videoID

	read := func() youtubeVideoProgress {
		t.Helper()
		response := doJSONRequest(t, handler, http.MethodGet, path, nil)
		if response.Code != http.StatusOK {
			t.Fatalf("GET progress status = %d; body = %s", response.Code, response.Body.String())
		}
		var progress youtubeVideoProgress
		if err := json.Unmarshal(response.Body.Bytes(), &progress); err != nil {
			t.Fatalf("decode progress: %v", err)
		}
		return progress
	}

	initial := read()
	if initial.VideoID != videoID || initial.PositionSeconds != 0 || initial.DurationSeconds != 0 {
		t.Fatalf("initial progress = %+v, want empty progress for %s", initial, videoID)
	}

	saved := doJSONRequest(t, handler, http.MethodPut, path, map[string]any{
		"videoId": videoID, "positionSeconds": 186, "durationSeconds": 2900,
	})
	if saved.Code != http.StatusOK {
		t.Fatalf("PUT progress status = %d; body = %s", saved.Code, saved.Body.String())
	}
	progress := read()
	if progress.PositionSeconds != 186 || progress.DurationSeconds != 2900 || progress.UpdatedAt == "" {
		t.Fatalf("persisted progress = %+v, want position 186 and duration 2900", progress)
	}

	otherVideo := doJSONRequest(t, handler, http.MethodGet,
		"/api/notes/"+note.ID+"/videos/"+blockID+"/progress?videoId=abcdefghijk", nil)
	if otherVideo.Code != http.StatusOK {
		t.Fatalf("GET different video status = %d; body = %s", otherVideo.Code, otherVideo.Body.String())
	}
	var empty youtubeVideoProgress
	if err := json.Unmarshal(otherVideo.Body.Bytes(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.PositionSeconds != 0 || empty.VideoID != "abcdefghijk" {
		t.Fatalf("different video inherited progress: %+v", empty)
	}

	invalid := doJSONRequest(t, handler, http.MethodPut, path, map[string]any{
		"videoId": videoID, "positionSeconds": 3000, "durationSeconds": 2900,
	})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid progress status = %d; body = %s", invalid.Code, invalid.Body.String())
	}
	missing := doJSONRequest(t, handler, http.MethodGet,
		"/api/notes/00000000000000000000000000000000/videos/"+blockID+"/progress?videoId="+videoID, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing note status = %d; body = %s", missing.Code, missing.Body.String())
	}
}
