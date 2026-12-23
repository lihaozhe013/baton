import { useMemo, useState } from "react";
import { Archive, ListChecks, Tray, WarningCircle } from "@phosphor-icons/react";
import { getErrorMessage } from "./api/client";
import { useQueueStatus, useSettingsMeta, useTasks } from "./api/queries";
import { ArchiveColumn } from "./components/ArchiveColumn";
import { BacklogColumn } from "./components/BacklogColumn";
import { Header } from "./components/Header";
import { NewTaskDialog } from "./components/NewTaskDialog";
import { QueueColumn } from "./components/QueueColumn";
import { TaskDrawer } from "./components/TaskDrawer";
import { groupTasks } from "./lib/tasks";

function BoardSkeleton() {
  return (
    <div className="grid gap-4 lg:min-h-0 lg:flex-1 lg:grid-cols-[minmax(250px,0.85fr)_minmax(360px,1.35fr)_minmax(270px,0.95fr)] lg:gap-5">
      {[
        { title: "Backlog", icon: <Tray size={15} aria-hidden="true" /> },
        { title: "Relay queue", icon: <ListChecks size={15} aria-hidden="true" /> },
        { title: "Results", icon: <Archive size={15} aria-hidden="true" /> },
      ].map((lane) => (
        <section key={lane.title} className="flex min-h-0 flex-col" aria-hidden="true">
          <div className="mb-2.5 flex items-center gap-2 px-1">
            <span className="flex h-6 w-6 items-center justify-center rounded-md border border-line bg-surface text-ink-soft">
              {lane.icon}
            </span>
            <span className="text-sm font-semibold text-ink">{lane.title}</span>
          </div>
          <div className="min-h-0 flex-1 rounded-2xl border border-line bg-panel/70 p-3.5">
            <div className="space-y-2.5">
              <div className="h-24 animate-pulse rounded-xl bg-line/45" />
              <div className="h-24 animate-pulse rounded-xl bg-line/35" />
            </div>
          </div>
        </section>
      ))}
    </div>
  );
}

export function App() {
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [createOpen, setCreateOpen] = useState(false);

  const tasksQuery = useTasks();
  const queueQuery = useQueueStatus();
  const metaQuery = useSettingsMeta();
  const tasks = tasksQuery.data ?? [];
  const grouped = useMemo(() => groupTasks(tasks), [tasks]);

  const hasTasks = tasks.length > 0;
  const showInitialLoader = tasksQuery.isLoading && !hasTasks;
  const showInitialError = tasksQuery.isError && !hasTasks;

  return (
    <div className="flex h-dvh flex-col overflow-hidden">
      <Header
        queue={queueQuery.data}
        meta={metaQuery.data}
        onNewTask={() => setCreateOpen(true)}
      />

      <main className="min-h-0 flex-1 overflow-y-auto px-4 pb-6 pt-4 sm:px-6 lg:overflow-hidden lg:px-8 lg:pb-6 lg:pt-5">
        <div className="mx-auto flex min-h-full max-w-[1540px] flex-col">
          {tasksQuery.isError && hasTasks ? (
            <div
              role="alert"
              className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[#e4bdb7] bg-danger-soft px-3.5 py-2.5 text-xs text-danger"
            >
              <span className="flex items-start gap-2">
                <WarningCircle size={15} className="mt-0.5 shrink-0" aria-hidden="true" />
                Could not refresh tasks: {getErrorMessage(tasksQuery.error)}
              </span>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => tasksQuery.refetch()}
              >
                Retry
              </button>
            </div>
          ) : null}

          {showInitialLoader ? (
            <BoardSkeleton />
          ) : showInitialError ? (
            <div className="flex flex-1 items-center justify-center py-16">
              <div
                role="alert"
                className="flex max-w-md flex-col items-center rounded-2xl border border-line border-solid bg-surface px-6 py-8 text-center shadow-sm"
              >
                <span className="flex h-11 w-11 items-center justify-center rounded-full bg-danger-soft text-danger">
                  <WarningCircle size={22} aria-hidden="true" />
                </span>
                <h2 className="mt-3 text-base font-semibold text-ink">Could not load tasks</h2>
                <p className="mt-1.5 text-sm leading-relaxed text-ink-soft">
                  {getErrorMessage(tasksQuery.error)}
                </p>
                <button
                  type="button"
                  className="btn btn-secondary mt-4"
                  onClick={() => tasksQuery.refetch()}
                >
                  Try again
                </button>
              </div>
            </div>
          ) : (
            <div className="grid gap-4 lg:min-h-0 lg:flex-1 lg:grid-cols-[minmax(250px,0.85fr)_minmax(360px,1.35fr)_minmax(270px,0.95fr)] lg:gap-5">
              <BacklogColumn
                tasks={grouped.backlog}
                onOpenTask={setSelectedTaskId}
                onNewTask={() => setCreateOpen(true)}
              />
              <QueueColumn
                queued={grouped.queued}
                running={grouped.running}
                queue={queueQuery.data}
                onOpenTask={setSelectedTaskId}
                onNewTask={() => setCreateOpen(true)}
              />
              <ArchiveColumn tasks={grouped.archive} onOpenTask={setSelectedTaskId} />
            </div>
          )}
        </div>
      </main>

      {createOpen ? (
        <NewTaskDialog
          onClose={() => setCreateOpen(false)}
          onCreated={() => setCreateOpen(false)}
        />
      ) : null}

      {selectedTaskId ? (
        <TaskDrawer
          key={selectedTaskId}
          taskId={selectedTaskId}
          onClose={() => setSelectedTaskId(null)}
        />
      ) : null}
    </div>
  );
}
