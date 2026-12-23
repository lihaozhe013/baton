package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/db"
	"github.com/lihaozhe013/baton/internal/git"
	"github.com/lihaozhe013/baton/internal/model"
	"github.com/lihaozhe013/baton/internal/runner"
	"github.com/lihaozhe013/baton/internal/scheduler"
)

const fakeAgentScript = `#!/bin/sh
set -u
if [ "$1" != "run" ] || [ "$2" != "--auto" ] || [ "$3" != "--model" ] || [ "$4" != "opencode-go/deepseek-v4.1-flash#max" ]; then
  echo "unexpected args: $*" >&2
  exit 90
fi
prompt="$5"
case "$prompt" in
  *SLEEP_FOREVER*)
    echo "sleeping"
    sleep 30
    exit 0
    ;;
  *SLEEPY*)
    echo "agent output" >> agent-server-output.txt
    echo "starting"
    sleep 0.4
    echo "done"
    echo "server agent finished"
    exit 0
    ;;
esac
echo "agent output" >> agent-server-output.txt
echo "server agent finished"
`

type serverFixture struct {
	ts        *httptest.Server
	store     *db.DB
	scheduler *scheduler.Scheduler
	broker    *runner.Broker
	repo      string
	client    *http.Client
}

func newFixture(t *testing.T, webFS fstest.MapFS) *serverFixture {
	t.Helper()
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "opencode"), []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init", "-q")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, repoDir, "add", "README.md")
	runGitCmd(t, repoDir, "commit", "-q", "-m", "initial")

	store, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "baton.db"))
	if err != nil {
		t.Fatal(err)
	}
	gitRepo := git.New(repoDir)
	broker := runner.NewBroker()
	sched, err := scheduler.New(context.Background(), store, gitRepo, broker, repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if webFS == nil {
		webFS = fstest.MapFS{
			"index.html":    &fstest.MapFile{Data: []byte("<!doctype html><div id=\"root\">Baton UI</div>")},
			"assets/app.js": &fstest.MapFile{Data: []byte("console.log('baton')")},
		}
	}
	srv := New(store, sched, gitRepo, broker, repoDir, webFS)
	ts := httptest.NewServer(srv.Handler())

	t.Cleanup(func() {
		ts.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = sched.Shutdown(ctx)
		_ = store.Close()
	})
	return &serverFixture{
		ts:        ts,
		store:     store,
		scheduler: sched,
		broker:    broker,
		repo:      repoDir,
		client:    &http.Client{Timeout: 5 * time.Second},
	}
}

func runGitCmd(t *testing.T, dir string, args ...string) string {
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

func (f *serverFixture) request(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reader = strings.NewReader(v)
		default:
			data, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
	}
	req, err := http.NewRequest(method, f.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}

func decodeBody[T any](t *testing.T, data []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return out
}

func poll(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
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

func TestAgentsAPIAndTaskCRUD(t *testing.T) {
	f := newFixture(t, nil)
	if err := f.scheduler.SetRunning(context.Background(), false); err != nil {
		t.Fatal(err)
	}

	status, body := f.request(t, http.MethodGet, "/api/agents", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/agents status = %d: %s", status, body)
	}
	agents := decodeBody[struct {
		Agents []model.Agent `json:"agents"`
	}](t, body).Agents
	if len(agents) != 1 {
		t.Fatalf("expected one built-in agent, got %+v", agents)
	}
	agent := agents[0]
	if agent.ID != "opencode" || agent.Name != "OpenCode" || agent.Command != "opencode" ||
		agent.Provider != "opencode-go" || agent.Reasoning != "max" ||
		agent.Model != "opencode-go/deepseek-v4.1-flash#max" || !agent.Builtin {
		t.Fatalf("unexpected agent definition: %+v", agent)
	}
	if strings.Join(agent.Args, " ") != "run --auto --model opencode-go/deepseek-v4.1-flash#max {{prompt}}" {
		t.Fatalf("unexpected agent args: %v", agent.Args)
	}

	status, body = f.request(t, http.MethodGet, "/api/settings", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/settings status = %d: %s", status, body)
	}
	settings := decodeBody[struct {
		GitPullBeforeRun bool   `json:"git_pull_before_run"`
		PauseOnFailure   bool   `json:"pause_on_failure"`
		RepoPath         string `json:"repo_path"`
		GitRepo          bool   `json:"git_repo"`
	}](t, body)
	if settings.GitPullBeforeRun || !settings.PauseOnFailure || !settings.GitRepo || settings.RepoPath != f.repo {
		t.Fatalf("unexpected settings: %+v", settings)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":       "Draft task",
		"description": "Draft details",
	})
	if status != http.StatusCreated {
		t.Fatalf("create task status = %d: %s", status, body)
	}
	draft := decodeBody[model.Task](t, body)
	if draft.ID != "TASK-1" || draft.Status != model.TaskBacklog || draft.AgentID != config.AgentID {
		t.Fatalf("unexpected draft task: %+v", draft)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":    "Unsupported agent",
		"agent_id": "claude-code",
	})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "unsupported agent") {
		t.Fatalf("custom agent should be rejected: %d %s", status, body)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":       "Queued one",
		"description": "First queued",
		"enqueue":     true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create queued status = %d: %s", status, body)
	}
	q1 := decodeBody[model.Task](t, body)
	status, body = f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":       "Queued two",
		"description": "Second queued",
		"status":      "QUEUED",
	})
	if status != http.StatusCreated {
		t.Fatalf("create queued two status = %d: %s", status, body)
	}
	q2 := decodeBody[model.Task](t, body)
	if q1.ID != "TASK-2" || q2.ID != "TASK-3" || q2.Position <= q1.Position {
		t.Fatalf("unexpected queued tasks: %+v %+v", q1, q2)
	}

	status, body = f.request(t, http.MethodGet, "/api/tasks", nil)
	if status != http.StatusOK {
		t.Fatalf("list tasks status = %d: %s", status, body)
	}
	tasks := decodeBody[struct {
		Tasks []model.Task `json:"tasks"`
	}](t, body).Tasks
	if len(tasks) != 3 || tasks[0].ID != "TASK-2" || tasks[1].ID != "TASK-3" || tasks[2].ID != "TASK-1" {
		t.Fatalf("unexpected task list order: %+v", tasks)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks/reorder", map[string]any{
		"ids": []string{"TASK-3", "TASK-2"},
	})
	if status != http.StatusOK {
		t.Fatalf("reorder status = %d: %s", status, body)
	}
	reordered := decodeBody[struct {
		Tasks []model.Task `json:"tasks"`
	}](t, body).Tasks
	if len(reordered) != 2 || reordered[0].ID != "TASK-3" || reordered[1].ID != "TASK-2" {
		t.Fatalf("unexpected reordered tasks: %+v", reordered)
	}

	status, body = f.request(t, http.MethodPatch, "/api/tasks/TASK-1", map[string]any{
		"title":       "Edited task",
		"description": "Updated details",
		"status":      "QUEUED",
	})
	if status != http.StatusOK {
		t.Fatalf("patch task status = %d: %s", status, body)
	}
	patched := decodeBody[model.Task](t, body)
	if patched.Title != "Edited task" || patched.Status != model.TaskQueued {
		t.Fatalf("unexpected patched task: %+v", patched)
	}

	status, body = f.request(t, http.MethodPatch, "/api/tasks/TASK-1", map[string]any{
		"agent_id": "codex",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("patch custom agent status = %d: %s", status, body)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks/TASK-1/followup", map[string]any{
		"content": "Please also cover edge cases",
		"pin":     true,
	})
	if status != http.StatusCreated {
		t.Fatalf("followup status = %d: %s", status, body)
	}
	followup := decodeBody[struct {
		Task    model.Task        `json:"task"`
		Message model.TaskMessage `json:"message"`
	}](t, body)
	if followup.Task.Status != model.TaskQueued || followup.Message.Role != model.RoleUser ||
		followup.Message.Content != "Please also cover edge cases" {
		t.Fatalf("unexpected followup response: %+v", followup)
	}

	status, body = f.request(t, http.MethodGet, "/api/tasks/TASK-1", nil)
	if status != http.StatusOK {
		t.Fatalf("get task status = %d: %s", status, body)
	}
	detail := decodeBody[model.TaskDetail](t, body)
	if len(detail.Messages) != 1 || len(detail.Runs) != 0 {
		t.Fatalf("unexpected detail: %+v", detail)
	}

	status, body = f.request(t, http.MethodPatch, "/api/settings", map[string]any{
		"git_pull_before_run": true,
		"pause_on_failure":    false,
	})
	if status != http.StatusOK {
		t.Fatalf("patch settings status = %d: %s", status, body)
	}
	updatedSettings := decodeBody[struct {
		GitPullBeforeRun bool `json:"git_pull_before_run"`
		PauseOnFailure   bool `json:"pause_on_failure"`
	}](t, body)
	if !updatedSettings.GitPullBeforeRun || updatedSettings.PauseOnFailure {
		t.Fatalf("settings not updated: %+v", updatedSettings)
	}

	status, _ = f.request(t, http.MethodDelete, "/api/tasks/TASK-2", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete status = %d", status)
	}
	status, body = f.request(t, http.MethodGet, "/api/tasks/TASK-2", nil)
	if status != http.StatusNotFound || !strings.Contains(string(body), "not found") {
		t.Fatalf("deleted task lookup = %d %s", status, body)
	}
	status, _ = f.request(t, http.MethodDelete, "/api/tasks/TASK-1", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete second status = %d", status)
	}
	status, _ = f.request(t, http.MethodDelete, "/api/tasks/TASK-3", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete third status = %d", status)
	}

	status, body = f.request(t, http.MethodPost, "/api/tasks", "{bad json")
	if status != http.StatusBadRequest {
		t.Fatalf("bad json status = %d: %s", status, body)
	}
	status, body = f.request(t, http.MethodGet, "/api/nope", nil)
	if status != http.StatusNotFound || !strings.Contains(string(body), "endpoint not found") {
		t.Fatalf("unknown api route = %d %s", status, body)
	}
}

func TestQueueToggleAndStatus(t *testing.T) {
	f := newFixture(t, nil)

	status, body := f.request(t, http.MethodGet, "/api/queue/status", nil)
	if status != http.StatusOK {
		t.Fatalf("queue status = %d: %s", status, body)
	}
	queue := decodeBody[model.QueueStatus](t, body)
	if !queue.Running || queue.Status != "RUNNING" || queue.CurrentTaskID != nil {
		t.Fatalf("unexpected initial queue status: %+v", queue)
	}

	status, body = f.request(t, http.MethodPost, "/api/queue/toggle", nil)
	if status != http.StatusOK {
		t.Fatalf("toggle status = %d: %s", status, body)
	}
	queue = decodeBody[model.QueueStatus](t, body)
	if queue.Running || queue.Status != "PAUSED" {
		t.Fatalf("queue should be paused: %+v", queue)
	}

	status, body = f.request(t, http.MethodPost, "/api/queue/toggle", map[string]any{"status": "RUNNING"})
	if status != http.StatusOK {
		t.Fatalf("toggle explicit status = %d: %s", status, body)
	}
	queue = decodeBody[model.QueueStatus](t, body)
	if !queue.Running || queue.Status != "RUNNING" {
		t.Fatalf("queue should be running: %+v", queue)
	}

	status, body = f.request(t, http.MethodPost, "/api/queue/abort", nil)
	if status != http.StatusConflict || !strings.Contains(string(body), "no task is currently running") {
		t.Fatalf("abort without run = %d %s", status, body)
	}
}

func TestTaskExecutionRunsAndSSE(t *testing.T) {
	f := newFixture(t, nil)
	status, body := f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":       "SLEEPY task",
		"description": "Stream log output",
		"enqueue":     true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create queued task = %d: %s", status, body)
	}
	task := decodeBody[model.Task](t, body)

	var runID int64
	poll(t, 5*time.Second, "task to enter RUNNING with a run", func() bool {
		status, body := f.request(t, http.MethodGet, "/api/tasks/"+task.ID, nil)
		if status != http.StatusOK {
			return false
		}
		detail := decodeBody[model.TaskDetail](t, body)
		if detail.Status == model.TaskRunning && len(detail.Runs) == 1 {
			runID = detail.Runs[0].ID
			return true
		}
		if detail.Status == model.TaskDone && len(detail.Runs) == 1 {
			runID = detail.Runs[0].ID
			return true
		}
		return false
	})

	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/runs/%d/stream", f.ts.URL, runID), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("open SSE stream: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("SSE content-type = %q", ct)
	}
	streamBody, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read SSE: %v", err)
	}
	stream := string(streamBody)
	for _, want := range []string{"event: log", "starting", "done", "event: end", `"status":"SUCCESS"`} {
		if !strings.Contains(stream, want) {
			t.Errorf("SSE stream missing %q:\n%s", want, stream)
		}
	}

	poll(t, 5*time.Second, "task to finish", func() bool {
		task, err := f.store.GetTask(context.Background(), task.ID)
		return err == nil && task.Status == model.TaskDone
	})
	detail, err := f.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages) != 1 || detail.Runs[0].Status != model.RunSuccess {
		t.Fatalf("unexpected finished task: %+v", detail)
	}
	if !strings.Contains(detail.Messages[0].Content, "server agent finished") ||
		!strings.Contains(detail.Messages[0].Content, "agent-server-output.txt") {
		t.Fatalf("agent message missing summary or diff:\n%s", detail.Messages[0].Content)
	}

	status, body = f.request(t, http.MethodGet, fmt.Sprintf("/api/runs/%d", runID), nil)
	if status != http.StatusOK {
		t.Fatalf("get run status = %d: %s", status, body)
	}
	runDetail := decodeBody[model.RunDetail](t, body)
	if runDetail.Status != model.RunSuccess || !strings.Contains(runDetail.RawLog, "starting") || !strings.Contains(runDetail.RawLog, "done") {
		t.Fatalf("unexpected run detail: %+v", runDetail)
	}

	// Completed runs replay from the persisted log and end cleanly.
	status, body = f.request(t, http.MethodGet, fmt.Sprintf("/api/runs/%d/stream", runID), nil)
	if status != http.StatusOK {
		t.Fatalf("replay SSE status = %d", status)
	}
	replay := string(body)
	for _, want := range []string{"event: log", "starting", "event: end", `"status":"SUCCESS"`} {
		if !strings.Contains(replay, want) {
			t.Errorf("replayed SSE missing %q:\n%s", want, replay)
		}
	}
}

func TestQueueAbortEndpoint(t *testing.T) {
	f := newFixture(t, nil)
	status, body := f.request(t, http.MethodPost, "/api/tasks", map[string]any{
		"title":   "SLEEP_FOREVER endpoint",
		"enqueue": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create task = %d: %s", status, body)
	}
	task := decodeBody[model.Task](t, body)

	poll(t, 5*time.Second, "task to enter RUNNING", func() bool {
		current, err := f.store.GetTask(context.Background(), task.ID)
		return err == nil && current.Status == model.TaskRunning
	})

	status, body = f.request(t, http.MethodPost, "/api/queue/abort", nil)
	if status != http.StatusOK {
		t.Fatalf("abort status = %d: %s", status, body)
	}
	aborted := decodeBody[struct {
		Aborted bool   `json:"aborted"`
		TaskID  string `json:"task_id"`
		RunID   int64  `json:"run_id"`
	}](t, body)
	if !aborted.Aborted || aborted.TaskID != task.ID || aborted.RunID <= 0 {
		t.Fatalf("unexpected abort response: %+v", aborted)
	}
	detail, err := f.store.GetTaskDetail(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Status != model.TaskFailed || detail.Runs[0].Status != model.RunKilled {
		t.Fatalf("unexpected task after abort: %+v", detail)
	}
	status, body = f.request(t, http.MethodGet, "/api/queue/status", nil)
	if status != http.StatusOK || !strings.Contains(string(body), `"status":"PAUSED"`) {
		t.Fatalf("queue should be paused after abort: %d %s", status, body)
	}
}

func TestStaticSPAAndAssets(t *testing.T) {
	f := newFixture(t, nil)
	client := &http.Client{Timeout: 3 * time.Second}

	resp, err := client.Get(f.ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Baton UI") {
		t.Fatalf("root static response = %d %s", resp.StatusCode, body)
	}

	resp, err = client.Get(f.ts.URL + "/tasks/TASK-1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Baton UI") {
		t.Fatalf("SPA fallback = %d %s", resp.StatusCode, body)
	}

	resp, err = client.Get(f.ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "console.log") {
		t.Fatalf("asset response = %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset cache-control = %q", resp.Header.Get("Cache-Control"))
	}

	resp, err = client.Get(f.ts.URL + "/assets/missing.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset status = %d", resp.StatusCode)
	}
}
