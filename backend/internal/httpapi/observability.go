package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"
)

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

type requestBodyIdleTimeout struct {
	body       io.ReadCloser
	controller *http.ResponseController
	timeout    time.Duration
}

func (body *requestBodyIdleTimeout) Read(p []byte) (int, error) {
	if body.controller != nil {
		err := body.controller.SetReadDeadline(time.Now().Add(body.timeout))
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			return 0, err
		}
	}
	n, err := body.body.Read(p)
	if err != nil && body.controller != nil {
		_ = body.controller.SetReadDeadline(time.Time{})
	}
	return n, err
}

func (body *requestBodyIdleTimeout) Close() error {
	err := body.body.Close()
	if body.controller != nil {
		_ = body.controller.SetReadDeadline(time.Time{})
	}
	return err
}

func (w *statusRecorder) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusRecorder) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += n
	return n, err
}

func observability(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID, err := newID()
		if err != nil {
			requestID = strconv.FormatInt(time.Now().UnixNano(), 36)
		}
		w.Header().Set("X-Request-ID", requestID)

		recorder := &statusRecorder{ResponseWriter: w}
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = &requestBodyIdleTimeout{
				body: r.Body, controller: http.NewResponseController(recorder), timeout: 60 * time.Second,
			}
		}
		started := time.Now()
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.Error("HTTP handler panic",
					"request_id", requestID,
					"method", r.Method,
					"path", r.URL.Path,
					"panic", fmt.Sprint(recovered),
					"stack", string(debug.Stack()),
				)
				if recorder.status == 0 {
					writeError(recorder, http.StatusInternalServerError, "internal_error", "Internal server error")
				}
			}

			status := recorder.status
			if status == 0 {
				status = http.StatusOK
			}
			attributes := []any{
				"request_id", requestID,
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", recorder.bytes,
				"duration_ms", time.Since(started).Milliseconds(),
			}
			if errorCode := recorder.Header().Get("X-Error-Code"); errorCode != "" {
				attributes = append(attributes, "error_code", errorCode)
			}
			switch {
			case status >= 500:
				slog.Error("HTTP request completed", attributes...)
			case status >= 400:
				slog.Warn("HTTP request completed", attributes...)
			default:
				slog.Info("HTTP request completed", attributes...)
			}
		}()

		next.ServeHTTP(recorder, r)
	})
}
