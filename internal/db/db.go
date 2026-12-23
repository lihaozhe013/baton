package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/model"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrTaskRunning  = errors.New("task is running")
	ErrInvalidInput = errors.New("invalid input")
)

const (
	settingQueueRunning     = "queue_running"
	settingGitPullBeforeRun = "git_pull_before_run"
	settingPauseOnFailure   = "pause_on_failure"
)

const schema = `
CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    position REAL NOT NULL DEFAULT 0,
    agent_id TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_tasks_status_position
    ON tasks(status, position);

CREATE TABLE IF NOT EXISTS task_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    role TEXT NOT NULL,
    agent_id TEXT,
    content TEXT NOT NULL,
    git_commit_before TEXT,
    git_commit_after TEXT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_task_messages_task
    ON task_messages(task_id, id);

CREATE TABLE IF NOT EXISTS execution_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    agent_id TEXT NOT NULL,
    status TEXT NOT NULL,
    exit_code INTEGER,
    raw_log TEXT,
    started_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_execution_runs_task
    ON execution_runs(task_id, id);

CREATE TABLE IF NOT EXISTS settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS counters (
    name TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);
`

// DB wraps the SQLite connection used by Baton.
type DB struct {
	sql  *sql.DB
	Path string
}

// Open creates the database file, applies the schema, and checks basic
// connectivity.
func Open(ctx context.Context, path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	dsn := "file:" + filepath.ToSlash(abs) +
		"?_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)"

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	// A single connection serializes writes and keeps transactions predictable.
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	d := &DB{sql: sqlDB, Path: abs}
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	if _, err := sqlDB.ExecContext(ctx, schema); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	return d, nil
}

// Close closes the underlying database connection.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// CreateTask inserts a new task in BACKLOG or QUEUED state.
func (d *DB) CreateTask(ctx context.Context, title, description string, status model.TaskStatus) (*model.Task, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, fmt.Errorf("%w: title is required", ErrInvalidInput)
	}
	if status == "" {
		status = model.TaskBacklog
	}
	if status != model.TaskBacklog && status != model.TaskQueued {
		return nil, fmt.Errorf("%w: new tasks must be BACKLOG or QUEUED", ErrInvalidInput)
	}

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	id, err := nextTaskID(ctx, tx)
	if err != nil {
		return nil, err
	}
	position, err := nextPosition(ctx, tx, status)
	if err != nil {
		return nil, err
	}
	now := nowUTC()
	_, err = tx.ExecContext(ctx,
		`INSERT INTO tasks (id, title, description, status, position, agent_id, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, title, description, string(status), position, config.AgentID, now, now)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.Task{
		ID:          id,
		Title:       title,
		Description: description,
		Status:      status,
		Position:    position,
		AgentID:     config.AgentID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

func nextTaskID(ctx context.Context, tx *sql.Tx) (string, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO counters (name, value) VALUES ('task_id', 1)
		 ON CONFLICT(name) DO UPDATE SET value = value + 1`); err != nil {
		return "", err
	}
	var value int64
	if err := tx.QueryRowContext(ctx, `SELECT value FROM counters WHERE name = 'task_id'`).Scan(&value); err != nil {
		return "", err
	}
	return fmt.Sprintf("TASK-%d", value), nil
}

func nextPosition(ctx context.Context, tx *sql.Tx, status model.TaskStatus) (float64, error) {
	var pos sql.NullFloat64
	if err := tx.QueryRowContext(ctx,
		`SELECT MAX(position) FROM tasks WHERE status = ?`, string(status)).Scan(&pos); err != nil {
		return 0, err
	}
	if !pos.Valid {
		return 1, nil
	}
	return pos.Float64 + 1, nil
}

const taskColumns = `t.id, t.title, t.description, t.status, t.position, t.agent_id,
	t.created_at, t.updated_at,
	(SELECT COUNT(*) FROM task_messages m WHERE m.task_id = t.id) AS message_count`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTask(scanner rowScanner) (*model.Task, error) {
	var (
		task      model.Task
		status    string
		createdAt any
		updatedAt any
	)
	err := scanner.Scan(
		&task.ID, &task.Title, &task.Description, &status, &task.Position, &task.AgentID,
		&createdAt, &updatedAt, &task.MessageCount,
	)
	if err != nil {
		return nil, err
	}
	task.Status = model.TaskStatus(status)
	task.CreatedAt = asTime(createdAt)
	task.UpdatedAt = asTime(updatedAt)
	return &task, nil
}

func scanTaskRow(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (*model.Task, error) {
	task, err := scanTask(q.QueryRowContext(ctx,
		`SELECT `+taskColumns+` FROM tasks t WHERE t.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return task, err
}

// ListTasks returns every task grouped by lifecycle order and queue position.
func (d *DB) ListTasks(ctx context.Context) ([]model.Task, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t
		ORDER BY CASE t.status
			WHEN 'RUNNING' THEN 0
			WHEN 'QUEUED' THEN 1
			WHEN 'BACKLOG' THEN 2
			WHEN 'FAILED' THEN 3
			WHEN 'DONE' THEN 4
			ELSE 5
		END, t.position ASC, t.created_at ASC, t.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := make([]model.Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, *task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, nil
}

// GetTask returns a task by ID.
func (d *DB) GetTask(ctx context.Context, id string) (*model.Task, error) {
	return scanTaskRow(ctx, d.sql, id)
}

// GetTaskDetail returns a task with its ordered messages and run summaries.
func (d *DB) GetTaskDetail(ctx context.Context, id string) (*model.TaskDetail, error) {
	task, err := d.GetTask(ctx, id)
	if err != nil {
		return nil, err
	}
	messages, err := d.ListMessages(ctx, id)
	if err != nil {
		return nil, err
	}
	runs, err := d.ListRuns(ctx, id)
	if err != nil {
		return nil, err
	}
	return &model.TaskDetail{Task: *task, Messages: messages, Runs: runs}, nil
}

// UpdateTask applies partial title, description, and status updates. Manual
// edits are rejected while a task is running.
func (d *DB) UpdateTask(ctx context.Context, id string, title, description *string, status *model.TaskStatus) (*model.Task, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	task, err := scanTaskRow(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	hasChange := false
	if title != nil {
		trimmed := strings.TrimSpace(*title)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: title is required", ErrInvalidInput)
		}
		if trimmed != task.Title {
			hasChange = true
		}
		title = &trimmed
	}
	if description != nil && *description != task.Description {
		hasChange = true
	}
	if status != nil {
		if !status.Valid() {
			return nil, fmt.Errorf("%w: unknown task status %q", ErrInvalidInput, *status)
		}
		if *status != task.Status {
			hasChange = true
		}
	}

	if !hasChange {
		return task, nil
	}
	if task.Status == model.TaskRunning {
		return nil, ErrTaskRunning
	}

	newTitle := task.Title
	if title != nil {
		newTitle = *title
	}
	newDescription := task.Description
	if description != nil {
		newDescription = *description
	}
	newStatus := task.Status
	newPosition := task.Position
	if status != nil && *status != task.Status {
		if *status == model.TaskRunning {
			return nil, fmt.Errorf("%w: tasks cannot be moved to RUNNING manually", ErrInvalidInput)
		}
		newStatus = *status
		switch newStatus {
		case model.TaskQueued, model.TaskBacklog:
			pos, err := nextPosition(ctx, tx, newStatus)
			if err != nil {
				return nil, err
			}
			newPosition = pos
		}
	}

	now := nowUTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET title = ?, description = ?, status = ?, position = ?, updated_at = ?
		WHERE id = ?`,
		newTitle, newDescription, string(newStatus), newPosition, now, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	task.Title = newTitle
	task.Description = newDescription
	task.Status = newStatus
	task.Position = newPosition
	task.UpdatedAt = now
	return task, nil
}

// DeleteTask deletes a non-running task and its related records.
func (d *DB) DeleteTask(ctx context.Context, id string) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	task, err := scanTaskRow(ctx, tx, id)
	if err != nil {
		return err
	}
	if task.Status == model.TaskRunning {
		return ErrTaskRunning
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ReorderQueued assigns new queue positions following the given ID order. Any
// queued tasks omitted from the request retain their relative order at the end.
func (d *DB) ReorderQueued(ctx context.Context, ids []string) ([]model.Task, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	queued, err := listQueuedTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]model.Task, len(queued))
	for _, task := range queued {
		byID[task.ID] = task
	}
	seen := make(map[string]struct{}, len(ids))
	ordered := make([]model.Task, 0, len(queued))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("%w: duplicate task id %q", ErrInvalidInput, id)
		}
		task, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: task %q is not queued", ErrInvalidInput, id)
		}
		seen[id] = struct{}{}
		ordered = append(ordered, task)
	}
	for _, task := range queued {
		if _, ok := seen[task.ID]; !ok {
			ordered = append(ordered, task)
		}
	}

	now := nowUTC()
	for i := range ordered {
		pos := float64(i + 1)
		if _, err := tx.ExecContext(ctx,
			`UPDATE tasks SET position = ?, updated_at = ? WHERE id = ?`,
			pos, now, ordered[i].ID); err != nil {
			return nil, err
		}
		ordered[i].Position = pos
		ordered[i].UpdatedAt = now
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ordered, nil
}

func listQueuedTx(ctx context.Context, tx *sql.Tx) ([]model.Task, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t
		WHERE t.status = 'QUEUED'
		ORDER BY t.position ASC, t.created_at ASC, t.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tasks := make([]model.Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, *task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, nil
}

// AddFollowup stores a user follow-up and puts the task back at the end (or
// front when pin is true) of the serial queue.
func (d *DB) AddFollowup(ctx context.Context, taskID, content string, pin bool) (*model.Task, *model.TaskMessage, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, nil, fmt.Errorf("%w: follow-up content is required", ErrInvalidInput)
	}

	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	task, err := scanTaskRow(ctx, tx, taskID)
	if err != nil {
		return nil, nil, err
	}
	if task.Status == model.TaskRunning {
		return nil, nil, ErrTaskRunning
	}

	now := nowUTC()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO task_messages (task_id, role, agent_id, content, created_at)
		VALUES (?, ?, NULL, ?, ?)`,
		taskID, string(model.RoleUser), content, now)
	if err != nil {
		return nil, nil, err
	}
	msgID, err := res.LastInsertId()
	if err != nil {
		return nil, nil, err
	}

	var minPos sql.NullFloat64
	if err := tx.QueryRowContext(ctx,
		`SELECT MIN(position) FROM tasks WHERE status = 'QUEUED' AND id <> ?`, taskID).Scan(&minPos); err != nil {
		return nil, nil, err
	}
	position := float64(1)
	if pin && minPos.Valid {
		position = minPos.Float64 - 1
	} else {
		pos, err := nextPosition(ctx, tx, model.TaskQueued)
		if err != nil {
			return nil, nil, err
		}
		position = pos
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE tasks SET status = 'QUEUED', position = ?, updated_at = ? WHERE id = ?`,
		position, now, taskID); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}

	task.Status = model.TaskQueued
	task.Position = position
	task.UpdatedAt = now
	msg := &model.TaskMessage{
		ID:        msgID,
		TaskID:    taskID,
		Role:      model.RoleUser,
		Content:   content,
		CreatedAt: now,
	}
	return task, msg, nil
}

// AddMessage inserts a user, agent, or system message into a task timeline.
func (d *DB) AddMessage(ctx context.Context, taskID string, role model.MessageRole, agentID, content, commitBefore, commitAfter string) (*model.TaskMessage, error) {
	now := nowUTC()
	var agent any
	if agentID != "" {
		agent = agentID
	}
	var before any
	if commitBefore != "" {
		before = commitBefore
	}
	var after any
	if commitAfter != "" {
		after = commitAfter
	}
	res, err := d.sql.ExecContext(ctx, `
		INSERT INTO task_messages (task_id, role, agent_id, content, git_commit_before, git_commit_after, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		taskID, string(role), agent, content, before, after, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	return &model.TaskMessage{
		ID:              id,
		TaskID:          taskID,
		Role:            role,
		AgentID:         agentID,
		Content:         content,
		GitCommitBefore: commitBefore,
		GitCommitAfter:  commitAfter,
		CreatedAt:       now,
	}, nil
}

// ListMessages returns all messages for a task in chronological order.
func (d *DB) ListMessages(ctx context.Context, taskID string) ([]model.TaskMessage, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, task_id, role, agent_id, content,
		       git_commit_before, git_commit_after, created_at
		FROM task_messages
		WHERE task_id = ?
		ORDER BY id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	messages := make([]model.TaskMessage, 0)
	for rows.Next() {
		var (
			msg       model.TaskMessage
			role      string
			agentID   sql.NullString
			before    sql.NullString
			after     sql.NullString
			createdAt any
		)
		if err := rows.Scan(&msg.ID, &msg.TaskID, &role, &agentID, &msg.Content, &before, &after, &createdAt); err != nil {
			return nil, err
		}
		msg.Role = model.MessageRole(role)
		msg.AgentID = agentID.String
		msg.GitCommitBefore = before.String
		msg.GitCommitAfter = after.String
		msg.CreatedAt = asTime(createdAt)
		messages = append(messages, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return messages, nil
}

// ClaimNextQueued atomically moves the first queued task to RUNNING and opens
// an execution run for it.
func (d *DB) ClaimNextQueued(ctx context.Context, agentID string) (*model.Task, int64, bool, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, false, err
	}
	defer tx.Rollback()

	task, err := scanTask(tx.QueryRowContext(ctx, `
		SELECT `+taskColumns+`
		FROM tasks t
		WHERE t.status = 'QUEUED'
		ORDER BY t.position ASC, t.created_at ASC, t.id ASC
		LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}

	now := nowUTC()
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET status = 'RUNNING', updated_at = ? WHERE id = ?`,
		now, task.ID); err != nil {
		return nil, 0, false, err
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO execution_runs (task_id, agent_id, status, started_at)
		VALUES (?, ?, 'RUNNING', ?)`,
		task.ID, agentID, now)
	if err != nil {
		return nil, 0, false, err
	}
	runID, err := res.LastInsertId()
	if err != nil {
		return nil, 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, false, err
	}
	task.Status = model.TaskRunning
	task.UpdatedAt = now
	return task, runID, true, nil
}

// FinishRun closes an execution run and moves its task to DONE or FAILED.
func (d *DB) FinishRun(ctx context.Context, runID int64, taskID string, status model.RunStatus, exitCode *int, rawLog string) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := nowUTC()
	var exit any
	if exitCode != nil {
		exit = *exitCode
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE execution_runs
		SET status = ?, exit_code = ?, raw_log = ?, finished_at = ?
		WHERE id = ?`,
		string(status), exit, rawLog, now, runID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	taskStatus := model.TaskFailed
	if status == model.RunSuccess {
		taskStatus = model.TaskDone
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET status = ?, updated_at = ? WHERE id = ?`,
		string(taskStatus), now, taskID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListRuns returns run summaries for a task, newest first.
func (d *DB) ListRuns(ctx context.Context, taskID string) ([]model.ExecutionRun, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, task_id, agent_id, status, exit_code, started_at, finished_at
		FROM execution_runs
		WHERE task_id = ?
		ORDER BY id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	runs := make([]model.ExecutionRun, 0)
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, *run)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return runs, nil
}

func scanRun(scanner rowScanner) (*model.ExecutionRun, error) {
	var (
		run        model.ExecutionRun
		status     string
		exitCode   sql.NullInt64
		startedAt  any
		finishedAt any
	)
	if err := scanner.Scan(&run.ID, &run.TaskID, &run.AgentID, &status, &exitCode, &startedAt, &finishedAt); err != nil {
		return nil, err
	}
	run.Status = model.RunStatus(status)
	if exitCode.Valid {
		v := int(exitCode.Int64)
		run.ExitCode = &v
	}
	run.StartedAt = asTime(startedAt)
	if finishedAt != nil {
		t := asTime(finishedAt)
		if !t.IsZero() {
			run.FinishedAt = &t
		}
	}
	return &run, nil
}

// GetRun returns one run including its complete raw log.
func (d *DB) GetRun(ctx context.Context, runID int64) (*model.RunDetail, error) {
	var (
		run        model.ExecutionRun
		status     string
		exitCode   sql.NullInt64
		rawLog     sql.NullString
		startedAt  any
		finishedAt any
	)
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, task_id, agent_id, status, exit_code, raw_log, started_at, finished_at
		FROM execution_runs
		WHERE id = ?`, runID).Scan(
		&run.ID, &run.TaskID, &run.AgentID, &status, &exitCode, &rawLog, &startedAt, &finishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	run.Status = model.RunStatus(status)
	if exitCode.Valid {
		v := int(exitCode.Int64)
		run.ExitCode = &v
	}
	run.StartedAt = asTime(startedAt)
	if finishedAt != nil {
		t := asTime(finishedAt)
		if !t.IsZero() {
			run.FinishedAt = &t
		}
	}
	run.RawLog = rawLog.String
	return &model.RunDetail{ExecutionRun: run, RawLog: rawLog.String}, nil
}

// CountQueued returns the number of tasks waiting in the queue.
func (d *DB) CountQueued(ctx context.Context) (int, error) {
	var count int
	if err := d.sql.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM tasks WHERE status = 'QUEUED'`).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// GetSettings loads global options with their defaults.
func (d *DB) GetSettings(ctx context.Context) (model.Settings, error) {
	settings := model.Settings{
		GitPullBeforeRun: false,
		PauseOnFailure:   true,
	}
	values, err := d.readSettings(ctx, settingQueueRunning, settingGitPullBeforeRun, settingPauseOnFailure)
	if err != nil {
		return settings, err
	}
	if v, ok := values[settingGitPullBeforeRun]; ok {
		settings.GitPullBeforeRun = v == "true"
	}
	if v, ok := values[settingPauseOnFailure]; ok {
		settings.PauseOnFailure = v == "true"
	}
	return settings, nil
}

// GetQueueRunning returns the persisted queue enabled state (default true).
func (d *DB) GetQueueRunning(ctx context.Context) (bool, error) {
	values, err := d.readSettings(ctx, settingQueueRunning)
	if err != nil {
		return false, err
	}
	if v, ok := values[settingQueueRunning]; ok {
		return v == "true", nil
	}
	return true, nil
}

func (d *DB) readSettings(ctx context.Context, keys ...string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		var value string
		err := d.sql.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

// SetSettingBool upserts a boolean setting.
func (d *DB) SetSettingBool(ctx context.Context, key string, value bool) error {
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, fmt.Sprintf("%t", value))
	return err
}

// SetQueueRunning persists the queue enabled state.
func (d *DB) SetQueueRunning(ctx context.Context, running bool) error {
	return d.SetSettingBool(ctx, settingQueueRunning, running)
}

// UpdateSettings persists user-adjustable global options.
func (d *DB) UpdateSettings(ctx context.Context, gitPullBeforeRun, pauseOnFailure *bool) (model.Settings, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return model.Settings{}, err
	}
	defer tx.Rollback()

	upsert := func(key string, value bool) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			key, fmt.Sprintf("%t", value))
		return err
	}
	if gitPullBeforeRun != nil {
		if err := upsert(settingGitPullBeforeRun, *gitPullBeforeRun); err != nil {
			return model.Settings{}, err
		}
	}
	if pauseOnFailure != nil {
		if err := upsert(settingPauseOnFailure, *pauseOnFailure); err != nil {
			return model.Settings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Settings{}, err
	}
	return d.GetSettings(ctx)
}

// RecoverInterrupted repairs state left behind by an unclean shutdown. It
// marks active runs and tasks as failed and records a system note.
func (d *DB) RecoverInterrupted(ctx context.Context) (bool, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id, task_id, raw_log FROM execution_runs WHERE status = 'RUNNING'`)
	if err != nil {
		return false, err
	}
	type activeRun struct {
		id     int64
		taskID string
		rawLog string
	}
	var active []activeRun
	for rows.Next() {
		var (
			r      activeRun
			rawLog sql.NullString
		)
		if err := rows.Scan(&r.id, &r.taskID, &rawLog); err != nil {
			rows.Close()
			return false, err
		}
		r.rawLog = rawLog.String
		active = append(active, r)
	}
	if err := rows.Close(); err != nil {
		return false, err
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(active) == 0 {
		return false, tx.Commit()
	}

	now := nowUTC()
	for _, run := range active {
		note := "\n\n[baton] Server restarted while this run was active; the run was marked as failed.\n"
		_, err := tx.ExecContext(ctx, `
			UPDATE execution_runs
			SET status = 'FAILED', raw_log = ?, finished_at = ?
			WHERE id = ?`,
			run.rawLog+note, now, run.id)
		if err != nil {
			return false, err
		}
	}

	taskRows, err := tx.QueryContext(ctx, `SELECT id FROM tasks WHERE status = 'RUNNING'`)
	if err != nil {
		return false, err
	}
	var runningTasks []string
	for taskRows.Next() {
		var id string
		if err := taskRows.Scan(&id); err != nil {
			taskRows.Close()
			return false, err
		}
		runningTasks = append(runningTasks, id)
	}
	if err := taskRows.Close(); err != nil {
		return false, err
	}
	if err := taskRows.Err(); err != nil {
		return false, err
	}
	for _, id := range runningTasks {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO task_messages (task_id, role, agent_id, content, created_at)
			 VALUES (?, 'system', NULL, ?, ?)`,
			id, "A previous run was interrupted by a server restart and was marked as failed.", now); err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE tasks SET status = 'FAILED', updated_at = ? WHERE id = ?`,
			now, id); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func nowUTC() time.Time {
	return time.Now().UTC().Truncate(time.Millisecond)
}

func asTime(v any) time.Time {
	switch t := v.(type) {
	case nil:
		return time.Time{}
	case time.Time:
		return t.UTC()
	case string:
		return parseTime(t)
	case []byte:
		return parseTime(string(t))
	default:
		return time.Time{}
	}
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	layouts := []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
