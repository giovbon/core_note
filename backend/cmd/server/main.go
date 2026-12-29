package main

import (
	"context"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"example.com/notes-core/backend/internal/database"
	"example.com/notes-core/backend/internal/httpapi"
	"example.com/notes-core/backend/internal/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dbPath := flag.String("db", defaultDBPath(), "SQLite database file")
	blobDir := flag.String("blobs", "", "directory for content-addressed attachment files")
	authPassword := os.Getenv("NOTES_AUTH_PASSWORD")
	flag.Parse()
	if strings.TrimSpace(*blobDir) == "" {
		*blobDir = filepath.Join(filepath.Dir(*dbPath), "blobs")
	}
	if !isLoopbackListenAddress(*addr) && authPassword == "" {
		slog.Error("refusing to listen on a non-loopback address without NOTES_AUTH_PASSWORD")
		os.Exit(1)
	}

	if err := os.MkdirAll(filepath.Dir(*dbPath), 0o755); err != nil {
		slog.Error("create database directory", "error", err)
		os.Exit(1)
	}

	db, err := database.Open(*dbPath)
	if err != nil {
		slog.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := os.MkdirAll(*blobDir, 0o700); err != nil {
		slog.Error("create blob storage directory", "error", err)
		os.Exit(1)
	}
	workerPath := findEmbeddingWorker()
	if workerPath == "" {
		slog.Warn("semantic recommendations are disabled; build embedding-worker or set NOTES_EMBEDDING_WORKER")
	} else {
		slog.Info("semantic embedding worker enabled", "path", workerPath)
	}
	handler, err := httpapi.NewWithOptions(db, web.FS(), *blobDir, authPassword, httpapi.ServerOptions{
		EmbeddingWorkerPath: workerPath,
		TrustedProxies:      os.Getenv("NOTES_TRUSTED_PROXIES"),
	})
	if err != nil {
		slog.Error("configure server", "error", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		// Bounds slow request bodies (including uploads) without cutting off
		// long-running backup/export downloads, so WriteTimeout stays unset.
		ReadTimeout:    60 * time.Second,
		IdleTimeout:    60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("Notes Core listening", "address", "http://"+*addr, "database", *dbPath, "blob_directory", *blobDir)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server failed", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("HTTP server shutdown", "error", err)
	}

	closeCtx, closeCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer closeCancel()
	if err := handler.Close(closeCtx); err != nil {
		slog.Error("application background shutdown", "error", err)
		// Do not close SQLite while a cancelled maintenance routine is still
		// unwinding; the second call waits for the same shutdown to finish.
		if waitErr := handler.Close(context.Background()); waitErr != nil {
			slog.Error("wait for application background shutdown", "error", waitErr)
		}
	}
}

func defaultDBPath() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		return filepath.Join("data", "notes.db")
	}
	return filepath.Join(base, "notes-core", "notes.db")
}

// findEmbeddingWorker locates the optional Rust helper next to the Go binary.
// NOTES_EMBEDDING_WORKER=off explicitly disables semantic indexing.
func findEmbeddingWorker() string {
	if configured, exists := os.LookupEnv("NOTES_EMBEDDING_WORKER"); exists {
		if strings.EqualFold(strings.TrimSpace(configured), "off") || strings.TrimSpace(configured) == "0" {
			return ""
		}
		if strings.TrimSpace(configured) != "" {
			if path := executableFile(configured); path != "" {
				return path
			}
			slog.Warn("configured embedding worker is not executable", "path", configured)
		}
	}
	if executable, err := os.Executable(); err == nil {
		if path := executableFile(filepath.Join(filepath.Dir(executable), "notes-embeddings")); path != "" {
			return path
		}
	}
	if path, err := exec.LookPath("notes-embeddings"); err == nil {
		return path
	}
	return ""
}

func executableFile(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return ""
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	return absolute
}

// isLoopbackListenAddress treats wildcard and unparseable listen hosts as
// network-exposed. Only localhost and explicit loopback IPs are local-only.
func isLoopbackListenAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil || host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
