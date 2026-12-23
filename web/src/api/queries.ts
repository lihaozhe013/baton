import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "./client";
import type { CreateTaskInput, PatchTaskInput } from "./client";
import type { QueueStatus, Settings, SettingsResponse, Task, TaskDetail } from "./types";

export const queryKeys = {
  tasks: ["tasks"] as const,
  task: (id: string) => ["task", id] as const,
  queue: ["queue"] as const,
  settings: ["settings"] as const,
  agents: ["agents"] as const,
};

export function useTasks() {
  return useQuery({
    queryKey: queryKeys.tasks,
    queryFn: api.getTasks,
    refetchInterval: 1500,
  });
}

export function useQueueStatus() {
  return useQuery({
    queryKey: queryKeys.queue,
    queryFn: api.getQueueStatus,
    refetchInterval: 1000,
  });
}

export function useTaskDetail(id: string | null) {
  return useQuery({
    queryKey: id ? queryKeys.task(id) : (["task", "none"] as const),
    queryFn: () => api.getTask(id as string),
    enabled: Boolean(id),
    refetchInterval: id ? 1200 : false,
  });
}

export function useSettingsMeta() {
  return useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
    refetchInterval: 15000,
  });
}

export function useAgents() {
  return useQuery({
    queryKey: queryKeys.agents,
    queryFn: api.getAgents,
    staleTime: Infinity,
  });
}

export function useCreateTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: CreateTaskInput) => api.createTask(input),
    onSuccess: (task) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
      queryClient.setQueryData(queryKeys.task(task.id), undefined);
    },
  });
}

export function usePatchTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, input }: { id: string; input: PatchTaskInput }) => api.patchTask(id, input),
    onSuccess: (_task, variables) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
      queryClient.invalidateQueries({ queryKey: queryKeys.task(variables.id) });
    },
  });
}

export function useDeleteTask() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => api.deleteTask(id),
    onSuccess: (_data, id) => {
      queryClient.removeQueries({ queryKey: queryKeys.task(id) });
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
    },
  });
}

export function useAddFollowup() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ id, content, pin }: { id: string; content: string; pin: boolean }) =>
      api.addFollowup(id, content, pin),
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
      queryClient.invalidateQueries({ queryKey: queryKeys.task(variables.id) });
    },
  });
}

export function useReorderTasks() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (ids: string[]) => api.reorderTasks(ids),
    onMutate: async (ids) => {
      await queryClient.cancelQueries({ queryKey: queryKeys.tasks });
      const previous = queryClient.getQueryData<Task[]>(queryKeys.tasks);
      if (previous) {
        const positions = new Map(ids.map((id, index) => [id, index + 1]));
        queryClient.setQueryData<Task[]>(
          queryKeys.tasks,
          previous.map((task) =>
            positions.has(task.id) ? { ...task, position: positions.get(task.id) as number } : task,
          ),
        );
      }
      return { previous };
    },
    onError: (_error, _ids, context) => {
      if (context?.previous) {
        queryClient.setQueryData(queryKeys.tasks, context.previous);
      }
    },
    onSettled: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
    },
  });
}

export function useToggleQueue() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.toggleQueue(),
    onSuccess: (status: QueueStatus) => {
      queryClient.setQueryData(queryKeys.queue, status);
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.settings });
    },
  });
}

export function useAbortQueue() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => api.abortQueue(),
    onSuccess: (result) => {
      queryClient.invalidateQueries({ queryKey: queryKeys.tasks });
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
      queryClient.invalidateQueries({ queryKey: queryKeys.task(result.task_id) });
    },
  });
}

export function useUpdateSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: Partial<Settings>) => api.updateSettings(input),
    onSuccess: (data: SettingsResponse) => {
      queryClient.setQueryData(queryKeys.settings, data);
      queryClient.setQueryData<QueueStatus>(queryKeys.queue, (previous) =>
        previous
          ? {
              ...previous,
              settings: {
                git_pull_before_run: data.git_pull_before_run,
                pause_on_failure: data.pause_on_failure,
              },
            }
          : previous,
      );
      queryClient.invalidateQueries({ queryKey: queryKeys.queue });
    },
  });
}

export function useTaskDetailData(id: string): TaskDetail | undefined {
  return useTaskDetail(id).data;
}
