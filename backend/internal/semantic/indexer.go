package semantic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	batchSize                 = 12
	maxInputBytes             = 16 * 1024
	maxEmbeddingMetadataBytes = 512
	maxEmbeddingBodyBytes     = 600
	workerTimeout             = 10 * time.Minute
	retryDelay                = 20 * time.Second
	idlePollInterval          = 30 * time.Second
	workerIdleTimeout         = 5 * time.Minute
	indexingDebounceWindow    = 1500 * time.Millisecond
	pendingScanLimit          = batchSize * 4

	maxWorkerResponseBytes = 4 * 1024 * 1024
	maxWorkerStderrBytes   = 64 * 1024
)

const legacyEmbeddingCompactionBatchSize = 256

type Indexer struct {
	workerMu       sync.Mutex
	db             *sql.DB
	ctx            context.Context
	cancel         context.CancelFunc
	done           chan struct{}
	closeOnce      sync.Once
	workerPath     string
	wake           chan struct{}
	debounceMu     sync.Mutex
	debouncedNotes map[string]time.Time
	errorMu        sync.RWMutex
	lastError      string
	worker         *workerSession
	lastWorkerUse  time.Time
	requestTimeout time.Duration
	idleTimeout    time.Duration
}

// workerSession is a long-lived embedding worker process. Keeping it alive lets
// the Rust model load once instead of paying that cost for every note batch.
type NoteAttribute struct {
	Name  string
	Value string
}

type noteSnapshot struct {
	ID         string
	Title      string
	Type       string
	Content    string
	Attributes []NoteAttribute
	UpdatedAt  string
	DebounceAt time.Time
}

type workerRequest struct {
	Items []workerInput `json:"items"`
}

type workerInput struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type workerResponse struct {
	ModelID       string         `json:"model_id"`
	ModelRevision string         `json:"model_revision"`
	Dimensions    int            `json:"dimensions"`
	Items         []workerOutput `json:"items"`
}

type workerOutput struct {
	ID        string    `json:"id"`
	Embedding []float32 `json:"embedding"`
}

func NewIndexer(db *sql.DB, workerPath string) *Indexer {
	if strings.TrimSpace(workerPath) == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	indexer := &Indexer{
		db: db, workerPath: workerPath, wake: make(chan struct{}, 1),
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
	}
	indexer.Wake()
	go func() {
		defer close(indexer.done)
		indexer.run(ctx)
	}()
	return indexer
}

// Close stops the indexing loop and terminates the worker process. It is safe
// to call more than once. A deadline can bound the caller's wait; cancellation
// still proceeds in the background after the deadline expires.
func (i *Indexer) Close(ctx context.Context) error {
	if i == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	i.closeOnce.Do(func() {
		if i.cancel != nil {
			i.cancel()
		}
		i.Wake()
	})
	if i.done == nil {
		i.workerMu.Lock()
		i.disposeWorkerLocked()
		i.workerMu.Unlock()
		return nil
	}
	select {
	case <-i.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (i *Indexer) Wake() {
	if i == nil {
		return
	}
	select {
	case i.wake <- struct{}{}:
	default:
	}
}

// WakeNote marks a saved note as recently changed. Repeated saves reset its
// quiet period so only the final version is embedded.
func (i *Indexer) WakeNote(noteID string) {
	if i == nil {
		return
	}
	i.markNoteChangedAt(noteID, time.Now())
	i.Wake()
}

func (i *Indexer) markNoteChangedAt(noteID string, changedAt time.Time) {
	if i == nil {
		return
	}
	noteID = strings.TrimSpace(noteID)
	if noteID == "" {
		return
	}
	i.debounceMu.Lock()
	if i.debouncedNotes == nil {
		i.debouncedNotes = make(map[string]time.Time)
	}
	i.debouncedNotes[noteID] = changedAt
	i.debounceMu.Unlock()
}

// ForgetNotes removes debounce state for notes that have been deleted.
func (i *Indexer) ForgetNotes(noteIDs []string) {
	if i == nil || len(noteIDs) == 0 {
		return
	}
	i.debounceMu.Lock()
	for _, noteID := range noteIDs {
		delete(i.debouncedNotes, noteID)
	}
	i.debounceMu.Unlock()
}

// debouncedBatch keeps first-time indexing immediate while delaying updates
// until each edited note has remained unchanged for the full quiet window.
func (i *Indexer) debouncedBatch(notes []noteSnapshot, now time.Time) ([]noteSnapshot, time.Duration) {
	ready := make([]noteSnapshot, 0, len(notes))
	var nextWait time.Duration

	i.debounceMu.Lock()
	defer i.debounceMu.Unlock()
	for _, note := range notes {
		changedAt, isDebounced := i.debouncedNotes[note.ID]
		if !isDebounced {
			ready = append(ready, note)
			continue
		}

		remaining := indexingDebounceWindow - now.Sub(changedAt)
		if remaining <= 0 {
			note.DebounceAt = changedAt
			ready = append(ready, note)
			continue
		}
		if nextWait == 0 || remaining < nextWait {
			nextWait = remaining
		}
	}
	if len(ready) > batchSize {
		ready = ready[:batchSize]
	}
	return ready, nextWait
}

// finishDebouncedBatch clears only the debounce generation that was actually
// processed. A concurrent save installs a newer timestamp and remains pending.
func (i *Indexer) finishDebouncedBatch(notes []noteSnapshot) {
	i.debounceMu.Lock()
	defer i.debounceMu.Unlock()
	for _, note := range notes {
		if note.DebounceAt.IsZero() {
			continue
		}
		if changedAt, ok := i.debouncedNotes[note.ID]; ok && changedAt.Equal(note.DebounceAt) {
			delete(i.debouncedNotes, note.ID)
		}
	}
}

func (i *Indexer) LastError() string {
	if i == nil {
		return ""
	}
	i.errorMu.RLock()
	defer i.errorMu.RUnlock()
	return i.lastError
}

func (i *Indexer) setError(err error) {
	i.errorMu.Lock()
	defer i.errorMu.Unlock()
	if err == nil {
		i.lastError = ""
		return
	}
	i.lastError = err.Error()
}

func (i *Indexer) run(ctx context.Context) {
	defer func() {
		i.workerMu.Lock()
		i.disposeWorkerLocked()
		i.lastWorkerUse = time.Time{}
		i.workerMu.Unlock()
	}()

	// Compact legacy float32 vectors in bounded pages. The keyset cursor keeps
	// the one-time backfill linear and each page commits independently.
	compactionCursor := ""
	compactionDone := false
	var compactedVectors, invalidatedVectors int
	for {
		if ctx.Err() != nil {
			return
		}
		if !compactionDone {
			result, err := i.compactLegacyEmbeddingBatch(ctx, compactionCursor)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Error("semantic index: compact legacy embeddings", "error", err)
				if !waitForContext(ctx, retryDelay) {
					return
				}
				continue
			}
			compactionCursor = result.nextCursor
			compactionDone = result.done
			compactedVectors += result.converted
			invalidatedVectors += result.invalidated
			if compactionDone && (compactedVectors > 0 || invalidatedVectors > 0) {
				slog.Info("semantic index: compacted legacy embeddings",
					"converted", compactedVectors,
					"reindex_required", invalidatedVectors,
					"model", ModelID,
				)
			}
		}

		notes, err := i.pendingBatchContext(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			i.setError(err)
			slog.Error("semantic index: load pending notes", "error", err)
			if !waitForContext(ctx, retryDelay) {
				return
			}
			continue
		}
		now := time.Now()
		notes, debounceWait := i.debouncedBatch(notes, now)
		if len(notes) == 0 {
			if !compactionDone {
				continue
			}
			wait := i.nextIdleWait(now)
			if debounceWait > 0 && debounceWait < wait {
				wait = debounceWait
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return
			case <-i.wake:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
			case <-timer.C:
			}
			continue
		}
		if err := i.processBatchContext(ctx, notes); err != nil {
			if ctx.Err() != nil {
				return
			}
			i.setError(err)
			slog.Error("semantic index: process note batch", "count", len(notes), "error", err)
			if !waitForContext(ctx, retryDelay) {
				return
			}
			continue
		}
		i.finishDebouncedBatch(notes)
		i.setError(nil)
	}
}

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
	`, ActiveModelID(ctx, i.db), afterNoteID, legacyEmbeddingCompactionBatchSize)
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
				candidate.encoded, candidate.noteID, ModelID, candidate.dimensions,
				candidate.updatedAt, candidate.dimensions*4,
			)
		} else {
			// A malformed vector cannot be ranked. Mark its note stale so the
			// regular indexer regenerates it from the original note content.
			update, err = invalidateStmt.ExecContext(ctx,
				candidate.noteID, ModelID, candidate.dimensions,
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

func waitForContext(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// nextIdleWait returns how long the loop may sleep before checking whether the
// idle worker should be stopped. Unloading is enabled by default; disabling it
// in settings keeps the model resident for instant incremental indexing.
func (i *Indexer) nextIdleWait(now time.Time) time.Duration {
	i.workerMu.Lock()
	defer i.workerMu.Unlock()
	if i.worker == nil || !i.unloadWorkerWhenIdle() {
		return idlePollInterval
	}
	timeout := i.idleTimeout
	if timeout <= 0 {
		timeout = workerIdleTimeout
	}
	if i.lastWorkerUse.IsZero() {
		return idlePollInterval
	}
	remaining := timeout - now.Sub(i.lastWorkerUse)
	if remaining <= 0 {
		slog.Info("semantic index: unloading idle embedding worker", "idle_timeout", timeout)
		i.disposeWorkerLocked()
		i.lastWorkerUse = time.Time{}
		return idlePollInterval
	}
	if remaining < idlePollInterval {
		return remaining
	}
	return idlePollInterval
}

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

func (i *Indexer) workerRequest(payload []byte) ([]byte, error) {
	return i.workerRequestContext(context.Background(), payload)
}

func (i *Indexer) workerRequestContext(parent context.Context, payload []byte) ([]byte, error) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	stop := func() {}
	if i.ctx != nil {
		stopAfter := context.AfterFunc(i.ctx, cancel)
		stop = func() {
			_ = stopAfter()
		}
	}
	defer func() {
		stop()
		cancel()
	}()

	i.workerMu.Lock()
	defer i.workerMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return i.workerRequestLocked(ctx, payload)
}

func (i *Indexer) workerRequestLocked(ctx context.Context, payload []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	timeout := i.requestTimeout
	if timeout <= 0 {
		timeout = workerTimeout
	}
	for attempt := 0; ; attempt++ {
		reused := i.worker != nil
		if i.worker == nil {
			session, err := startWorkerSession(i.workerPath, StoredModelRevision(ctx, i.db))
			if err != nil {
				return nil, fmt.Errorf("embedding worker failed: %s", err)
			}
			i.worker = session
		}

		line, err := i.worker.exchange(ctx, payload, timeout)
		if err == nil {
			i.lastWorkerUse = time.Now()
			return line, nil
		}
		i.disposeWorkerLocked()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		var timeoutErr *workerTimeoutError
		if errors.As(err, &timeoutErr) || !reused || attempt > 0 {
			return nil, err
		}
		// An already running worker can disappear between batches (for
		// example, if it was killed externally). Retry once with a fresh one.
	}
}

// EmbedTexts asks the shared worker to embed arbitrary query or token text.
// It serializes access with background indexing and starts the worker on demand,
// so searches also honor the unload-when-idle preference.
func (i *Indexer) EmbedTexts(texts []string) ([][]float32, error) {
	return i.EmbedTextsContext(context.Background(), texts)
}

// invalidWorkerResponseError marks a structurally invalid worker response so
// batch indexing can discard the worker while query embeddings only report it.
type invalidWorkerResponseError struct {
	err error
}

func (e *invalidWorkerResponseError) Error() string { return e.err.Error() }
func (e *invalidWorkerResponseError) Unwrap() error { return e.err }

type workerEmbeddings struct {
	modelID       string
	modelRevision string
	dimensions    int
	vectors       [][]float32
}

func parseWorkerResponse(responseBytes []byte, items []workerInput, normalize bool) (workerEmbeddings, error) {
	var response workerResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil {
		return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("decode embedding worker response: %w", err)}
	}
	if response.ModelID != ModelID || !IsValidModelRevision(response.ModelRevision) || response.Dimensions <= 0 {
		return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf(
			"embedding worker returned incompatible model %q revision %q with %d dimensions",
			response.ModelID, response.ModelRevision, response.Dimensions,
		)}
	}
	itemLabel := func(id string) string { return id }
	itemCountLabel := "texts"
	if normalize {
		itemLabel = func(id string) string { return "note " + id }
		itemCountLabel = "notes"
	}
	if len(response.Items) != len(items) {
		return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("embedding worker returned %d vectors for %d %s", len(response.Items), len(items), itemCountLabel)}
	}

	byID := make(map[string][]float32, len(response.Items))
	for _, item := range response.Items {
		if len(item.Embedding) != response.Dimensions {
			return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("embedding for %s has %d dimensions", itemLabel(item.ID), len(item.Embedding))}
		}
		vector := item.Embedding
		if normalize {
			normalized, ok := NormalizeVector(item.Embedding)
			if !ok {
				return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("embedding for %s cannot be normalized", itemLabel(item.ID))}
			}
			vector = normalized
		} else {
			for _, value := range item.Embedding {
				if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
					return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("embedding for %s contains a non-finite value", itemLabel(item.ID))}
				}
			}
		}
		byID[item.ID] = vector
	}

	vectors := make([][]float32, len(items))
	for index, item := range items {
		vector, ok := byID[item.ID]
		if !ok {
			label := item.ID
			if normalize {
				label = "note " + item.ID
			}
			return workerEmbeddings{}, &invalidWorkerResponseError{fmt.Errorf("embedding worker omitted %s", label)}
		}
		vectors[index] = vector
	}
	return workerEmbeddings{
		modelID: ModelKey(response.ModelID, response.ModelRevision),
		modelRevision: strings.ToLower(response.ModelRevision),
		dimensions: response.Dimensions,
		vectors: vectors,
	}, nil
}

func (i *Indexer) requestEmbeddings(ctx context.Context, items []workerInput, normalize bool) (workerEmbeddings, error) {
	payload, err := json.Marshal(workerRequest{Items: items})
	if err != nil {
		return workerEmbeddings{}, fmt.Errorf("encode embedding request: %w", err)
	}
	responseBytes, err := i.workerRequestContext(ctx, payload)
	if err != nil {
		return workerEmbeddings{}, err
	}
	embeddings, err := parseWorkerResponse(responseBytes, items, normalize)
	if err != nil {
		return workerEmbeddings{}, err
	}
	persisted, err := persistModelRevision(ctx, i.db, embeddings.modelRevision)
	if err != nil {
		return workerEmbeddings{}, fmt.Errorf("persist semantic model revision: %w", err)
	}
	if !persisted {
		// Minimal unit-test databases without migrations keep their unversioned
		// fixture key. Production databases always persist the resolved SHA.
		embeddings.modelID = ModelID
	}
	return embeddings, nil
}

// EmbedTextsContext shares the persistent worker with background indexing
// while allowing HTTP request cancellation and application shutdown to stop
// a worker exchange in progress.
func (i *Indexer) EmbedTextsContext(ctx context.Context, texts []string) ([][]float32, error) {
	if i == nil {
		return nil, errors.New("semantic embedding worker is unavailable")
	}
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	items := make([]workerInput, 0, len(texts))
	for index, text := range texts {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, fmt.Errorf("embedding text %d is empty", index)
		}
		items = append(items, workerInput{ID: fmt.Sprintf("query-%d", index), Text: text})
	}
	embeddings, err := i.requestEmbeddings(ctx, items, false)
	if err != nil {
		return nil, err
	}
	return embeddings.vectors, nil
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

// HasMeaningfulContent reports whether a note has body text or descriptive
// local labels. Titles alone are not enough to create a useful vector.
func HasMeaningfulContent(noteType, content string, attributes ...[]NoteAttribute) bool {
	if noteBody(noteType, content) != "" {
		return true
	}
	if len(attributes) == 0 {
		return false
	}
	for _, attribute := range attributes[0] {
		if strings.TrimSpace(attribute.Name) != "" || strings.TrimSpace(attribute.Value) != "" {
			return true
		}
	}
	return false
}

func noteBody(noteType, content string) string {
	return extractNoteBody(noteType, content)
}

// TextForEmbedding builds the embedding input for an unsaved note so ad-hoc
// suggestions use the same compact title/metadata/lead layout as indexed notes.
func TextForEmbedding(title, noteType, content string, attributes []NoteAttribute) string {
	return embeddingText(noteSnapshot{Title: title, Type: noteType, Content: content, Attributes: attributes})
}

func embeddingText(note noteSnapshot) string {
	var builder strings.Builder
	builder.WriteString(strings.TrimSpace(note.Title))

	// Keep labels useful without letting large metadata sets or long pages
	// dominate the model's averaged token representation.
	var metadata strings.Builder
	for _, attribute := range note.Attributes {
		name := strings.TrimSpace(attribute.Name)
		value := strings.TrimSpace(attribute.Value)
		if name == "" && value == "" {
			continue
		}
		if metadata.Len() > 0 {
			metadata.WriteString("\n")
		}
		metadata.WriteString("- ")
		metadata.WriteString(name)
		if value != "" {
			metadata.WriteString(": ")
			metadata.WriteString(value)
		}
	}
	if metadata.Len() > 0 {
		if builder.Len() > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(truncateUTF8(metadata.String(), maxEmbeddingMetadataBytes))
	}

	if body := compactEmbeddingBody(noteBody(note.Type, note.Content)); body != "" {
		if builder.Len() > 0 {
			builder.WriteString("\n\n")
		}
		builder.WriteString(body)
	}
	return truncateUTF8(builder.String(), maxInputBytes)
}

var (
	captureFrontmatterPattern     = regexp.MustCompile("(?s)^\\x{feff}?\\s*---\\r?\\n.*?\\r?\\n---[ \\t]*(?:\\r?\\n|$)")
	markdownImagePattern          = regexp.MustCompile("!\\[[^\\]]*\\](?:\\([^)]*\\)|\\[[^\\]]*\\])")
	markdownLinkPattern           = regexp.MustCompile("\\[([^\\]]+)\\]\\([^)]*\\)")
	markdownReferenceLinkPattern  = regexp.MustCompile("\\[([^\\]]+)\\]\\[[^\\]]*\\]")
	markdownLinkDefinitionPattern = regexp.MustCompile("(?m)^\\s{0,3}\\[[^\\]]+\\]:\\s*\\S+.*$")
	markdownAutolinkPattern       = regexp.MustCompile("(?i)<(?:https?://|mailto:)[^>]+>")
	rawURLPattern                 = regexp.MustCompile("(?i)\\b(?:https?://|www\\.)[^\\s<>()\\[\\]{}]+|\\b(?:[a-z0-9-]+\\.)*(?:youtube\\.com|youtu\\.be|jw\\.org)(?:/[^\\s<>()\\[\\]{}]*)?")
	captionLinePattern            = regexp.MustCompile("(?im)^.*\\b(?:foto|imagem|crédito|legenda)\\s*:.*$")
	sourceLinePattern             = regexp.MustCompile("(?im)^\\s*(?:fonte|origem|url)\\s*:\\s*\\S+\\s*$")
	markdownRulePattern           = regexp.MustCompile("(?m)^\\s{0,3}(?:(?:\\*\\s*){3,}|(?:-\\s*){3,}|(?:_\\s*){3,})\\s*$")
	markdownPrefixPattern         = regexp.MustCompile("^\\s{0,3}(?:#{1,6}\\s+|>\\s*|[-*+]\\s+|\\d+[.)]\\s+)")
	emptyMarkdownWrapperPattern   = regexp.MustCompile("(?:\\[\\]|\\(\\))")
	markdownTableSeparatorCell    = regexp.MustCompile("^:?-{3,}:?$")
	capturedInterfaceNoisePattern = regexp.MustCompile("(?i)^\\s*(?:adicionar|compartilhar|compartilhe|copiar(?:\\s+link)?|imprimir|voltar ao topo|leia também|veja também|mais notícias|siga-nos|inscreva-se|assine(?:\\s+já)?|cadastre-se|entrar|login|publicidade|anúncio|anuncios?|conteúdo patrocinado|aceitar cookies|configurar cookies|rejeitar cookies|salvar preferências|menu|home|início|página inicial)\\s*[.!?…]*\\s*$")
)

// compactEmbeddingBody removes capture noise and Markdown syntax before selecting
// the lead. Model2Vec averages every token, so URLs, navigation and page chrome
// must not consume the small body budget or pull the vector away from the topic.
func compactEmbeddingBody(body string) string {
	body = captureFrontmatterPattern.ReplaceAllString(body, "")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")

	lines := strings.Split(body, "\n")
	cleaned := make([]string, 0, len(lines))
	for index := 0; index < len(lines); index++ {
		line := strings.TrimSpace(lines[index])
		if line == "" || markdownRulePattern.MatchString(line) ||
			captionLinePattern.MatchString(line) || sourceLinePattern.MatchString(line) ||
			markdownLinkDefinitionPattern.MatchString(line) {
			continue
		}

		// Convert a Markdown table into labeled values. This keeps the useful
		// relationship between each column and value without embedding pipes
		// or the separator row as if they were content.
		if headers, ok := splitMarkdownTableRow(line); ok &&
			index+1 < len(lines) && isMarkdownTableSeparator(lines[index+1]) {
			for column := range headers {
				headers[column] = cleanEmbeddingLine(headers[column])
			}
			index += 2
			rowCount := 0
			for index < len(lines) {
				rowLine := strings.TrimSpace(lines[index])
				if rowLine == "" {
					index++
					break
				}
				cells, isRow := splitMarkdownTableRow(rowLine)
				if !isRow || isMarkdownTableSeparator(rowLine) {
					break
				}
				for column := range cells {
					cells[column] = cleanEmbeddingLine(cells[column])
				}
				if row := formatEmbeddingTableRow(headers, cells); row != "" {
					cleaned = append(cleaned, row)
					rowCount++
				}
				index++
			}
			if rowCount == 0 {
				header := strings.Join(nonEmptyStrings(headers), " ")
				if header != "" {
					cleaned = append(cleaned, header)
				}
			}
			index-- // The outer loop advances to the first line after the table.
			continue
		}

		line = cleanEmbeddingLine(line)
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}

	body = strings.Join(cleaned, " ")
	body = strings.Join(strings.Fields(body), " ")
	return truncateUTF8(body, maxEmbeddingBodyBytes)
}

// cleanEmbeddingLine removes formatting and destinations while retaining the
// readable label of Markdown links, including links that occupy a whole line.
func cleanEmbeddingLine(line string) string {
	line = markdownImagePattern.ReplaceAllString(line, " ")
	line = markdownLinkDefinitionPattern.ReplaceAllString(line, " ")
	line = markdownReferenceLinkPattern.ReplaceAllString(line, "$1")
	line = markdownLinkPattern.ReplaceAllString(line, "$1")
	line = markdownAutolinkPattern.ReplaceAllString(line, " ")
	line = rawURLPattern.ReplaceAllString(line, " ")
	line = markdownPrefixPattern.ReplaceAllString(line, "")
	line = strings.NewReplacer(
		"**", "", "__", "", "~~", "", "\x60", "",
	).Replace(line)
	line = emptyMarkdownWrapperPattern.ReplaceAllString(line, " ")
	line = strings.ReplaceAll(line, "|", " ")
	line = strings.Join(strings.Fields(line), " ")
	if capturedInterfaceNoisePattern.MatchString(line) {
		return ""
	}
	return strings.TrimSpace(line)
}

func splitMarkdownTableRow(line string) ([]string, bool) {
	line = strings.TrimSpace(line)
	if !strings.Contains(line, "|") {
		return nil, false
	}
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	cells := strings.Split(line, "|")
	if len(cells) < 2 {
		return nil, false
	}
	for index := range cells {
		cells[index] = strings.TrimSpace(strings.ReplaceAll(cells[index], "\\|", "|"))
	}
	return cells, true
}

func isMarkdownTableSeparator(line string) bool {
	cells, ok := splitMarkdownTableRow(line)
	if !ok {
		return false
	}
	for _, cell := range cells {
		if !markdownTableSeparatorCell.MatchString(strings.TrimSpace(cell)) {
			return false
		}
	}
	return true
}

func formatEmbeddingTableRow(headers, cells []string) string {
	values := make([]string, 0, len(cells))
	for index, cell := range cells {
		if cell == "" {
			continue
		}
		if index < len(headers) && headers[index] != "" {
			values = append(values, headers[index]+": "+cell)
		} else {
			values = append(values, cell)
		}
	}
	return strings.Join(values, "; ")
}

func nonEmptyStrings(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func truncateUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
