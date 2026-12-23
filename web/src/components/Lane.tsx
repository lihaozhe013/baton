import type { ReactNode } from "react";

interface LaneProps {
  title: string;
  icon: ReactNode;
  count: number;
  right?: ReactNode;
  bodyClassName?: string;
  className?: string;
  children: ReactNode;
}

export function Lane({
  title,
  icon,
  count,
  right,
  bodyClassName = "",
  className = "",
  children,
}: LaneProps) {
  return (
    <section className={`flex min-h-0 flex-col ${className}`} aria-label={title}>
      <div className="mb-2.5 flex items-center justify-between gap-2 px-1">
        <div className="flex items-center gap-2">
          <span className="flex h-6 w-6 items-center justify-center rounded-md border border-line bg-surface text-ink-soft">
            {icon}
          </span>
          <h2 className="text-sm font-semibold tracking-[-0.01em] text-ink">{title}</h2>
          <span className="rounded-full bg-ink/[0.06] px-1.5 py-px font-mono text-[11px] text-ink-soft">
            {count}
          </span>
        </div>
        {right}
      </div>
      <div
        className={`flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain rounded-2xl border border-line bg-panel/70 p-3 shadow-[inset_0_1px_0_rgba(255,255,255,0.7)] sm:p-3.5 ${bodyClassName}`}
      >
        {children}
      </div>
    </section>
  );
}
