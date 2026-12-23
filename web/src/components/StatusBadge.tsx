import type { RunStatus, TaskStatus } from "../api/types";

const taskStyles: Record<TaskStatus, { label: string; className: string; dot: string }> = {
  BACKLOG: {
    label: "Backlog",
    className: "border-[#d4dcd5] bg-[#e9ede9] text-[#4c5a52]",
    dot: "bg-[#78847c]",
  },
  QUEUED: {
    label: "Queued",
    className: "border-[#e7d6b4] bg-[#f4ebd8] text-[#82520c]",
    dot: "bg-[#a97116]",
  },
  RUNNING: {
    label: "Running",
    className: "border-[#ebc6bb] bg-[#f6e3dc] text-[#99381f]",
    dot: "bg-signal live-dot",
  },
  DONE: {
    label: "Done",
    className: "border-[#beddce] bg-[#e1efe8] text-[#1b644e]",
    dot: "bg-pine",
  },
  FAILED: {
    label: "Failed",
    className: "border-[#e9c1bc] bg-[#f6e1de] text-[#982a20]",
    dot: "bg-danger",
  },
};

export function taskStatusLabel(status: TaskStatus): string {
  return taskStyles[status]?.label ?? status;
}

export function StatusBadge({ status, className = "" }: { status: TaskStatus; className?: string }) {
  const style = taskStyles[status] ?? taskStyles.BACKLOG;
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium leading-4 ${style.className} ${className}`}
    >
      <span className={`h-1.5 w-1.5 rounded-full ${style.dot}`} aria-hidden="true" />
      {style.label}
    </span>
  );
}

export function runStatusLabel(status: RunStatus | string | null | undefined): string {
  switch (status) {
    case "RUNNING":
      return "Running";
    case "SUCCESS":
      return "Success";
    case "FAILED":
      return "Failed";
    case "KILLED":
      return "Aborted";
    case "TIMEOUT":
      return "Timed out";
    default:
      return status ? String(status) : "";
  }
}

export function runStatusClass(status: RunStatus | string | null | undefined): string {
  switch (status) {
    case "RUNNING":
      return "text-[#f0b29f]";
    case "SUCCESS":
      return "text-[#8fd0af]";
    case "FAILED":
    case "TIMEOUT":
      return "text-[#f0a292]";
    case "KILLED":
      return "text-[#e6c48a]";
    default:
      return "text-term-dim";
  }
}
