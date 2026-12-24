import { useMemo, type Dispatch, type SetStateAction } from "react";

import type { Video } from "../../types";
import { cn } from "../../lib/utils";
import { IconButton } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { Icon } from "../../ui/icon";
import { BottomSheet } from "../../ui/sheet";
import { TaskActions } from "../../views/tasks/TaskActions";
import {
  TaskAppliedFilters,
  TaskFilterSections,
  TaskSearchField,
  TaskTypeChips,
} from "../../views/tasks/TaskCenterControls";
import {
  TaskCenterEmpty,
  TaskCenterError,
  TaskCenterLoading,
  TaskDetailBody,
  TaskDetailHeading,
  TaskRow,
  TaskStatusBadge,
  TaskVideoGroupHeader,
} from "../../views/tasks/TaskCenterParts";
import { useTaskCenter, useTaskDetail } from "../../views/tasks/useTaskCenter";
import {
  groupTasksByVideo,
  TASK_SORT_LABEL,
  taskFilterCount,
  totalTaskCount,
  type TaskCenterFilters,
  type TaskSortKey,
} from "../../utils/taskCenter";

const SORT_KEYS: TaskSortKey[] = ["updated_desc", "code", "failed"];

export function TaskCenterView({
  onOpenVideo,
  onOpenLibrary,
  onNotify,
  selectedTaskId,
  onOpenTask,
  onCloseTask,
  filters,
  onFiltersChange,
  filterOpen,
  onFilterOpenChange,
}: {
  onOpenVideo: (video: Video) => void;
  onOpenLibrary: () => void;
  onNotify?: (message: string, kind: "success" | "error") => void;
  selectedTaskId: number | null;
  onOpenTask: (taskId: number) => void;
  onCloseTask: () => void;
  filters: TaskCenterFilters;
  onFiltersChange: Dispatch<SetStateAction<TaskCenterFilters>>;
  filterOpen: boolean;
  onFilterOpenChange: (open: boolean) => void;
}) {
  const center = useTaskCenter({ pollMs: 4000, filters, onFiltersChange });
  const data = center.data;
  const facets = data?.facets;
  const items = useMemo(() => data?.items ?? [], [data?.items]);
  const groups = useMemo(() => groupTasksByVideo(items), [items]);
  const selectedItem = items.find((item) => item.task.id === selectedTaskId) ?? null;
  const detail = useTaskDetail(selectedTaskId, 4000);
  const filterCount = taskFilterCount(center.filters);
  const hasFilter = filterCount > 0;
  const totalAll = totalTaskCount(facets);
  const runningCount = facets?.statuses?.running ?? 0;
  const waitingCount = facets?.statuses?.waiting ?? 0;
  const summary = data
    ? `${data.total} 条任务${hasFilter ? `（共 ${totalAll} 条）` : ""} · ${runningCount} 条运行中${waitingCount > 0 ? ` · ${waitingCount} 条等待访问 JavDB` : ""}`
    : center.loading
      ? "正在读取任务…"
      : "无法读取任务状态";

  if (selectedTaskId !== null) {
    const currentTask = detail.data?.task ?? selectedItem?.task ?? null;
    const currentVideo = detail.data?.video ?? selectedItem?.video;
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        <header className="flex items-center gap-2 border-b border-[var(--border)] bg-[var(--panel)] px-2 py-1.5">
          <IconButton
            icon={<Icon className="size-4" name="arrow-left" />}
            label="返回任务列表"
            onClick={onCloseTask}
            size="sm"
            tooltip="返回任务列表"
            variant="ghost"
          />
          {currentTask ? (
            <>
              <TaskDetailHeading compact task={currentTask} video={currentVideo} />
              <TaskStatusBadge task={currentTask} />
            </>
          ) : (
            <h1 className="m-0 min-w-0 flex-1 truncate text-[15px] font-semibold">任务详情</h1>
          )}
        </header>
        <div
          className="scroll-area min-h-0 flex-1 px-4 pb-8 pt-3"
          data-scroll-key="main"
        >
          {currentTask ? (
            <>
              <div className="mb-3 empty:hidden">
                <TaskActions task={currentTask} />
              </div>
              <TaskDetailBody
                compact
                detail={detail.data}
                error={detail.error}
                key={currentTask.id}
                loading={detail.loading}
                onOpenVideo={onOpenVideo}
                reload={detail.reload}
                task={currentTask}
                video={currentVideo}
              />
            </>
          ) : detail.loading ? (
            <TaskCenterLoading compact />
          ) : (
            <TaskCenterError
              compact
              error={detail.error ?? "任务不存在"}
              reload={detail.reload}
            />
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex flex-col gap-2.5 border-b border-[var(--border)] bg-[var(--panel)] px-4 pb-3 pt-3">
        <div className="flex items-start gap-2">
          <div className="min-w-0 flex-1">
            <h1 className="m-0 text-[17px] font-semibold leading-6">任务</h1>
            <p className="mb-0 mt-0.5 text-[11px] leading-4 text-[var(--muted)]">{summary}</p>
          </div>
          <Button
            aria-label="筛选与排序"
            className={cn(
              "h-9 shrink-0 px-3 text-[12px]",
              filterCount > 0 && "border-[var(--accent)] text-[var(--accent-text)]",
            )}
            icon={<Icon className="size-3.5" name="filter" />}
            onClick={() => onFilterOpenChange(true)}
            size="sm"
          >
            {filterCount > 0 ? `筛选 ${filterCount}` : "筛选与排序"}
          </Button>
        </div>
        <TaskSearchField onChange={center.setKeyword} value={center.filters.keyword} />
      </header>

      <div className="px-4 py-2">
        <TaskTypeChips
          facets={facets}
          filters={center.filters}
          onClear={center.clearQuickFilters}
          onToggle={center.toggleType}
          onToggleRetryable={center.toggleRetryable}
          total={totalAll}
        />
      </div>
      <TaskAppliedFilters
        className="border-x-0 px-4"
        filters={center.filters}
        onClear={center.clearFilters}
        onRemoveKeyword={center.clearKeyword}
        onRemoveRetryable={center.toggleRetryable}
        onRemoveStatus={center.toggleStatus}
        onRemoveTrigger={center.toggleTrigger}
        onRemoveType={center.toggleType}
      />

      <div
        className="scroll-area min-h-0 flex-1 pb-6"
        data-scroll-key="main"
      >
        {center.loading && !data ? (
          <TaskCenterLoading compact />
        ) : center.error && !data ? (
          <div className="px-4">
            <TaskCenterError compact error={center.error} reload={center.reload} />
          </div>
        ) : !data || items.length === 0 ? (
          <div className="px-4">
            <TaskCenterEmpty
              compact
              filtered={hasFilter}
              onClearFilters={center.clearFilters}
              onOpenLibrary={onOpenLibrary}
            />
          </div>
        ) : (
          <div className="flex flex-col gap-3 px-4">
            {center.error ? (
              <div
                className="flex items-center gap-2 rounded-[var(--radius)] border border-[var(--danger)]/30 bg-[var(--danger)]/10 px-3 py-2 text-[12px] text-[var(--danger)]"
                role="alert"
              >
                <span className="min-w-0 truncate">{center.error}</span>
                <Button className="ml-auto h-7 shrink-0 px-2 text-[11px]" onClick={center.reload} size="sm" variant="ghost">
                  重试
                </Button>
              </div>
            ) : null}
            {groups.map((group) => (
              <section
                className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-3"
                key={group.key}
              >
                <TaskVideoGroupHeader
                  compact
                  group={group}
                  onOpenVideo={onOpenVideo}
                />
                <div className="mt-2.5 flex flex-col gap-1.5">
                  {group.tasks.map((item) => (
                    <TaskRow
                      compact
                      item={item}
                      key={item.task.id}
                      onNotify={onNotify}
                      onSelect={onOpenTask}
                      selected={selectedTaskId === item.task.id}
                    />
                  ))}
                </div>
              </section>
            ))}
            {items.length < data.total ? (
              <div className="flex items-center justify-between gap-3 border-t border-[var(--border)] pt-3 text-[11px] text-[var(--muted)]">
                <span className="tabular-nums">
                  已显示 {items.length} / {data.total} 条
                </span>
                {center.loadedLimit >= 1000 ? (
                  <span>请用筛选缩小范围</span>
                ) : (
                  <Button onClick={center.loadMore} size="sm">
                    加载更多
                  </Button>
                )}
              </div>
            ) : null}
          </div>
        )}
      </div>

      <BottomSheet
        headerEnd={
          <IconButton
            className="size-8 p-0 text-[var(--muted)]"
            icon={<Icon className="size-4" name="x" />}
            label="关闭筛选"
            onClick={() => onFilterOpenChange(false)}
            size="sm"
            tooltip="关闭筛选"
            variant="ghost"
          />
        }
        height="tall"
        onClose={() => onFilterOpenChange(false)}
        open={filterOpen}
        subtitle={
          filterCount === 0
            ? "未选择条件，显示全部任务。"
            : `已选 ${filterCount} 个条件；同一栏内取并集，不同栏之间取交集。`
        }
        title="筛选与排序"
      >
        <div className="px-1 pb-4">
          <section className="px-2 py-2">
            <h3 className="m-0 mb-2 text-[12px] font-semibold text-[var(--text)]">排序</h3>
            <div className="flex flex-wrap gap-1.5">
              {SORT_KEYS.map((sort) => {
                const active = center.filters.sort === sort;
                return (
                  <Button
                    aria-pressed={active}
                    className={cn(
                      "h-8 rounded-full border px-3 text-[12px]",
                      active
                        ? "border-transparent bg-[var(--accent)] text-white"
                        : "border-[var(--border)] bg-[var(--panel-2)] text-[var(--text)]",
                    )}
                    key={sort}
                    onClick={() => center.setSort(sort)}
                    size="sm"
                    variant="ghost"
                  >
                    {TASK_SORT_LABEL[sort]}
                  </Button>
                );
              })}
            </div>
          </section>

          <div className="border-t border-[var(--border)] px-2 pt-3">
            <TaskFilterSections
              facets={facets}
              filters={center.filters}
              onToggleStatus={center.toggleStatus}
              onToggleRetryable={center.toggleRetryable}
              onToggleTrigger={center.toggleTrigger}
            />
          </div>

          <div className="sticky bottom-0 z-10 -mx-1 mt-2 flex items-center gap-2 border-t border-[var(--border)] bg-[var(--panel)] px-3 pb-3 pt-3">
            <Button
              className="h-10 shrink-0 px-4 text-sm"
              disabled={filterCount === 0}
              onClick={center.clearFilters}
              variant="ghost"
            >
              重置
            </Button>
            <Button
              className="h-10 flex-1 text-sm"
              onClick={() => onFilterOpenChange(false)}
              variant="primary"
            >
              查看 {data?.total ?? 0} 条任务
            </Button>
          </div>
        </div>
      </BottomSheet>
    </div>
  );
}
