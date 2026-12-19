import {
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useState,
  type Dispatch,
  type SetStateAction,
} from "react";

import { useLiveQuery } from "../../hooks/useLiveQuery";
import { client } from "../../services/client";
import {
  buildTaskQuery,
  EMPTY_TASK_FILTERS,
  type TaskCenterFilters,
  type TaskSortKey,
  type TaskStatusKey,
  type TaskTriggerKey,
  type TaskTypeKey,
} from "../../utils/taskCenter";

const PAGE_STEP = 200;
const PAGE_LIMIT = 1000;

export function useTaskCenter({
  pollMs = 0,
  filters: controlledFilters,
  onFiltersChange,
}: {
  pollMs?: number;
  filters?: TaskCenterFilters;
  onFiltersChange?: Dispatch<SetStateAction<TaskCenterFilters>>;
} = {}) {
  const [internalFilters, setInternalFilters] = useState<TaskCenterFilters>(EMPTY_TASK_FILTERS);
  const filters = controlledFilters ?? internalFilters;
  const [limit, setLimit] = useState(PAGE_STEP);
  const deferredKeyword = useDeferredValue(filters.keyword);
  const effectiveFilters = useMemo(
    () => ({ ...filters, keyword: deferredKeyword }),
    [deferredKeyword, filters],
  );
  const query = useMemo(() => buildTaskQuery(effectiveFilters, limit), [effectiveFilters, limit]);
  const key = useMemo(() => `task-center:${JSON.stringify(query)}`, [query]);
  const live = useLiveQuery(() => client.queryTasks(query), key, { keepPreviousData: true });

  const updateFilters = useCallback(
    (updater: (current: TaskCenterFilters) => TaskCenterFilters) => {
      if (controlledFilters !== undefined) {
        onFiltersChange?.(updater);
        return;
      }
      setInternalFilters(updater);
    },
    [controlledFilters, onFiltersChange],
  );

  useEffect(() => {
    if (pollMs <= 0) return;
    const timer = window.setInterval(live.reload, pollMs);
    return () => window.clearInterval(timer);
  }, [live.reload, pollMs]);

  const setKeyword = useCallback((keyword: string) => {
    updateFilters((current) => ({ ...current, keyword }));
  }, [updateFilters]);

  const clearKeyword = useCallback(() => {
    updateFilters((current) => ({ ...current, keyword: "" }));
  }, [updateFilters]);

  const toggleType = useCallback((value: TaskTypeKey) => {
    updateFilters((current) => ({
      ...current,
      types: current.types.includes(value)
        ? current.types.filter((item) => item !== value)
        : [...current.types, value],
    }));
  }, [updateFilters]);

  const clearTypes = useCallback(() => {
    updateFilters((current) => (current.types.length === 0 ? current : { ...current, types: [] }));
  }, [updateFilters]);

  const toggleRetryable = useCallback(() => {
    updateFilters((current) => ({ ...current, retryable: !current.retryable }));
  }, [updateFilters]);

  const clearQuickFilters = useCallback(() => {
    updateFilters((current) =>
      current.types.length === 0 && !current.retryable
        ? current
        : { ...current, types: [], retryable: false },
    );
  }, [updateFilters]);

  const toggleStatus = useCallback((value: TaskStatusKey) => {
    updateFilters((current) => ({
      ...current,
      statuses: current.statuses.includes(value)
        ? current.statuses.filter((item) => item !== value)
        : [...current.statuses, value],
    }));
  }, [updateFilters]);

  const toggleTrigger = useCallback((value: TaskTriggerKey) => {
    updateFilters((current) => ({
      ...current,
      triggers: current.triggers.includes(value)
        ? current.triggers.filter((item) => item !== value)
        : [...current.triggers, value],
    }));
  }, [updateFilters]);

  const setSort = useCallback((sort: TaskSortKey) => {
    updateFilters((current) => ({ ...current, sort }));
  }, [updateFilters]);

  const clearFilters = useCallback(() => {
    updateFilters((current) => ({ ...EMPTY_TASK_FILTERS, sort: current.sort }));
  }, [updateFilters]);

  const resetFilters = useCallback(() => {
    updateFilters(() => EMPTY_TASK_FILTERS);
  }, [updateFilters]);

  const loadMore = useCallback(() => {
    setLimit((current) => Math.min(current + PAGE_STEP, PAGE_LIMIT));
  }, []);

  return {
    filters,
    data: live.data,
    loading: live.loading,
    error: live.error,
    reload: live.reload,
    setKeyword,
    clearKeyword,
    toggleType,
    clearTypes,
    toggleRetryable,
    clearQuickFilters,
    toggleStatus,
    toggleTrigger,
    setSort,
    clearFilters,
    resetFilters,
    loadMore,
    loadedLimit: limit,
  };
}

export function useTaskDetail(taskId: number | null, pollMs = 0) {
  const live = useLiveQuery(
    () => (taskId ? client.taskDetail(taskId) : Promise.resolve(null)),
    `task-detail:${taskId ?? "none"}`,
    { enabled: taskId !== null },
  );

  useEffect(() => {
    if (pollMs <= 0 || taskId === null) return;
    const timer = window.setInterval(live.reload, pollMs);
    return () => window.clearInterval(timer);
  }, [live.reload, pollMs, taskId]);

  return live;
}
