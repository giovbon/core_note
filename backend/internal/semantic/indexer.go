package semantic

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ModelID                   = "minishlab/blink-multilingual-64M-int8"
	Dimensions                = 256
	batchSize                 = 12
	maxInputBytes             = 16 * 1024
	maxEmbeddingMetadataBytes = 2 * 1024
	workerTimeout             = 10 * time.Minute
	retryDelay                = 20 * time.Second
	idlePollInterval          = 30 * time.Second
	workerIdleTimeout         = 5 * time.Minute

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
	errorMu        sync.RWMutex
	lastError      string
	worker         *workerSession
	lastWorkerUse  time.Time
	requestTimeout time.Duration
	idleTimeout    time.Duration
}

// workerSession is a long-lived embedding worker process. Keeping it alive lets
// the Rust model load once instead of paying that cost for every note batch.
type workerSession struct {
	cmd       *exec.Cmd
	stdin     *os.File
	stdout    *os.File
	reader    *bufio.Reader
	stderr    *limitedBuffer
	closeOnce sync.Once
}

type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	written := len(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = b.buf.Write(p)
	}
	return written, nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type workerTimeoutError struct {
	timeout time.Duration
}

func (e *workerTimeoutError) Error() string {
	return fmt.Sprintf("embedding worker timed out after %s", e.timeout)
}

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
}

type workerRequest struct {
	Items []workerInput `json:"items"`
}

type workerInput struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type workerResponse struct {
	ModelID    string         `json:"model_id"`
	Dimensions int            `json:"dimensions"`
	Items      []workerOutput `json:"items"`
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
		if len(notes) == 0 {
			wait := i.nextIdleWait(time.Now())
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
		LEFT JOIN note_embedding_skips s ON s.note_id = n.id
		WHERE n.is_deleted = 0
		  AND (e.note_id IS NULL OR e.model_id <> ? OR e.note_updated_at <> n.updated_at)
		  AND (s.note_id IS NULL OR s.note_updated_at <> n.updated_at)
		ORDER BY n.updated_at ASC, n.id
		LIMIT ?
	`, ModelID, batchSize)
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

	// Load local labels in a second bounded query. Attributes are deliberately
	// local to the note: inherited labels describe its parent context, not its
	// own content, and would require descendant-wide invalidation.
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
		 WHERE kind = 'label' AND note_id IN (`+strings.Join(placeholders, ",")+`)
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

func startWorkerSession(path string) (*workerSession, error) {
	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		_ = stdinRead.Close()
		_ = stdinWrite.Close()
		return nil, err
	}

	stderr := &limitedBuffer{limit: maxWorkerStderrBytes}
	command := exec.Command(path, "--serve")
	// Keep semantic indexing from monopolizing small home-server CPUs.
	command.Env = append(os.Environ(), "RAYON_NUM_THREADS=2")
	command.Stdin = stdinRead
	command.Stdout = stdoutWrite
	command.Stderr = stderr
	if err := command.Start(); err != nil {
		_ = stdinRead.Close()
		_ = stdinWrite.Close()
		_ = stdoutRead.Close()
		_ = stdoutWrite.Close()
		return nil, err
	}
	// The child owns its ends now; keep only the parent's pipe ends open.
	_ = stdinRead.Close()
	_ = stdoutWrite.Close()

	return &workerSession{
		cmd:    command,
		stdin:  stdinWrite,
		stdout: stdoutRead,
		reader: bufio.NewReaderSize(stdoutRead, 64*1024),
		stderr: stderr,
	}, nil
}

func (w *workerSession) close() {
	if w == nil {
		return
	}
	w.closeOnce.Do(func() {
		_ = w.stdin.Close()
		if w.cmd.Process != nil {
			_ = w.cmd.Process.Kill()
		}
		_ = w.cmd.Wait()
		_ = w.stdout.Close()
	})
}

func (i *Indexer) disposeWorker() {
	if i == nil {
		return
	}
	i.workerMu.Lock()
	defer i.workerMu.Unlock()
	i.disposeWorkerLocked()
}

func (i *Indexer) disposeWorkerLocked() {
	if i.worker != nil {
		i.worker.close()
		i.worker = nil
	}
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
	if response.ModelID != ModelID || response.Dimensions != Dimensions {
		return nil, fmt.Errorf("embedding worker returned incompatible model %q with %d dimensions", response.ModelID, response.Dimensions)
	}
	if len(response.Items) != len(input.Items) {
		return nil, fmt.Errorf("embedding worker returned %d vectors for %d texts", len(response.Items), len(input.Items))
	}
	byID := make(map[string][]float32, len(response.Items))
	for _, item := range response.Items {
		if len(item.Embedding) != Dimensions {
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

func (w *workerSession) exchange(ctx context.Context, payload []byte, timeout time.Duration) ([]byte, error) {
	type result struct {
		line []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := w.roundTrip(payload)
		done <- result{line: line, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case outcome := <-done:
		if outcome.err != nil {
			detail := strings.TrimSpace(w.stderr.String())
			if detail == "" {
				detail = outcome.err.Error()
			}
			return nil, fmt.Errorf("embedding worker failed: %s", detail)
		}
		return outcome.line, nil
	case <-timer.C:
		return nil, &workerTimeoutError{timeout: timeout}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (w *workerSession) roundTrip(payload []byte) ([]byte, error) {
	if err := writeAll(w.stdin, payload); err != nil {
		return nil, err
	}
	if err := writeAll(w.stdin, []byte{'\n'}); err != nil {
		return nil, err
	}
	return readLineLimited(w.reader, maxWorkerResponseBytes)
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := writer.Write(data)
		if written > 0 {
			data = data[written:]
		}
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func readLineLimited(reader *bufio.Reader, limit int) ([]byte, error) {
	line := make([]byte, 0, 64*1024)
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(line)+len(fragment) > limit {
			return nil, fmt.Errorf("worker response exceeds %d bytes", limit)
		}
		line = append(line, fragment...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(line) > 0 && line[len(line)-1] == '\n' {
			return line[:len(line)-1], nil
		}
	}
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

	byID := make(map[string][]float32, len(indexable))
	if len(indexable) > 0 {
		input := workerRequest{Items: make([]workerInput, 0, len(indexable))}
		for _, note := range indexable {
			input.Items = append(input.Items, workerInput{ID: note.ID, Text: embeddingText(note)})
		}
		payload, err := json.Marshal(input)
		if err != nil {
			return fmt.Errorf("encode worker request: %w", err)
		}

		responseBytes, err := i.workerRequestContext(ctx, payload)
		if err != nil {
			return err
		}

		var response workerResponse
		if err := json.Unmarshal(responseBytes, &response); err != nil {
			i.disposeWorker()
			return fmt.Errorf("decode embedding worker response: %w", err)
		}
		if response.ModelID != ModelID || response.Dimensions != Dimensions {
			i.disposeWorker()
			return fmt.Errorf("embedding worker returned incompatible model %q with %d dimensions", response.ModelID, response.Dimensions)
		}
		if len(response.Items) != len(indexable) {
			i.disposeWorker()
			return fmt.Errorf("embedding worker returned %d vectors for %d notes", len(response.Items), len(indexable))
		}

		for _, item := range response.Items {
			if len(item.Embedding) != Dimensions {
				i.disposeWorker()
				return fmt.Errorf("embedding for note %s has %d dimensions", item.ID, len(item.Embedding))
			}
			normalized, ok := NormalizeVector(item.Embedding)
			if !ok {
				i.disposeWorker()
				return fmt.Errorf("embedding for note %s cannot be normalized", item.ID)
			}
			byID[item.ID] = normalized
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
		_, err = tx.ExecContext(ctx, `
			INSERT INTO note_embeddings(note_id, model_id, dimensions, vector, note_updated_at, embedded_at)
			VALUES(?, ?, ?, ?, ?, ?)
			ON CONFLICT(note_id) DO UPDATE SET
				model_id = excluded.model_id,
				dimensions = excluded.dimensions,
				vector = excluded.vector,
				note_updated_at = excluded.note_updated_at,
				embedded_at = excluded.embedded_at
		`, note.ID, ModelID, Dimensions, EncodeVector(vector), note.UpdatedAt, time.Now().UTC().Format(time.RFC3339Nano))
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
	slog.Info("semantic index: note embeddings updated", "count", len(indexable), "skipped", len(notes)-len(indexable), "model", ModelID)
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

func EncodeVector(values []float32) []byte {
	encoded := make([]byte, len(values)*4)
	for index, value := range values {
		binary.LittleEndian.PutUint32(encoded[index*4:], math.Float32bits(value))
	}
	return encoded
}

func DecodeVector(encoded []byte, dimensions int) ([]float32, bool) {
	if dimensions <= 0 || len(encoded) != dimensions*4 {
		return nil, false
	}
	values := make([]float32, dimensions)
	for index := range values {
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		values[index] = value
	}
	return values, true
}

// NormalizeVector returns a unit-length copy suitable for storage and dot-product
// ranking. Float64 accumulation keeps normalization stable for float32 input.
func NormalizeVector(values []float32) ([]float32, bool) {
	if len(values) == 0 {
		return nil, false
	}
	var normSquared float64
	for _, value := range values {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return nil, false
		}
		v := float64(value)
		normSquared += v * v
	}
	if normSquared == 0 || math.IsInf(normSquared, 0) || math.IsNaN(normSquared) {
		return nil, false
	}
	inverseNorm := 1 / math.Sqrt(normSquared)
	normalized := make([]float32, len(values))
	for index, value := range values {
		normalized[index] = float32(float64(value) * inverseNorm)
	}
	return normalized, true
}

// DotProductNormalizedEncoded compares a normalized query with a persisted
// normalized float32 vector without decoding or recomputing either norm.
func DotProductNormalizedEncoded(query []float32, encoded []byte) (float64, bool) {
	if len(query) == 0 || len(encoded) != len(query)*4 {
		return 0, false
	}
	var dot float64
	for index, queryValue := range query {
		if math.IsNaN(float64(queryValue)) || math.IsInf(float64(queryValue), 0) {
			return 0, false
		}
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return 0, false
		}
		dot += float64(queryValue) * float64(value)
	}
	if dot > 1 {
		dot = 1
	} else if dot < -1 {
		dot = -1
	}
	return dot, true
}

func CosineSimilarity(left, right []float32) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return 0
	}
	var dot, leftNorm, rightNorm float64
	for index := range left {
		a, b := float64(left[index]), float64(right[index])
		dot += a * b
		leftNorm += a * a
		rightNorm += b * b
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}

// CosineSimilarityEncoded calculates cosine similarity directly from the
// persisted little-endian float32 representation. It avoids allocating a
// decoded []float32 for every candidate scanned by semantic search.
func CosineSimilarityEncoded(query []float32, encoded []byte) (float64, bool) {
	if len(query) == 0 || len(encoded) != len(query)*4 {
		return 0, false
	}
	var dot, queryNorm, vectorNorm float64
	for index, queryValue := range query {
		if math.IsNaN(float64(queryValue)) || math.IsInf(float64(queryValue), 0) {
			return 0, false
		}
		value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[index*4:]))
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return 0, false
		}
		left, right := float64(queryValue), float64(value)
		dot += left * right
		queryNorm += left * left
		vectorNorm += right * right
	}
	if queryNorm == 0 || vectorNorm == 0 {
		return 0, true
	}
	return dot / (math.Sqrt(queryNorm) * math.Sqrt(vectorNorm)), true
}
