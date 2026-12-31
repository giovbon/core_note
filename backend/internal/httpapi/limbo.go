package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"
)

const limboCleanupInterval = time.Hour

type restoreNoteRequest struct {
	IncludeDescendants bool `json:"includeDescendants"`
}

func (s *Server) limboTree(w http.ResponseWriter, r *http.Request) {
	if _, err := s.purgeExpiredLimbo(r.Context()); err != nil {
		slog.Error("purge expired limbo notes", "error", err)
	}

	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	parentID := strings.TrimSpace(r.URL.Query().Get("parentId"))

	from := ` FROM branches b JOIN notes n ON n.id = b.child_id `
	condition := ` WHERE n.is_deleted = 1 AND (b.parent_id IS NULL OR EXISTS (
		SELECT 1 FROM notes p WHERE p.id = b.parent_id AND p.is_deleted = 0
	)) `
	args := make([]any, 0, 4)
	if parentID != "" {
		condition = ` WHERE b.parent_id = ? AND n.is_deleted = 1 `
		args = append(args, parentID)
	}

	query := `
		SELECT b.id, n.id, n.title, n.type, n.updated_at, COALESCE(n.deleted_at, n.updated_at),
		       EXISTS(
		           SELECT 1 FROM branches child
		           JOIN notes deleted_child ON deleted_child.id = child.child_id AND deleted_child.is_deleted = 1
		           WHERE child.parent_id = n.id
		       ),
		       EXISTS(SELECT 1 FROM note_attachments a WHERE a.parent_id = n.id),
		       EXISTS(SELECT 1 FROM branches other WHERE other.child_id = n.id AND other.id <> b.id),
		       CASE WHEN ? THEN substr(n.content, 1, 500) ELSE '' END
		` + from + condition + ` ORDER BY b.position, n.title COLLATE NOCASE LIMIT ? OFFSET ?`
	queryArgs := make([]any, 0, len(args)+3)
	queryArgs = append(queryArgs, r.URL.Query().Get("preview") == "1")
	queryArgs = append(queryArgs, args...)
	queryArgs = append(queryArgs, page.Limit, page.Offset)
	items, total, ok := queryPage(w, r, s.db,
		`SELECT COUNT(*)`+from+condition, args,
		query, queryArgs,
		pageQueryMessages{
			count:  "Could not count Limbo notes",
			load:   "Could not load Limbo tree",
			read:   "Could not read Limbo tree",
			finish: "Could not finish reading Limbo tree",
		},
		func(rows *sql.Rows) (TreeItem, error) {
			var item TreeItem
			var hasChildren, hasAttachments, isCloned int
			if err := rows.Scan(
				&item.BranchID, &item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &item.DeletedAt,
				&hasChildren, &hasAttachments, &isCloned, &item.Preview,
			); err != nil {
				return TreeItem{}, err
			}
			item.HasChildren = hasChildren != 0
			item.HasAttachments = hasAttachments != 0
			item.IsCloned = isCloned != 0
			return item, nil
		},
	)
	if !ok {
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) restoreNote(w http.ResponseWriter, r *http.Request) {
	var req restoreNoteRequest
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON request body")
			return
		}
	}
	id := r.PathValue("id")

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not start restore transaction")
		return
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 1`, id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "limbo_note_not_found", "Deleted note not found")
		} else {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load deleted note")
		}
		return
	}

	ids := []string{id}
	if req.IncludeDescendants {
		rows, err := tx.QueryContext(r.Context(), `
			WITH RECURSIVE subtree(id) AS (
				SELECT ?
				UNION
				SELECT b.child_id
				FROM branches b
				JOIN subtree s ON b.parent_id = s.id
			)
			SELECT id FROM subtree
		`, id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not load deleted hierarchy")
			return
		}
		ids = ids[:0]
		for rows.Next() {
			var childID string
			if err := rows.Scan(&childID); err != nil {
				rows.Close()
				writeError(w, http.StatusInternalServerError, "database_error", "Could not read deleted hierarchy")
				return
			}
			ids = append(ids, childID)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading deleted hierarchy")
			return
		}
		rows.Close()
	}

	restored := 0
	for _, batch := range stringBatches(ids) {
		placeholders := notesPlaceholders(len(batch))
		batchArgs := make([]any, 0, len(batch))
		for _, restoreID := range batch {
			batchArgs = append(batchArgs, restoreID)
		}
		result, err := tx.ExecContext(r.Context(), `
			UPDATE notes SET is_deleted = 0, deleted_at = NULL WHERE id IN (`+placeholders+`) AND is_deleted = 1
		`, batchArgs...)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not restore note")
			return
		}
		affected, err := result.RowsAffected()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not verify note restore")
			return
		}
		restored += int(affected)
	}

	// If the restored root was nested inside a note that is still in the Limbo,
	// detach those hidden locations. Without a visible location, promote it to
	// the notebook root so the restored note can be found immediately.
	if _, err := tx.ExecContext(r.Context(), `
		DELETE FROM branches
		WHERE child_id = ? AND parent_id IN (SELECT id FROM notes WHERE is_deleted = 1)
	`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not detach restored note")
		return
	}
	var locations int
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM branches WHERE child_id = ?`, id).Scan(&locations); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not check restored note location")
		return
	}
	if locations == 0 {
		branchID, err := newID()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "id_error", "Could not generate branch ID")
			return
		}
		position, err := nextPosition(r.Context(), tx, nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not order restored note")
			return
		}
		if _, err := tx.ExecContext(r.Context(), `
			INSERT INTO branches(id, parent_id, child_id, position, created_at)
			VALUES(?, NULL, ?, ?, ?)
		`, branchID, id, position, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", "Could not add restored note to the tree")
			return
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", "Could not save note restore")
		return
	}
	if s.indexer != nil {
		s.indexer.Wake()
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": restored})
}

func (s *Server) runLimboCleanupLoop(ctx context.Context) {
	run := func() {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.purgeExpiredLimbo(ctx); err != nil && ctx.Err() == nil {
			slog.Error("limbo cleanup failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(limboCleanupInterval)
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

// permanentlyDeleteLimboNote removes a deleted note and its deleted descendants.
 // Active notes found below a deleted node are preserved and promoted to the root
 // only when deleting the subtree would otherwise leave them without a location.
 func (s *Server) permanentlyDeleteLimboNote(w http.ResponseWriter, r *http.Request) {
  id := r.PathValue("id")

  s.blobMu.Lock()
  defer s.blobMu.Unlock()

  tx, err := s.db.BeginTx(r.Context(), nil)
  if err != nil {
   writeError(w, http.StatusInternalServerError, "database_error", "Could not start permanent deletion transaction")
   return
  }
  defer tx.Rollback()

  var exists int
  if err := tx.QueryRowContext(r.Context(), `SELECT 1 FROM notes WHERE id = ? AND is_deleted = 1`, id).Scan(&exists); err != nil {
   if errors.Is(err, sql.ErrNoRows) {
    writeError(w, http.StatusNotFound, "limbo_note_not_found", "Deleted note not found")
   } else {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not load deleted note")
   }
   return
  }

  rows, err := tx.QueryContext(r.Context(), `
   WITH RECURSIVE subtree(id) AS (
    SELECT id FROM notes WHERE id = ? AND is_deleted = 1
    UNION
    SELECT b.child_id
    FROM branches b
    JOIN subtree parent ON parent.id = b.parent_id
    JOIN notes child ON child.id = b.child_id AND child.is_deleted = 1
   )
   SELECT id FROM subtree
  `, id)
  if err != nil {
   writeError(w, http.StatusInternalServerError, "database_error", "Could not load Limbo hierarchy")
   return
  }
  ids := make([]string, 0)
  for rows.Next() {
   var noteID string
   if err := rows.Scan(&noteID); err != nil {
    rows.Close()
    writeError(w, http.StatusInternalServerError, "database_error", "Could not read Limbo hierarchy")
    return
   }
   ids = append(ids, noteID)
  }
  if err := rows.Err(); err != nil {
   rows.Close()
   writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading Limbo hierarchy")
   return
  }
  rows.Close()
  if len(ids) == 0 {
   writeError(w, http.StatusNotFound, "limbo_note_not_found", "Deleted note not found")
   return
  }

  batches := stringBatches(ids)
  blobHashSet := make(map[string]struct{})
  preservedChildren := make(map[string]struct{})

  for _, batch := range batches {
   placeholders := notesPlaceholders(len(batch))
   args := make([]any, 0, len(batch)*2)
   for _, noteID := range batch {
    args = append(args, noteID)
   }
   for _, noteID := range batch {
    args = append(args, noteID)
   }
   blobRows, err := tx.QueryContext(r.Context(), `
    SELECT DISTINCT blob_sha256 FROM note_attachments
    WHERE note_id IN (`+placeholders+`) OR parent_id IN (`+placeholders+`)
   `, args...)
   if err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not load Limbo attachments")
    return
   }
   for blobRows.Next() {
    var hash string
    if err := blobRows.Scan(&hash); err != nil {
     blobRows.Close()
     writeError(w, http.StatusInternalServerError, "database_error", "Could not read Limbo attachments")
     return
    }
    blobHashSet[hash] = struct{}{}
   }
   if err := blobRows.Err(); err != nil {
    blobRows.Close()
    writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading Limbo attachments")
    return
   }
   blobRows.Close()

   childArgs := make([]any, 0, len(batch))
   for _, noteID := range batch {
    childArgs = append(childArgs, noteID)
   }
   childRows, err := tx.QueryContext(r.Context(), `
    SELECT DISTINCT b.child_id
    FROM branches b
    JOIN notes child ON child.id = b.child_id AND child.is_deleted = 0
    WHERE b.parent_id IN (`+placeholders+`)
   `, childArgs...)
   if err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not load active child notes")
    return
   }
   for childRows.Next() {
    var childID string
    if err := childRows.Scan(&childID); err != nil {
     childRows.Close()
     writeError(w, http.StatusInternalServerError, "database_error", "Could not read active child notes")
     return
    }
    preservedChildren[childID] = struct{}{}
   }
   if err := childRows.Err(); err != nil {
    childRows.Close()
    writeError(w, http.StatusInternalServerError, "database_error", "Could not finish reading active child notes")
    return
   }
   childRows.Close()
  }

  for _, batch := range batches {
   placeholders := notesPlaceholders(len(batch))
   args := make([]any, 0, len(batch))
   for _, noteID := range batch {
    args = append(args, noteID)
   }
   if _, err := tx.ExecContext(r.Context(), `DELETE FROM notes WHERE id IN (`+placeholders+`)`, args...); err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not permanently delete Limbo hierarchy")
    return
   }
  }

  now := time.Now().UTC().Format(time.RFC3339Nano)
  for childID := range preservedChildren {
   var locations int
   if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM branches WHERE child_id = ?`, childID).Scan(&locations); err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not check active child locations")
    return
   }
   if locations > 0 {
    continue
   }
   branchID, err := newID()
   if err != nil {
    writeError(w, http.StatusInternalServerError, "id_error", "Could not create a root location for an active child")
    return
   }
   position, err := nextPosition(r.Context(), tx, nil)
   if err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not position active child note")
    return
   }
   if _, err := tx.ExecContext(r.Context(), `
    INSERT INTO branches(id, parent_id, child_id, position, created_at)
    VALUES(?, NULL, ?, ?, ?)
   `, branchID, childID, position, now); err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not preserve active child note")
    return
   }
  }

  filesToRemove := make([]string, 0)
  for hash := range blobHashSet {
   var references int64
   if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hash).Scan(&references); err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not check attachment references")
    return
   }
   if references != 0 {
    continue
   }
   if _, err := tx.ExecContext(r.Context(), `DELETE FROM blobs WHERE sha256 = ?`, hash); err != nil {
    writeError(w, http.StatusInternalServerError, "database_error", "Could not remove unreferenced blob metadata")
    return
   }
   if filePath := blobStoragePath(s.blobDir, hash); filePath != "" {
    filesToRemove = append(filesToRemove, filePath)
   }
  }

  if err := tx.Commit(); err != nil {
   writeError(w, http.StatusInternalServerError, "database_error", "Could not commit permanent deletion")
   return
  }
  for _, filePath := range filesToRemove {
   if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
    slog.Error("remove permanently deleted Limbo blob", "path", filePath, "error", err)
   }
  }
  if s.indexer != nil {
   s.indexer.ForgetNotes(ids)
   s.indexer.Wake()
  }
  w.WriteHeader(http.StatusNoContent)
}

func (s *Server) purgeExpiredLimbo(ctx context.Context) (int, error) {
	days, err := storedLimboRetentionDays(ctx, s.db)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	s.blobMu.Lock()
	defer s.blobMu.Unlock()

	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM notes
		WHERE is_deleted = 1
		  AND julianday(COALESCE(deleted_at, updated_at)) <= julianday(?)
	`, cutoff.Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	expired := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		expired = append(expired, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(expired) == 0 {
		return 0, nil
	}

	expiredSet := make(map[string]struct{}, len(expired))
	for _, id := range expired {
		expiredSet[id] = struct{}{}
	}
	batches := stringBatches(expired)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	blobHashSet := make(map[string]struct{})
	for _, batch := range batches {
		placeholders := notesPlaceholders(len(batch))
		batchArgs := make([]any, 0, len(batch)*2)
		for _, id := range batch {
			batchArgs = append(batchArgs, id)
		}
		for _, id := range batch {
			batchArgs = append(batchArgs, id)
		}
		blobRows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT blob_sha256 FROM note_attachments
			WHERE note_id IN (`+placeholders+`) OR parent_id IN (`+placeholders+`)
		`, batchArgs...)
		if err != nil {
			return 0, err
		}
		for blobRows.Next() {
			var hash string
			if err := blobRows.Scan(&hash); err != nil {
				blobRows.Close()
				return 0, err
			}
			blobHashSet[hash] = struct{}{}
		}
		if err := blobRows.Err(); err != nil {
			blobRows.Close()
			return 0, err
		}
		blobRows.Close()
	}
	blobHashes := make([]string, 0, len(blobHashSet))
	for hash := range blobHashSet {
		blobHashes = append(blobHashes, hash)
	}

	childSeen := make(map[string]struct{})
	children := make([]string, 0)
	for _, batch := range batches {
		placeholders := notesPlaceholders(len(batch))
		batchArgs := make([]any, 0, len(batch))
		for _, id := range batch {
			batchArgs = append(batchArgs, id)
		}
		childRows, err := tx.QueryContext(ctx, `
			SELECT DISTINCT child_id FROM branches WHERE parent_id IN (`+placeholders+`)
		`, batchArgs...)
		if err != nil {
			return 0, err
		}
		for childRows.Next() {
			var childID string
			if err := childRows.Scan(&childID); err != nil {
				childRows.Close()
				return 0, err
			}
			if _, deleted := expiredSet[childID]; deleted {
				continue
			}
			if _, seen := childSeen[childID]; seen {
				continue
			}
			childSeen[childID] = struct{}{}
			children = append(children, childID)
		}
		if err := childRows.Err(); err != nil {
			childRows.Close()
			return 0, err
		}
		childRows.Close()
	}

	for _, batch := range batches {
		placeholders := notesPlaceholders(len(batch))
		batchArgs := make([]any, 0, len(batch))
		for _, id := range batch {
			batchArgs = append(batchArgs, id)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM notes WHERE id IN (`+placeholders+`)`, batchArgs...); err != nil {
			return 0, err
		}
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, childID := range children {
		var locations int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM branches WHERE child_id = ?`, childID).Scan(&locations); err != nil {
			return 0, err
		}
		if locations > 0 {
			continue
		}
		branchID, err := newID()
		if err != nil {
			return 0, err
		}
		position, err := nextPosition(ctx, tx, nil)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO branches(id, parent_id, child_id, position, created_at)
			VALUES(?, NULL, ?, ?, ?)
		`, branchID, childID, position, now); err != nil {
			return 0, err
		}
	}

	filesToRemove := make([]string, 0)
	for _, hash := range blobHashes {
		var references int64
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM note_attachments WHERE blob_sha256 = ?`, hash).Scan(&references); err != nil {
			return 0, err
		}
		if references != 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM blobs WHERE sha256 = ?`, hash); err != nil {
			return 0, err
		}
		if filePath := blobStoragePath(s.blobDir, hash); filePath != "" {
			filesToRemove = append(filesToRemove, filePath)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	for _, filePath := range filesToRemove {
		if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Error("remove purged limbo blob", "path", filePath, "error", err)
		}
	}
	if s.indexer != nil {
		s.indexer.ForgetNotes(expired)
		s.indexer.Wake()
	}
	return len(expired), nil
}

func notesPlaceholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}
