package semantic

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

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


// WorkerRSSMiB reports the resident memory of the Rust embedding worker.
// It returns zero when the worker is not running or /proc is unavailable.
func (i *Indexer) WorkerRSSMiB() float64 {
	if i == nil {
		return 0
	}
	i.workerMu.Lock()
	defer i.workerMu.Unlock()
	if i.worker == nil || i.worker.cmd == nil || i.worker.cmd.Process == nil {
		return 0
	}
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", i.worker.cmd.Process.Pid))
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(status), "\n") {
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0
		}
		kib, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0
		}
		return float64(kib) / 1024
	}
	return 0
}
