package semantic

import (
	"context"
	"database/sql"
	"fmt"
)

type legacyEmbeddingCompactionResult struct {
	converted   int
	invalidated int
	nextCursor  string
	done        bool
}

// compactLegacyEmbeddingBatch converts one bounded page of fresh current-model
// float32 vectors to FP16 without re-embedding note content. Converted rows no
// longer match the selection, so the keyset cursor can resume after a restart.
func (i *Indexer) compactLegacyEmbeddingBatch(ctx context.Context, afterNoteID string) (legacyEmbeddingCompactionResult, error) {
	if i == nil || i.db == nil {
		return legacyEmbeddingCompactionResult{done: true}, nil
	}
	modelID := ActiveModelID(ctx, i.db)
	rows, err := i.db.QueryContext(ctx, `
		SELECT e.note_id, e.dimensions, e.vector, e.note_updated_at
		FROM note_embeddings e
		JOIN notes n ON n.id = e.note_id
		WHERE e.model_id = ?
		  AND e.note_id > ?
		  AND e.dimensions > 0
		  AND e.note_updated_at = n.updated_at
		  AND n.is_deleted = 0
		  AND length(e.vector) <> e.dimensions * 2
		ORDER BY e.note_id
		LIMIT ?
	`, modelID, afterNoteID, legacyEmbeddingCompactionBatchSize)
	if err != nil {
		return legacyEmbeddingCompactionResult{}, err
	}

	candidates := make([]legacyEmbeddingCandidate, 0, legacyEmbeddingCompactionBatchSize)
	for rows.Next() {
		var candidate legacyEmbeddingCandidate
		var rawVector []byte
		if err := rows.Scan(&candidate.noteID, &candidate.dimensions, &rawVector, &candidate.updatedAt); err != nil {
			_ = rows.Close()
			return legacyEmbeddingCompactionResult{}, err
		}
		decoded, valid := DecodeVector(rawVector, candidate.dimensions)
		if valid {
			candidate.encoded, valid = EncodeVectorFloat16(decoded)
		}
		candidate.vectorBytes = len(rawVector)
		candidate.valid = valid
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return legacyEmbeddingCompactionResult{}, err
	}
	if err := rows.Close(); err != nil {
		return legacyEmbeddingCompactionResult{}, err
	}

	result := legacyEmbeddingCompactionResult{
		nextCursor: afterNoteID,
		done:       len(candidates) < legacyEmbeddingCompactionBatchSize,
	}
	if len(candidates) == 0 {
		return result, nil
	}
	result.nextCursor = candidates[len(candidates)-1].noteID

	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return legacyEmbeddingCompactionResult{}, fmt.Errorf("begin legacy embedding compaction: %w", err)
	}
	defer tx.Rollback()

	compactStmt, err := tx.PrepareContext(ctx, `
		UPDATE note_embeddings
		SET vector = ?
		WHERE note_id = ?
		  AND model_id = ?
		  AND dimensions = ?
		  AND note_updated_at = ?
		  AND length(vector) = ?
	`)
	if err != nil {
		return legacyEmbeddingCompactionResult{}, fmt.Errorf("prepare FP16 embedding update: %w", err)
	}
	defer compactStmt.Close()

	invalidateStmt, err := tx.PrepareContext(ctx, `
		UPDATE note_embeddings
		SET note_updated_at = ''
		WHERE note_id = ?
		  AND model_id = ?
		  AND dimensions = ?
		  AND note_updated_at = ?
		  AND length(vector) = ?
	`)
	if err != nil {
		return legacyEmbeddingCompactionResult{}, fmt.Errorf("prepare invalid embedding reindex: %w", err)
	}
	defer invalidateStmt.Close()

	for _, candidate := range candidates {
		var update sql.Result
		if candidate.valid {
			update, err = compactStmt.ExecContext(ctx,
				candidate.encoded, candidate.noteID, modelID, candidate.dimensions,
				candidate.updatedAt, candidate.dimensions*4,
			)
		} else {
			// A malformed vector cannot be ranked. Mark its note stale so the
			// regular indexer regenerates it from the original note content.
			update, err = invalidateStmt.ExecContext(ctx,
				candidate.noteID, modelID, candidate.dimensions,
				candidate.updatedAt, candidate.vectorBytes,
			)
		}
		if err != nil {
			return legacyEmbeddingCompactionResult{}, fmt.Errorf("update legacy embedding for note %s: %w", candidate.noteID, err)
		}
		affected, err := update.RowsAffected()
		if err != nil {
			return legacyEmbeddingCompactionResult{}, fmt.Errorf("count legacy embedding update for note %s: %w", candidate.noteID, err)
		}
		if candidate.valid {
			result.converted += int(affected)
		} else {
			result.invalidated += int(affected)
		}
	}
	if err := tx.Commit(); err != nil {
		return legacyEmbeddingCompactionResult{}, fmt.Errorf("commit legacy embedding compaction: %w", err)
	}
	return result, nil
}

type legacyEmbeddingCandidate struct {
	noteID      string
	dimensions  int
	updatedAt   string
	vectorBytes int
	encoded     []byte
	valid       bool
}
