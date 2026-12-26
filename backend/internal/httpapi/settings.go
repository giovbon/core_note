package httpapi

import (
    "database/sql"
    "errors"
    "net/http"
)

const defaultAttachmentMiB int64 = 16
const maxAttachmentSettingMiB int64 = 1024

type appSettings struct {
    MaxAttachmentMiB int64 `json:"maxAttachmentMiB"`
}

func (s *Server) attachmentLimitMiB(r *http.Request) (int64, error) {
    var value int64
    err := s.db.QueryRowContext(r.Context(), "SELECT value FROM app_settings WHERE key = ?", "max_attachment_mib").Scan(&value)
    if errors.Is(err, sql.ErrNoRows) {
        return defaultAttachmentMiB, nil
    }
    if err != nil { return 0, err }
    if value < 1 || value > maxAttachmentSettingMiB { return 0, errors.New("invalid stored attachment limit") }
    return value, nil
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
    value, err := s.attachmentLimitMiB(r)
    if err != nil {
        writeError(w, http.StatusInternalServerError, "database_error", "Could not load settings")
        return
    }
    writeJSON(w, http.StatusOK, appSettings{MaxAttachmentMiB: value})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
    var settings appSettings
    if !decodeJSON(w, r, &settings) { return }
    if settings.MaxAttachmentMiB < 1 || settings.MaxAttachmentMiB > maxAttachmentSettingMiB {
        writeError(w, http.StatusBadRequest, "invalid_settings", "Attachment limit must be between 1 and 1024 MiB")
        return
    }
    _, err := s.db.ExecContext(r.Context(), `INSERT INTO app_settings(key, value) VALUES(?, ?)
        ON CONFLICT(key) DO UPDATE SET value = excluded.value`, "max_attachment_mib", settings.MaxAttachmentMiB)
    if err != nil {
        writeError(w, http.StatusInternalServerError, "database_error", "Could not save settings")
        return
    }
    writeJSON(w, http.StatusOK, settings)
}
