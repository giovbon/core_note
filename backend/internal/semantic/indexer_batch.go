package semantic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

func (i *Indexer) pendingBatch() ([]noteSnapshot, error) {
	return i.pendingBatchContext(context.Background())
}

func (i *Indexer) pendingBatchContext(ctx context.Context) ([]noteSnapshot, error) {
	rows, err := i.db.QueryContext(ctx, `
		SELECT n.id, n.title, n.type, n.content, n.updated_at
		FROM notes n
		LEFT JOIN note_embeddings e ON e.note_id = n.id
		LEFT JOIN note_embedding_skips s ON s.note_id = n.id
		WHERE n.is_deleted = 0
		  AND (e.note_id IS NULL OR e.model_id <> ? OR e.note_updated_at <> n.updated_at)
		  AND (s.note_id IS NULL OR s.note_updated_at <> n.updated_at)
		ORDER BY n.updated_at ASC, n.id
		LIMIT ?
	`, ActiveModelID(ctx, i.db), pendingScanLimit)
	if err != nil {
		return nil, err
	}
	notes := make([]noteSnapshot, 0, batchSize)
	for rows.Next() {
		var note noteSnapshot
		if err := rows.Scan(&note.ID, &note.Title, &note.Type, &note.Content, &note.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		notes = append(notes, note)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(notes) == 0 {
		return notes, nil
	}

	// Load local tags in a second bounded query. Tags are deliberately local to
	// the note: inherited tags describe its parent context, not its own content,
	// and would require descendant-wide invalidation.
	args := make([]any, 0, len(notes))
	placeholders := make([]string, 0, len(notes))
	byID := make(map[string]int, len(notes))
	for index, note := range notes {
		args = append(args, note.ID)
		placeholders = append(placeholders, "?")
		byID[note.ID] = index
	}
	attributeRows, err := i.db.QueryContext(ctx,
		`SELECT note_id, name, value
		 FROM attributes
		 WHERE note_id IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY note_id, position, name`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer attributeRows.Close()
	for attributeRows.Next() {
		var noteID string
		var attribute NoteAttribute
		if err := attributeRows.Scan(&noteID, &attribute.Name, &attribute.Value); err != nil {
			return nil, err
		}
		if index, ok := byID[noteID]; ok {
			notes[index].Attributes = append(notes[index].Attributes, attribute)
		}
	}
	if err := attributeRows.Err(); err != nil {
		return nil, err
	}
	return notes, nil
}

func (i *Indexer) processBatch(notes []noteSnapshot) error {
	return i.processBatchContext(context.Background(), notes)
}

func (i *Indexer) processBatchContext(ctx context.Context, notes []noteSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	indexable := make([]noteSnapshot, 0, len(notes))
	for _, note := range notes {
		if HasMeaningfulContent(note.Type, note.Content, note.Attributes) {
			indexable = append(indexable, note)
		}
	}

	embeddingDimensions := 0
	embeddingModelID := ModelID
	byID := make(map[string][]float32, len(indexable))
	if len(indexable) > 0 {
		items := make([]workerInput, 0, len(indexable))
		for _, note := range indexable {
			items = append(items, workerInput{ID: note.ID, Text: embeddingText(note)})
		}
		embeddings, err := i.requestEmbeddings(ctx, items, true)
		if err != nil {
			var invalidResponse *invalidWorkerResponseError
			if errors.As(err, &invalidResponse) {
				i.disposeWorker()
			}
			return err
		}
		embeddingDimensions = embeddings.dimensions
		embeddingModelID = embeddings.modelID
		for index, note := range indexable {
			byID[note.ID] = embeddings.vectors[index]
		}
	}

	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin embedding transaction: %w", err)
	}
	defer tx.Rollback()
	for _, note := range notes {
		var currentUpdatedAt string
		err := tx.QueryRowContext(ctx, `SELECT updated_at FROM notes WHERE id = ? AND is_deleted = 0`, note.ID).Scan(&currentUpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("check note %s before storing embedding: %w", note.ID, err)
		}
		if currentUpdatedAt != note.UpdatedAt {
			// The snapshot became stale while the worker was embedding it. Start
			// a fresh quiet period so the latest version is generated only once.
			i.markNoteChangedAt(note.ID, time.Now())
			continue
		}
		if !HasMeaningfulContent(note.Type, note.Content, note.Attributes) {
			// Notes without body text must not feed recommendations. Remove any
			// stale embedding and remember this version so it is not retried.
			if _, err := tx.ExecContext(ctx, `DELETE FROM note_embeddings WHERE note_id = ?`, note.ID); err != nil {
				return fmt.Errorf("delete embedding for empty note %s: %w", note.ID, err)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO note_embedding_skips(note_id, note_updated_at)
				VALUES(?, ?)
				ON CONFLICT(note_id) DO UPDATE SET note_updated_at = excluded.note_updated_at
			`, note.ID, note.UpdatedAt); err != nil {
				return fmt.Errorf("remember skipped note %s: %w", note.ID, err)
			}
			continue
		}
		vector, ok := byID[note.ID]
		if !ok {
			i.disposeWorker()
			return fmt.Errorf("embedding worker omitted note %s", note.ID)
		}
		encodedVector, valid := EncodeVectorFloat16(vector)
		if !valid {
			return fmt.Errorf("encode embedding for note %s as FP16", note.ID)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
			VALUES(?, ?, ?, ?, ?, ?)
			ON CONFLICT(note_id) DO UPDATE SET
				model_id = excluded.model_id,
				dimensions = excluded.dimensions,
				vector = excluded.vector,
				note_updated_at = excluded.note_updated_at,
				embedded_at = excluded.embedded_at
		`, note.ID, embeddingModelID, embeddingDimensions, encodedVector, note.UpdatedAt, time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return fmt.Errorf("store embedding for note %s: %w", note.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM note_embedding_skips WHERE note_id = ?`, note.ID); err != nil {
			return fmt.Errorf("clear skip for note %s: %w", note.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit note embeddings: %w", err)
	}
	slog.Info("semantic index: note embeddings updated", "count", len(indexable), "skipped", len(notes)-len(indexable), "model", embeddingModelID)
	return nil
}
