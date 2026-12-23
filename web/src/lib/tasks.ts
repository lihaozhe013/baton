import type { Task } from "../api/types";

function compareTasksByPosition(a: Task, b: Task): number {
  if (a.position !== b.position) {
    return a.position - b.position;
  }
  const created = a.created_at.localeCompare(b.created_at);
  if (created !== 0) {
    return created;
  }
  return a.id.localeCompare(b.id);
}

function compareTasksByUpdated(a: Task, b: Task): number {
  const updated = b.updated_at.localeCompare(a.updated_at);
  if (updated !== 0) {
    return updated;
  }
  return b.id.localeCompare(a.id);
}

export interface GroupedTasks {
  backlog: Task[];
  queued: Task[];
  running: Task | null;
  archive: Task[];
}

export function groupTasks(tasks: Task[]): GroupedTasks {
  const backlog: Task[] = [];
  const queued: Task[] = [];
  const archive: Task[] = [];
  let running: Task | null = null;

  for (const task of tasks) {
    switch (task.status) {
      case "BACKLOG":
        backlog.push(task);
        break;
      case "QUEUED":
        queued.push(task);
        break;
      case "RUNNING":
        running = task;
        break;
      case "DONE":
      case "FAILED":
        archive.push(task);
        break;
    }
  }

  backlog.sort(compareTasksByPosition);
  queued.sort(compareTasksByPosition);
  archive.sort(compareTasksByUpdated);

  return { backlog, queued, running, archive };
}
