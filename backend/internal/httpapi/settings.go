package httpapi

import (
	"context"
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
const settingRelatedMinScorePercent = "related_min_score_percent"
const settingRelatedScoreFloorPercent = "related_score_floor_percent"
const settingHybridSearchSemanticFloorPercent = "hybrid_search_semantic_floor_percent"
const defaultRelatedMinScorePercent int64 = 70
const defaultRelatedScoreFloorPercent int64 = 30
const minRelatedScoreFloorPercent int64 = 0
const maxRelatedScoreFloorPercent int64 = 100
const defaultHybridSearchSemanticFloorPercent int64 = 20
const minHybridSearchSemanticFloorPercent int64 = 0
const maxHybridSearchSemanticFloorPercent int64 = 100
const minRelatedMinScorePercent int64 = 30
const maxRelatedMinScorePercent int64 = 100
const settingSearchTextWeight = "search_text_weight"
const settingSearchSemanticWeight = "search_semantic_weight"
const defaultSearchTextWeight int64 = 60
const defaultSearchSemanticWeight int64 = 40
const settingTextNoteFontSize = "text_note_font_size"
const defaultTextNoteFontSize int64 = 16
const minTextNoteFontSize int64 = 12
const maxTextNoteFontSize int64 = 28
const settingLimboRetentionDays = "limbo_retention_days"
const defaultLimboRetentionDays int64 = 7
const minLimboRetentionDays int64 = 1
const maxLimboRetentionDays int64 = 3650

type appSettings struct {
	MaxAttachmentMiB                 int64    `json:"maxAttachmentMiB"`
	MaxRelatedNotes                  int64    `json:"maxRelatedNotes"`
	RelatedMinScorePercent           int64    `json:"relatedMinScorePercent"`
	RelatedScoreFloorPercent         int64    `json:"relatedScoreFloorPercent"`
	HybridSearchSemanticFloorPercent int64    `json:"hybridSearchSemanticFloorPercent"`
	UnloadSemanticWorkerWhenIdle     bool     `json:"unloadSemanticWorkerWhenIdle"`
	SearchTextWeight                 int64    `json:"searchTextWeight"`
	SearchSemanticWeight             int64    `json:"searchSemanticWeight"`
	TextNoteFontSize                 int64    `json:"textNoteFontSize"`
	TaskMarkers                      []string `json:"taskMarkers"`
	LimboRetentionDays               int64    `json:"limboRetentionDays"`
}

type settingsUpdate struct {
	MaxAttachmentMiB                 *int64    `json:"maxAttachmentMiB"`
	MaxRelatedNotes                  *int64    `json:"maxRelatedNotes"`
	RelatedMinScorePercent           *int64    `json:"relatedMinScorePercent"`
	RelatedScoreFloorPercent         *int64    `json:"relatedScoreFloorPercent"`
	HybridSearchSemanticFloorPercent *int64    `json:"hybridSearchSemanticFloorPercent"`
	UnloadSemanticWorkerWhenIdle     *bool     `json:"unloadSemanticWorkerWhenIdle"`
	SearchTextWeight                 *int64    `json:"searchTextWeight"`
	SearchSemanticWeight             *int64    `json:"searchSemanticWeight"`
	TextNoteFontSize                 *int64    `json:"textNoteFontSize"`
	TaskMarkers                      *[]string `json:"taskMarkers"`
	LimboRetentionDays               *int64    `json:"limboRetentionDays"`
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

func storedRelatedMinScorePercent(ctx context.Context, db *sql.DB) (int64, error) {
	var value int64
	err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key = ?", settingRelatedMinScorePercent).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultRelatedMinScorePercent, nil
	}
	if err != nil {
		return 0, err
	}
	if value < minRelatedMinScorePercent || value > maxRelatedMinScorePercent {
		return 0, errors.New("invalid stored related similarity percentage")
	}
	return value, nil
}

func storedRelatedScoreFloorPercent(ctx context.Context, db *sql.DB) (int64, error) {
	var value int64
	err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key = ?", settingRelatedScoreFloorPercent).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultRelatedScoreFloorPercent, nil
	}
	if err != nil {
		return 0, err
	}
	if value < minRelatedScoreFloorPercent || value > maxRelatedScoreFloorPercent {
		return 0, errors.New("invalid stored absolute similarity floor")
	}
	return value, nil
}

func storedHybridSearchSemanticFloorPercent(ctx context.Context, db *sql.DB) (int64, error) {
	var value int64
	err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key = ?", settingHybridSearchSemanticFloorPercent).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultHybridSearchSemanticFloorPercent, nil
	}
	if err != nil {
		return 0, err
	}
	if value < minHybridSearchSemanticFloorPercent || value > maxHybridSearchSemanticFloorPercent {
		return 0, errors.New("invalid stored hybrid semantic similarity floor")
	}
	return value, nil
}

func (s *Server) textNoteFontSize(r *http.Request) (int64, error) {
	var value int64
	err := s.db.QueryRowContext(r.Context(), "SELECT value FROM app_settings WHERE key = ?", settingTextNoteFontSize).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultTextNoteFontSize, nil
	}
	if err != nil {
		return 0, err
	}
	if value < minTextNoteFontSize || value > maxTextNoteFontSize {
		return 0, errors.New("invalid stored text note font size")
	}
	return value, nil
}

func storedLimboRetentionDays(ctx context.Context, db *sql.DB) (int64, error) {
	var value int64
	err := db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE key = ?", settingLimboRetentionDays).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultLimboRetentionDays, nil
	}
	if err != nil {
		return 0, err
	}
	if value < minLimboRetentionDays || value > maxLimboRetentionDays {
		return 0, errors.New("invalid stored limbo retention days")
	}
	return value, nil
}

func storedWeight(db *sql.DB, key string, fallback int64) (int64, error) {
	var value int64
	err := db.QueryRow("SELECT value FROM app_settings WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return fallback, nil
	}
	if err != nil {
		return 0, err
	}
	if value < 0 || value > 100 {
		return 0, errors.New("invalid stored search weight")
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
	relatedMinScorePercent, err := storedRelatedMinScorePercent(r.Context(), s.db)
	if err != nil {
		return appSettings{}, err
	}
	relatedScoreFloorPercent, err := storedRelatedScoreFloorPercent(r.Context(), s.db)
	if err != nil {
		return appSettings{}, err
	}
	hybridSearchSemanticFloorPercent, err := storedHybridSearchSemanticFloorPercent(r.Context(), s.db)
	if err != nil {
		return appSettings{}, err
	}
	textWeight, err := storedWeight(s.db, settingSearchTextWeight, defaultSearchTextWeight)
	if err != nil {
		return appSettings{}, err
	}
	semanticWeight, err := storedWeight(s.db, settingSearchSemanticWeight, defaultSearchSemanticWeight)
	if err != nil {
		return appSettings{}, err
	}
	if textWeight+semanticWeight != 100 {
		return appSettings{}, errors.New("stored search weights must total 100")
	}
	fontSize, err := s.textNoteFontSize(r)
	if err != nil {
		return appSettings{}, err
	}
	taskMarkers, err := loadTaskMarkers(r.Context(), s.db)
	if err != nil {
		return appSettings{}, err
	}
	limboRetentionDays, err := storedLimboRetentionDays(r.Context(), s.db)
	if err != nil {
		return appSettings{}, err
	}
	return appSettings{
		MaxAttachmentMiB:                 limit,
		MaxRelatedNotes:                  relatedLimit,
		RelatedMinScorePercent:           relatedMinScorePercent,
		RelatedScoreFloorPercent:         relatedScoreFloorPercent,
		HybridSearchSemanticFloorPercent: hybridSearchSemanticFloorPercent,
		UnloadSemanticWorkerWhenIdle:     semantic.BoolSetting(s.db, semantic.SettingUnloadWorkerWhenIdle, true),
		SearchTextWeight:                 textWeight,
		SearchSemanticWeight:             semanticWeight,
		TextNoteFontSize:                 fontSize,
		TaskMarkers:                      taskMarkers,
		LimboRetentionDays:               limboRetentionDays,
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
	if update.RelatedMinScorePercent != nil && (*update.RelatedMinScorePercent < minRelatedMinScorePercent || *update.RelatedMinScorePercent > maxRelatedMinScorePercent) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Related similarity must be between 30 and 100 percent")
		return
	}
	if update.RelatedScoreFloorPercent != nil && (*update.RelatedScoreFloorPercent < minRelatedScoreFloorPercent || *update.RelatedScoreFloorPercent > maxRelatedScoreFloorPercent) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Absolute similarity floor must be between 0 and 100 percent")
		return
	}
	if update.HybridSearchSemanticFloorPercent != nil && (*update.HybridSearchSemanticFloorPercent < minHybridSearchSemanticFloorPercent || *update.HybridSearchSemanticFloorPercent > maxHybridSearchSemanticFloorPercent) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Hybrid semantic similarity floor must be between 0 and 100 percent")
		return
	}
	if update.SearchTextWeight != nil && (*update.SearchTextWeight < 0 || *update.SearchTextWeight > 100) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Text search weight must be between 0 and 100")
		return
	}
	if update.SearchSemanticWeight != nil && (*update.SearchSemanticWeight < 0 || *update.SearchSemanticWeight > 100) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Semantic search weight must be between 0 and 100")
		return
	}
	if update.SearchTextWeight != nil && update.SearchSemanticWeight != nil &&
		*update.SearchTextWeight+*update.SearchSemanticWeight != 100 {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Text and semantic search weights must total 100")
		return
	}
	if update.TextNoteFontSize != nil && (*update.TextNoteFontSize < minTextNoteFontSize || *update.TextNoteFontSize > maxTextNoteFontSize) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Text note font size must be between 12 and 28 px")
		return
	}
	if update.LimboRetentionDays != nil && (*update.LimboRetentionDays < minLimboRetentionDays || *update.LimboRetentionDays > maxLimboRetentionDays) {
		writeError(w, http.StatusBadRequest, "invalid_settings", "Limbo retention must be between 1 and 3650 days")
		return
	}
	var normalizedMarkers []string
	if update.TaskMarkers != nil {
		normalized, err := normalizeTaskMarkers(*update.TaskMarkers)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_settings", err.Error())
			return
		}
		normalizedMarkers = normalized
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
	if update.RelatedMinScorePercent != nil {
		current.RelatedMinScorePercent = *update.RelatedMinScorePercent
	}
	if update.RelatedScoreFloorPercent != nil {
		current.RelatedScoreFloorPercent = *update.RelatedScoreFloorPercent
	}
	if update.HybridSearchSemanticFloorPercent != nil {
		current.HybridSearchSemanticFloorPercent = *update.HybridSearchSemanticFloorPercent
	}
	if update.UnloadSemanticWorkerWhenIdle != nil {
		current.UnloadSemanticWorkerWhenIdle = *update.UnloadSemanticWorkerWhenIdle
	}
	if update.SearchTextWeight != nil {
		current.SearchTextWeight = *update.SearchTextWeight
		current.SearchSemanticWeight = 100 - current.SearchTextWeight
	} else if update.SearchSemanticWeight != nil {
		current.SearchSemanticWeight = *update.SearchSemanticWeight
		current.SearchTextWeight = 100 - current.SearchSemanticWeight
	}
	if update.TextNoteFontSize != nil {
		current.TextNoteFontSize = *update.TextNoteFontSize
	}
	if update.TaskMarkers != nil {
		current.TaskMarkers = normalizedMarkers
	}
	if update.LimboRetentionDays != nil {
		current.LimboRetentionDays = *update.LimboRetentionDays
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
		return
	}
	defer tx.Rollback()
	for key, value := range map[string]int64{
		settingMaxAttachmentMiB:                 current.MaxAttachmentMiB,
		settingRelatedNotesLimit:                current.MaxRelatedNotes,
		settingRelatedMinScorePercent:           current.RelatedMinScorePercent,
		settingRelatedScoreFloorPercent:         current.RelatedScoreFloorPercent,
		settingHybridSearchSemanticFloorPercent: current.HybridSearchSemanticFloorPercent,
		semantic.SettingUnloadWorkerWhenIdle:    boolToInt(current.UnloadSemanticWorkerWhenIdle),
		settingSearchTextWeight:                 current.SearchTextWeight,
		settingSearchSemanticWeight:             current.SearchSemanticWeight,
		settingTextNoteFontSize:                 current.TextNoteFontSize,
		settingLimboRetentionDays:               current.LimboRetentionDays,
	} {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO app_settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
			return
		}
	}
	if update.TaskMarkers != nil {
		if _, err := tx.ExecContext(r.Context(), `DELETE FROM task_markers`); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not save task markers")
			return
		}
		for position, marker := range current.TaskMarkers {
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO task_markers(marker, position) VALUES(?, ?)`, marker, position); err != nil {
				writeError(w, http.StatusInternalServerError, "database_error", "Could not save task markers")
				return
			}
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
