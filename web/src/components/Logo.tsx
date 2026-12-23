export function BatonMark({ className = "" }: { className?: string }) {
  return (
    <svg viewBox="0 0 40 40" className={className} aria-hidden="true" fill="none">
      <rect x="4" y="12" width="32" height="1.5" rx="0.75" fill="currentColor" opacity="0.32" />
      <rect x="4" y="26.5" width="32" height="1.5" rx="0.75" fill="currentColor" opacity="0.32" />
      <rect
        x="13"
        y="16"
        width="21"
        height="8"
        rx="4"
        transform="rotate(-24 23.5 20)"
        fill="var(--color-signal)"
      />
      <circle cx="8.5" cy="20" r="2.6" fill="currentColor" />
    </svg>
  );
}
