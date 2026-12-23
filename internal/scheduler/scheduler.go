package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/db"
	"github.com/lihaozhe013/baton/internal/git"
	"github.com/lihaozhe013/baton/internal/model"
	"github.com/lihaozhe013/baton/internal/runner"
)

type activeRun struct {
	taskID string
	title  string
	runID  int64
	cancel context.CancelFunc
	done   chan struct{}
}

// Scheduler owns the serial queue worker and task lifecycle transitions.
type Scheduler struct {
	store    *db.DB
	repo     *git.Repo
	broker   *runner.Broker
	repoPath string

	mu           sync.Mutex
	queueRunning bool
	settings     model.Settings
	current      *activeRun

	wake   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// New prepares the scheduler, repairs interrupted runs, and starts the serial
// worker goroutine. The worker begins processing queued tasks immediately when
// the persisted queue state is running.
func New(ctx context.Context, store *db.DB, repo *git.Repo, broker *runner.Broker, repoPath string) (*Scheduler, error) {
	recovered, err := store.RecoverInterrupted(ctx)
	if err != nil {
		return nil, fmt.Errorf("recover interrupted runs: %w", err)
	}
	settings, err := store.GetSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("load settings: %w", err)
	}
	queueRunning, err := store.GetQueueRunning(ctx)
	if err != nil {
		return nil, fmt.Errorf("load queue state: %w", err)
	}
	if recovered && settings.PauseOnFailure {
		queueRunning = false
		if err := store.SetQueueRunning(ctx, false); err != nil {
			return nil, fmt.Errorf("pause queue after recovery: %w", err)
		}
	}

	sctx, cancel := context.WithCancel(context.Background())
	s := &Scheduler{
		store:        store,
		repo:         repo,
		broker:       broker,
		repoPath:     repoPath,
		queueRunning: queueRunning,
		settings:     settings,
		wake:         make(chan struct{}, 1),
		ctx:          sctx,
		cancel:       cancel,
		done:         make(chan struct{}),
	}
	go s.loop()
	return s, nil
}

// Wake nudges the scheduler to look for queued work.
func (s *Scheduler) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Scheduler) loop() {
	defer close(s.done)
	for {
		if s.enabled() {
			ran, err := s.runNext()
			if err != nil {
				log.Printf("scheduler: %v", err)
			}
			if ran {
				continue
			}
		}
		select {
		case <-s.wake:
		case <-s.ctx.Done():
			return
		}
	}
}

func (s *Scheduler) enabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queueRunning
}

func (s *Scheduler) currentSettings() model.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

func (s *Scheduler) runNext() (bool, error) {
	if !s.enabled() {
		return false, nil
	}
	task, runID, ok, err := s.store.ClaimNextQueued(s.ctx, config.AgentID)
	if err != nil {
		return false, fmt.Errorf("claim queued task: %w", err)
	}
	if !ok {
		return false, nil
	}

	s.broker.Register(runID)
	runCtx, cancel := context.WithCancel(s.ctx)
	cur := &activeRun{
		taskID: task.ID,
		title:  task.Title,
		runID:  runID,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	s.mu.Lock()
	s.current = cur
	s.mu.Unlock()

	defer func() {
		cancel()
		s.mu.Lock()
		if s.current == cur {
			s.current = nil
		}
		s.mu.Unlock()
		close(cur.done)
	}()

	s.processTask(runCtx, task, runID)
	return true, nil
}

func (s *Scheduler) processTask(ctx context.Context, task *model.Task, runID int64) {
	var rawPrefix strings.Builder
	headCtx, cancelHead := context.WithTimeout(context.Background(), 5*time.Second)
	commitBefore := s.repo.Head(headCtx)
	untrackedBefore := s.repo.UntrackedFiles(headCtx)
	cancelHead()

	abortIfCanceled := func() bool {
		if ctx.Err() == nil {
			return false
		}
		status := model.RunFailed
		message := "Execution could not start: " + ctx.Err().Error()
		if errors.Is(ctx.Err(), context.Canceled) {
			status = model.RunKilled
			message = "Execution was aborted"
		}
		result := runner.Result{
			Status: status,
			Error:  message,
			RawLog: rawPrefix.String(),
		}
		s.finalizeRun(context.Background(), task, runID, result, rawPrefix.String(), commitBefore, untrackedBefore)
		return true
	}
	if abortIfCanceled() {
		return
	}

	if s.currentSettings().GitPullBeforeRun {
		header := "[baton] running git pull --rebase\n"
		rawPrefix.WriteString(header)
		s.broker.Publish(runID, "system", header)

		pullCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		output, code, err := s.repo.PullRebase(pullCtx)
		pullErr := pullCtx.Err()
		cancel()
		if output != "" {
			rawPrefix.WriteString(output)
			rawPrefix.WriteString("\n")
			s.broker.Publish(runID, "system", output+"\n")
		}
		if err != nil {
			if output != "" {
				s.broker.Publish(runID, "system", "\n")
			}
			status := model.RunFailed
			message := "git pull --rebase failed"
			if errors.Is(ctx.Err(), context.Canceled) {
				status = model.RunKilled
				message = "git pull --rebase was aborted"
			} else if errors.Is(pullErr, context.DeadlineExceeded) {
				status = model.RunTimeout
				message = "git pull --rebase timed out"
			} else {
				message += ": " + err.Error()
			}
			result := runner.Result{
				Status:   status,
				ExitCode: code,
				Error:    message,
				RawLog:   rawPrefix.String(),
			}
			s.finalizeRun(ctx, task, runID, result, rawPrefix.String(), commitBefore, untrackedBefore)
			return
		}
	}

	if abortIfCanceled() {
		return
	}
	messages, err := s.store.ListMessages(ctx, task.ID)
	if err != nil {
		status := model.RunFailed
		message := "failed to load task history: " + err.Error()
		if errors.Is(ctx.Err(), context.Canceled) {
			status = model.RunKilled
			message = "Execution was aborted"
		}
		failure := runner.Result{
			Status: status,
			Error:  message,
			RawLog: rawPrefix.String(),
		}
		s.finalizeRun(ctx, task, runID, failure, rawPrefix.String(), commitBefore, untrackedBefore)
		return
	}
	prompt := AssemblePrompt(*task, messages, s.repoPath)
	result := s.broker.Execute(ctx, runID, config.AgentCommand, config.AgentArgs(prompt), s.repoPath, config.AgentTimeout)
	rawLog := rawPrefix.String() + result.RawLog
	s.finalizeRun(ctx, task, runID, result, rawLog, commitBefore, untrackedBefore)
}

func (s *Scheduler) finalizeRun(ctx context.Context, task *model.Task, runID int64, result runner.Result, rawLog, commitBefore string, untrackedBefore []string) {
	postCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	commitAfter := s.repo.Head(postCtx)
	diffSummary := s.repo.DiffSummaryExcluding(postCtx, commitBefore, untrackedBefore)
	content := buildAgentMessage(result, commitBefore, commitAfter, diffSummary)
	if _, err := s.store.AddMessage(postCtx, task.ID, model.RoleAgent, config.AgentID, content, commitBefore, commitAfter); err != nil {
		log.Printf("scheduler: add agent message for %s: %v", task.ID, err)
	}
	if err := s.store.FinishRun(postCtx, runID, task.ID, result.Status, result.ExitCode, rawLog); err != nil {
		log.Printf("scheduler: finish run %d for %s: %v", runID, task.ID, err)
	}
	if result.Status != model.RunSuccess && s.currentSettings().PauseOnFailure {
		if err := s.setQueueRunning(postCtx, false); err != nil {
			log.Printf("scheduler: pause queue after failure: %v", err)
		}
	}
	s.broker.Finish(runID, result.Status, result.ExitCode, result.Error)
}

func (s *Scheduler) setQueueRunning(ctx context.Context, running bool) error {
	if err := s.store.SetQueueRunning(ctx, running); err != nil {
		return err
	}
	s.mu.Lock()
	s.queueRunning = running
	s.mu.Unlock()
	if running {
		s.Wake()
	}
	return nil
}

// Status returns the current queue state and active run.
func (s *Scheduler) Status(ctx context.Context) (model.QueueStatus, error) {
	s.mu.Lock()
	running := s.queueRunning
	settings := s.settings
	var current *activeRun
	if s.current != nil {
		copied := *s.current
		current = &copied
	}
	s.mu.Unlock()

	queued, err := s.store.CountQueued(ctx)
	if err != nil {
		return model.QueueStatus{}, err
	}
	status := "PAUSED"
	if running {
		status = "RUNNING"
	}
	qs := model.QueueStatus{
		Status:      status,
		Running:     running,
		QueuedCount: queued,
		Settings:    settings,
	}
	if current != nil {
		qs.CurrentTaskID = &current.taskID
		qs.CurrentTaskTitle = current.title
		qs.CurrentRunID = &current.runID
	}
	return qs, nil
}

// Toggle flips the queue between running and paused.
func (s *Scheduler) Toggle(ctx context.Context) (model.QueueStatus, error) {
	s.mu.Lock()
	next := !s.queueRunning
	s.mu.Unlock()
	if err := s.SetRunning(ctx, next); err != nil {
		return model.QueueStatus{}, err
	}
	return s.Status(ctx)
}

// SetRunning sets the persisted queue state explicitly.
func (s *Scheduler) SetRunning(ctx context.Context, running bool) error {
	if err := s.setQueueRunning(ctx, running); err != nil {
		return err
	}
	return nil
}

// UpdateSettings updates persisted global options.
func (s *Scheduler) UpdateSettings(ctx context.Context, gitPullBeforeRun, pauseOnFailure *bool) (model.Settings, error) {
	settings, err := s.store.UpdateSettings(ctx, gitPullBeforeRun, pauseOnFailure)
	if err != nil {
		return model.Settings{}, err
	}
	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()
	return settings, nil
}

// Abort cancels the current agent process, if any, and waits briefly for the
// failure transition to be persisted.
func (s *Scheduler) Abort() (taskID string, runID int64, ok bool) {
	s.mu.Lock()
	cur := s.current
	s.mu.Unlock()
	if cur == nil {
		return "", 0, false
	}
	cur.cancel()
	select {
	case <-cur.done:
	case <-time.After(5 * time.Second):
	}
	return cur.taskID, cur.runID, true
}

// Shutdown stops the worker, aborts any active agent, and waits for
// finalization.
func (s *Scheduler) Shutdown(ctx context.Context) error {
	s.cancel()
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func buildAgentMessage(result runner.Result, commitBefore, commitAfter, diffSummary string) string {
	var b strings.Builder
	statusLabel := runStatusText(result.Status)
	switch result.Status {
	case model.RunSuccess:
		body := strings.TrimSpace(cleanOutput(result.Stdout))
		if body == "" {
			body = "Execution completed with no textual output."
		}
		b.WriteString(body)
	case model.RunFailed, model.RunTimeout, model.RunKilled:
		b.WriteString("**")
		b.WriteString(failureHeadline(result))
		b.WriteString("**")
		body := strings.TrimSpace(cleanOutput(result.Stdout))
		if body != "" {
			b.WriteString("\n\n")
			b.WriteString(body)
		}
		stderr := strings.TrimSpace(cleanOutput(result.Stderr))
		if stderr != "" {
			if len(stderr) > 4000 {
				stderr = "...\n" + stderr[len(stderr)-4000:]
			}
			b.WriteString("\n\n**stderr**\n\n```text\n")
			b.WriteString(stderr)
			b.WriteString("\n```")
		}
	default:
		b.WriteString("Execution ended with status ")
		b.WriteString(statusLabel)
		b.WriteString(".")
	}

	b.WriteString("\n\n---\n\n**Execution:** ")
	b.WriteString(statusLabel)
	if result.ExitCode != nil {
		b.WriteString(fmt.Sprintf(" (exit code %d)", *result.ExitCode))
	}
	if commitBefore != "" || commitAfter != "" {
		before := shortSHA(commitBefore)
		if before == "" {
			before = "none"
		}
		after := shortSHA(commitAfter)
		if after == "" {
			after = "none"
		}
		b.WriteString("\n\n**Commits:** ")
		b.WriteString(before)
		b.WriteString(" -> ")
		b.WriteString(after)
	}
	b.WriteString("\n\n**Changes:**\n\n")
	if strings.TrimSpace(diffSummary) == "" {
		b.WriteString("No file changes detected.")
	} else {
		b.WriteString("```text\n")
		b.WriteString(diffSummary)
		b.WriteString("\n```")
	}
	return b.String()
}

func failureHeadline(result runner.Result) string {
	switch result.Status {
	case model.RunTimeout:
		if result.Error != "" {
			detail := strings.TrimSpace(strings.TrimPrefix(result.Error, "Execution timed out"))
			detail = strings.TrimSpace(strings.TrimPrefix(detail, ":"))
			if detail != "" {
				return "Execution timed out: " + detail
			}
		}
		return "Execution timed out"
	case model.RunKilled:
		if result.Error != "" && result.Error != "Execution was aborted" {
			return "Execution aborted: " + result.Error
		}
		return "Execution aborted"
	default:
		if result.ExitCode != nil {
			if result.Error != "" && !strings.HasPrefix(result.Error, "exit status") {
				return fmt.Sprintf("Execution failed with exit code %d: %s", *result.ExitCode, result.Error)
			}
			return fmt.Sprintf("Execution failed with exit code %d", *result.ExitCode)
		}
		if result.Error != "" {
			return "Execution failed: " + result.Error
		}
		return "Execution failed"
	}
}

func runStatusText(status model.RunStatus) string {
	switch status {
	case model.RunSuccess:
		return "success"
	case model.RunFailed:
		return "failed"
	case model.RunKilled:
		return "aborted"
	case model.RunTimeout:
		return "timed out"
	default:
		return strings.ToLower(string(status))
	}
}

func shortSHA(sha string) string {
	sha = strings.TrimSpace(sha)
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}

var ansiPattern = regexp.MustCompile(`\x1b\][^\x07]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-Z\\-_]`)

func cleanOutput(s string) string {
	s = ansiPattern.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}
