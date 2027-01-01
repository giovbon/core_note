package semantic

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"sync"
	"time"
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

// nextIdleWait returns how long the loop may sleep before checking whether the
// idle worker should be stopped. Unloading is enabled by default; disabling it
// in settings keeps the model resident for instant incremental indexing.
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

