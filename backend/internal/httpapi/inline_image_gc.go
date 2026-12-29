package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"
)

const (
	inlineImageCleanupInterval = 24 * time.Hour
	inlineImageRetention       = 24 * time.Hour
)

func (s *Server) runInlineImageCleanupLoop(ctx context.Context) {
	run := func() {
		if ctx.Err() != nil {
			return
		}
		s.blobMu.Lock()
		defer s.blobMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		removed, err := cleanupUnreferencedInlineImages(ctx, s.db, s.blobDir, time.Now().Add(-inlineImageRetention))
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("inline image garbage collection failed", "error", err)
			}
			return
		}
		if removed > 0 {
			slog.Info("removed unreferenced inline images", "count", removed)
		}
	}
	run()
	ticker := time.NewTicker(inlineImageCleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

type documentQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func collectInlineImageReferences(ctx context.Context, db documentQuerier) (map[string]struct{}, error) {
	rows, err := db.QueryContext(ctx, `SELECT document_json FROM notes WHERE document_json IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	referenced := make(map[string]struct{})
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err := collectInlineImageIDs(json.RawMessage(raw), referenced); err != nil {
			rows.Close()
			return nil, err // Fail closed if any stored document is malformed.
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return referenced, nil
}

type inlineImageCandidate struct {
	id   string
	hash string
}

func cleanupUnreferencedInlineImages(ctx context.Context, db *sql.DB, blobDir string, cutoff time.Time) (int, error) {
	stale, err := findStaleInlineImages(ctx, db, cutoff)
	if err != nil || len(stale) == 0 {
		return 0, err
	}
	return removeStaleInlineImages(ctx, db, blobDir, stale)
}

func findStaleInlineImages(ctx context.Context, db *sql.DB, cutoff time.Time) ([]inlineImageCandidate, error) {
	referenced, err := collectInlineImageReferences(ctx, db)
	if err != nil {
		return nil, err
	}

	candidates, err := db.QueryContext(ctx, `SELECT id, blob_sha256, created_at FROM note_attachments WHERE is_inline = 1`)
	if err != nil {
		return nil, err
	}
	defer candidates.Close()
	var stale []inlineImageCandidate
	for candidates.Next() {
		var item inlineImageCandidate
		var createdAt string
		if err := candidates.Scan(&item.id, &item.hash, &createdAt); err != nil {
			return nil, err
		}
		if _, used := referenced[item.id]; used {
			continue
		}
		created, err := time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, err
		}
		if created.Before(cutoff) {
			stale = append(stale, item)
		}
	}
	if err := candidates.Err(); err != nil {
		return nil, err
	}
	return stale, nil
}

func removeStaleInlineImages(ctx context.Context, db *sql.DB, blobDir string, stale []inlineImageCandidate) (int, error) {
	if len(stale) == 0 {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	// Re-check references inside the transaction so a note saved between the
	// initial scan and the delete transaction cannot lose a newly referenced
	// image. If a concurrent writer commits after this read, SQLite rejects
	// the write upgrade and the next cleanup pass retries safely.
	currentReferences, err := collectInlineImageReferences(ctx, tx)
	if err != nil {
		return 0, err
	}
	hashes := make(map[string]struct{})
	removed := 0
	for _, item := range stale {
		if _, used := currentReferences[item.id]; used {
			continue
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM note_attachments WHERE id = ? AND is_inline = 1`, item.id)
		if err != nil {
			return 0, err
		}
		rowsAffected, err := result.RowsAffected()
		if err != nil {
			return 0, err
		}
		if rowsAffected == 0 {
			continue
		}
		removed++
		hashes[item.hash] = struct{}{}
	}
	if removed == 0 {
		return 0, nil
	}
	var filesToRemove []string
	for hash := range hashes {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hash).Scan(&count); err != nil {
			return 0, err
		}
		if count != 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE sha256 = ?`, hash); err != nil {
			return 0, err
		}
		if path := blobStoragePath(blobDir, hash); path != "" {
			filesToRemove = append(filesToRemove, path)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	for _, path := range filesToRemove {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Error("remove orphaned inline image blob", "path", path, "error", err)
		}
	}
	return removed, nil
}

func collectInlineImageIDs(raw json.RawMessage, referenced map[string]struct{}) error {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return err
	}
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case map[string]any:
			if node["type"] == "image" {
				if attrs, ok := node["attrs"].(map[string]any); ok {
					if id, ok := attrs["attachmentId"].(string); ok && id != "" {
						referenced[id] = struct{}{}
					}
				}
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(root)
	return nil
}
