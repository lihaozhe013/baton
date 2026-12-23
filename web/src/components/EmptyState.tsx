import type { ReactNode } from "react";

interface EmptyStateProps {
  icon: ReactNode;
  title: string;
  hint: string;
  action?: ReactNode;
}

export function EmptyState({ icon, title, hint, action }: EmptyStateProps) {
  return (
    <div className="my-auto flex shrink-0 flex-col items-center justify-center rounded-xl border border-dashed border-line-strong bg-paper/45 px-4 py-9 text-center">
      <span className="flex h-10 w-10 items-center justify-center rounded-full border border-line bg-surface text-ink-soft">
        {icon}
      </span>
      <p className="mt-3 text-sm font-medium text-ink">{title}</p>
      <p className="mt-1 max-w-[250px] text-xs leading-relaxed text-ink-soft">{hint}</p>
      {action ? <div className="mt-3.5">{action}</div> : null}
    </div>
  );
}
