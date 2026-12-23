import { createContext, useCallback, useContext, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { CheckCircle, Info, WarningCircle, X } from "@phosphor-icons/react";

type ToastTone = "success" | "error" | "info";

interface ToastItem {
  id: number;
  message: string;
  tone: ToastTone;
}

interface ToastContextValue {
  notify: (message: string, tone?: ToastTone) => void;
}

const ToastContext = createContext<ToastContextValue | null>(null);

let nextToastID = 0;

const toneStyles: Record<ToastTone, { container: string; icon: ReactNode }> = {
  success: {
    container: "border-[#bcd8ca] bg-[#f3faf6] text-[#194f3f]",
    icon: <CheckCircle size={17} weight="fill" aria-hidden="true" />,
  },
  error: {
    container: "border-[#e4bdb7] bg-[#fdf3f1] text-[#8c221b]",
    icon: <WarningCircle size={17} weight="fill" aria-hidden="true" />,
  },
  info: {
    container: "border-line-strong bg-surface text-ink",
    icon: <Info size={17} weight="fill" aria-hidden="true" />,
  },
};

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<ToastItem[]>([]);

  const dismiss = useCallback((id: number) => {
    setToasts((prev) => prev.filter((toast) => toast.id !== id));
  }, []);

  const notify = useCallback(
    (message: string, tone: ToastTone = "info") => {
      const id = ++nextToastID;
      setToasts((prev) => [...prev.slice(-3), { id, message, tone }]);
      window.setTimeout(() => dismiss(id), 4200);
    },
    [dismiss],
  );

  const value = useMemo(() => ({ notify }), [notify]);

  return (
    <ToastContext.Provider value={value}>
      {children}
      <div
        className="pointer-events-none fixed bottom-5 right-4 z-[90] flex w-[min(360px,calc(100vw-2rem))] flex-col items-stretch gap-2 sm:right-6"
        aria-live="polite"
      >
        {toasts.map((toast) => {
          const tone = toneStyles[toast.tone];
          return (
            <div
              key={toast.id}
              role={toast.tone === "error" ? "alert" : "status"}
              className={`pointer-events-auto modal-panel flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-sm shadow-[0_18px_40px_-24px_rgba(21,33,27,0.55)] ${tone.container}`}
            >
              <span className="mt-0.5 shrink-0">{tone.icon}</span>
              <p className="min-w-0 flex-1 leading-snug">{toast.message}</p>
              <button
                type="button"
                className="-mr-1 -mt-0.5 rounded-md p-1 opacity-60 transition-opacity hover:opacity-100"
                aria-label="Dismiss notification"
                onClick={() => dismiss(toast.id)}
              >
                <X size={14} weight="bold" aria-hidden="true" />
              </button>
            </div>
          );
        })}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): ToastContextValue {
  const context = useContext(ToastContext);
  if (!context) {
    throw new Error("useToast must be used inside ToastProvider.");
  }
  return context;
}
