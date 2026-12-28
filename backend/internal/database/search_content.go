package database

import (
	"database/sql"

	"example.com/notes-core/backend/internal/notetext"
)

type searchContentUpdate struct {
	id      string
	content string
}

// backfillSearchContent fills extracted search text for structured notes that
// predate the search_content column (or were inserted without it). The update
// trigger refreshes notes_fts for every changed row.
func backfillSearchContent(db *sql.DB) error {
	rows, err := db.Query(`
		SELECT id, type, content
		FROM notes
		WHERE type NOT IN ('text', 'code') AND search_content IS NULL
	`)
	if err != nil {
		return err
	}
	updates := make([]searchContentUpdate, 0)
	for rows.Next() {
		var id, noteType, content string
		if err := rows.Scan(&id, &noteType, &content); err != nil {
			rows.Close()
			return err
		}
		updates = append(updates, searchContentUpdate{
			id:      id,
			content: notetext.Extract(noteType, content),
		})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if len(updates) == 0 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statement, err := tx.Prepare(`UPDATE notes SET search_content = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer statement.Close()
	for _, update := range updates {
		if _, err := statement.Exec(update.content, update.id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
