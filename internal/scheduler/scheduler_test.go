package scheduler

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/db"
	"github.com/lihaozhe013/baton/internal/git"
	"github.com/lihaozhe013/baton/internal/model"
	"github.com/lihaozhe013/baton/internal/runner"
)

const fakeOpenCode = `#!/bin/sh
set -u
if [ "$1" != "run" ] || [ "$2" != "--auto" ] || [ "$3" != "--model" ] || [ "$4" != "opencode-go/deepseek-v4.1-flash#max" ]; then
  echo "unexpected args: $*" >&2
  exit 90
fi
prompt="$5"
if [ -n "${FAKE_PROMPT_FILE:-}" ]; then
  printf '%s' "$prompt" > "$FAKE_PROMPT_FILE"
fi
if [ -n "${FAKE_ORDER_FILE:-}" ]; then
  printf '%s\n' "$(printf '%s' "$prompt" | head -n 1)" >> "$FAKE_ORDER_FILE"
fi
case "$prompt" in
  *TRIGGER_FAIL*)
    echo "failing on purpose" >&2
    exit 3
    ;;
  *SLEEP_FOREVER*)
    echo "sleeping"
    sleep 30
    exit 0
    ;;
  *SLEEPY*)
    echo "starting"
    sleep 0.4
    echo "done"
    exit 0
    ;;
esac
echo "agent output" >> fake-agent-output.txt
printf '\033[32mgreen\033[0m\n'
echo "Agent finished."
`

type testEnv struct {
	repo      string
	store     *db.DB
	broker    *runner.Broker
	scheduler *Scheduler
	prompt    string
}

func setupEnv(t *testing.T) *testEnv {
	t.Helper()
	binDir := t.TempDir()
	script := filepath.Join(binDir, "opencode")
	if err := os.WriteFile(script, []byte(fakeOpenCode), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repoDir := t.TempDir()
	runGit(t, repoDir, "init", "-q")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repoDir, "add", "README.md")
	runGit(t, repoDir, "commit", "-q", "-m", "initial")

	store, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "baton.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	promptFile := filepath.Join(t.TempDir(), "prompt.txt")
	t.Setenv("FAKE_PROMPT_FILE", promptFile)
	return &testEnv{
		repo:   repoDir,
		store:  store,
		broker: runner.NewBroker(),
		prompt: promptFile,
	}
}

func (e *testEnv) startScheduler(t *testing.T) {
	t.Helper()
	sched, err := New(context.Background(), e.store, git.New(e.repo), e.broker, e.repo)
	if err != nil {
		t.Fatal(err)
	}
	e.scheduler = sched
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sched.Shutdown(ctx)
	})
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestSchedulerRunsTaskAndInjectsHistoryOnFollowup(t *testing.T) {
	env := setupEnv(t)
	task, err := env.store.CreateTask(context.Background(), "Build feature", "Implement X carefully", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	env.startScheduler(t)

	waitFor(t, 5*time.Second, "first run to finish", func() bool {
		detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
		return err == nil && detail.Status == model.TaskDone && len(detail.Messages) == 1 && len(detail.Runs) == 1
	})

	prompt := readFile(t, env.prompt)
	for _, want := range []string{
		"# Baton task TASK-1",
		"**Title:** Build feature",
		"Implement X carefully",
		"## Working rules",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("first prompt missing %q:\n%s", want, prompt)
		}
	}

	detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	msg := detail.Messages[0]
	if msg.Role != model.RoleAgent || msg.AgentID != config.AgentID {
		t.Fatalf("unexpected agent message: %+v", msg)
	}
	for _, want := range []string{
		"Agent finished.",
		"green",
		"**Execution:** success (exit code 0)",
		"fake-agent-output.txt",
		"Untracked files:",
	} {
		if !strings.Contains(msg.Content, want) {
			t.Errorf("agent message missing %q:\n%s", want, msg.Content)
		}
	}
	if strings.Contains(msg.Content, "\x1b") {
		t.Fatalf("agent message contains raw ANSI escapes: %q", msg.Content)
	}
	if msg.GitCommitBefore == "" || msg.GitCommitBefore != msg.GitCommitAfter {
		t.Fatalf("unexpected commit snapshots: before=%q after=%q", msg.GitCommitBefore, msg.GitCommitAfter)
	}
	run := detail.Runs[0]
	if run.Status != model.RunSuccess || run.ExitCode == nil || *run.ExitCode != 0 {
		t.Fatalf("unexpected run: %+v", run)
	}
	runDetail, err := env.store.GetRun(context.Background(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runDetail.RawLog, "Agent finished.") {
		t.Fatalf("raw log missing agent stdout: %q", runDetail.RawLog)
	}

	if err := os.WriteFile(env.prompt, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.store.AddFollowup(context.Background(), task.ID, "Now add unit tests", false); err != nil {
		t.Fatalf("add followup: %v", err)
	}
	env.scheduler.Wake()
	waitFor(t, 5*time.Second, "followup run to finish", func() bool {
		detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
		return err == nil && detail.Status == model.TaskDone && len(detail.Runs) >= 2 && len(detail.Messages) >= 3
	})

	secondPrompt := readFile(t, env.prompt)
	for _, want := range []string{
		"Implement X carefully",
		"## Conversation and execution history",
		"Agent report (opencode)",
		"Agent finished.",
		"User message",
		"Now add unit tests",
		"## Working rules",
	} {
		if !strings.Contains(secondPrompt, want) {
			t.Errorf("second prompt missing %q:\n%s", want, secondPrompt)
		}
	}
}

func TestSchedulerFailurePausesQueue(t *testing.T) {
	env := setupEnv(t)
	failing, err := env.store.CreateTask(context.Background(), "TRIGGER_FAIL task", "fail now", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := env.store.CreateTask(context.Background(), "Later task", "run after resume", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	env.startScheduler(t)

	waitFor(t, 5*time.Second, "failing task to be marked failed", func() bool {
		detail, err := env.store.GetTaskDetail(context.Background(), failing.ID)
		return err == nil && detail.Status == model.TaskFailed && len(detail.Messages) == 1
	})

	status, err := env.scheduler.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Running || status.Status != "PAUSED" {
		t.Fatalf("queue should be paused after failure: %+v", status)
	}
	waiting, err := env.store.GetTask(context.Background(), queued.ID)
	if err != nil {
		t.Fatal(err)
	}
	if waiting.Status != model.TaskQueued {
		t.Fatalf("second task status = %s, want QUEUED", waiting.Status)
	}

	detail, err := env.store.GetTaskDetail(context.Background(), failing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Runs[0].Status != model.RunFailed || detail.Runs[0].ExitCode == nil || *detail.Runs[0].ExitCode != 3 {
		t.Fatalf("unexpected failed run: %+v", detail.Runs[0])
	}
	msg := detail.Messages[0].Content
	for _, want := range []string{"Execution failed with exit code 3", "failing on purpose"} {
		if !strings.Contains(msg, want) {
			t.Errorf("failure message missing %q:\n%s", want, msg)
		}
	}

	if err := env.scheduler.SetRunning(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, "queued task to finish after resume", func() bool {
		task, err := env.store.GetTask(context.Background(), queued.ID)
		return err == nil && task.Status == model.TaskDone
	})
}

func TestSchedulerAbortKillsRunningTask(t *testing.T) {
	env := setupEnv(t)
	task, err := env.store.CreateTask(context.Background(), "SLEEP_FOREVER task", "", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	env.startScheduler(t)

	waitFor(t, 5*time.Second, "task to enter RUNNING", func() bool {
		current, err := env.store.GetTask(context.Background(), task.ID)
		return err == nil && current.Status == model.TaskRunning
	})

	start := time.Now()
	taskID, runID, ok := env.scheduler.Abort()
	if !ok || taskID != task.ID || runID <= 0 {
		t.Fatalf("abort = (%q, %d, %v)", taskID, runID, ok)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("abort took too long: %s", time.Since(start))
	}

	detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != model.TaskFailed || len(detail.Runs) != 1 || detail.Runs[0].Status != model.RunKilled {
		t.Fatalf("unexpected aborted task: %+v", detail)
	}
	status, err := env.scheduler.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Running {
		t.Fatalf("queue should pause after aborted run: %+v", status)
	}
}

func TestSchedulerGitPullFailure(t *testing.T) {
	env := setupEnv(t)
	yes := true
	if _, err := env.store.UpdateSettings(context.Background(), &yes, nil); err != nil {
		t.Fatal(err)
	}
	task, err := env.store.CreateTask(context.Background(), "Pull then work", "", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	env.startScheduler(t)

	waitFor(t, 5*time.Second, "pull failure to fail the task", func() bool {
		detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
		return err == nil && detail.Status == model.TaskFailed && len(detail.Messages) == 1
	})
	detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail.Messages[0].Content, "git pull --rebase failed") {
		t.Fatalf("failure message missing pull error:\n%s", detail.Messages[0].Content)
	}
	runDetail, err := env.store.GetRun(context.Background(), detail.Runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runDetail.RawLog, "[baton] running git pull --rebase") {
		t.Fatalf("raw log missing pull header:\n%s", runDetail.RawLog)
	}
	status, err := env.scheduler.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.Running {
		t.Fatalf("queue should pause after pull failure: %+v", status)
	}
}

func TestSchedulerShutdownAbortsActiveRun(t *testing.T) {
	env := setupEnv(t)
	task, err := env.store.CreateTask(context.Background(), "SLEEP_FOREVER shutdown", "", model.TaskQueued)
	if err != nil {
		t.Fatal(err)
	}
	env.startScheduler(t)
	waitFor(t, 5*time.Second, "task to enter RUNNING", func() bool {
		current, err := env.store.GetTask(context.Background(), task.ID)
		return err == nil && current.Status == model.TaskRunning
	})

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := env.scheduler.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("shutdown took too long: %s", time.Since(start))
	}
	detail, err := env.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != model.TaskFailed || detail.Runs[0].Status != model.RunKilled {
		t.Fatalf("unexpected task after shutdown: %+v", detail)
	}
}
