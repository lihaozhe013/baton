import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { TerminalWindow, WarningCircle } from "@phosphor-icons/react";
import type { ExecutionRun } from "../api/types";
import { queryKeys } from "../api/queries";
import { useRunLog } from "../api/useRunLog";
import { formatClockTime, formatDuration } from "../lib/format";
import { normalizeTerminalText } from "../lib/terminal";
import { runStatusClass, runStatusLabel } from "./StatusBadge";

interface TerminalPanelProps {
  taskId: string;
  runId: number | null;
  run?: ExecutionRun;
}

export function TerminalPanel({ taskId, runId, run }: TerminalPanelProps) {
  const queryClient = useQueryClient();
  const [now, setNow] = useState(() => Date.now());
  const [follow, setFollow] = useState(true);
  const scrollRef = useRef<HTMLDivElement>(null);

  const handleEnd = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
    queryClient.invalidateQueries({ queryKey: queryKeys.queue });
    queryClient.invalidateQueries({ queryKey: queryKeys.task(taskId) });
  }, [queryClient, taskId]);

  const stream = useRunLog(runId, handleEnd);
  const live = run?.status === "RUNNING" && !stream.ended;
  const status = stream.ended ? stream.status : (run?.status ?? null);
  const exitCode = stream.ended ? stream.exitCode : (run?.exit_code ?? null);
  const text = useMemo(
    () => normalizeTerminalText(stream.chunks.map((chunk) => chunk.data).join("")),
    [stream.chunks],
  );

  useEffect(() => {
    setFollow(true);
  }, [runId]);

  useEffect(() => {
    if (!live) {
      return;
    }
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [live]);

  useEffect(() => {
    if (!follow) {
      return;
    }
    const element = scrollRef.current;
    if (element) {
      element.scrollTop = element.scrollHeight;
    }
  }, [text, follow, stream.ended, runId]);

  const handleScroll = () => {
    const element = scrollRef.current;
    if (!element) {
      return;
    }
    const atBottom = element.scrollHeight - element.scrollTop - element.clientHeight < 36;
    if (atBottom !== follow) {
      setFollow(atBottom);
    }
  };

  if (runId === null) {
    return (
      <div className="rounded-xl border border-line bg-panel px-4 py-5 text-xs text-ink-soft">
        No execution log yet.
      </div>
    );
  }

  const duration = run
    ? formatDuration(
        run.started_at,
        stream.ended ? (run.finished_at ?? new Date().toISOString()) : live ? null : run.finished_at,
        now,
      )
    : "";
  const statusLabel = runStatusLabel(status);
  const streamError =
    stream.error && !/^exit status \d+$/.test(stream.error) ? stream.error : null;

  return (
    <div className="overflow-hidden rounded-xl border border-term-line bg-term shadow-[0_16px_36px_-26px_rgba(17,26,21,0.9)]">
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-b border-white/10 bg-white/[0.03] px-3.5 py-2.5">
        <div className="flex items-center gap-2.5">
          <TerminalWindow size={15} className="text-term-dim" aria-hidden="true" />
          <span className="font-mono text-xs text-term-ink">Run #{runId}</span>
          {live ? (
            <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[#f0b29f]">
              <span className="live-dot h-1.5 w-1.5 rounded-full bg-[#e27452]" aria-hidden="true" />
              Live
            </span>
          ) : stream.connected ? (
            <span className="text-[11px] text-term-dim">Streaming</span>
          ) : stream.ended ? (
            <span className={`text-[11px] font-medium ${runStatusClass(status)}`}>{statusLabel}</span>
          ) : (
            <span className="text-[11px] text-term-dim">Connecting...</span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-term-dim">
          {exitCode !== null ? <span>exit {exitCode}</span> : null}
          {run ? <span>{formatClockTime(run.started_at)}</span> : null}
          {duration ? <span>{duration}</span> : null}
        </div>
      </div>

      {stream.transportError || (stream.ended && streamError) ? (
        <div className="flex items-start gap-2 border-b border-white/10 bg-[#2a1b16] px-3.5 py-2 text-[11px] leading-relaxed text-[#f3bba9]">
          <WarningCircle size={14} className="mt-0.5 shrink-0" aria-hidden="true" />
          <span>{stream.transportError ?? streamError}</span>
        </div>
      ) : null}

      <div
        ref={scrollRef}
        onScroll={handleScroll}
        role="log"
        aria-label={`Execution log for run ${runId}`}
        className="terminal-scroll max-h-[320px] min-h-[132px] overflow-auto px-3.5 py-3 font-mono text-[12px] leading-[1.65] text-term-ink"
      >
        {text ? (
          <pre className="whitespace-pre-wrap break-words font-mono">{text}</pre>
        ) : (
          <span className="text-term-dim">
            {stream.ended ? "No output was captured for this run." : "Waiting for output..."}
          </span>
        )}
      </div>

      {!follow && text ? (
        <div className="flex justify-end border-t border-white/10 bg-white/[0.02] px-3 py-2">
          <button
            type="button"
            className="rounded-md border border-white/15 px-2 py-1 text-[11px] font-medium text-term-ink transition-colors hover:bg-white/10"
            onClick={() => setFollow(true)}
          >
            Jump to latest
          </button>
        </div>
      ) : null}
    </div>
  );
}
