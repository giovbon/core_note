// Command perf-scale measures the real Notes Core server process against
// isolated synthetic notebooks. It reports API latency, process RSS, CPU time
// and database size as the number of notes grows. It never opens the user's
// configured database: every scenario uses a temporary SQLite file.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"example.com/notes-core/backend/internal/database"
)

const (
	defaultSizes     = "1000,10000,50000"
	serverStartupTTL = 15 * time.Second
	clockTicksPerSec = 100 // Linux USER_HZ on the supported platforms.
)

type options struct {
	sizes       []int
	iterations  int
	writes      int
	concurrency int
	duration    time.Duration
	serverBin   string
	keep        bool
	jsonOutput  bool
}

type latencySummary struct {
	Samples int     `json:"samples"`
	Errors  int     `json:"errors,omitempty"`
	MinMs   float64 `json:"minMs"`
	P50Ms   float64 `json:"p50Ms"`
	P95Ms   float64 `json:"p95Ms"`
	P99Ms   float64 `json:"p99Ms"`
	MaxMs   float64 `json:"maxMs"`
	MeanMs  float64 `json:"meanMs"`
}

type mixedResult struct {
	Requests    int64          `json:"requests"`
	Errors      int64          `json:"errors"`
	WallSeconds float64        `json:"wallSeconds"`
	Throughput  float64        `json:"throughputRps"`
	CPUPercent  float64        `json:"cpuPercent"`
	Latency     latencySummary `json:"latency"`
	SampleError string         `json:"sampleError,omitempty"`
}

type sizeResult struct {
	Notes          int                       `json:"notes"`
	SeedSeconds    float64                   `json:"seedSeconds"`
	DBBytes        int64                     `json:"dbBytes"`
	ProcAvailable  bool                      `json:"procAvailable"`
	RSSIdleMB      float64                   `json:"rssIdleMB"`
	RSSPeakMB      float64                   `json:"rssPeakMB"`
	RSSFinalMB     float64                   `json:"rssFinalMB"`
	SequentialCPU  float64                   `json:"sequentialCpuSeconds"`
	SequentialWall float64                   `json:"sequentialWallSeconds"`
	ReadLatency    map[string]latencySummary `json:"latencies"`
	Mixed          mixedResult               `json:"mixed"`
}

func main() {
	opts, err := parseOptions()
	if err != nil {
		fatalf("%v", err)
	}

	backendRoot, err := findBackendRoot()
	if err != nil {
		fatalf("%v", err)
	}
	workDir, err := os.MkdirTemp("", "notes-core-perf-*")
	if err != nil {
		fatalf("create temporary directory: %v", err)
	}
	if opts.keep {
		fmt.Fprintf(os.Stderr, "keeping temporary files in %s\n", workDir)
	} else {
		defer os.RemoveAll(workDir)
	}

	serverBin := opts.serverBin
	if serverBin == "" {
		serverBin = filepath.Join(workDir, "notes-core")
		fmt.Fprintln(os.Stderr, "building Notes Core server binary...")
		build := exec.Command("go", "build", "-o", serverBin, "./cmd/server")
		build.Dir = backendRoot
		build.Stdout = os.Stderr
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			fatalf("build server binary: %v", err)
		}
	}

	results := make([]sizeResult, 0, len(opts.sizes))
	for _, size := range opts.sizes {
		fmt.Fprintf(os.Stderr, "measuring notebook with %d notes...\n", size)
		result, err := runSize(opts, serverBin, workDir, size)
		if err != nil {
			fatalf("notes=%d: %v", size, err)
		}
		results = append(results, result)
	}

	if opts.jsonOutput {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(results); err != nil {
			fatalf("encode JSON: %v", err)
		}
		return
	}
	printReport(results)
}

func parseOptions() (options, error) {
	var opts options
	sizesRaw := flag.String("sizes", defaultSizes, "comma-separated note counts (for example 1000,10000,50000)")
	flag.IntVar(&opts.iterations, "iterations", 30, "sequential requests per read scenario")
	flag.IntVar(&opts.writes, "writes", 15, "create/update/delete cycles per notebook")
	flag.IntVar(&opts.concurrency, "concurrency", 8, "concurrent workers in the mixed read phase")
	flag.DurationVar(&opts.duration, "duration", 2*time.Second, "duration of the mixed read phase")
	flag.StringVar(&opts.serverBin, "server", "", "prebuilt notes-core binary (default: build ./cmd/server)")
	flag.BoolVar(&opts.keep, "keep", false, "keep temporary databases and server logs")
	flag.BoolVar(&opts.jsonOutput, "json", false, "print machine-readable JSON instead of tables")
	flag.Parse()

	if opts.iterations < 1 {
		return opts, errors.New("-iterations must be at least 1")
	}
	if opts.writes < 0 {
		return opts, errors.New("-writes cannot be negative")
	}
	if opts.concurrency < 1 {
		return opts, errors.New("-concurrency must be at least 1")
	}
	if opts.duration < 0 {
		return opts, errors.New("-duration cannot be negative")
	}
	if strings.TrimSpace(*sizesRaw) == "" {
		return opts, errors.New("-sizes cannot be empty")
	}
	for _, raw := range strings.Split(*sizesRaw, ",") {
		size, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || size < 100 {
			return opts, fmt.Errorf("invalid note count %q (minimum 100)", raw)
		}
		opts.sizes = append(opts.sizes, size)
	}
	return opts, nil
}

func findBackendRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "cmd", "server")); err == nil {
				return dir, nil
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not locate the backend module; run from the backend directory")
		}
		dir = parent
	}
}

func runSize(opts options, serverBin, workDir string, noteCount int) (sizeResult, error) {
	runDir := filepath.Join(workDir, fmt.Sprintf("notes-%d", noteCount))
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return sizeResult{}, err
	}
	dbPath := filepath.Join(runDir, "notes.db")
	blobDir := filepath.Join(runDir, "blobs")

	seedStart := time.Now()
	seed, err := seedDatabase(dbPath, noteCount)
	if err != nil {
		return sizeResult{}, err
	}
	seedDuration := time.Since(seedStart)

	server, err := startServer(serverBin, dbPath, blobDir, filepath.Join(runDir, "server.log"))
	if err != nil {
		return sizeResult{}, err
	}
	defer server.stop()

	client := newHTTPClient()
	baseURL := "http://" + server.addr
	result := sizeResult{
		Notes:       noteCount,
		SeedSeconds: seedDuration.Seconds(),
		DBBytes:     seed.dbBytes,
		ReadLatency: make(map[string]latencySummary),
	}
	procAvailable := procFSExists()
	result.ProcAvailable = procAvailable

	time.Sleep(150 * time.Millisecond)
	pid := server.cmd.Process.Pid
	if procAvailable {
		result.RSSIdleMB = procRSSMB(pid)
	}

	if err := warmUp(client, baseURL, seed.rootID); err != nil {
		return sizeResult{}, err
	}

	treeFirstURL := baseURL + "/api/tree?limit=100&parentId=" + url.QueryEscape(seed.rootID)
	deepOffset := noteCount - 100
	if deepOffset < 0 {
		deepOffset = 0
	}
	treeDeepURL := baseURL + "/api/tree?limit=100&offset=" + strconv.Itoa(deepOffset) + "&parentId=" + url.QueryEscape(seed.rootID)
	searchURL := baseURL + "/api/search?limit=50&q=" + url.QueryEscape("needle")
	suggestURL := baseURL + "/api/notes/suggest?q=" + url.QueryEscape("Synthetic")

	noteURL := func(index int) string {
		noteID := seed.noteIDs[(index*7919+13)%len(seed.noteIDs)]
		return baseURL + "/api/notes/" + url.QueryEscape(noteID)
	}

	seqStart := time.Now()
	cpuBeforeSeq := procCPUSeconds(pid)
	scenarios := []struct {
		name string
		fn   func(i int) error
	}{
		{"tree_first", func(int) error { return getExpectOK(client, treeFirstURL) }},
		{"tree_deep", func(int) error { return getExpectOK(client, treeDeepURL) }},
		{"note_get", func(i int) error { return getExpectOK(client, noteURL(i)) }},
		{"search", func(int) error { return getExpectOK(client, searchURL) }},
		{"suggest", func(int) error { return getExpectOK(client, suggestURL) }},
	}
	for _, scenario := range scenarios {
		summary, err := measureSequential(opts.iterations, scenario.fn)
		if err != nil {
			return sizeResult{}, fmt.Errorf("%s: %w", scenario.name, err)
		}
		result.ReadLatency[scenario.name] = summary
	}

	writeSummary, err := measureWrites(client, baseURL, seed.rootID, opts.writes)
	if err != nil {
		return sizeResult{}, err
	}
	for name, summary := range writeSummary {
		result.ReadLatency[name] = summary
	}
	cpuAfterSeq := procCPUSeconds(pid)
	result.SequentialCPU = math.Max(0, cpuAfterSeq-cpuBeforeSeq)
	result.SequentialWall = time.Since(seqStart).Seconds()

	if opts.duration > 0 {
		cpuBeforeMixed := procCPUSeconds(pid)
		mixed := runMixed(client, baseURL, seed.rootID, seed.noteIDs, opts.concurrency, opts.duration)
		cpuAfterMixed := procCPUSeconds(pid)
		if mixed.WallSeconds > 0 {
			mixed.CPUPercent = math.Max(0, cpuAfterMixed-cpuBeforeMixed) / mixed.WallSeconds * 100
		}
		result.Mixed = mixed
	}

	if procAvailable {
		result.RSSPeakMB = procPeakRSSMB(pid)
		result.RSSFinalMB = procRSSMB(pid)
	}
	server.stop()
	return result, nil
}

type seedInfo struct {
	rootID  string
	noteIDs []string
	dbBytes int64
}

func seedDatabase(dbPath string, noteCount int) (seedInfo, error) {
	db, err := database.Open(dbPath)
	if err != nil {
		return seedInfo{}, fmt.Errorf("open benchmark database: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()

	tx, err := db.Begin()
	if err != nil {
		return seedInfo{}, fmt.Errorf("begin seed transaction: %w", err)
	}
	rollback := true
	defer func() {
		if rollback {
			_ = tx.Rollback()
		}
	}()

	const timestamp = "2026-01-01T00:00:00Z"
	rootID := fmt.Sprintf("%032x", 1)
	rootBranchID := fmt.Sprintf("%032x", 100_000_000)
	if _, err := tx.Exec(
		"INSERT INTO notes(id, title, type, mime, content, created_at, updated_at) VALUES(?, 'Perf notebook', 'text', 'text/plain', 'Synthetic notebook root', ?, ?)",
		rootID, timestamp, timestamp,
	); err != nil {
		return seedInfo{}, fmt.Errorf("insert root note: %w", err)
	}
	if _, err := tx.Exec(
		"INSERT INTO branches(id, parent_id, child_id, position, created_at) VALUES(?, NULL, ?, 0, ?)",
		rootBranchID, rootID, timestamp,
	); err != nil {
		return seedInfo{}, fmt.Errorf("insert root branch: %w", err)
	}

	noteStmt, err := tx.Prepare(
		"INSERT INTO notes(id, title, type, mime, content, created_at, updated_at) VALUES(?, ?, 'text', 'text/plain', ?, ?, ?)",
	)
	if err != nil {
		return seedInfo{}, fmt.Errorf("prepare note insert: %w", err)
	}
	defer noteStmt.Close()
	branchStmt, err := tx.Prepare(
		"INSERT INTO branches(id, parent_id, child_id, position, created_at) VALUES(?, ?, ?, ?, ?)",
	)
	if err != nil {
		return seedInfo{}, fmt.Errorf("prepare branch insert: %w", err)
	}
	defer branchStmt.Close()

	noteIDs := make([]string, 0, noteCount)
	for i := 0; i < noteCount; i++ {
		id := fmt.Sprintf("%032x", i+2)
		title := fmt.Sprintf("Synthetic note %06d", i)
		content := fmt.Sprintf(
			"Nota sintética %06d para medição de desempenho.\n\n%s",
			i,
			strings.Repeat("O aplicativo armazena notas em SQLite e pesquisa usando FTS5. ", 5),
		)
		if i%10 == 0 {
			content += " needle"
		}
		if _, err := noteStmt.Exec(id, title, content, timestamp, timestamp); err != nil {
			return seedInfo{}, fmt.Errorf("insert note %d: %w", i, err)
		}
		if _, err := branchStmt.Exec(fmt.Sprintf("%032x", 200_000_000+i), rootID, id, i, timestamp); err != nil {
			return seedInfo{}, fmt.Errorf("insert branch %d: %w", i, err)
		}
		noteIDs = append(noteIDs, id)
	}
	if err := tx.Commit(); err != nil {
		return seedInfo{}, fmt.Errorf("commit seed transaction: %w", err)
	}
	rollback = false

	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return seedInfo{}, fmt.Errorf("checkpoint benchmark database: %w", err)
	}
	if err := db.Close(); err != nil {
		return seedInfo{}, fmt.Errorf("close benchmark database: %w", err)
	}
	closed = true

	var dbBytes int64
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		info, err := os.Stat(path)
		if err == nil {
			dbBytes += info.Size()
		}
	}
	return seedInfo{rootID: rootID, noteIDs: noteIDs, dbBytes: dbBytes}, nil
}

type serverProcess struct {
	cmd     *exec.Cmd
	addr    string
	done    chan struct{}
	waitErr error
	logPath string
	logFile *os.File
}

func startServer(serverBin, dbPath, blobDir, logPath string) (*serverProcess, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("reserve local port: %w", err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		return nil, fmt.Errorf("release local port: %w", err)
	}

	if err := os.MkdirAll(blobDir, 0o700); err != nil {
		return nil, fmt.Errorf("create blob directory: %w", err)
	}
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, fmt.Errorf("create server log: %w", err)
	}

	cmd := exec.Command(serverBin, "-addr", addr, "-db", dbPath, "-blobs", blobDir)
	cmd.Env = sanitizedServerEnv()
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return nil, fmt.Errorf("start server: %w", err)
	}
	process := &serverProcess{
		cmd: cmd, addr: addr, done: make(chan struct{}), logPath: logPath, logFile: logFile,
	}
	go func() {
		process.waitErr = cmd.Wait()
		_ = logFile.Close()
		close(process.done)
	}()

	healthClient := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(serverStartupTTL)
	healthURL := "http://" + addr + "/api/health"
	for {
		select {
		case <-process.done:
			return nil, fmt.Errorf("server exited during startup: %v\n%s", process.waitErr, tailFile(logPath, 20))
		default:
		}
		resp, requestErr := healthClient.Get(healthURL)
		if requestErr == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return process, nil
			}
		}
		if time.Now().After(deadline) {
			process.stop()
			return nil, fmt.Errorf("server did not become healthy within %s\n%s", serverStartupTTL, tailFile(logPath, 20))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func sanitizedServerEnv() []string {
	env := os.Environ()
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		key := strings.ToUpper(strings.SplitN(entry, "=", 2)[0])
		switch key {
		case "NOTES_AUTH_PASSWORD", "NOTES_EMBEDDING_WORKER", "NOTES_TRUSTED_PROXIES":
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "NOTES_EMBEDDING_WORKER=off")
}

func (p *serverProcess) stop() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	select {
	case <-p.done:
		return
	default:
	}
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.done:
	case <-time.After(10 * time.Second):
		_ = p.cmd.Process.Kill()
		<-p.done
	}
}

func tailFile(path string, lines int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return strings.Join(parts, "\n")
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     30 * time.Second,
		},
	}
}

func warmUp(client *http.Client, baseURL, rootID string) error {
	urls := []string{
		baseURL + "/api/tree?limit=100&parentId=" + url.QueryEscape(rootID),
		baseURL + "/api/search?limit=50&q=" + url.QueryEscape("needle"),
		baseURL + "/api/notes/suggest?q=" + url.QueryEscape("Synthetic"),
	}
	for i := 0; i < 3; i++ {
		for _, target := range urls {
			if err := getExpectOK(client, target); err != nil {
				return fmt.Errorf("warm-up: %w", err)
			}
		}
	}
	return nil
}

func getExpectOK(client *http.Client, target string) error {
	status, body, _, err := doHTTP(client, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("GET %s: status %d: %s", target, status, snippet(body))
	}
	return nil
}

func doHTTP(client *http.Client, method, target string, body []byte) (int, []byte, time.Duration, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequest(method, target, reader)
	if err != nil {
		return 0, nil, 0, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	start := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, time.Since(start), err
	}
	payload, readErr := io.ReadAll(response.Body)
	closeErr := response.Body.Close()
	duration := time.Since(start)
	if readErr != nil {
		return response.StatusCode, nil, duration, readErr
	}
	if closeErr != nil {
		return response.StatusCode, nil, duration, closeErr
	}
	return response.StatusCode, payload, duration, nil
}

func snippet(body []byte) string {
	const limit = 200
	if len(body) > limit {
		return string(body[:limit]) + "..."
	}
	return string(body)
}

func measureSequential(iterations int, fn func(i int) error) (latencySummary, error) {
	durations := make([]time.Duration, 0, iterations)
	for i := 0; i < iterations; i++ {
		start := time.Now()
		err := fn(i)
		duration := time.Since(start)
		if err != nil {
			return latencySummary{}, fmt.Errorf("request %d: %w", i, err)
		}
		durations = append(durations, duration)
	}
	return summarizeLatencies(durations, 0), nil
}

func measureWrites(client *http.Client, baseURL, rootID string, cycles int) (map[string]latencySummary, error) {
	created := make([]time.Duration, 0, cycles)
	updated := make([]time.Duration, 0, cycles)
	deleted := make([]time.Duration, 0, cycles)
	for i := 0; i < cycles; i++ {
		payload, err := json.Marshal(map[string]any{
			"title":    fmt.Sprintf("Perf write %03d", i),
			"type":     "text",
			"content":  "Synthetic write benchmark body needle",
			"parentId": rootID,
		})
		if err != nil {
			return nil, err
		}
		status, body, duration, err := doHTTP(client, http.MethodPost, baseURL+"/api/notes", payload)
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}
		if status != http.StatusCreated {
			return nil, fmt.Errorf("create note: status %d: %s", status, snippet(body))
		}
		created = append(created, duration)

		var note struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(body, &note); err != nil || note.ID == "" {
			return nil, fmt.Errorf("decode created note: %v body=%s", err, snippet(body))
		}

		status, body, duration, err = doHTTP(
			client,
			http.MethodPatch,
			baseURL+"/api/notes/"+url.PathEscape(note.ID),
			[]byte(`{"content":"Synthetic write benchmark updated body needle"}`),
		)
		if err != nil {
			return nil, fmt.Errorf("update request: %w", err)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("update note: status %d: %s", status, snippet(body))
		}
		updated = append(updated, duration)

		status, body, duration, err = doHTTP(
			client,
			http.MethodDelete,
			baseURL+"/api/notes/"+url.PathEscape(note.ID),
			nil,
		)
		if err != nil {
			return nil, fmt.Errorf("delete request: %w", err)
		}
		if status != http.StatusNoContent {
			return nil, fmt.Errorf("delete note: status %d: %s", status, snippet(body))
		}
		deleted = append(deleted, duration)
	}
	return map[string]latencySummary{
		"write_create": summarizeLatencies(created, 0),
		"write_update": summarizeLatencies(updated, 0),
		"write_delete": summarizeLatencies(deleted, 0),
	}, nil
}

func runMixed(client *http.Client, baseURL, rootID string, noteIDs []string, concurrency int, duration time.Duration) mixedResult {
	treeFirstURL := baseURL + "/api/tree?limit=100&parentId=" + url.QueryEscape(rootID)
	searchURL := baseURL + "/api/search?limit=50&q=" + url.QueryEscape("needle")
	suggestURL := baseURL + "/api/notes/suggest?q=" + url.QueryEscape("Synthetic")
	noteURL := func(index int) string {
		noteID := noteIDs[index%len(noteIDs)]
		return baseURL + "/api/notes/" + url.QueryEscape(noteID)
	}

	deadline := time.Now().Add(duration)
	var sequence atomic.Uint64
	var total atomic.Int64
	var failures atomic.Int64
	var sampleError atomic.Value

	perWorker := make([][]time.Duration, concurrency)
	var workers sync.WaitGroup
	start := time.Now()
	for worker := 0; worker < concurrency; worker++ {
		workers.Add(1)
		go func(workerIndex int) {
			defer workers.Done()
			local := make([]time.Duration, 0, 256)
			for time.Now().Before(deadline) {
				index := sequence.Add(1) - 1
				slot := index % 100
				var target string
				switch {
				case slot < 55:
					target = treeFirstURL
				case slot < 75:
					target = noteURL(int(index))
				case slot < 95:
					target = searchURL
				default:
					target = suggestURL
				}

				requestStart := time.Now()
				err := getExpectOK(client, target)
				elapsed := time.Since(requestStart)
				if err != nil {
					failures.Add(1)
					sampleError.CompareAndSwap(nil, err.Error())
					continue
				}
				local = append(local, elapsed)
				total.Add(1)
			}
			perWorker[workerIndex] = local
		}(worker)
	}
	workers.Wait()
	wall := time.Since(start)

	allDurations := make([]time.Duration, 0)
	for _, durations := range perWorker {
		allDurations = append(allDurations, durations...)
	}
	summary := summarizeLatencies(allDurations, int(failures.Load()))
	mixed := mixedResult{
		Requests:    total.Load(),
		Errors:      failures.Load(),
		WallSeconds: wall.Seconds(),
		Latency:     summary,
	}
	if wall > 0 {
		mixed.Throughput = float64(mixed.Requests) / wall.Seconds()
	}
	if value := sampleError.Load(); value != nil {
		mixed.SampleError = value.(string)
	}
	return mixed
}

func summarizeLatencies(durations []time.Duration, failures int) latencySummary {
	if len(durations) == 0 {
		return latencySummary{Errors: failures}
	}
	values := make([]float64, len(durations))
	var sum float64
	for i, duration := range durations {
		ms := float64(duration) / float64(time.Millisecond)
		values[i] = ms
		sum += ms
	}
	sort.Float64s(values)
	percentile := func(q float64) float64 {
		if len(values) == 1 {
			return values[0]
		}
		index := int(math.Ceil(q*float64(len(values)))) - 1
		if index < 0 {
			index = 0
		}
		if index >= len(values) {
			index = len(values) - 1
		}
		return values[index]
	}
	return latencySummary{
		Samples: len(values),
		Errors:  failures,
		MinMs:   values[0],
		P50Ms:   percentile(0.50),
		P95Ms:   percentile(0.95),
		P99Ms:   percentile(0.99),
		MaxMs:   values[len(values)-1],
		MeanMs:  sum / float64(len(values)),
	}
}

func procFSExists() bool {
	_, err := os.Stat("/proc/self/status")
	return err == nil
}

func procStatus(pid int) (rssKB, hwmKB float64, ok bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "VmRSS:":
			rssKB, _ = strconv.ParseFloat(fields[1], 64)
		case "VmHWM:":
			hwmKB, _ = strconv.ParseFloat(fields[1], 64)
		}
	}
	return rssKB, hwmKB, true
}

func procRSSMB(pid int) float64 {
	rssKB, _, ok := procStatus(pid)
	if !ok {
		return 0
	}
	return rssKB / 1024
}

func procPeakRSSMB(pid int) float64 {
	_, hwmKB, ok := procStatus(pid)
	if !ok {
		return 0
	}
	return hwmKB / 1024
}

func procCPUSeconds(pid int) float64 {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	text := string(data)
	closeParen := strings.LastIndexByte(text, ')')
	if closeParen < 0 || closeParen+2 >= len(text) {
		return 0
	}
	fields := strings.Fields(text[closeParen+2:])
	if len(fields) < 13 {
		return 0
	}
	userTicks, _ := strconv.ParseFloat(fields[11], 64)
	systemTicks, _ := strconv.ParseFloat(fields[12], 64)
	return (userTicks + systemTicks) / clockTicksPerSec
}

func printReport(results []sizeResult) {
	if len(results) == 0 {
		return
	}
	fmt.Println("Recursos do processo do servidor (worker semântico desativado)")
	fmt.Printf("%-8s %-9s %-11s %-12s %-12s %-12s %-13s %-12s\n",
		"Notas", "DB MiB", "RSS ocioso", "RSS pico", "RSS final", "CPU seq (s)", "CPU mixed %", "Mixed req/s")
	for _, result := range results {
		if result.ProcAvailable {
			fmt.Printf("%-8d %-9.2f %-11.2f %-12.2f %-12.2f %-12.3f %-13.1f %-12.1f\n",
				result.Notes,
				float64(result.DBBytes)/(1024*1024),
				result.RSSIdleMB,
				result.RSSPeakMB,
				result.RSSFinalMB,
				result.SequentialCPU,
				result.Mixed.CPUPercent,
				result.Mixed.Throughput,
			)
		} else {
			fmt.Printf("%-8d %-9.2f %-11s %-12s %-12s %-12.3f %-13s %-12.1f\n",
				result.Notes,
				float64(result.DBBytes)/(1024*1024),
				"n/d", "n/d", "n/d",
				result.SequentialCPU,
				"n/d",
				result.Mixed.Throughput,
			)
		}
	}

	fmt.Println()
	fmt.Println("Latências (ms): p50 / p95")
	columns := []struct {
		key   string
		label string
	}{
		{"tree_first", "tree 1ª pág."},
		{"tree_deep", "tree fim"},
		{"note_get", "ler nota"},
		{"search", "busca FTS"},
		{"suggest", "sugestão"},
		{"write_create", "criar"},
		{"write_update", "editar"},
		{"write_delete", "excluir"},
	}
	fmt.Printf("%-8s", "Notas")
	for _, column := range columns {
		fmt.Printf(" %-17s", column.label)
	}
	fmt.Printf(" %-17s %-17s %-17s\n", "mixed p50", "mixed p95", "mixed p99")
	for _, result := range results {
		fmt.Printf("%-8d", result.Notes)
		for _, column := range columns {
			summary, ok := result.ReadLatency[column.key]
			if !ok {
				fmt.Printf(" %-17s", "n/d")
				continue
			}
			fmt.Printf(" %-17s", fmt.Sprintf("%.2f / %.2f", summary.P50Ms, summary.P95Ms))
		}
		fmt.Printf(" %-17s %-17s %-17s\n",
			fmt.Sprintf("%.2f", result.Mixed.Latency.P50Ms),
			fmt.Sprintf("%.2f", result.Mixed.Latency.P95Ms),
			fmt.Sprintf("%.2f", result.Mixed.Latency.P99Ms),
		)
	}

	fmt.Println()
	fmt.Println("Detalhes da carga mista")
	fmt.Printf("%-8s %-10s %-10s %-12s %-10s %-10s\n", "Notas", "requisições", "erros", "duração (s)", "req/s", "RSS pico")
	for _, result := range results {
		fmt.Printf("%-8d %-10d %-10d %-12.2f %-10.1f %-10.2f\n",
			result.Notes,
			result.Mixed.Requests,
			result.Mixed.Errors,
			result.Mixed.WallSeconds,
			result.Mixed.Throughput,
			result.RSSPeakMB,
		)
	}
	for _, result := range results {
		if result.Mixed.SampleError != "" {
			fmt.Printf("notes=%d sample error: %s\n", result.Notes, result.Mixed.SampleError)
		}
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "perf-scale: "+format+"\n", args...)
	os.Exit(1)
}
