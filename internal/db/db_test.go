package db

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/model"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	store, err := Open(context.Background(), filepath.Join(t.TempDir(), "baton.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestTaskLifecycleReorderFollowupAndRuns(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	backlog, err := store.CreateTask(ctx, " Backlog task ", "draft details", model.TaskBacklog)
	if err != nil {
		t.Fatalf("create backlog: %v", err)
	}
	if backlog.ID != "TASK-1" || backlog.Status != model.TaskBacklog || backlog.Title != "Backlog task" {
		t.Fatalf("unexpected backlog task: %+v", backlog)
	}
	if backlog.AgentID != config.AgentID {
		t.Fatalf("agent_id = %q, want %q", backlog.AgentID, config.AgentID)
	}
	if backlog.CreatedAt.IsZero() || backlog.UpdatedAt.IsZero() {
		t.Fatalf("timestamps were not populated: %+v", backlog)
	}

	first, err := store.CreateTask(ctx, "First queued", "first", model.TaskQueued)
	if err != nil {
		t.Fatalf("create first queued: %v", err)
	}
	second, err := store.CreateTask(ctx, "Second queued", "second", model.TaskQueued)
	if err != nil {
		t.Fatalf("create second queued: %v", err)
	}
	if first.ID != "TASK-2" || second.ID != "TASK-3" || first.Position != 1 || second.Position != 2 {
		t.Fatalf("unexpected queued tasks: %+v %+v", first, second)
	}

	tasks, err := store.ListTasks(ctx)
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 3 || tasks[0].ID != "TASK-2" || tasks[1].ID != "TASK-3" || tasks[2].ID != "TASK-1" {
		t.Fatalf("unexpected task ordering: %+v", tasks)
	}

	reordered, err := store.ReorderQueued(ctx, []string{"TASK-3", "TASK-2"})
	if err != nil {
		t.Fatalf("reorder: %v", err)
	}
	if len(reordered) != 2 || reordered[0].ID != "TASK-3" || reordered[0].Position != 1 || reordered[1].ID != "TASK-2" || reordered[1].Position != 2 {
		t.Fatalf("unexpected reorder result: %+v", reordered)
	}
	if _, err := store.ReorderQueued(ctx, []string{"TASK-4"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("reorder unknown task error = %v, want ErrInvalidInput", err)
	}
	if _, err := store.ReorderQueued(ctx, []string{"TASK-1"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("reorder backlog task error = %v, want ErrInvalidInput", err)
	}
	if _, err := store.ReorderQueued(ctx, []string{"TASK-3", "TASK-3"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("reorder duplicate error = %v, want ErrInvalidInput", err)
	}

	followUpTask, message, err := store.AddFollowup(ctx, "TASK-1", "Please also add tests", true)
	if err != nil {
		t.Fatalf("add followup: %v", err)
	}
	if followUpTask.Status != model.TaskQueued || followUpTask.Position >= 1 {
		t.Fatalf("followup did not pin task to queue front: %+v", followUpTask)
	}
	if message.Role != model.RoleUser || message.Content != "Please also add tests" {
		t.Fatalf("unexpected followup message: %+v", message)
	}

	newTitle := "Updated backlog"
	newDescription := "updated description"
	done := model.TaskDone
	updated, err := store.UpdateTask(ctx, "TASK-1", &newTitle, &newDescription, &done)
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Title != newTitle || updated.Description != newDescription || updated.Status != model.TaskDone {
		t.Fatalf("unexpected updated task: %+v", updated)
	}
	running := model.TaskRunning
	if _, err := store.UpdateTask(ctx, "TASK-1", nil, nil, &running); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("manual RUNNING error = %v, want ErrInvalidInput", err)
	}
	if _, err := store.UpdateTask(ctx, "TASK-1", nil, nil, &[]model.TaskStatus{"BOGUS"}[0]); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bogus status error = %v, want ErrInvalidInput", err)
	}

	claimer, runID, ok, err := store.ClaimNextQueued(ctx, config.AgentID)
	if err != nil || !ok {
		t.Fatalf("claim next queued: ok=%v err=%v", ok, err)
	}
	if claimer.ID != "TASK-3" {
		t.Fatalf("claimed %s, want TASK-3", claimer.ID)
	}
	if _, err := store.UpdateTask(ctx, "TASK-3", &newTitle, nil, nil); !errors.Is(err, ErrTaskRunning) {
		t.Fatalf("update running error = %v, want ErrTaskRunning", err)
	}
	if err := store.DeleteTask(ctx, "TASK-3"); !errors.Is(err, ErrTaskRunning) {
		t.Fatalf("delete running error = %v, want ErrTaskRunning", err)
	}
	if _, _, err := store.AddFollowup(ctx, "TASK-3", "while running", false); !errors.Is(err, ErrTaskRunning) {
		t.Fatalf("followup running error = %v, want ErrTaskRunning", err)
	}

	msg, err := store.AddMessage(ctx, "TASK-3", model.RoleAgent, config.AgentID, "Agent report", "before123", "after456")
	if err != nil {
		t.Fatalf("add message: %v", err)
	}
	if msg.AgentID != config.AgentID || msg.GitCommitBefore != "before123" || msg.GitCommitAfter != "after456" {
		t.Fatalf("unexpected message: %+v", msg)
	}
	zero := 0
	if err := store.FinishRun(ctx, runID, "TASK-3", model.RunSuccess, &zero, "raw log text"); err != nil {
		t.Fatalf("finish run: %v", err)
	}

	detail, err := store.GetTaskDetail(ctx, "TASK-3")
	if err != nil {
		t.Fatalf("get detail: %v", err)
	}
	if detail.Status != model.TaskDone || len(detail.Messages) != 1 || len(detail.Runs) != 1 {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.Runs[0].Status != model.RunSuccess || detail.Runs[0].ExitCode == nil || *detail.Runs[0].ExitCode != 0 {
		t.Fatalf("unexpected run summary: %+v", detail.Runs[0])
	}
	if detail.Runs[0].FinishedAt == nil || detail.Runs[0].FinishedAt.IsZero() {
		t.Fatalf("run finished_at not set: %+v", detail.Runs[0])
	}
	if detail.Messages[0].CreatedAt.IsZero() {
		t.Fatalf("message timestamp missing: %+v", detail.Messages[0])
	}

	runDetail, err := store.GetRun(ctx, runID)
	if err != nil {
		t.Fatalf("get run: %v", err)
	}
	if runDetail.RawLog != "raw log text" {
		t.Fatalf("raw log = %q", runDetail.RawLog)
	}

	if err := store.DeleteTask(ctx, "TASK-2"); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if _, err := store.GetTask(ctx, "TASK-2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted task error = %v, want ErrNotFound", err)
	}
	if err := store.DeleteTask(ctx, "TASK-999"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing task error = %v, want ErrNotFound", err)
	}
}

func TestSettingsAndRecovery(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	settings, err := store.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get settings: %v", err)
	}
	if settings.GitPullBeforeRun || !settings.PauseOnFailure {
		t.Fatalf("unexpected default settings: %+v", settings)
	}
	running, err := store.GetQueueRunning(ctx)
	if err != nil || !running {
		t.Fatalf("queue default running = %v err = %v", running, err)
	}
	yes := true
	no := false
	settings, err = store.UpdateSettings(ctx, &yes, &no)
	if err != nil {
		t.Fatalf("update settings: %v", err)
	}
	if !settings.GitPullBeforeRun || settings.PauseOnFailure {
		t.Fatalf("settings update did not persist: %+v", settings)
	}
	if err := store.SetQueueRunning(ctx, false); err != nil {
		t.Fatalf("set queue running: %v", err)
	}
	running, err = store.GetQueueRunning(ctx)
	if err != nil || running {
		t.Fatalf("queue running after pause = %v err = %v", running, err)
	}

	if _, err := store.CreateTask(ctx, "Interrupted", "", model.TaskQueued); err != nil {
		t.Fatalf("create task: %v", err)
	}
	task, runID, ok, err := store.ClaimNextQueued(ctx, config.AgentID)
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	if task.Status != model.TaskRunning {
		t.Fatalf("claimed task status = %s", task.Status)
	}

	recovered, err := store.RecoverInterrupted(ctx)
	if err != nil || !recovered {
		t.Fatalf("recover: recovered=%v err=%v", recovered, err)
	}
	detail, err := store.GetTaskDetail(ctx, task.ID)
	if err != nil {
		t.Fatalf("get detail after recovery: %v", err)
	}
	if detail.Status != model.TaskFailed || len(detail.Messages) != 1 || detail.Messages[0].Role != model.RoleSystem {
		t.Fatalf("unexpected recovered task: %+v", detail)
	}
	if len(detail.Runs) != 1 || detail.Runs[0].ID != runID || detail.Runs[0].Status != model.RunFailed || detail.Runs[0].FinishedAt == nil {
		t.Fatalf("unexpected recovered run: %+v", detail.Runs)
	}
	runDetail, err := store.GetRun(ctx, runID)
	if err != nil {
		t.Fatalf("get recovered run: %v", err)
	}
	if runDetail.RawLog == "" {
		t.Fatalf("recovery note missing from raw log")
	}

	recovered, err = store.RecoverInterrupted(ctx)
	if err != nil || recovered {
		t.Fatalf("second recover: recovered=%v err=%v", recovered, err)
	}
}
