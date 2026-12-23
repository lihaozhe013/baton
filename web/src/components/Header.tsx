import {
  CircleNotch,
  GitBranch,
  Pause,
  Play,
  Plus,
  Stop,
  WarningCircle,
} from "@phosphor-icons/react";
import type { QueueStatus, SettingsResponse } from "../api/types";
import { getErrorMessage } from "../api/client";
import { useAbortQueue, useToggleQueue } from "../api/queries";
import { basename } from "../lib/format";
import { BatonMark } from "./Logo";
import { SettingsMenu } from "./SettingsMenu";
import { useToast } from "./Toast";

interface HeaderProps {
  queue?: QueueStatus;
  meta?: SettingsResponse;
  onNewTask: () => void;
}

export function Header({ queue, meta, onNewTask }: HeaderProps) {
  const toggleQueue = useToggleQueue();
  const abortQueue = useAbortQueue();
  const { notify } = useToast();

  const handleToggle = () => {
    toggleQueue.mutate(undefined, {
      onSuccess: (status) =>
        notify(status.running ? "Queue resumed" : "Queue paused", "info"),
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  const handleAbort = () => {
    abortQueue.mutate(undefined, {
      onSuccess: (result) =>
        notify(`Aborted run #${result.run_id} on ${result.task_id}`, "info"),
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  return (
    <header className="z-30 shrink-0 border-b border-line bg-paper/90 backdrop-blur-md">
      <div className="mx-auto flex max-w-[1540px] flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 sm:px-6 lg:flex-nowrap lg:px-8">
        <div className="mr-auto flex min-w-0 items-center gap-3">
          <div className="flex items-center gap-2.5">
            <span className="flex h-9 w-9 items-center justify-center rounded-[0.7rem] border border-line bg-surface text-ink shadow-[0_1px_0_rgba(21,33,27,0.04)]">
              <BatonMark className="h-7 w-7" />
            </span>
            <div className="leading-none">
              <span className="block text-[1.15rem] font-semibold tracking-[-0.03em] text-ink">Baton</span>
              <span className="mt-1 block text-[10px] font-medium tracking-[0.02em] text-ink-faint">
                Serial handoff desk
              </span>
            </div>
          </div>

          {meta ? (
            <div
              className="hidden min-w-0 items-center gap-1.5 rounded-full border border-line bg-surface/70 px-2.5 py-1 text-xs text-ink-soft xl:flex"
              title={meta.repo_path}
            >
              <GitBranch size={14} aria-hidden="true" />
              <span className="max-w-[230px] truncate font-medium text-ink">
                {basename(meta.repo_path)}
              </span>
              {!meta.git_repo ? (
                <span className="ml-0.5 inline-flex items-center gap-1 text-[#82520c]">
                  <WarningCircle size={13} aria-hidden="true" />
                  Not a Git repository
                </span>
              ) : null}
            </div>
          ) : null}
        </div>

        <div className="order-3 flex w-full items-center lg:order-none lg:w-auto">
          {queue ? (
            <div className="flex w-full items-center gap-2 rounded-xl border border-line bg-surface/90 p-1.5 shadow-[0_1px_0_rgba(21,33,27,0.03)] lg:w-auto lg:rounded-full">
              <div className="flex items-center gap-2 pl-2 pr-1 text-xs font-medium text-ink">
                <span
                  className={`h-2 w-2 rounded-full ${
                    queue.running ? "live-dot bg-pine text-pine" : "bg-[#a97116]"
                  }`}
                  aria-hidden="true"
                />
                <span>{queue.running ? "Queue running" : "Queue paused"}</span>
              </div>
              <div className="ml-auto flex items-center gap-1.5">
                {queue.current_task_id ? (
                  <button
                    type="button"
                    onClick={handleAbort}
                    disabled={abortQueue.isPending}
                    className="btn btn-danger-ghost btn-sm"
                    title={`Abort ${queue.current_task_id}`}
                  >
                    {abortQueue.isPending ? (
                      <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                    ) : (
                      <Stop size={14} weight="fill" aria-hidden="true" />
                    )}
                    <span>Abort</span>
                  </button>
                ) : null}
                <button
                  type="button"
                  onClick={handleToggle}
                  disabled={toggleQueue.isPending}
                  className={`btn btn-sm ${queue.running ? "btn-secondary" : "btn-primary"}`}
                  aria-label={queue.running ? "Pause queue" : "Resume queue"}
                >
                  {toggleQueue.isPending ? (
                    <CircleNotch size={14} className="animate-spin" aria-hidden="true" />
                  ) : queue.running ? (
                    <Pause size={14} weight="fill" aria-hidden="true" />
                  ) : (
                    <Play size={14} weight="fill" aria-hidden="true" />
                  )}
                  <span>{queue.running ? "Pause" : "Resume"}</span>
                </button>
              </div>
            </div>
          ) : (
            <div className="h-10 w-full animate-pulse rounded-full bg-line/60 lg:w-64" />
          )}
        </div>

        <div className="flex items-center gap-1.5">
          <SettingsMenu />
          <button type="button" className="btn btn-primary" onClick={onNewTask}>
            <Plus size={16} weight="bold" aria-hidden="true" />
            New task
          </button>
        </div>
      </div>
    </header>
  );
}
