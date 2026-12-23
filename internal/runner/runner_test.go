package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lihaozhe013/baton/internal/model"
)

func TestExecuteSuccessStreamsLogs(t *testing.T) {
	broker := NewBroker()
	broker.Register(1)
	sub, ok := broker.Subscribe(1)
	if !ok {
		t.Fatal("subscribe failed")
	}
	defer sub.Close()

	result := broker.Execute(context.Background(), 1, "/bin/sh", []string{"-c", "printf out; printf err >&2"}, t.TempDir(), 5*time.Second)
	broker.Finish(1, result.Status, result.ExitCode, result.Error)

	if result.Status != model.RunSuccess {
		t.Fatalf("status = %s, want SUCCESS", result.Status)
	}
	if result.ExitCode == nil || *result.ExitCode != 0 {
		t.Fatalf("exit code = %v, want 0", result.ExitCode)
	}
	if result.Stdout != "out" || result.Stderr != "err" {
		t.Fatalf("stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
	if !strings.Contains(result.RawLog, "out") || !strings.Contains(result.RawLog, "err") {
		t.Fatalf("raw log = %q, want both stdout and stderr", result.RawLog)
	}

	var events []Event
	timeout := time.After(2 * time.Second)
	for {
		select {
		case ev := <-sub.Events:
			events = append(events, ev)
			if ev.Type == "end" {
				goto done
			}
		case <-timeout:
			t.Fatalf("timed out waiting for end event, got %+v", events)
		}
	}
done:
	var stdout, stderr strings.Builder
	var end Event
	for _, ev := range events {
		switch ev.Type {
		case "log":
			switch ev.Stream {
			case "stdout":
				stdout.WriteString(ev.Data)
			case "stderr":
				stderr.WriteString(ev.Data)
			}
		case "end":
			end = ev
		}
	}
	if stdout.String() != "out" || stderr.String() != "err" {
		t.Fatalf("streamed stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	if end.Status != string(model.RunSuccess) || end.RunID != 1 {
		t.Fatalf("unexpected end event: %+v", end)
	}
}

func TestExecuteFailureExitCode(t *testing.T) {
	broker := NewBroker()
	broker.Register(2)
	result := broker.Execute(context.Background(), 2, "/bin/sh", []string{"-c", "printf partial; printf problem >&2; exit 7"}, t.TempDir(), 5*time.Second)
	if result.Status != model.RunFailed {
		t.Fatalf("status = %s, want FAILED", result.Status)
	}
	if result.ExitCode == nil || *result.ExitCode != 7 {
		t.Fatalf("exit code = %v, want 7", result.ExitCode)
	}
	if result.Stdout != "partial" || !strings.Contains(result.Stderr, "problem") {
		t.Fatalf("unexpected output: stdout=%q stderr=%q", result.Stdout, result.Stderr)
	}
	if result.Error == "" {
		t.Fatal("expected error text for failed process")
	}
}

func TestExecuteTimeoutKillsProcess(t *testing.T) {
	broker := NewBroker()
	broker.Register(3)
	start := time.Now()
	result := broker.Execute(context.Background(), 3, "/bin/sh", []string{"-c", "echo before-timeout; sleep 30"}, t.TempDir(), 200*time.Millisecond)
	elapsed := time.Since(start)
	if result.Status != model.RunTimeout {
		t.Fatalf("status = %s, want TIMEOUT", result.Status)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("timeout took too long: %s", elapsed)
	}
	if !strings.Contains(result.RawLog, "before-timeout") {
		t.Fatalf("output before timeout missing: %q", result.RawLog)
	}
	if result.Error == "" {
		t.Fatal("timeout error text is empty")
	}
}

func TestExecuteAbort(t *testing.T) {
	broker := NewBroker()
	broker.Register(4)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	result := broker.Execute(ctx, 4, "/bin/sh", []string{"-c", "sleep 30"}, t.TempDir(), 10*time.Second)
	if result.Status != model.RunKilled {
		t.Fatalf("status = %s, want KILLED", result.Status)
	}
	if result.Error != "Execution was aborted" {
		t.Fatalf("error = %q", result.Error)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("abort did not stop the process promptly")
	}
}

func TestExecuteStartFailure(t *testing.T) {
	broker := NewBroker()
	broker.Register(5)
	result := broker.Execute(context.Background(), 5, "definitely-not-a-real-binary-baton", nil, t.TempDir(), time.Second)
	if result.Status != model.RunFailed || result.Error == "" || !strings.Contains(result.RawLog, "failed to start agent") {
		t.Fatalf("unexpected start failure result: %+v", result)
	}
}

func TestBrokerSnapshotAndRetention(t *testing.T) {
	broker := NewBroker()
	broker.Register(9)
	broker.Publish(9, "stdout", "first")
	broker.Publish(9, "stderr", "second")
	zero := 0
	broker.Finish(9, model.RunSuccess, &zero, "")

	sub, ok := broker.Subscribe(9)
	if !ok {
		t.Fatal("expected completed stream to be retained")
	}
	defer sub.Close()
	if !sub.Done {
		t.Fatal("completed stream should report Done")
	}
	if len(sub.Snapshot) != 3 {
		t.Fatalf("snapshot len = %d, want 3", len(sub.Snapshot))
	}
	if sub.Snapshot[0].Data != "first" || sub.Snapshot[1].Data != "second" {
		t.Fatalf("unexpected snapshot: %+v", sub.Snapshot)
	}
	if sub.Snapshot[2].Type != "end" || sub.Snapshot[2].Status != string(model.RunSuccess) {
		t.Fatalf("unexpected end snapshot: %+v", sub.Snapshot[2])
	}
	if _, ok := broker.Subscribe(404); ok {
		t.Fatal("unknown run should not subscribe")
	}
}

func TestSplitValidUTF8(t *testing.T) {
	text := []byte("ok €")
	cut := 3 + 1 // first byte of a 3-byte rune
	valid, rest := splitValidUTF8(text[:cut])
	if string(valid) != "ok " {
		t.Fatalf("valid = %q, want %q", valid, "ok ")
	}
	if len(rest) != 1 {
		t.Fatalf("rest = %q, want 1 byte", rest)
	}
	valid2, rest2 := splitValidUTF8(append(rest, text[cut:]...))
	if string(valid2) != "€" || len(rest2) != 0 {
		t.Fatalf("second split valid=%q rest=%q", valid2, rest2)
	}
}
