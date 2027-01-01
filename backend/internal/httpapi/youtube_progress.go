package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"time"
)

const maxYouTubeVideoSeconds = 7 * 24 * 60 * 60

var youtubeVideoIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// youtubeVideoProgress stores the latest playback position for one video block in a note.
type youtubeVideoProgress struct {
	VideoID         string `json:"videoId"`
	PositionSeconds int    `json:"positionSeconds"`
	DurationSeconds int    `json:"durationSeconds"`
	UpdatedAt       string `json:"updatedAt"`
}

func validYouTubeVideoBlockID(id string) bool {
	return validNoteID(id)
}

func (s *Server) getYouTubeVideoProgress(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	blockID := r.PathValue("blockId")
	videoID := r.URL.Query().Get("videoId")
	if !validNoteID(noteID) || !validYouTubeVideoBlockID(blockID) || !youtubeVideoIDPattern.MatchString(videoID) {
		writeError(w, http.StatusBadRequest, "invalid_video_reference", "Invalid video reference")
		return
	}

	var active int
	if err := s.db.QueryRowContext(r.Context(), "SELECT 1 FROM notes WHERE id = ? AND is_deleted = 0", noteID).Scan(&active); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load video progress")
		return
	}

	progress := youtubeVideoProgress{VideoID: videoID}
	err := s.db.QueryRowContext(r.Context(), "SELECT video_id, position_seconds, duration_seconds, updated_at FROM note_video_progress WHERE note_id = ? AND block_id = ?", noteID, blockID).Scan(&progress.VideoID, &progress.PositionSeconds, &progress.DurationSeconds, &progress.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && progress.VideoID != videoID) {
		writeJSON(w, http.StatusOK, youtubeVideoProgress{VideoID: videoID})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load video progress")
		return
	}
	writeJSON(w, http.StatusOK, progress)
}

func (s *Server) setYouTubeVideoProgress(w http.ResponseWriter, r *http.Request) {
	noteID := r.PathValue("id")
	blockID := r.PathValue("blockId")
	if !validNoteID(noteID) || !validYouTubeVideoBlockID(blockID) {
		writeError(w, http.StatusBadRequest, "invalid_video_reference", "Invalid video reference")
		return
	}

	var input youtubeVideoProgress
	if !decodeJSON(w, r, &input) {
		return
	}
	if !youtubeVideoIDPattern.MatchString(input.VideoID) ||
		input.PositionSeconds < 0 || input.PositionSeconds > maxYouTubeVideoSeconds ||
		input.DurationSeconds < 0 || input.DurationSeconds > maxYouTubeVideoSeconds ||
		(input.DurationSeconds > 0 && input.PositionSeconds > input.DurationSeconds) {
		writeError(w, http.StatusBadRequest, "invalid_video_progress", "Invalid video progress values")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := s.db.ExecContext(r.Context(), "INSERT INTO note_video_progress(note_id, block_id, video_id, position_seconds, duration_seconds, updated_at) SELECT id, ?, ?, ?, ?, ? FROM notes WHERE id = ? AND is_deleted = 0 ON CONFLICT(note_id, block_id) DO UPDATE SET video_id = excluded.video_id, position_seconds = excluded.position_seconds, duration_seconds = excluded.duration_seconds, updated_at = excluded.updated_at",
		blockID, input.VideoID, input.PositionSeconds, input.DurationSeconds, now, noteID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save video progress")
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save video progress")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "note_not_found", "Note not found")
		return
	}

	input.UpdatedAt = now
	writeJSON(w, http.StatusOK, input)
}
