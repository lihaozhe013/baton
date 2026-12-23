package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lihaozhe013/baton/internal/model"
)

// Result is the outcome of one external agent process.
type Result struct {
	Status     model.RunStatus
	ExitCode   *int
	RawLog     string
	Stdout     string
	Stderr     string
	Error      string
	StartedAt  time.Time
	FinishedAt time.Time
}

// Execute runs command with args inside dir with a closed stdin and a
// task-level timeout. On cancellation or timeout the child process group is
// killed. The caller is responsible for finalizing the run in storage and on
// the broker after consuming the returned result.
func (b *Broker) Execute(ctx context.Context, runID int64, command string, args []string, dir string, timeout time.Duration) Result {
	startedAt := time.Now().UTC()
	result := Result{StartedAt: startedAt}

	if err := ctx.Err(); err != nil {
		result.Status = model.RunKilled
		result.Error = "Execution canceled before start"
		result.RawLog = "[baton] " + result.Error + "\n"
		result.FinishedAt = time.Now().UTC()
		b.Publish(runID, "system", "[baton] "+result.Error+"\n")
		return result
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.Command(command, args...)
	cmd.Dir = dir
	cmd.Stdin = nil
	cmd.Env = os.Environ()
	raw := &lockedBuffer{}
	stdout := newStreamWriter(b, runID, "stdout", raw)
	stderr := newStreamWriter(b, runID, "stderr", raw)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	configureProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		result.Status = model.RunFailed
		result.Error = err.Error()
		result.RawLog = "[baton] failed to start agent: " + err.Error() + "\n"
		result.FinishedAt = time.Now().UTC()
		b.Publish(runID, "system", result.RawLog)
		return result
	}

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-waitCh:
	case <-runCtx.Done():
		killProcessGroup(cmd)
		waitErr = <-waitCh
	}

	stdout.Flush()
	stderr.Flush()
	result.RawLog = raw.String()
	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	result.FinishedAt = time.Now().UTC()

	if waitErr == nil {
		code := 0
		result.ExitCode = &code
		result.Status = model.RunSuccess
		return result
	}

	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			result.ExitCode = &code
		}
	}

	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		result.Status = model.RunTimeout
		result.Error = "Execution timed out after " + timeout.String()
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(runCtx.Err(), context.Canceled):
		result.Status = model.RunKilled
		result.Error = "Execution was aborted"
	default:
		result.Status = model.RunFailed
		result.Error = waitErr.Error()
	}
	return result
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) appendBytes(p []byte) {
	b.mu.Lock()
	_, _ = b.buf.Write(p)
	b.mu.Unlock()
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type streamWriter struct {
	broker  *Broker
	runID   int64
	stream  string
	raw     *lockedBuffer
	mu      sync.Mutex
	own     bytes.Buffer
	pending []byte
}

func newStreamWriter(broker *Broker, runID int64, stream string, raw *lockedBuffer) *streamWriter {
	return &streamWriter{broker: broker, runID: runID, stream: stream, raw: raw}
}

func (w *streamWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.raw.appendBytes(p)

	w.mu.Lock()
	_, _ = w.own.Write(p)
	buf := make([]byte, 0, len(w.pending)+len(p))
	buf = append(buf, w.pending...)
	buf = append(buf, p...)
	valid, rest := splitValidUTF8(buf)
	w.pending = append(w.pending[:0], rest...)
	w.mu.Unlock()

	if len(valid) > 0 {
		w.broker.Publish(w.runID, w.stream, strings.ToValidUTF8(string(valid), "\uFFFD"))
	}
	return len(p), nil
}

func (w *streamWriter) Flush() {
	w.mu.Lock()
	pending := append([]byte(nil), w.pending...)
	w.pending = nil
	w.mu.Unlock()
	if len(pending) > 0 {
		w.broker.Publish(w.runID, w.stream, strings.ToValidUTF8(string(pending), "\uFFFD"))
	}
}

func (w *streamWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.own.String()
}

// splitValidUTF8 separates a trailing incomplete UTF-8 sequence so live stream
// chunks can be safely encoded as JSON.
func splitValidUTF8(b []byte) (valid, rest []byte) {
	if len(b) == 0 {
		return nil, nil
	}
	start := len(b) - 1
	lower := len(b) - utf8.UTFMax
	if lower < 0 {
		lower = 0
	}
	for start >= lower && !utf8.RuneStart(b[start]) {
		start--
	}
	if start >= 0 && start < len(b) && !utf8.FullRune(b[start:]) {
		return b[:start], b[start:]
	}
	return b, nil
}
