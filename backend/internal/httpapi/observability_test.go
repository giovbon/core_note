package httpapi

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type readDeadlineResponseWriter struct {
	header        http.Header
	status        int
	body          bytes.Buffer
	readDeadlines []time.Time
}

func (w *readDeadlineResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *readDeadlineResponseWriter) WriteHeader(status int) {
	w.status = status
}

func (w *readDeadlineResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *readDeadlineResponseWriter) SetReadDeadline(deadline time.Time) error {
	w.readDeadlines = append(w.readDeadlines, deadline)
	return nil
}

func TestObservabilityRenewsRequestBodyIdleDeadline(t *testing.T) {
	handler := observability(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
			return
		}
		_, _ = w.Write(body)
	}))
	request := httptest.NewRequest(http.MethodPost, "/api/test", strings.NewReader("payload"))
	response := &readDeadlineResponseWriter{}
	handler.ServeHTTP(response, request)

	if response.status != http.StatusOK || response.body.String() != "payload" {
		t.Fatalf("response = %d %q", response.status, response.body.String())
	}
	if len(response.readDeadlines) < 2 {
		t.Fatalf("SetReadDeadline calls = %d, want deadline refresh and reset", len(response.readDeadlines))
	}
	last := response.readDeadlines[len(response.readDeadlines)-1]
	if !last.IsZero() {
		t.Fatalf("final read deadline = %v, want cleared deadline", last)
	}
	for _, deadline := range response.readDeadlines[:len(response.readDeadlines)-1] {
		if deadline.IsZero() {
			t.Fatal("read deadline was cleared before request body reached EOF")
		}
	}
}
