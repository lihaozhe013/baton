export type TaskStatus = "BACKLOG" | "QUEUED" | "RUNNING" | "DONE" | "FAILED";

export type MessageRole = "user" | "agent" | "system";

export type RunStatus = "RUNNING" | "SUCCESS" | "FAILED" | "KILLED" | "TIMEOUT";

export interface Task {
  id: string;
  title: string;
  description: string;
  status: TaskStatus;
  position: number;
  agent_id: string;
  created_at: string;
  updated_at: string;
  message_count: number;
}

export interface TaskMessage {
  id: number;
  task_id: string;
  role: MessageRole;
  agent_id?: string;
  content: string;
  git_commit_before?: string;
  git_commit_after?: string;
  created_at: string;
}

export interface ExecutionRun {
  id: number;
  task_id: string;
  agent_id: string;
  status: RunStatus;
  exit_code: number | null;
  started_at: string;
  finished_at: string | null;
}

export interface RunDetail extends ExecutionRun {
  raw_log: string;
}

export interface TaskDetail extends Task {
  messages: TaskMessage[];
  runs: ExecutionRun[];
}

export interface Agent {
  id: string;
  name: string;
  command: string;
  args: string[];
  model: string;
  model_name: string;
  provider: string;
  reasoning: string;
  timeout_minutes: number;
  builtin: boolean;
}

export interface Settings {
  git_pull_before_run: boolean;
  pause_on_failure: boolean;
}

export interface SettingsResponse extends Settings {
  repo_path: string;
  git_repo: boolean;
}

export interface QueueStatus {
  status: "RUNNING" | "PAUSED";
  running: boolean;
  current_task_id: string | null;
  current_task_title?: string;
  current_run_id: number | null;
  queued_count: number;
  settings: Settings;
}
