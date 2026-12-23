import { useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  ArrowClockwise,
  ArrowRight,
  ArrowUp,
  CircleNotch,
  FileText,
  Info,
  ListChecks,
  PencilSimple,
  TerminalWindow,
  Trash,
  User,
  WarningCircle,
  X,
} from "@phosphor-icons/react";
import type { RunStatus, TaskMessage, TaskStatus } from "../api/types";
import { getErrorMessage } from "../api/client";
import {
  useAbortQueue,
  useAddFollowup,
  useAgents,
  useDeleteTask,
  usePatchTask,
  useTaskDetail,
} from "../api/queries";
import { formatDateTime, shortCommit } from "../lib/format";
import { useBodyScrollLock } from "../lib/useBodyScrollLock";
import { MarkdownContent } from "./MarkdownContent";
import { runStatusLabel, StatusBadge } from "./StatusBadge";
import { TerminalPanel } from "./TerminalPanel";
import { useToast } from "./Toast";

interface TaskDrawerProps {
  taskId: string;
  onClose: () => void;
}

function runDotClass(status: RunStatus): string {
  switch (status) {
    case "RUNNING":
      return "bg-[#e27452] live-dot";
    case "SUCCESS":
      return "bg-pine";
    case "FAILED":
    case "TIMEOUT":
      return "bg-danger";
    case "KILLED":
      return "bg-[#a97116]";
    default:
      return "bg-ink-faint";
  }
}

function TimelineMessage({ message }: { message: TaskMessage }) {
  if (message.role === "user") {
    return (
      <li className="relative pl-5">
        <span className="absolute left-0 top-3 h-1.5 w-1.5 rounded-full bg-pine ring-4 ring-surface" aria-hidden="true" />
        <div className="rounded-xl border border-[#cfe0d4] bg-[#eef5ef] px-4 py-3">
          <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-ink-soft">
              <User size={13} weight="bold" aria-hidden="true" />
              User follow-up
            </span>
            <span className="text-[11px] text-ink-faint">{formatDateTime(message.created_at)}</span>
          </div>
          <p className="whitespace-pre-wrap text-sm leading-relaxed text-ink">{message.content}</p>
        </div>
      </li>
    );
  }

  if (message.role === "agent") {
    const before = shortCommit(message.git_commit_before);
    const after = shortCommit(message.git_commit_after);
    return (
      <li className="relative pl-5">
        <span className="absolute left-0 top-3 h-1.5 w-1.5 rounded-full bg-signal ring-4 ring-surface" aria-hidden="true" />
        <div className="rounded-xl border border-line bg-surface px-4 py-3.5">
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-ink-soft">
              <TerminalWindow size={13} aria-hidden="true" />
              {message.agent_id ?? "opencode"} report
            </span>
            <div className="flex flex-wrap items-center gap-2 text-[11px] text-ink-faint">
              {before || after ? (
                <span className="font-mono">
                  {before && after && before !== after
                    ? `${before} -> ${after}`
                    : (after || before)}
                </span>
              ) : null}
              <span>{formatDateTime(message.created_at)}</span>
            </div>
          </div>
          <MarkdownContent content={message.content} />
        </div>
      </li>
    );
  }

  return (
    <li className="relative pl-5">
      <span className="absolute left-0 top-3 h-1.5 w-1.5 rounded-full bg-[#a97116] ring-4 ring-surface" aria-hidden="true" />
      <div className="rounded-xl border border-[#e7d6b4] bg-[#f8f1e2] px-4 py-3 text-sm leading-relaxed text-[#68460e]">
        <div className="mb-1 flex items-center justify-between gap-2 text-[11px] font-medium">
          <span className="inline-flex items-center gap-1.5">
            <Info size={13} weight="bold" aria-hidden="true" />
            System note
          </span>
          <span className="font-normal text-[#8a6a2e]">{formatDateTime(message.created_at)}</span>
        </div>
        <p className="whitespace-pre-wrap">{message.content}</p>
      </div>
    </li>
  );
}

export function TaskDrawer({ taskId, onClose }: TaskDrawerProps) {
  const detailQuery = useTaskDetail(taskId);
  const agentsQuery = useAgents();
  const patchTask = usePatchTask();
  const deleteTask = useDeleteTask();
  const addFollowup = useAddFollowup();
  const abortQueue = useAbortQueue();
  const { notify } = useToast();

  const [editing, setEditing] = useState(false);
  const [editTitle, setEditTitle] = useState("");
  const [editDescription, setEditDescription] = useState("");
  const [followupText, setFollowupText] = useState("");
  const [pinFollowup, setPinFollowup] = useState(false);
  const [deleteArmed, setDeleteArmed] = useState(false);
  const [selectedRunId, setSelectedRunId] = useState<number | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);
  const previousLatestRun = useRef<number | null>(null);

  const detail = detailQuery.data;
  const isRunning = detail?.status === "RUNNING";
  const latestRunId = detail?.runs[0]?.id ?? null;
  const activeRunId = selectedRunId ?? latestRunId;
  const selectedRun = detail?.runs.find((run) => run.id === activeRunId) ?? detail?.runs[0];

  useBodyScrollLock(true);

  useEffect(() => {
    closeButtonRef.current?.focus();
  }, []);

  useEffect(() => {
    if (latestRunId !== null && latestRunId !== previousLatestRun.current) {
      previousLatestRun.current = latestRunId;
      setSelectedRunId(latestRunId);
    }
  }, [latestRunId]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") {
        return;
      }
      if (editing) {
        setEditing(false);
        setActionError(null);
      } else {
        onClose();
      }
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [editing, onClose]);

  const startEdit = () => {
    if (!detail) {
      return;
    }
    setEditTitle(detail.title);
    setEditDescription(detail.description);
    setActionError(null);
    setEditing(true);
  };

  const saveEdit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!detail) {
      return;
    }
    const title = editTitle.trim();
    if (!title) {
      return;
    }
    setActionError(null);
    patchTask.mutate(
      { id: detail.id, input: { title, description: editDescription } },
      {
        onSuccess: () => {
          setEditing(false);
          notify("Task updated", "success");
        },
        onError: (error) => {
          const message = getErrorMessage(error);
          setActionError(message);
          notify(message, "error");
        },
      },
    );
  };

  const changeStatus = (status: TaskStatus) => {
    setActionError(null);
    patchTask.mutate(
      { id: taskId, input: { status } },
      {
        onSuccess: () =>
          notify(
            status === "QUEUED" ? `${taskId} added to the relay queue` : `${taskId} moved to Backlog`,
            "success",
          ),
        onError: (error) => {
          const message = getErrorMessage(error);
          setActionError(message);
          notify(message, "error");
        },
      },
    );
  };

  const handleDelete = () => {
    setActionError(null);
    deleteTask.mutate(taskId, {
      onSuccess: () => {
        notify(`${taskId} deleted`, "info");
        onClose();
      },
      onError: (error) => {
        const message = getErrorMessage(error);
        setActionError(message);
        notify(message, "error");
      },
    });
  };

  const handleAbort = () => {
    setActionError(null);
    abortQueue.mutate(undefined, {
      onSuccess: (result) => notify(`Aborted run #${result.run_id} on ${result.task_id}`, "info"),
      onError: (error) => {
        const message = getErrorMessage(error);
        setActionError(message);
        notify(message, "error");
      },
    });
  };

  const submitFollowup = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const content = followupText.trim();
    if (!content || addFollowup.isPending) {
      return;
    }
    setActionError(null);
    addFollowup.mutate(
      { id: taskId, content, pin: pinFollowup },
      {
        onSuccess: () => {
          setFollowupText("");
          setPinFollowup(false);
          notify("Follow-up added and queued", "success");
        },
        onError: (error) => {
          const message = getErrorMessage(error);
          setActionError(message);
          notify(message, "error");
        },
      },
    );
  };

  const agent = agentsQuery.data?.[0];

  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div
        className="absolute inset-0 bg-ink/35 backdrop-blur-[1px]"
        aria-hidden="true"
        onClick={onClose}
      />
      <aside
        role="dialog"
        aria-modal="true"
        aria-labelledby="task-drawer-title"
        className="drawer-panel relative flex h-full w-full max-w-[760px] flex-col border-l border-line-strong bg-surface shadow-[-24px_0_60px_-30px_rgba(21,33,27,0.45)]"
      >
        {!detail ? (
          <>
            <div className="flex items-center justify-between border-b border-line px-5 py-4 sm:px-6">
              <h2 id="task-drawer-title" className="text-base font-semibold text-ink">
                Task details
              </h2>
              <button
                ref={closeButtonRef}
                type="button"
                className="icon-btn -mr-1.5"
                aria-label="Close task details"
                onClick={onClose}
              >
                <X size={18} weight="bold" aria-hidden="true" />
              </button>
            </div>
            <div className="flex-1 overflow-y-auto px-5 py-5 sm:px-6">
              {detailQuery.isError ? (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-xl border border-[#e4bdb7] bg-danger-soft px-4 py-3 text-sm text-danger"
                >
                  <WarningCircle size={17} className="mt-0.5 shrink-0" aria-hidden="true" />
                  <span>{getErrorMessage(detailQuery.error)}</span>
                </div>
              ) : (
                <div className="space-y-4">
                  <div className="h-7 w-2/3 animate-pulse rounded-lg bg-line/60" />
                  <div className="h-24 animate-pulse rounded-xl bg-line/45" />
                  <div className="h-36 animate-pulse rounded-xl bg-line/45" />
                </div>
              )}
            </div>
          </>
        ) : (
          <>
            <header className="shrink-0 border-b border-line px-5 pb-4 pt-4 sm:px-6">
              <div className="flex items-start justify-between gap-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs font-medium text-ink-soft">{detail.id}</span>
                  <StatusBadge status={detail.status} />
                </div>
                <button
                  ref={closeButtonRef}
                  type="button"
                  className="icon-btn -mr-1.5 -mt-1"
                  aria-label="Close task details"
                  onClick={onClose}
                >
                  <X size={18} weight="bold" aria-hidden="true" />
                </button>
              </div>
              <h2
                id="task-drawer-title"
                className="mt-2 pr-2 text-xl font-semibold leading-snug tracking-[-0.02em] text-ink"
              >
                {detail.title}
              </h2>
              <div className="mt-3.5 flex flex-wrap items-center gap-2">
                {detail.status === "BACKLOG" ? (
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    disabled={patchTask.isPending}
                    onClick={() => changeStatus("QUEUED")}
                  >
                    <ArrowRight size={14} weight="bold" aria-hidden="true" />
                    Add to queue
                  </button>
                ) : null}
                {detail.status === "QUEUED" ? (
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={patchTask.isPending}
                    onClick={() => changeStatus("BACKLOG")}
                  >
                    <ArrowRight size={14} className="rotate-180" aria-hidden="true" />
                    Send to Backlog
                  </button>
                ) : null}
                {detail.status === "DONE" || detail.status === "FAILED" ? (
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    disabled={patchTask.isPending}
                    onClick={() => changeStatus("QUEUED")}
                  >
                    <ArrowClockwise size={14} aria-hidden="true" />
                    Run again
                  </button>
                ) : null}
                {isRunning ? (
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-sm"
                    disabled={abortQueue.isPending}
                    onClick={handleAbort}
                  >
                    {abortQueue.isPending ? (
                      <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                    ) : (
                      <X size={14} weight="bold" aria-hidden="true" />
                    )}
                    Abort run
                  </button>
                ) : null}

                <span className="hidden items-center gap-1.5 rounded-full border border-line bg-panel px-2.5 py-1 font-mono text-[10px] text-ink-soft sm:inline-flex">
                  <TerminalWindow size={12} aria-hidden="true" />
                  {agent?.name ?? "OpenCode"}
                  <span className="text-ink-faint">/</span>
                  <span>{agent?.model.split("/").pop() ?? "deepseek-v4.1-flash#max"}</span>
                </span>

                <div className="ml-auto flex items-center gap-1.5">
                  {!isRunning ? (
                    <button
                      type="button"
                      className="icon-btn h-8 w-8 border border-line bg-surface"
                      aria-label="Edit task"
                      title="Edit task"
                      onClick={startEdit}
                    >
                      <PencilSimple size={15} aria-hidden="true" />
                    </button>
                  ) : null}
                  {!isRunning && !deleteArmed ? (
                    <button
                      type="button"
                      className="icon-btn h-8 w-8 border border-line bg-surface hover:border-[#e4bdb7] hover:bg-danger-soft hover:text-danger"
                      aria-label="Delete task"
                      title="Delete task"
                      onClick={() => setDeleteArmed(true)}
                    >
                      <Trash size={15} aria-hidden="true" />
                    </button>
                  ) : null}
                  {!isRunning && deleteArmed ? (
                    <>
                      <button
                        type="button"
                        className="btn btn-danger btn-sm"
                        disabled={deleteTask.isPending}
                        onClick={handleDelete}
                      >
                        {deleteTask.isPending ? (
                          <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                        ) : (
                          <Trash size={14} aria-hidden="true" />
                        )}
                        Confirm delete
                      </button>
                      <button
                        type="button"
                        className="icon-btn h-8 w-8 border border-line bg-surface"
                        aria-label="Cancel delete"
                        title="Cancel"
                        onClick={() => setDeleteArmed(false)}
                      >
                        <X size={14} weight="bold" aria-hidden="true" />
                      </button>
                    </>
                  ) : null}
                </div>
              </div>
            </header>

            <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-5 py-5 sm:px-6">
              {actionError ? (
                <div
                  role="alert"
                  className="flex items-start gap-2 rounded-lg border border-[#e4bdb7] bg-danger-soft px-3 py-2 text-xs text-danger"
                >
                  <WarningCircle size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
                  <span>{actionError}</span>
                </div>
              ) : null}

              {detail.runs.length > 0 && activeRunId !== null ? (
                <section aria-label="Execution log">
                  <div className="mb-2 flex items-center justify-between gap-2">
                    <h3 className="flex items-center gap-1.5 text-xs font-semibold text-ink-soft">
                      <TerminalWindow size={14} aria-hidden="true" />
                      Execution log
                    </h3>
                    {detail.runs.length > 1 ? (
                      <span className="text-[11px] text-ink-faint">{detail.runs.length} runs</span>
                    ) : null}
                  </div>
                  {detail.runs.length > 1 ? (
                    <div
                      className="mb-2 flex gap-1.5 overflow-x-auto pb-1"
                      role="tablist"
                      aria-label="Choose run"
                    >
                      {detail.runs.map((run) => {
                        const active = run.id === activeRunId;
                        return (
                          <button
                            key={run.id}
                            type="button"
                            role="tab"
                            aria-selected={active}
                            onClick={() => setSelectedRunId(run.id)}
                            className={`inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors ${
                              active
                                ? "border-ink bg-ink text-term-ink"
                                : "border-line bg-surface text-ink-soft hover:border-line-strong hover:text-ink"
                            }`}
                          >
                            <span>Run #{run.id}</span>
                            <span
                              className={`h-1.5 w-1.5 rounded-full ${runDotClass(run.status)}`}
                              aria-hidden="true"
                            />
                            <span className={active ? "text-term-dim" : "text-ink-faint"}>
                              {runStatusLabel(run.status)}
                            </span>
                          </button>
                        );
                      })}
                    </div>
                  ) : null}
                  <TerminalPanel taskId={taskId} runId={activeRunId} run={selectedRun} />
                </section>
              ) : null}

              {editing ? (
                <form
                  onSubmit={saveEdit}
                  className="space-y-3 rounded-xl border border-line-strong bg-panel p-4"
                >
                  <div>
                    <label htmlFor="edit-task-title" className="mb-1.5 block text-xs font-medium text-ink-soft">
                      Title
                    </label>
                    <input
                      id="edit-task-title"
                      className="field"
                      value={editTitle}
                      onChange={(event) => setEditTitle(event.target.value)}
                      maxLength={200}
                      required
                    />
                  </div>
                  <div>
                    <label
                      htmlFor="edit-task-description"
                      className="mb-1.5 block text-xs font-medium text-ink-soft"
                    >
                      Description
                    </label>
                    <textarea
                      id="edit-task-description"
                      className="field min-h-[140px] resize-y"
                      value={editDescription}
                      onChange={(event) => setEditDescription(event.target.value)}
                      rows={6}
                    />
                  </div>
                  <div className="flex justify-end gap-2">
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => {
                        setEditing(false);
                        setActionError(null);
                      }}
                    >
                      Cancel
                    </button>
                    <button
                      type="submit"
                      className="btn btn-primary btn-sm"
                      disabled={!editTitle.trim() || patchTask.isPending}
                    >
                      {patchTask.isPending ? (
                        <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                      ) : null}
                      Save changes
                    </button>
                  </div>
                </form>
              ) : (
                <section aria-labelledby="original-request-heading">
                  <h3
                    id="original-request-heading"
                    className="mb-2 flex items-center gap-1.5 text-xs font-semibold text-ink-soft"
                  >
                    <FileText size={14} aria-hidden="true" />
                    Original request
                  </h3>
                  <div className="rounded-xl border border-line bg-panel px-4 py-3">
                    {detail.description.trim() ? (
                      <p className="whitespace-pre-wrap text-sm leading-relaxed text-ink">
                        {detail.description}
                      </p>
                    ) : (
                      <p className="text-sm italic text-ink-faint">No description provided.</p>
                    )}
                  </div>
                </section>
              )}

              <section aria-labelledby="conversation-heading">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <h3
                    id="conversation-heading"
                    className="flex items-center gap-1.5 text-xs font-semibold text-ink-soft"
                  >
                    <ListChecks size={14} aria-hidden="true" />
                    Conversation
                  </h3>
                  {detail.messages.length > 0 ? (
                    <span className="text-[11px] text-ink-faint">
                      {detail.messages.length} {detail.messages.length === 1 ? "entry" : "entries"}
                    </span>
                  ) : null}
                </div>
                {detail.messages.length === 0 ? (
                  <p className="rounded-xl border border-dashed border-line-strong bg-panel/50 px-4 py-4 text-xs leading-relaxed text-ink-soft">
                    No follow-ups or agent reports yet. The original request above is the full brief
                    for the first run.
                  </p>
                ) : (
                  <div className="relative">
                    <span
                      className="absolute bottom-3 left-[3px] top-3 w-px bg-line"
                      aria-hidden="true"
                    />
                    <ol className="space-y-3">
                      {detail.messages.map((message) => (
                        <TimelineMessage key={message.id} message={message} />
                      ))}
                    </ol>
                  </div>
                )}
              </section>
            </div>

            <footer className="shrink-0 border-t border-line bg-panel px-5 py-4 sm:px-6">
              {isRunning ? (
                <div className="flex items-start gap-2 rounded-lg border border-line bg-surface px-3 py-2.5 text-xs leading-relaxed text-ink-soft">
                  <Info size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
                  <span>
                    Follow-ups become available when the current run finishes. You can abort the
                    running task with Abort run above.
                  </span>
                </div>
              ) : (
                <form onSubmit={submitFollowup}>
                  <label
                    htmlFor="followup-input"
                    className="mb-1.5 flex items-center gap-1.5 text-xs font-medium text-ink-soft"
                  >
                    <ArrowUp size={13} aria-hidden="true" />
                    Add a follow-up
                  </label>
                  <textarea
                    id="followup-input"
                    className="field min-h-[72px] resize-y"
                    value={followupText}
                    onChange={(event) => setFollowupText(event.target.value)}
                    placeholder="Describe what to change next. Baton starts a fresh session with the full task history."
                    rows={2}
                  />
                  <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2.5">
                    <label className="inline-flex cursor-pointer select-none items-center gap-2 text-xs text-ink-soft">
                      <input
                        type="checkbox"
                        className="h-3.5 w-3.5 accent-[var(--color-signal)]"
                        checked={pinFollowup}
                        onChange={(event) => setPinFollowup(event.target.checked)}
                      />
                      Queue at the front
                    </label>
                    <button
                      type="submit"
                      className="btn btn-primary btn-sm"
                      disabled={!followupText.trim() || addFollowup.isPending}
                    >
                      {addFollowup.isPending ? (
                        <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                      ) : (
                        <ArrowRight size={14} weight="bold" aria-hidden="true" />
                      )}
                      Add and queue
                    </button>
                  </div>
                </form>
              )}
            </footer>
          </>
        )}
      </aside>
    </div>
  );
}
