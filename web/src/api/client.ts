import type {
  Agent,
  QueueStatus,
  RunDetail,
  Settings,
  SettingsResponse,
  Task,
  TaskDetail,
  TaskMessage,
  TaskStatus,
} from "./types";

export class ApiError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

export function getErrorMessage(error: unknown): string {
  if (error instanceof Error && error.message) {
    return error.message;
  }
  return "Something went wrong.";
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  let response: Response;
  try {
    response = await fetch(path, init);
  } catch {
    throw new ApiError(0, "Could not reach the Baton server.");
  }
  if (response.status === 204) {
    return undefined as T;
  }
  const text = await response.text();
  let payload: unknown = null;
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = null;
    }
  }
  if (!response.ok) {
    const message =
      payload &&
      typeof payload === "object" &&
      "error" in payload &&
      typeof payload.error === "string"
        ? payload.error
        : `Request failed with status ${response.status}.`;
    throw new ApiError(response.status, message);
  }
  return payload as T;
}

function jsonRequest(method: string, body?: unknown): RequestInit {
  return {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  };
}

export interface CreateTaskInput {
  title: string;
  description: string;
  status?: TaskStatus;
  enqueue?: boolean;
}

export interface PatchTaskInput {
  title?: string;
  description?: string;
  status?: TaskStatus;
}

export const api = {
  async getTasks(): Promise<Task[]> {
    const data = await request<{ tasks: Task[] }>("/api/tasks");
    return data.tasks ?? [];
  },

  getTask(id: string): Promise<TaskDetail> {
    return request<TaskDetail>(`/api/tasks/${encodeURIComponent(id)}`);
  },

  createTask(input: CreateTaskInput): Promise<Task> {
    return request<Task>("/api/tasks", jsonRequest("POST", input));
  },

  patchTask(id: string, input: PatchTaskInput): Promise<Task> {
    return request<Task>(`/api/tasks/${encodeURIComponent(id)}`, jsonRequest("PATCH", input));
  },

  deleteTask(id: string): Promise<void> {
    return request<void>(`/api/tasks/${encodeURIComponent(id)}`, { method: "DELETE" });
  },

  reorderTasks(ids: string[]): Promise<Task[]> {
    return request<{ tasks: Task[] }>("/api/tasks/reorder", jsonRequest("POST", { ids })).then(
      (data) => data.tasks ?? [],
    );
  },

  addFollowup(id: string, content: string, pin: boolean): Promise<{ task: Task; message: TaskMessage }> {
    return request<{ task: Task; message: TaskMessage }>(
      `/api/tasks/${encodeURIComponent(id)}/followup`,
      jsonRequest("POST", { content, pin }),
    );
  },

  getQueueStatus(): Promise<QueueStatus> {
    return request<QueueStatus>("/api/queue/status");
  },

  toggleQueue(): Promise<QueueStatus> {
    return request<QueueStatus>("/api/queue/toggle", jsonRequest("POST"));
  },

  abortQueue(): Promise<{ aborted: boolean; task_id: string; run_id: number }> {
    return request<{ aborted: boolean; task_id: string; run_id: number }>(
      "/api/queue/abort",
      jsonRequest("POST"),
    );
  },

  getAgents(): Promise<Agent[]> {
    return request<{ agents: Agent[] }>("/api/agents").then((data) => data.agents ?? []);
  },

  getSettings(): Promise<SettingsResponse> {
    return request<SettingsResponse>("/api/settings");
  },

  updateSettings(input: Partial<Settings>): Promise<SettingsResponse> {
    return request<SettingsResponse>("/api/settings", jsonRequest("PATCH", input));
  },

  getRun(id: number): Promise<RunDetail> {
    return request<RunDetail>(`/api/runs/${id}`);
  },
};
