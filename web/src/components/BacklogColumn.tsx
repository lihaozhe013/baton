import { ArrowRight, Plus, Tray } from "@phosphor-icons/react";
import type { Task } from "../api/types";
import { getErrorMessage } from "../api/client";
import { usePatchTask } from "../api/queries";
import { formatRelativeTime } from "../lib/format";
import { EmptyState } from "./EmptyState";
import { Lane } from "./Lane";
import { useToast } from "./Toast";

interface BacklogColumnProps {
  tasks: Task[];
  onOpenTask: (id: string) => void;
  onNewTask: () => void;
}

export function BacklogColumn({ tasks, onOpenTask, onNewTask }: BacklogColumnProps) {
  const patchTask = usePatchTask();
  const { notify } = useToast();

  const queueTask = (task: Task) => {
    patchTask.mutate(
      { id: task.id, input: { status: "QUEUED" } },
      {
        onSuccess: () => notify(`${task.id} added to the relay queue`, "success"),
        onError: (error) => notify(getErrorMessage(error), "error"),
      },
    );
  };

  return (
    <Lane title="Backlog" icon={<Tray size={15} aria-hidden="true" />} count={tasks.length} className="order-2 lg:order-1">
      {tasks.length === 0 ? (
        <EmptyState
          icon={<Tray size={18} aria-hidden="true" />}
          title="Backlog is empty"
          hint="Draft a task now and decide when it joins the relay."
          action={
            <button type="button" className="btn btn-secondary btn-sm" onClick={onNewTask}>
              <Plus size={13} weight="bold" aria-hidden="true" />
              New task
            </button>
          }
        />
      ) : (
        <div className="flex shrink-0 flex-col gap-2.5">
          {tasks.map((task) => (
            <article key={task.id} className="task-card p-3.5">
              <button
                type="button"
                className="block w-full rounded-md text-left"
                onClick={() => onOpenTask(task.id)}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-[11px] font-medium text-ink-soft">{task.id}</span>
                  <span className="text-[11px] text-ink-faint">{formatRelativeTime(task.updated_at)}</span>
                </div>
                <h3 className="mt-1.5 line-clamp-2 text-sm font-medium leading-snug text-ink">
                  {task.title}
                </h3>
                {task.description.trim() ? (
                  <p className="mt-1 line-clamp-2 whitespace-pre-line text-xs leading-relaxed text-ink-soft">
                    {task.description}
                  </p>
                ) : null}
              </button>
              <div className="mt-3 flex items-center justify-between gap-2 border-t border-line/75 pt-2.5">
                <span className="text-[11px] text-ink-faint">
                  {task.message_count > 0 ? `${task.message_count} updates` : "Draft"}
                </span>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm -mr-1 text-ink-soft hover:text-ink"
                  disabled={patchTask.isPending}
                  aria-label={`Queue ${task.id}`}
                  onClick={() => queueTask(task)}
                >
                  Queue
                  <ArrowRight size={13} aria-hidden="true" />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}
    </Lane>
  );
}
