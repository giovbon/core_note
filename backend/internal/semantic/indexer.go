package semantic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	batchSize                 = 12
	maxInputBytes             = 16 * 1024
	maxEmbeddingMetadataBytes = 2 * 1024
	workerTimeout             = 10 * time.Minute
	retryDelay                = 20 * time.Second
	idlePollInterval          = 30 * time.Second
	workerIdleTimeout         = 5 * time.Minute
	indexingDebounceWindow    = 1500 * time.Millisecond
	pendingScanLimit          = batchSize * 4

	maxWorkerResponseBytes = 4 * 1024 * 1024
	maxWorkerStderrBytes   = 64 * 1024
)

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
	Mode  string        `json:"mode,omitempty"`
	Items []workerInput `json:"items"`
}

type workerInput struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type workerResponse struct {
	ModelID     string               `json:"model_id"`
	Dimensions  int                  `json:"dimensions"`
	Items       []workerOutput       `json:"items"`
	SparseItems []workerSparseOutput `json:"sparse_items,omitempty"`
}

type workerOutput struct {
	ID        string    `json:"id"`
	Embedding []float32 `json:"embedding"`
}

type workerSparseOutput struct {
	ID      string    `json:"id"`
	Indices []uint32  `json:"indices"`
	Weights []float32 `json:"weights"`
}

// SparseTerm is a weighted vocabulary term emitted by the sparse retrieval model.
type SparseTerm struct {
	ID     uint32
	Weight float32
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

	for {
		if ctx.Err() != nil {
			return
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
		LEFT JOIN note_sparse_documents d ON d.note_id = n.id
		LEFT JOIN note_embedding_skips s ON s.note_id = n.id
		WHERE n.is_deleted = 0
		  AND (
			e.note_id IS NULL OR e.model_id <> ? OR e.note_updated_at <> n.updated_at
			OR d.note_id IS NULL OR d.model_id <> ? OR d.note_updated_at <> n.updated_at
		  )
		  AND (s.note_id IS NULL OR s.note_updated_at <> n.updated_at)
		ORDER BY n.updated_at ASC, n.id
		LIMIT ?
	`, ModelID, SparseModelID, pendingScanLimit)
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
			session, err := startWorkerSession(i.workerPath)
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
	input := workerRequest{Items: make([]workerInput, 0, len(texts))}
	for index, text := range texts {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, fmt.Errorf("embedding text %d is empty", index)
		}
		input.Items = append(input.Items, workerInput{ID: fmt.Sprintf("query-%d", index), Text: text})
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode query embedding request: %w", err)
	}
	responseBytes, err := i.workerRequestContext(ctx, payload)
	if err != nil {
		return nil, err
	}
	var response workerResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil {
		return nil, fmt.Errorf("decode query embedding response: %w", err)
	}
	if response.ModelID != ModelID || response.Dimensions <= 0 {
		return nil, fmt.Errorf("embedding worker returned incompatible model %q with %d dimensions", response.ModelID, response.Dimensions)
	}
	if len(response.Items) != len(input.Items) {
		return nil, fmt.Errorf("embedding worker returned %d vectors for %d texts", len(response.Items), len(input.Items))
	}
	byID := make(map[string][]float32, len(response.Items))
	for _, item := range response.Items {
		if len(item.Embedding) != response.Dimensions {
			return nil, fmt.Errorf("embedding for %s has %d dimensions", item.ID, len(item.Embedding))
		}
		for _, value := range item.Embedding {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return nil, fmt.Errorf("embedding for %s contains a non-finite value", item.ID)
			}
		}
		byID[item.ID] = item.Embedding
	}
	vectors := make([][]float32, len(input.Items))
	for index, item := range input.Items {
		vector, ok := byID[item.ID]
		if !ok {
			return nil, fmt.Errorf("embedding worker omitted %s", item.ID)
		}
		vectors[index] = vector
	}
	return vectors, nil
}

 
// EmbedSparseQueryContext encodes one search query using the configured sparse
// model. The result contains only nonzero vocabulary terms and their weights.
func (i *Indexer) EmbedSparseQueryContext(ctx context.Context, text string) ([]SparseTerm, error) {
	if i == nil {
		return nil, errors.New("sparse retrieval worker is unavailable")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("sparse query text is empty")
	}
	input := workerRequest{
		Mode: "sparse_query",
		Items: []workerInput{{ID: "sparse-query", Text: text}},
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("encode sparse query request: %w", err)
	}
	responseBytes, err := i.workerRequestContext(ctx, payload)
	if err != nil {
		return nil, err
	}
	var response workerResponse
	if err := json.Unmarshal(responseBytes, &response); err != nil {
		return nil, fmt.Errorf("decode sparse query response: %w", err)
	}
	if response.ModelID != SparseModelID || response.Dimensions <= 0 {
		return nil, fmt.Errorf("sparse worker returned incompatible model %q with %d vocabulary dimensions", response.ModelID, response.Dimensions)
	}
	if len(response.SparseItems) != 1 || response.SparseItems[0].ID != "sparse-query" {
		return nil, errors.New("sparse worker returned an invalid query result")
	}
	item := response.SparseItems[0]
	if len(item.Indices) != len(item.Weights) {
		return nil, errors.New("sparse query has mismatched indices and weights")
	}
	terms := make([]SparseTerm, len(item.Indices))
	var previous uint32
	for index, termID := range item.Indices {
		weight := item.Weights[index]
		if int(termID) >= response.Dimensions || (index > 0 && termID <= previous) {
			return nil, errors.New("sparse query contains invalid or unordered term IDs")
		}
		if math.IsNaN(float64(weight)) || math.IsInf(float64(weight), 0) || weight <= 0 {
			return nil, errors.New("sparse query contains an invalid weight")
		}
		terms[index] = SparseTerm{ID: termID, Weight: weight}
		previous = termID
	}
	return terms, nil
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
	sparseDimensions := 0
	byID := make(map[string][]float32, len(indexable))
	sparseByID := make(map[string]workerSparseOutput, len(indexable))
	if len(indexable) > 0 {
		items := make([]workerInput, 0, len(indexable))
		for _, note := range indexable {
			items = append(items, workerInput{ID: note.ID, Text: embeddingText(note)})
		}

		payload, err := json.Marshal(workerRequest{Items: items})
		if err != nil {
			return fmt.Errorf("encode dense worker request: %w", err)
		}
		responseBytes, err := i.workerRequestContext(ctx, payload)
		if err != nil {
			return err
		}

		var denseResponse workerResponse
		if err := json.Unmarshal(responseBytes, &denseResponse); err != nil {
			i.disposeWorker()
			return fmt.Errorf("decode dense worker response: %w", err)
		}
		if denseResponse.ModelID != ModelID || denseResponse.Dimensions <= 0 {
			i.disposeWorker()
			return fmt.Errorf("embedding worker returned incompatible model %q with %d dimensions", denseResponse.ModelID, denseResponse.Dimensions)
		}
		embeddingDimensions = denseResponse.Dimensions
		if len(denseResponse.Items) != len(indexable) {
			i.disposeWorker()
			return fmt.Errorf("embedding worker returned %d dense vectors for %d notes", len(denseResponse.Items), len(indexable))
		}
		for _, item := range denseResponse.Items {
			if len(item.Embedding) != denseResponse.Dimensions {
				i.disposeWorker()
				return fmt.Errorf("embedding for note %s has %d dimensions", item.ID, len(item.Embedding))
			}
			normalized, ok := NormalizeVector(item.Embedding)
			if !ok {
				i.disposeWorker()
				return fmt.Errorf("embedding for note %s cannot be normalized", item.ID)
			}
			if _, duplicate := byID[item.ID]; duplicate {
				i.disposeWorker()
				return fmt.Errorf("embedding worker returned duplicate dense result for note %s", item.ID)
			}
			byID[item.ID] = normalized
		}

		sparsePayload, err := json.Marshal(workerRequest{Mode: "sparse_document", Items: items})
		if err != nil {
			return fmt.Errorf("encode sparse worker request: %w", err)
		}
		sparseResponseBytes, err := i.workerRequestContext(ctx, sparsePayload)
		if err != nil {
			return err
		}
		var sparseResponse workerResponse
		if err := json.Unmarshal(sparseResponseBytes, &sparseResponse); err != nil {
			i.disposeWorker()
			return fmt.Errorf("decode sparse worker response: %w", err)
		}
		if sparseResponse.ModelID != SparseModelID || sparseResponse.Dimensions <= 0 {
			i.disposeWorker()
			return fmt.Errorf("sparse worker returned incompatible model %q with %d vocabulary dimensions", sparseResponse.ModelID, sparseResponse.Dimensions)
		}
		sparseDimensions = sparseResponse.Dimensions
		if len(sparseResponse.SparseItems) != len(indexable) {
			i.disposeWorker()
			return fmt.Errorf("sparse worker returned %d documents for %d notes", len(sparseResponse.SparseItems), len(indexable))
		}
		for _, item := range sparseResponse.SparseItems {
			if len(item.Indices) != len(item.Weights) {
				i.disposeWorker()
				return fmt.Errorf("sparse representation for note %s has mismatched indices and weights", item.ID)
			}
			var previous uint32
			for index, termID := range item.Indices {
				if int(termID) >= sparseResponse.Dimensions || (index > 0 && termID <= previous) {
					i.disposeWorker()
					return fmt.Errorf("sparse representation for note %s has invalid or unordered term IDs", item.ID)
				}
				weight := item.Weights[index]
				if math.IsNaN(float64(weight)) || math.IsInf(float64(weight), 0) || weight <= 0 {
					i.disposeWorker()
					return fmt.Errorf("sparse representation for note %s has an invalid weight", item.ID)
				}
				previous = termID
			}
			if _, duplicate := sparseByID[item.ID]; duplicate {
				i.disposeWorker()
				return fmt.Errorf("sparse worker returned duplicate result for note %s", item.ID)
			}
			sparseByID[item.ID] = item
		}
		for _, note := range indexable {
			if _, ok := byID[note.ID]; !ok {
				i.disposeWorker()
				return fmt.Errorf("dense worker omitted note %s", note.ID)
			}
			if _, ok := sparseByID[note.ID]; !ok {
				i.disposeWorker()
				return fmt.Errorf("sparse worker omitted note %s", note.ID)
			}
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
			if _, err := tx.ExecContext(ctx, `DELETE FROM note_sparse_documents WHERE note_id = ?`, note.ID); err != nil {
				return fmt.Errorf("delete sparse index for empty note %s: %w", note.ID, err)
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
		_, err = tx.ExecContext(ctx, `
			INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
			VALUES(?, ?, ?, ?, ?, ?)
			ON CONFLICT(note_id) DO UPDATE SET
				model_id = excluded.model_id,
				dimensions = excluded.dimensions,
				vector = excluded.vector,
				note_updated_at = excluded.note_updated_at,
				embedded_at = excluded.embedded_at
		`, note.ID, ModelID, embeddingDimensions, EncodeVector(vector), note.UpdatedAt, time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return fmt.Errorf("store embedding for note %s: %w", note.ID, err)
		}
		sparseItem, ok := sparseByID[note.ID]
		if !ok {
			i.disposeWorker()
			return fmt.Errorf("sparse worker omitted note %s", note.ID)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM note_sparse_documents WHERE note_id = ?`, note.ID); err != nil {
			return fmt.Errorf("replace sparse document for note %s: %w", note.ID, err)
		}
		indexedAt := time.Now().UTC().Format(time.RFC3339Nano)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO note_sparse_documents(note_id, model_id, vocabulary_size, note_updated_at, indexed_at)
			VALUES(?, ?, ?, ?, ?)
		`, note.ID, SparseModelID, sparseDimensions, note.UpdatedAt, indexedAt); err != nil {
			return fmt.Errorf("store sparse document for note %s: %w", note.ID, err)
		}
		for index, termID := range sparseItem.Indices {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO note_sparse_terms(note_id, term_id, weight)
				VALUES(?, ?, ?)
			`, note.ID, termID, sparseItem.Weights[index]); err != nil {
				return fmt.Errorf("store sparse term %d for note %s: %w", termID, note.ID, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM note_embedding_skips WHERE note_id = ?`, note.ID); err != nil {
			return fmt.Errorf("clear skip for note %s: %w", note.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit note embeddings: %w", err)
	}
	slog.Info("semantic index: dense and sparse note indexes updated", "count", len(indexable), "skipped", len(notes)-len(indexable), "dense_model", ModelID, "sparse_model", SparseModelID)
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
// suggestions use the same title/type/metadata/content layout as indexed notes.
func TextForEmbedding(title, noteType, content string, attributes []NoteAttribute) string {
	return embeddingText(noteSnapshot{Title: title, Type: noteType, Content: content, Attributes: attributes})
}

func embeddingText(note noteSnapshot) string {
	var builder strings.Builder
	builder.WriteString("Título: ")
	builder.WriteString(strings.TrimSpace(note.Title))
	builder.WriteString("\nTipo: ")
	builder.WriteString(strings.TrimSpace(note.Type))

	// Keep labels useful without letting a large metadata set crowd the
	// actual note text out of the model's fixed input window.
	var metadata strings.Builder
	for _, attribute := range note.Attributes {
		name := strings.TrimSpace(attribute.Name)
		value := strings.TrimSpace(attribute.Value)
		if name == "" && value == "" {
			continue
		}
		metadata.WriteString("\n- ")
		metadata.WriteString(name)
		if value != "" {
			metadata.WriteString(": ")
			metadata.WriteString(value)
		}
	}
	if metadata.Len() > 0 {
		builder.WriteString("\n\nMetadados:")
		builder.WriteString(truncateUTF8(metadata.String(), maxEmbeddingMetadataBytes))
	}

	if body := noteBody(note.Type, note.Content); body != "" {
		builder.WriteString("\n\nConteúdo:\n")
		builder.WriteString(body)
	}
	return truncateUTF8(builder.String(), maxInputBytes)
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
