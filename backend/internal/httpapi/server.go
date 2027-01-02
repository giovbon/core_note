package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	pathpkg "path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"example.com/notes-core/backend/internal/semantic"
)

const maxRequestBodyBytes = 8 << 20

type Handler struct {
	http.Handler
	server *Server
}

// Close stops application background services. Call it after http.Server.Shutdown
// and before closing the SQLite database.
func (h *Handler) Close(ctx context.Context) error {
	if h == nil || h.server == nil {
		return nil
	}
	return h.server.Close(ctx)
}

type Server struct {
	db             *sql.DB
	static         fs.FS
	mux            *http.ServeMux
	blobDir        string
	blobMu         sync.Mutex
	auth           *authManager
	trustedProxies []netip.Prefix
	indexer        *semantic.Indexer
	ctx            context.Context
	cancel         context.CancelFunc
	maintenance    sync.WaitGroup
	closeOnce      sync.Once
	closeDone      chan struct{}
}

func New(db *sql.DB, static fs.FS) *Handler {
	return NewWithBlobDir(db, static, filepath.Join("data", "blobs"))
}

// NewWithBlobDir configures the filesystem directory used for content-addressed
// attachment data. Keep this directory together with the SQLite database in backups.
func NewWithBlobDir(db *sql.DB, static fs.FS, blobDir string) *Handler {
	return newServerHandler(db, static, blobDir, nil, "", nil)
}

// ServerOptions configures optional server integrations.
type ServerOptions struct {
	EmbeddingWorkerPath string
	// TrustedProxies is a comma-separated list of IPs or CIDR ranges allowed to
	// supply X-Forwarded-* headers. Empty trusts loopback peers only.
	TrustedProxies string
}

// NewWithBlobDirAndAuth enables single-password sessions when password is not
// empty. An empty password keeps the local-only development mode unauthenticated.
func NewWithBlobDirAndAuth(db *sql.DB, static fs.FS, blobDir, password string) (*Handler, error) {
	return NewWithOptions(db, static, blobDir, password, ServerOptions{})
}

// NewWithBlobDirAndAuthAndEmbeddingWorker enables semantic recommendations when
// workerPath points to the optional Rust Model2Vec executable.
func NewWithBlobDirAndAuthAndEmbeddingWorker(db *sql.DB, static fs.FS, blobDir, password, workerPath string) (*Handler, error) {
	return NewWithOptions(db, static, blobDir, password, ServerOptions{EmbeddingWorkerPath: workerPath})
}

// NewWithOptions configures authentication, trusted reverse proxies and the
// optional embedding worker.
func NewWithOptions(db *sql.DB, static fs.FS, blobDir, password string, options ServerOptions) (*Handler, error) {
	trustedProxies, err := parseTrustedProxies(options.TrustedProxies)
	if err != nil {
		return nil, err
	}
	var auth *authManager
	if password != "" {
		auth, err = newAuthManagerWithProxies(password, trustedProxies)
		if err != nil {
			return nil, err
		}
	}
	return newServerHandler(db, static, blobDir, auth, options.EmbeddingWorkerPath, trustedProxies), nil
}

func newServerHandler(db *sql.DB, static fs.FS, blobDir string, auth *authManager, workerPath string, trustedProxies []netip.Prefix) *Handler {
	if strings.TrimSpace(blobDir) == "" {
		blobDir = filepath.Join("data", "blobs")
	}
	if trustedProxies == nil {
		trustedProxies = defaultTrustedProxyPrefixes
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		db: db, static: static, mux: http.NewServeMux(), blobDir: blobDir,
		auth: auth, trustedProxies: append([]netip.Prefix(nil), trustedProxies...),
		indexer: semantic.NewIndexer(db, workerPath),
		ctx:     ctx, cancel: cancel, closeDone: make(chan struct{}),
	}
	s.routes()
	var next http.Handler = s.mux
	if auth != nil {
		next = auth.middleware(next)
	}
	handler := observability(s.securityHeaders(next))
	s.maintenance.Add(2)
	go func() {
		defer s.maintenance.Done()
		s.runInlineImageCleanupLoop(ctx)
	}()
	go func() {
		defer s.maintenance.Done()
		s.runLimboCleanupLoop(ctx)
	}()
	return &Handler{Handler: handler, server: s}
}

// Close cancels maintenance and semantic indexing before the caller closes the
// shared SQLite connection pool.
func (s *Server) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.closeDone == nil {
		if s.cancel != nil {
			s.cancel()
		}
		if s.indexer != nil {
			return s.indexer.Close(ctx)
		}
		return nil
	}
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		go func() {
			if s.indexer != nil {
				_ = s.indexer.Close(context.Background())
			}
			s.maintenance.Wait()
			close(s.closeDone)
		}()
	})
	if s.closeDone == nil {
		return nil
	}
	select {
	case <-s.closeDone:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/health", s.health)
	s.mux.HandleFunc("POST /api/web/capture", s.fetchWebPage)
	s.mux.HandleFunc("POST /api/web/capture/suggestions", s.captureSuggestions)
	s.mux.HandleFunc("GET /api/auth/status", s.authStatus)
	s.mux.HandleFunc("POST /api/auth/login", s.authLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.authLogout)
	s.mux.HandleFunc("GET /api/settings", s.getSettings)
	s.mux.HandleFunc("PUT /api/settings", s.updateSettings)
	s.mux.HandleFunc("GET /api/tree", s.tree)
	s.mux.HandleFunc("GET /api/notes/{id}/path", s.notePath)
	s.mux.HandleFunc("GET /api/notes/{id}/recommendations", s.noteRecommendations)
	s.mux.HandleFunc("GET /api/notes/{id}", s.getNote)
	s.mux.HandleFunc("GET /api/notes/{id}/view", s.getNoteView)
	s.mux.HandleFunc("PUT /api/notes/{id}/view", s.setNoteView)
	s.mux.HandleFunc("PUT /api/notes/{id}/code-language", s.setCodeLanguage)
	s.mux.HandleFunc("GET /api/notes/{id}/videos/{blockId}/progress", s.getYouTubeVideoProgress)
	s.mux.HandleFunc("PUT /api/notes/{id}/videos/{blockId}/progress", s.setYouTubeVideoProgress)
	s.mux.HandleFunc("POST /api/notes", s.createNote)
	s.mux.HandleFunc("PATCH /api/notes/{id}", s.updateNote)
	s.mux.HandleFunc("DELETE /api/notes/{id}", s.deleteNote)
	s.mux.HandleFunc("POST /api/notes/{id}/restore", s.restoreNote)
	s.mux.HandleFunc("GET /api/limbo", s.limboTree)
	s.mux.HandleFunc("DELETE /api/limbo/{id}", s.permanentlyDeleteLimboNote)
	s.mux.HandleFunc("POST /api/branches", s.createBranch)
	s.mux.HandleFunc("PATCH /api/branches/{id}", s.updateBranch)
	s.mux.HandleFunc("GET /api/branches/{id}/organize", s.organizeSuggestions)
	s.mux.HandleFunc("DELETE /api/branches/{id}", s.deleteBranch)
	s.mux.HandleFunc("GET /api/notes/{id}/backlinks", s.backlinks)
	s.mux.HandleFunc("GET /api/notes/{id}/links", s.outgoingLinks)
	s.mux.HandleFunc("GET /api/notes/{id}/attributes", s.listAttributes)
	s.mux.HandleFunc("GET /api/notes/{id}/inherited-attributes", s.listInheritedAttributes)
	s.mux.HandleFunc("GET /api/notes/{id}/attachments", s.listAttachments)
	s.mux.HandleFunc("POST /api/notes/{id}/attachments", s.uploadAttachment)
	s.mux.HandleFunc("GET /api/attachments", s.listAttachmentsByParent)
	s.mux.HandleFunc("PATCH /api/attachments/{id}", s.moveAttachment)
	s.mux.HandleFunc("GET /api/backup", s.downloadBackup)
	s.mux.HandleFunc("GET /api/export", s.downloadExport)
	s.mux.HandleFunc("GET /api/attachments/{id}/download", s.downloadAttachment)
	s.mux.HandleFunc("DELETE /api/attachments/{id}", s.deleteAttachment)
	s.mux.HandleFunc("POST /api/notes/{id}/attributes", s.createAttribute)
	s.mux.HandleFunc("PATCH /api/attributes/{id}", s.updateAttribute)
	s.mux.HandleFunc("DELETE /api/attributes/{id}", s.deleteAttribute)
	s.mux.HandleFunc("GET /api/search", s.search)
	s.mux.HandleFunc("GET /api/search/hybrid", s.hybridSearch)
	s.mux.HandleFunc("GET /api/tasks", s.tasks)
	s.mux.HandleFunc("GET /api/notes/suggest", s.suggestNotes)
	s.mux.HandleFunc("/", s.serveFrontend)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.db.PingContext(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "Database is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) serveFrontend(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not_found", "API endpoint not found")
		return
	}
	assetPath := strings.TrimPrefix(r.URL.Path, "/")
	if assetPath == "" {
		assetPath = "index.html"
	}
	servedFile := assetPath
	data, err := fs.ReadFile(s.static, assetPath)
	if err != nil {
		// Missing hashed assets must not masquerade as the SPA entry point.
		if strings.HasPrefix(assetPath, "assets/") {
			writeError(w, http.StatusNotFound, "asset_not_found", "Asset not found")
			return
		}
		// Client-side routes fall back to the SPA entry point.
		servedFile = "index.html"
		data, err = fs.ReadFile(s.static, servedFile)
		if err != nil {
			writeError(w, http.StatusNotFound, "frontend_not_built", "Frontend assets not found; run npm run build in frontend/")
			return
		}
	}
	ext := pathpkg.Ext(servedFile)
	contentType := mime.TypeByExtension(ext)
	switch ext {
	case ".js", ".mjs":
		contentType = "text/javascript; charset=utf-8"
	case ".css":
		contentType = "text/css; charset=utf-8"
	case ".html":
		contentType = "text/html; charset=utf-8"
	case ".json":
		contentType = "application/json; charset=utf-8"
	case ".svg":
		contentType = "image/svg+xml"
	case ".woff2":
		contentType = "font/woff2"
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if strings.HasPrefix(servedFile, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, servedFile, time.Time{}, bytes.NewReader(data))
}

const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self' 'wasm-unsafe-eval' https://www.youtube.com https://s.ytimg.com; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data:; " +
	"connect-src 'self' https://www.youtube.com https://www.youtube-nocookie.com https://s.ytimg.com; " +
	"media-src 'self' blob:; " +
	"worker-src 'self' blob:; " +
	"frame-src 'self' blob: https://www.youtube-nocookie.com https://www.youtube.com; " +
	"object-src 'none'; " +
	"base-uri 'none'; " +
	"form-action 'self'; " +
	"frame-ancestors 'self'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		if requestIsHTTPS(r, s.trustedProxies) {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds the 8 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON request body")
		}
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds the 8 MiB limit")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_json", "Request body must contain exactly one JSON value")
		}
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("write JSON response", "error", err, "request_id", w.Header().Get("X-Request-ID"))
	}
}

type apiError struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"requestId,omitempty"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("X-Error-Code", code)
	payload := apiError{}
	payload.Error.Code = code
	payload.Error.Message = message
	payload.Error.RequestID = w.Header().Get("X-Request-ID")
	writeJSON(w, status, payload)
}
