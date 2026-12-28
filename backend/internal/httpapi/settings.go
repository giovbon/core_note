package httpapi

import (
	"database/sql"
	"errors"
	"net/http"

	"example.com/notes-core/backend/internal/semantic"
)

const defaultAttachmentMiB int64 = 16
const maxAttachmentSettingMiB int64 = 1024
const settingMaxAttachmentMiB = "max_attachment_mib"
const defaultRelatedNotesLimit int64 = 6
const settingRelatedNotesLimit = "related_notes_limit"

type appSettings struct {
	MaxAttachmentMiB             int64 `json:"maxAttachmentMiB"`
	MaxRelatedNotes               int64 `json:"maxRelatedNotes"`
	UnloadSemanticWorkerWhenIdle bool  `json:"unloadSemanticWorkerWhenIdle"`
}

type settingsUpdate struct {
	MaxAttachmentMiB             *int64 `json:"maxAttachmentMiB"`
	MaxRelatedNotes               *int64 `json:"maxRelatedNotes"`
	UnloadSemanticWorkerWhenIdle *bool  `json:"unloadSemanticWorkerWhenIdle"`
}

func (s *Server) attachmentLimitMiB(r *http.Request) (int64, error) {
	var value int64
	err := s.db.QueryRowContext(r.Context(), "SELECT value FROM app_settings WHERE key = ?", settingMaxAttachmentMiB).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultAttachmentMiB, nil
	}
	if err != nil {
		return 0, err
	}
	if value < 1 || value > maxAttachmentSettingMiB {
		return 0, errors.New("invalid stored attachment limit")
	}
	return value, nil
}

func (s *Server) relatedNotesLimit(r *http.Request) (int64, error) {
	var value int64
	err := s.db.QueryRowContext(r.Context(), "SELECT value FROM app_settings WHERE key = ?", settingRelatedNotesLimit).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultRelatedNotesLimit, nil
	}
	if err != nil {
		return 0, err
	}
	if value != 3 && value != 6 && value != 9 && value != 12 && value != 15 {
		return 0, errors.New("invalid stored related notes limit")
	}
	return value, nil
}

func (s *Server) loadSettings(r *http.Request) (appSettings, error) {
	limit, err := s.attachmentLimitMiB(r)
	if err != nil {
		return appSettings{}, err
	}
	relatedLimit, err := s.relatedNotesLimit(r)
	if err != nil {
		return appSettings{}, err
	}
	return appSettings{
		MaxAttachmentMiB:             limit,
		MaxRelatedNotes:               relatedLimit,
		UnloadSemanticWorkerWhenIdle: semantic.BoolSetting(s.db, semantic.SettingUnloadWorkerWhenIdle, true),
	}, nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.loadSettings(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load settings")
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var update settingsUpdate
	if !decodeJSON(w, r, &update) {
		return
	}
	if update.MaxAttachmentMiB == nil || *update.MaxAttachmentMiB < 1 || *update.MaxAttachmentMiB > maxAttachmentSettingMiB {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Attachment limit must be between 1 and 1024 MiB")
		return
	}
	if update.MaxRelatedNotes != nil && *update.MaxRelatedNotes != 3 && *update.MaxRelatedNotes != 6 && *update.MaxRelatedNotes != 9 && *update.MaxRelatedNotes != 12 && *update.MaxRelatedNotes != 15 {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Related notes limit must be 3, 6, 9, 12 or 15")
		return
	}
	current, err := s.loadSettings(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not load settings")
		return
	}
	current.MaxAttachmentMiB = *update.MaxAttachmentMiB
	if update.MaxRelatedNotes != nil {
		current.MaxRelatedNotes = *update.MaxRelatedNotes
	}
	if update.UnloadSemanticWorkerWhenIdle != nil {
		current.UnloadSemanticWorkerWhenIdle = *update.UnloadSemanticWorkerWhenIdle
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
		return
	}
	defer tx.Rollback()
	for key, value := range map[string]int64{
		settingMaxAttachmentMiB:              current.MaxAttachmentMiB,
		settingRelatedNotesLimit:             current.MaxRelatedNotes,
		semantic.SettingUnloadWorkerWhenIdle: boolToInt(current.UnloadSemanticWorkerWhenIdle),
	} {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO app_settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
		return
	}
	if s.indexer != nil {
		s.indexer.Wake()
	}
	writeJSON(w, http.StatusOK, current)
}

func boolToInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}
