import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  CircleNotch,
  Plus,
  TerminalWindow,
  WarningCircle,
  X,
} from "@phosphor-icons/react";
import { getErrorMessage } from "../api/client";
import { useAgents, useCreateTask } from "../api/queries";
import { useBodyScrollLock } from "../lib/useBodyScrollLock";
import { useToast } from "./Toast";

interface NewTaskDialogProps {
  onClose: () => void;
  onCreated: (task: { id: string; status: string }) => void;
}

export function NewTaskDialog({ onClose, onCreated }: NewTaskDialogProps) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [enqueue, setEnqueue] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const createTask = useCreateTask();
  const agentsQuery = useAgents();
  const { notify } = useToast();
  const titleRef = useRef<HTMLInputElement>(null);

  const agent = agentsQuery.data?.[0];

  useBodyScrollLock(true);

  useEffect(() => {
    titleRef.current?.focus();
  }, []);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        onClose();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [onClose]);

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const trimmedTitle = title.trim();
    if (!trimmedTitle || createTask.isPending) {
      return;
    }
    setError(null);
    createTask.mutate(
      {
        title: trimmedTitle,
        description,
        enqueue,
        status: enqueue ? "QUEUED" : "BACKLOG",
      },
      {
        onSuccess: (task) => {
          notify(
            task.status === "QUEUED"
              ? `${task.id} added to the relay queue`
              : `${task.id} saved to Backlog`,
            "success",
          );
          onCreated(task);
        },
        onError: (mutationError) => {
          const message = getErrorMessage(mutationError);
          setError(message);
          notify(message, "error");
        },
      },
    );
  };

  return (
    <div
      className="fixed inset-0 z-[60] flex items-center justify-center bg-ink/35 p-4 backdrop-blur-[2px]"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) {
          onClose();
        }
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="new-task-title"
        className="modal-panel w-full max-w-lg overflow-hidden rounded-2xl border border-line-strong bg-surface shadow-[0_32px_80px_-30px_rgba(21,33,27,0.65)]"
      >
        <div className="flex items-start justify-between gap-4 border-b border-line px-5 py-4">
          <div>
            <h2 id="new-task-title" className="text-lg font-semibold tracking-[-0.015em] text-ink">
              New task
            </h2>
            <p className="mt-0.5 text-xs text-ink-soft">
              Write the request now and decide whether it joins the relay.
            </p>
          </div>
          <button type="button" className="icon-btn -mr-1.5 -mt-1" aria-label="Close new task dialog" onClick={onClose}>
            <X size={18} weight="bold" aria-hidden="true" />
          </button>
        </div>

        <form onSubmit={submit}>
          <div className="space-y-4 px-5 py-4">
            <div>
              <label htmlFor="task-title" className="mb-1.5 block text-xs font-medium text-ink-soft">
                Title
              </label>
              <input
                ref={titleRef}
                id="task-title"
                className="field"
                value={title}
                onChange={(event) => setTitle(event.target.value)}
                placeholder="What needs to be done?"
                maxLength={200}
                required
                autoComplete="off"
              />
            </div>

            <div>
              <label htmlFor="task-description" className="mb-1.5 block text-xs font-medium text-ink-soft">
                Description
              </label>
              <textarea
                id="task-description"
                className="field min-h-[132px] resize-y"
                value={description}
                onChange={(event) => setDescription(event.target.value)}
                placeholder="Add context, constraints, and how to verify the change..."
                rows={5}
              />
            </div>

            <label className="flex cursor-pointer items-start gap-2.5 rounded-xl border border-line bg-panel/70 px-3.5 py-3">
              <input
                type="checkbox"
                className="mt-0.5 h-4 w-4 accent-[var(--color-signal)]"
                checked={enqueue}
                onChange={(event) => setEnqueue(event.target.checked)}
              />
              <span className="min-w-0">
                <span className="block text-sm font-medium text-ink">Add to queue immediately</span>
                <span className="mt-0.5 block text-xs leading-relaxed text-ink-soft">
                  Leave unchecked to keep the task in Backlog for later ordering.
                </span>
              </span>
            </label>

            <div className="flex items-center gap-2 rounded-lg bg-panel px-3 py-2 text-[11px] text-ink-soft">
              <TerminalWindow size={14} className="shrink-0 text-ink-soft" aria-hidden="true" />
              <span className="min-w-0 break-words font-mono">
                {agent?.name ?? "OpenCode"} / {agent?.model ?? "opencode-go/deepseek-v4.1-flash#max"}
              </span>
            </div>

            {error ? (
              <div
                role="alert"
                className="flex items-start gap-2 rounded-lg border border-[#e4bdb7] bg-danger-soft px-3 py-2 text-xs text-danger"
              >
                <WarningCircle size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
                <span>{error}</span>
              </div>
            ) : null}
          </div>

          <div className="flex items-center justify-end gap-2 border-t border-line bg-panel/60 px-5 py-3.5">
            <button type="button" className="btn btn-secondary" onClick={onClose} disabled={createTask.isPending}>
              Cancel
            </button>
            <button
              type="submit"
              className="btn btn-primary"
              disabled={!title.trim() || createTask.isPending}
            >
              {createTask.isPending ? (
                <CircleNotch size={15} className="animate-spin" aria-hidden="true" />
              ) : (
                <Plus size={15} weight="bold" aria-hidden="true" />
              )}
              {createTask.isPending ? "Creating..." : "Create task"}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
