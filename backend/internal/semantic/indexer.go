package semantic

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	ModelID          = "minishlab/blink-multilingual-64M-int8"
	Dimensions       = 256
	batchSize        = 12
	maxInputBytes    = 16 * 1024
	workerTimeout    = 10 * time.Minute
	retryDelay       = 20 * time.Second
	idlePollInterval = 30 * time.Second
)

type Indexer struct {
	db         *sql.DB
	workerPath string
	wake       chan struct{}
	errorMu    sync.RWMutex
	lastError  string
}

type noteSnapshot struct {
	ID        string
	Title     string
	Type      string
	Content   string
	UpdatedAt string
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
	indexer := &Indexer{db: db, workerPath: workerPath, wake: make(chan struct{}, 1)}
	indexer.Wake()
	go indexer.run()
	return indexer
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

func (i *Indexer) run() {
	for {
		notes, err := i.pendingBatch()
		if err != nil {
			i.setError(err)
			slog.Error("semantic index: load pending notes", "error", err)
			time.Sleep(retryDelay)
			continue
		}
		if len(notes) == 0 {
			select {
			case <-i.wake:
			case <-time.After(idlePollInterval):
			}
			continue
		}
		if err := i.processBatch(notes); err != nil {
			i.setError(err)
			slog.Error("semantic index: process note batch", "count", len(notes), "error", err)
			time.Sleep(retryDelay)
			continue
		}
		i.setError(nil)
	}
}

func (i *Indexer) pendingBatch() ([]noteSnapshot, error) {
	rows, err := i.db.Query(`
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
	defer rows.Close()
	notes := make([]noteSnapshot, 0, batchSize)
	for rows.Next() {
		var note noteSnapshot
		if err := rows.Scan(&note.ID, &note.Title, &note.Type, &note.Content, &note.UpdatedAt); err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, rows.Err()
}

func (i *Indexer) processBatch(notes []noteSnapshot) error {
	indexable := make([]noteSnapshot, 0, len(notes))
	for _, note := range notes {
		if HasMeaningfulContent(note.Type, note.Content) {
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

		ctx, cancel := context.WithTimeout(context.Background(), workerTimeout)
		defer cancel()
		command := exec.CommandContext(ctx, i.workerPath)
		// Keep semantic indexing from monopolizing small home-server CPUs.
		command.Env = append(os.Environ(), "RAYON_NUM_THREADS=2")
		command.Stdin = bytes.NewReader(payload)
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		command.Stdout = &stdout
		command.Stderr = &stderr
		if err := command.Run(); err != nil {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = err.Error()
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return fmt.Errorf("embedding worker timed out after %s", workerTimeout)
			}
			return fmt.Errorf("embedding worker failed: %s", detail)
		}

		var response workerResponse
		if err := json.Unmarshal(stdout.Bytes(), &response); err != nil {
			return fmt.Errorf("decode embedding worker response: %w", err)
		}
		if response.ModelID != ModelID || response.Dimensions != Dimensions {
			return fmt.Errorf("embedding worker returned incompatible model %q with %d dimensions", response.ModelID, response.Dimensions)
		}
		if len(response.Items) != len(indexable) {
			return fmt.Errorf("embedding worker returned %d vectors for %d notes", len(response.Items), len(indexable))
		}

		for _, item := range response.Items {
			if len(item.Embedding) != Dimensions {
				return fmt.Errorf("embedding for note %s has %d dimensions", item.ID, len(item.Embedding))
			}
			for _, value := range item.Embedding {
				if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
					return fmt.Errorf("embedding for note %s contains a non-finite value", item.ID)
				}
			}
			byID[item.ID] = item.Embedding
		}
	}

	tx, err := i.db.Begin()
	if err != nil {
		return fmt.Errorf("begin embedding transaction: %w", err)
	}
	defer tx.Rollback()
	for _, note := range notes {
		var currentUpdatedAt string
		err := tx.QueryRow(`SELECT updated_at FROM notes WHERE id = ? AND is_deleted = 0`, note.ID).Scan(&currentUpdatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("check note %s before storing embedding: %w", note.ID, err)
		}
		if currentUpdatedAt != note.UpdatedAt {
			continue
		}
		if !HasMeaningfulContent(note.Type, note.Content) {
			// Notes without body text must not feed recommendations. Remove any
			// stale embedding and remember this version so it is not retried.
			if _, err := tx.Exec(`DELETE FROM note_embeddings WHERE note_id = ?`, note.ID); err != nil {
				return fmt.Errorf("delete embedding for empty note %s: %w", note.ID, err)
			}
			if _, err := tx.Exec(`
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
			return fmt.Errorf("embedding worker omitted note %s", note.ID)
		}
		_, err = tx.Exec(`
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
		if _, err := tx.Exec(`DELETE FROM note_embedding_skips WHERE note_id = ?`, note.ID); err != nil {
			return fmt.Errorf("clear skip for note %s: %w", note.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit note embeddings: %w", err)
	}
	slog.Info("semantic index: note embeddings updated", "count", len(indexable), "skipped", len(notes)-len(indexable), "model", ModelID)
	return nil
}

// HasMeaningfulContent reports whether a note has body text to index. Titles
// alone are not enough: embedding them produces vectors for empty notes that
// then show up as unrelated recommendations.
func HasMeaningfulContent(noteType, content string) bool {
	return noteBody(noteType, content) != ""
}

func noteBody(noteType, content string) string {
	body := strings.TrimSpace(content)
	if noteType != "text" && noteType != "code" {
		var structured any
		if json.Unmarshal([]byte(content), &structured) == nil {
			var values []string
			collectStructuredText(structured, "", &values)
			body = strings.Join(values, "\n")
		}
	}
	return strings.TrimSpace(body)
}

func embeddingText(note noteSnapshot) string {
	body := noteBody(note.Type, note.Content)
	text := "Título: " + note.Title + "\nTipo: " + note.Type + "\n\n" + body
	return truncateUTF8(text, maxInputBytes)
}

func collectStructuredText(value any, key string, output *[]string) {
	switch item := value.(type) {
	case string:
		if !ignoredStructuredKey(key) {
			trimmed := strings.TrimSpace(item)
			if trimmed != "" {
				*output = append(*output, trimmed)
			}
		}
	case []any:
		for _, child := range item {
			collectStructuredText(child, key, output)
		}
	case map[string]any:
		keys := make([]string, 0, len(item))
		for childKey := range item {
			keys = append(keys, childKey)
		}
		sort.Strings(keys)
		for _, childKey := range keys {
			if !ignoredStructuredKey(childKey) {
				collectStructuredText(item[childKey], childKey, output)
			}
		}
	}
}

func ignoredStructuredKey(key string) bool {
	switch strings.ToLower(key) {
	case "id", "noteid", "attachmentid", "href", "url", "target", "rel",
		"style", "theme", "color", "stroke", "fill", "width", "height",
		"x", "y", "rotation", "opacity", "src", "source", "createdat",
		"updatedat", "position", "index", "language", "mime", "filename":
		return true
	default:
		return false
	}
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
