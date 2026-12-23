import { useEffect, useRef, useState } from "react";

export interface LogChunk {
  stream: string;
  data: string;
}

export interface RunStreamState {
  chunks: LogChunk[];
  connected: boolean;
  ended: boolean;
  status: string | null;
  exitCode: number | null;
  error: string | null;
  transportError: string | null;
}

const initialState: RunStreamState = {
  chunks: [],
  connected: false,
  ended: false,
  status: null,
  exitCode: null,
  error: null,
  transportError: null,
};

interface EndPayload {
  status?: string;
  exit_code?: number | null;
  error?: string;
}

/**
 * Subscribes to a run's SSE stream. The server replays the full log for
 * completed runs and sends a live stream for active ones. On reconnect the
 * server replays from the start, so the buffer is reset when the connection
 * opens.
 */
export function useRunLog(runId: number | null, onEnd?: (status: string) => void) {
  const [state, setState] = useState<RunStreamState>(initialState);
  const onEndRef = useRef(onEnd);

  useEffect(() => {
    onEndRef.current = onEnd;
  }, [onEnd]);

  useEffect(() => {
    if (runId === null) {
      setState(initialState);
      return;
    }

    setState({ ...initialState, connected: false });
    let closed = false;
    let ended = false;
    const pending: LogChunk[] = [];
    let frame: number | null = null;
    const source = new EventSource(`/api/runs/${runId}/stream`);

    const mergePending = (prev: RunStreamState, patch?: Partial<RunStreamState>): RunStreamState => {
      if (pending.length === 0) {
        return patch ? { ...prev, ...patch } : prev;
      }
      const batch = pending.splice(0, pending.length);
      return { ...prev, ...(patch ?? {}), chunks: [...prev.chunks, ...batch] };
    };

    const scheduleFlush = () => {
      if (frame !== null) {
        return;
      }
      frame = window.requestAnimationFrame(() => {
        frame = null;
        if (closed) {
          return;
        }
        setState((prev) => mergePending(prev));
      });
    };

    source.onopen = () => {
      if (closed || ended) {
        return;
      }
      pending.length = 0;
      setState({ ...initialState, connected: true });
    };

    source.addEventListener("log", (event) => {
      if (closed || ended) {
        return;
      }
      try {
        const payload = JSON.parse((event as MessageEvent).data) as {
          stream?: string;
          data?: string;
        };
        if (typeof payload.data === "string" && payload.data.length > 0) {
          pending.push({ stream: payload.stream ?? "combined", data: payload.data });
          scheduleFlush();
        }
      } catch {
        // Ignore malformed log events.
      }
    });

    source.addEventListener("end", (event) => {
      if (closed || ended) {
        return;
      }
      ended = true;
      let payload: EndPayload = {};
      try {
        payload = JSON.parse((event as MessageEvent).data) as EndPayload;
      } catch {
        payload = {};
      }
      if (frame !== null) {
        window.cancelAnimationFrame(frame);
        frame = null;
      }
      const status = typeof payload.status === "string" ? payload.status : "SUCCESS";
      setState((prev) =>
        mergePending(prev, {
          connected: false,
          ended: true,
          status,
          exitCode: typeof payload.exit_code === "number" ? payload.exit_code : null,
          error: typeof payload.error === "string" && payload.error ? payload.error : null,
          transportError: null,
        }),
      );
      source.close();
      onEndRef.current?.(status);
    });

    source.onerror = () => {
      if (closed || ended) {
        return;
      }
      setState((prev) => ({
        ...prev,
        connected: false,
        transportError: "Connection interrupted. Reconnecting...",
      }));
    };

    return () => {
      closed = true;
      if (frame !== null) {
        window.cancelAnimationFrame(frame);
      }
      source.close();
    };
  }, [runId]);

  return state;
}
