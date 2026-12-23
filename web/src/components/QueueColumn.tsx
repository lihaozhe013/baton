import { useState } from "react";
import {
  closestCenter,
  DndContext,
  DragOverlay,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import type { DragEndEvent, DragStartEvent } from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import {
  ArrowLineUp,
  CircleNotch,
  DotsSixVertical,
  ListChecks,
  Plus,
  TerminalWindow,
} from "@phosphor-icons/react";
import type { QueueStatus, Task } from "../api/types";
import { getErrorMessage } from "../api/client";
import { useReorderTasks, useToggleQueue } from "../api/queries";
import { formatRelativeTime } from "../lib/format";
import { EmptyState } from "./EmptyState";
import { Lane } from "./Lane";
import { useToast } from "./Toast";

interface QueueColumnProps {
  queued: Task[];
  running: Task | null;
  queue?: QueueStatus;
  onOpenTask: (id: string) => void;
  onNewTask: () => void;
}

function RunningTaskCard({
  task,
  runId,
  onOpen,
}: {
  task: Task;
  runId: number | null;
  onOpen: (id: string) => void;
}) {
  return (
    <article className="overflow-hidden rounded-xl border border-[#0e2a20] bg-ink text-term-ink shadow-[0_18px_40px_-26px_rgba(21,33,27,0.9)]">
      <div className="p-4">
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-[11px] font-medium text-[#f0b29f]">
            <span className="live-dot h-2 w-2 rounded-full bg-[#e27452] text-[#e27452]" aria-hidden="true" />
            Running now
          </div>
          <span className="font-mono text-[11px] text-term-dim">
            {runId ? `Run #${runId}` : "Starting..."}
          </span>
        </div>
        <p className="mt-2 font-mono text-[11px] text-term-dim">{task.id}</p>
        <h3 className="mt-1 text-base font-medium leading-snug text-[#f4f7f4]">{task.title}</h3>
        {task.description.trim() ? (
          <p className="mt-1.5 line-clamp-2 whitespace-pre-line text-xs leading-relaxed text-[#a9b9ae]">
            {task.description}
          </p>
        ) : null}
        <div className="relay-progress mt-4" aria-hidden="true" />
        <div className="mt-3.5 flex flex-wrap items-center justify-between gap-2">
          <span className="text-[11px] text-[#8fa196]">OpenCode is working in the repository.</span>
          <button
            type="button"
            onClick={() => onOpen(task.id)}
            className="inline-flex items-center gap-1.5 rounded-lg border border-white/15 bg-white/[0.07] px-2.5 py-1.5 text-xs font-medium text-[#f4f7f4] transition-colors hover:bg-white/[0.12]"
          >
            <TerminalWindow size={14} aria-hidden="true" />
            View log
          </button>
        </div>
      </div>
    </article>
  );
}

interface SortableQueueItemProps {
  task: Task;
  index: number;
  onOpen: (id: string) => void;
  onPinToTop: (id: string) => void;
  reordering: boolean;
}

function SortableQueueItem({ task, index, onOpen, onPinToTop, reordering }: SortableQueueItemProps) {
  const {
    attributes,
    listeners,
    setNodeRef,
    setActivatorNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: task.id });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <li ref={setNodeRef} style={style} className={`relative ${isDragging ? "z-20 opacity-40" : ""}`}>
      <span
        className="absolute -left-7 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-full border border-line-strong bg-surface font-mono text-[10px] font-medium text-ink-soft shadow-sm"
        aria-hidden="true"
      >
        {index + 1}
      </span>
      <article className="task-card flex items-stretch overflow-hidden">
        <button
          ref={setActivatorNodeRef}
          type="button"
          {...attributes}
          {...listeners}
          aria-label={`Drag ${task.id} to reorder`}
          className="flex w-8 shrink-0 cursor-grab touch-none items-center justify-center border-r border-line/80 bg-panel/60 text-ink-faint transition-colors hover:bg-panel hover:text-ink active:cursor-grabbing"
        >
          <DotsSixVertical size={16} aria-hidden="true" />
        </button>
        <button
          type="button"
          className="min-w-0 flex-1 px-3 py-2.5 text-left"
          onClick={() => onOpen(task.id)}
        >
          <div className="flex items-center justify-between gap-2">
            <span className="font-mono text-[11px] font-medium text-ink-soft">{task.id}</span>
            <span className="text-[11px] text-ink-faint">{formatRelativeTime(task.updated_at)}</span>
          </div>
          <h3 className="mt-1 line-clamp-2 text-sm font-medium leading-snug text-ink">{task.title}</h3>
        </button>
        {index > 0 ? (
          <button
            type="button"
            className="icon-btn m-1.5 h-8 w-8 shrink-0 self-center"
            aria-label={`Move ${task.id} to top`}
            title="Move to top"
            disabled={reordering}
            onClick={() => onPinToTop(task.id)}
          >
            <ArrowLineUp size={15} aria-hidden="true" />
          </button>
        ) : null}
      </article>
    </li>
  );
}

export function QueueColumn({ queued, running, queue, onOpenTask, onNewTask }: QueueColumnProps) {
  const reorderTasks = useReorderTasks();
  const toggleQueue = useToggleQueue();
  const { notify } = useToast();
  const [activeId, setActiveId] = useState<string | null>(null);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  const activeTask = activeId ? queued.find((task) => task.id === activeId) ?? null : null;

  const handleDragStart = (event: DragStartEvent) => {
    setActiveId(String(event.active.id));
  };

  const handleDragEnd = (event: DragEndEvent) => {
    const active = String(event.active.id);
    const over = event.over ? String(event.over.id) : null;
    setActiveId(null);
    if (!over || active === over) {
      return;
    }
    const oldIndex = queued.findIndex((task) => task.id === active);
    const newIndex = queued.findIndex((task) => task.id === over);
    if (oldIndex < 0 || newIndex < 0) {
      return;
    }
    const ids = arrayMove(queued, oldIndex, newIndex).map((task) => task.id);
    reorderTasks.mutate(ids, {
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  const pinToTop = (id: string) => {
    const ids = [id, ...queued.filter((task) => task.id !== id).map((task) => task.id)];
    reorderTasks.mutate(ids, {
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  const resumeQueue = () => {
    toggleQueue.mutate(undefined, {
      onSuccess: () => notify("Queue resumed", "info"),
      onError: (error) => notify(getErrorMessage(error), "error"),
    });
  };

  const totalInRelay = queued.length + (running ? 1 : 0);

  return (
    <Lane
      title="Relay queue"
      icon={<ListChecks size={15} aria-hidden="true" />}
      count={totalInRelay}
      className="order-1 lg:order-2"
      bodyClassName="bg-surface/70"
    >
      {running ? (
        <div className="mb-3 shrink-0">
          <RunningTaskCard task={running} runId={queue?.current_run_id ?? null} onOpen={onOpenTask} />
        </div>
      ) : null}

      {queue && !queue.running && totalInRelay > 0 ? (
        <div className="mb-3 flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-lg border border-[#e7d6b4] bg-[#f7f0e0] px-3 py-2 text-xs text-[#75500f]">
          <span>Queue is paused. Resume to start the next task.</span>
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            disabled={toggleQueue.isPending}
            onClick={resumeQueue}
          >
            {toggleQueue.isPending ? (
              <CircleNotch size={13} className="animate-spin" aria-hidden="true" />
            ) : null}
            Resume
          </button>
        </div>
      ) : null}

      {queued.length === 0 && !running ? (
        <EmptyState
          icon={<ListChecks size={18} aria-hidden="true" />}
          title="Queue is clear"
          hint="Move a task from Backlog or create a new one to start the relay."
          action={
            <button type="button" className="btn btn-secondary btn-sm" onClick={onNewTask}>
              <Plus size={13} weight="bold" aria-hidden="true" />
              New task
            </button>
          }
        />
      ) : queued.length > 0 ? (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          onDragStart={handleDragStart}
          onDragEnd={handleDragEnd}
          onDragCancel={() => setActiveId(null)}
        >
          <SortableContext items={queued.map((task) => task.id)} strategy={verticalListSortingStrategy}>
            <ol className="relative flex shrink-0 flex-col gap-2.5 pl-7">
              <span
                className="pointer-events-none absolute bottom-4 left-[11px] top-4 w-px bg-line-strong"
                aria-hidden="true"
              />
              {queued.map((task, index) => (
                <SortableQueueItem
                  key={task.id}
                  task={task}
                  index={index}
                  onOpen={onOpenTask}
                  onPinToTop={pinToTop}
                  reordering={reorderTasks.isPending}
                />
              ))}
            </ol>
          </SortableContext>
          <DragOverlay>
            {activeTask ? (
              <article className="task-card flex items-stretch overflow-hidden shadow-[0_22px_45px_-20px_rgba(21,33,27,0.55)]">
                <span className="flex w-8 shrink-0 items-center justify-center border-r border-line/80 bg-panel/60 text-ink-faint">
                  <DotsSixVertical size={16} aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1 px-3 py-2.5">
                  <span className="font-mono text-[11px] font-medium text-ink-soft">{activeTask.id}</span>
                  <h3 className="mt-1 line-clamp-2 text-sm font-medium leading-snug text-ink">
                    {activeTask.title}
                  </h3>
                </div>
              </article>
            ) : null}
          </DragOverlay>
        </DndContext>
      ) : null}
    </Lane>
  );
}
