import { useEffect, useRef, useState } from "react";
import {
  CircleNotch,
  GearSix,
  TerminalWindow,
  WarningCircle,
  X,
} from "@phosphor-icons/react";
import type { Settings } from "../api/types";
import { getErrorMessage } from "../api/client";
import { useAgents, useSettingsMeta, useUpdateSettings } from "../api/queries";
import { useBodyScrollLock } from "../lib/useBodyScrollLock";
import { useToast } from "./Toast";

interface ToggleRowProps {
  label: string;
  description: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (next: boolean) => void;
}

function ToggleRow({ label, description, checked, disabled, onChange }: ToggleRowProps) {
  return (
    <div className="flex items-start justify-between gap-4 py-3">
      <div className="min-w-0">
        <p className="text-sm font-medium text-ink">{label}</p>
        <p className="mt-0.5 text-xs leading-relaxed text-ink-soft">{description}</p>
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={`relative mt-0.5 inline-flex h-5 w-9 shrink-0 items-center rounded-full border transition-colors disabled:cursor-not-allowed disabled:opacity-50 ${
          checked ? "border-pine bg-pine" : "border-line-strong bg-line/70"
        }`}
      >
        <span
          className={`inline-block h-3.5 w-3.5 rounded-full bg-white shadow-sm transition-transform ${
            checked ? "translate-x-[18px]" : "translate-x-[2px]"
          }`}
          aria-hidden="true"
        />
      </button>
    </div>
  );
}

export function SettingsMenu() {
  const [open, setOpen] = useState(false);
  const containerRef = useRef<HTMLDivElement>(null);
  const metaQuery = useSettingsMeta();
  const agentsQuery = useAgents();
  const updateSettings = useUpdateSettings();
  const { notify } = useToast();

  useBodyScrollLock(open && window.innerWidth < 640);

  useEffect(() => {
    if (!open) {
      return;
    }
    const handlePointerDown = (event: PointerEvent) => {
      if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setOpen(false);
      }
    };
    document.addEventListener("pointerdown", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("pointerdown", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [open]);

  const meta = metaQuery.data;
  const agent = agentsQuery.data?.[0];

  const update = (patch: Partial<Settings>) => {
    updateSettings.mutate(patch, {
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  return (
    <div className="relative" ref={containerRef}>
      <button
        type="button"
        className="icon-btn border border-line bg-surface"
        aria-label="Queue settings"
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
      >
        <GearSix size={18} aria-hidden="true" />
      </button>

      {open ? (
        <div
          role="dialog"
          aria-label="Queue settings"
          className="modal-panel fixed left-4 right-4 top-4 z-50 max-h-[calc(100dvh-2rem)] w-auto overflow-y-auto rounded-2xl border border-line-strong bg-surface shadow-[0_28px_60px_-28px_rgba(21,33,27,0.55)] sm:absolute sm:left-auto sm:right-0 sm:top-[calc(100%+0.55rem)] sm:w-[min(370px,calc(100vw-2rem))]"
        >
          <div className="flex items-center justify-between border-b border-line px-4 py-3">
            <div>
              <h2 className="text-sm font-semibold text-ink">Queue settings</h2>
              {meta ? (
                <p className="mt-0.5 max-w-[280px] truncate font-mono text-[11px] text-ink-faint" title={meta.repo_path}>
                  {meta.repo_path}
                </p>
              ) : null}
            </div>
            <button
              type="button"
              className="icon-btn -mr-1.5 h-8 w-8"
              aria-label="Close queue settings"
              onClick={() => setOpen(false)}
            >
              <X size={16} weight="bold" aria-hidden="true" />
            </button>
          </div>

          <div className="px-4 py-1">
            {metaQuery.isError ? (
              <div className="my-3 flex items-start gap-2 rounded-lg border border-[#e4bdb7] bg-danger-soft px-3 py-2 text-xs text-danger">
                <WarningCircle size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
                <span>{getErrorMessage(metaQuery.error)}</span>
              </div>
            ) : meta ? (
              <div className="divide-y divide-line/80">
                <ToggleRow
                  label="Pull latest code before each task"
                  description="Runs git pull --rebase before the agent starts. Leave off to work from the current repository state."
                  checked={meta.git_pull_before_run}
                  disabled={updateSettings.isPending}
                  onChange={(next) => update({ git_pull_before_run: next })}
                />
                <ToggleRow
                  label="Pause queue on failure"
                  description="Stop starting new tasks when a run fails, times out, or is aborted."
                  checked={meta.pause_on_failure}
                  disabled={updateSettings.isPending}
                  onChange={(next) => update({ pause_on_failure: next })}
                />
              </div>
            ) : (
              <div className="space-y-2 py-3">
                <div className="h-10 animate-pulse rounded-lg bg-line/50" />
                <div className="h-10 animate-pulse rounded-lg bg-line/50" />
              </div>
            )}
          </div>

          <div className="border-t border-line bg-panel/70 px-4 py-3.5">
            <div className="rounded-xl border border-line bg-surface p-3">
              <div className="flex items-center gap-2.5">
                <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-ink text-term-ink">
                  <TerminalWindow size={16} aria-hidden="true" />
                </span>
                <div className="min-w-0">
                  <p className="text-sm font-medium text-ink">{agent?.name ?? "OpenCode"}</p>
                  <p className="text-[11px] text-ink-soft">Built-in agent with a fixed configuration</p>
                </div>
              </div>
              <dl className="mt-3 grid grid-cols-[64px_1fr] gap-x-2 gap-y-1.5 text-[11px]">
                <dt className="text-ink-faint">Model</dt>
                <dd className="break-words font-mono text-ink">
                  {agent?.model ?? "opencode-go/deepseek-v4.1-flash#max"}
                </dd>
                <dt className="text-ink-faint">Reasoning</dt>
                <dd className="font-mono text-ink">{agent?.reasoning ?? "max"}</dd>
                <dt className="text-ink-faint">Command</dt>
                <dd className="break-words font-mono text-ink">
                  {agent
                    ? `${agent.command} ${agent.args.join(" ")}`
                    : "opencode run --auto --model opencode-go/deepseek-v4.1-flash#max {{prompt}}"}
                </dd>
              </dl>
              <p className="mt-3 border-t border-line pt-2.5 text-[11px] leading-relaxed text-ink-soft">
                Only OpenCode is supported in this build. Additional agents will be added later.
              </p>
            </div>
            {updateSettings.isPending ? (
              <p className="mt-2 flex items-center gap-1.5 text-[11px] text-ink-soft">
                <CircleNotch size={12} className="animate-spin" aria-hidden="true" />
                Saving settings...
              </p>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  );
}
