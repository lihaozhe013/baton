package model

import "time"

// TaskStatus is the lifecycle state of a task.
type TaskStatus string

const (
	TaskBacklog TaskStatus = "BACKLOG"
	TaskQueued  TaskStatus = "QUEUED"
	TaskRunning TaskStatus = "RUNNING"
	TaskDone    TaskStatus = "DONE"
	TaskFailed  TaskStatus = "FAILED"
)

func (s TaskStatus) Valid() bool {
	switch s {
	case TaskBacklog, TaskQueued, TaskRunning, TaskDone, TaskFailed:
		return true
	default:
		return false
	}
}

// MessageRole identifies who authored a task message.
type MessageRole string

const (
	RoleUser   MessageRole = "user"
	RoleAgent  MessageRole = "agent"
	RoleSystem MessageRole = "system"
)

// RunStatus is the terminal or active state of a single agent execution.
type RunStatus string

const (
	RunRunning RunStatus = "RUNNING"
	RunSuccess RunStatus = "SUCCESS"
	RunFailed  RunStatus = "FAILED"
	RunKilled  RunStatus = "KILLED"
	RunTimeout RunStatus = "TIMEOUT"
)

// Task is a unit of work in the Baton queue.
type Task struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Status       TaskStatus `json:"status"`
	Position     float64    `json:"position"`
	AgentID      string     `json:"agent_id"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	MessageCount int        `json:"message_count"`
}

// TaskMessage is an entry in a task's conversation history.
type TaskMessage struct {
	ID              int64       `json:"id"`
	TaskID          string      `json:"task_id"`
	Role            MessageRole `json:"role"`
	AgentID         string      `json:"agent_id,omitempty"`
	Content         string      `json:"content"`
	GitCommitBefore string      `json:"git_commit_before,omitempty"`
	GitCommitAfter  string      `json:"git_commit_after,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
}

// ExecutionRun records one attempt to execute a task.
type ExecutionRun struct {
	ID         int64      `json:"id"`
	TaskID     string     `json:"task_id"`
	AgentID    string     `json:"agent_id"`
	Status     RunStatus  `json:"status"`
	ExitCode   *int       `json:"exit_code"`
	RawLog     string     `json:"-"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// RunDetail is a run including its complete raw terminal log.
type RunDetail struct {
	ExecutionRun
	RawLog string `json:"raw_log"`
}

// TaskDetail is a task with its messages and run history.
type TaskDetail struct {
	Task
	Messages []TaskMessage  `json:"messages"`
	Runs     []ExecutionRun `json:"runs"`
}

// Agent describes an external coding agent adapter.
type Agent struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Command        string   `json:"command"`
	Args           []string `json:"args"`
	Model          string   `json:"model"`
	ModelName      string   `json:"model_name"`
	Provider       string   `json:"provider"`
	Reasoning      string   `json:"reasoning"`
	TimeoutMinutes int      `json:"timeout_minutes"`
	Builtin        bool     `json:"builtin"`
}

// Settings holds persisted global queue options.
type Settings struct {
	GitPullBeforeRun bool `json:"git_pull_before_run"`
	PauseOnFailure   bool `json:"pause_on_failure"`
}

// QueueStatus reports the scheduler state and the active run.
type QueueStatus struct {
	Status           string   `json:"status"`
	Running          bool     `json:"running"`
	CurrentTaskID    *string  `json:"current_task_id"`
	CurrentTaskTitle string   `json:"current_task_title,omitempty"`
	CurrentRunID     *int64   `json:"current_run_id"`
	QueuedCount      int      `json:"queued_count"`
	Settings         Settings `json:"settings"`
}
