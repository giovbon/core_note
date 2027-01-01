package semantic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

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
		modelID:       ModelKey(response.ModelID, response.ModelRevision),
		modelRevision: strings.ToLower(response.ModelRevision),
		dimensions:    response.Dimensions,
		vectors:       vectors,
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
