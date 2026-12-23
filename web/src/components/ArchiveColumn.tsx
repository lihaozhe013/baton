import { useState } from "react";
import { Archive, ArrowClockwise } from "@phosphor-icons/react";
import type { Task } from "../api/types";
import { getErrorMessage } from "../api/client";
import { usePatchTask } from "../api/queries";
import { formatRelativeTime } from "../lib/format";
import { EmptyState } from "./EmptyState";
import { Lane } from "./Lane";
import { StatusBadge } from "./StatusBadge";
import { useToast } from "./Toast";

type Filter = "ALL" | "DONE" | "FAILED";

const filters: { id: Filter; label: string }[] = [
  { id: "ALL", label: "All" },
  { id: "DONE", label: "Done" },
  { id: "FAILED", label: "Failed" },
];

interface ArchiveColumnProps {
  tasks: Task[];
  onOpenTask: (id: string) => void;
}

export function ArchiveColumn({ tasks, onOpenTask }: ArchiveColumnProps) {
  const [filter, setFilter] = useState<Filter>("ALL");
  const patchTask = usePatchTask();
  const { notify } = useToast();

  const visible = filter === "ALL" ? tasks : tasks.filter((task) => task.status === filter);

  const rerun = (task: Task) => {
    patchTask.mutate(
      { id: task.id, input: { status: "QUEUED" } },
      {
        onSuccess: () => notify(`${task.id} queued for another run`, "success"),
        onError: (error) => notify(getErrorMessage(error), "error"),
      },
    );
  };

  const emptyByFilter: Record<Filter, { title: string; hint: string }> = {
    ALL: {
      title: "No finished runs yet",
      hint: "Completed and failed tasks land here with their logs and reports.",
    },
    DONE: {
      title: "Nothing completed yet",
      hint: "Finished handoffs will appear here for review.",
    },
    FAILED: {
      title: "No failed tasks",
      hint: "Failures pause the queue and show up here when they happen.",
    },
  };

  return (
    <Lane
      title="Results"
      icon={<Archive size={15} aria-hidden="true" />}
      count={tasks.length}
      className="order-3"
    >
      <div
        className="mb-3 flex shrink-0 rounded-lg border border-line bg-surface/80 p-0.5 text-[11px]"
        role="group"
        aria-label="Filter results"
      >
        {filters.map((item) => {
          const active = filter === item.id;
          return (
            <button
              key={item.id}
              type="button"
              aria-pressed={active}
              onClick={() => setFilter(item.id)}
              className={`flex-1 rounded-md px-2 py-1 font-medium transition-colors ${
                active ? "bg-ink text-term-ink shadow-sm" : "text-ink-soft hover:bg-ink/[0.05] hover:text-ink"
              }`}
            >
              {item.label}
            </button>
          );
        })}
      </div>

      {visible.length === 0 ? (
        <EmptyState
          icon={<Archive size={18} aria-hidden="true" />}
          title={emptyByFilter[filter].title}
          hint={emptyByFilter[filter].hint}
        />
      ) : (
        <div className="flex shrink-0 flex-col gap-2.5">
          {visible.map((task) => (
            <article key={task.id} className="task-card p-3.5">
              <button
                type="button"
                className="block w-full rounded-md text-left"
                onClick={() => onOpenTask(task.id)}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-mono text-[11px] font-medium text-ink-soft">{task.id}</span>
                  <StatusBadge status={task.status} />
                </div>
                <h3 className="mt-2 line-clamp-2 text-sm font-medium leading-snug text-ink">
                  {task.title}
                </h3>
                <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-ink-faint">
                  <span>{formatRelativeTime(task.updated_at)}</span>
                  {task.message_count > 0 ? <span>{task.message_count} updates</span> : null}
                </div>
              </button>
              <div className="mt-3 flex items-center justify-between gap-2 border-t border-line/75 pt-2.5">
                <span className="text-[11px] text-ink-faint">
                  {task.status === "DONE" ? "Ready for review" : "Needs attention"}
                </span>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm -mr-1 text-ink-soft hover:text-ink"
                  disabled={patchTask.isPending}
                  aria-label={`Run ${task.id} again`}
                  onClick={() => rerun(task)}
                >
                  <ArrowClockwise size={13} aria-hidden="true" />
                  Run again
                </button>
              </div>
            </article>
          ))}
        </div>
      )}
    </Lane>
  );
}
