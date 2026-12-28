import { useMemo, useState } from "react";

import type { Video } from "../types";
import { cn } from "../lib/utils";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { client } from "../services/client";
import { invalidate } from "../services/live";
import { Button } from "../ui/button";
import { Icon } from "../ui/icon";
import {
  TaskAppliedFilters,
  TaskFilterSections,
  TaskSearchField,
  TaskSortMenu,
  TaskTypeChips,
} from "../views/tasks/TaskCenterControls";
import {
  TaskCenterEmpty,
  TaskCenterError,
  TaskCenterLoading,
  TaskInlineDetail,
  TaskRow,
  TaskVideoGroupHeader,
} from "../views/tasks/TaskCenterParts";
import { useTaskCenter, useTaskDetail } from "../views/tasks/useTaskCenter";
import { subtitlePipelineSummary } from "../utils/subtitle";
import {
  groupTasksByVideo,
  taskFilterCount,
  totalTaskCount,
} from "../utils/taskCenter";

export default function TaskBoard({
  onOpen,
  onOpenLibrary,
  onNotify,
}: {
  onOpen: (video: Video) => void;
  onOpenLibrary?: () => void;
  onNotify?: (message: string, kind: "success" | "error") => void;
}) {
  const [filterOpen, setFilterOpen] = useState(false);
  const [selectedTaskId, setSelectedTaskId] = useState<number | null>(null);
  const [subtitleBusy, setSubtitleBusy] = useState(false);
  const [subtitleError, setSubtitleError] = useState<string | null>(null);
  const subtitlePipeline = useLiveQuery(
    () => client.subtitlePipelineState(),
    "subtitle-pipeline",
  );
  const center = useTaskCenter();
  const data = center.data;
  const facets = data?.facets;
  const items = useMemo(() => data?.items ?? [], [data?.items]);
  const groups = useMemo(() => groupTasksByVideo(items), [items]);
  const selectedItem = items.find((item) => item.task.id === selectedTaskId) ?? null;
  const detail = useTaskDetail(selectedItem?.task.id ?? null);
  const filterCount = taskFilterCount(center.filters);
  const hasFilter = filterCount > 0;
  const totalAll = totalTaskCount(facets);
  const runningCount = facets?.statuses?.running ?? 0;
  const waitingCount = facets?.statuses?.waiting ?? 0;
  const pipelineSummary = subtitlePipelineSummary(subtitlePipeline.data);
  const summary = data
    ? `${data.total} 条任务${hasFilter ? `（共 ${totalAll} 条）` : ""} · ${runningCount} 条运行中${waitingCount > 0 ? ` · ${waitingCount} 条等待访问 JavDB` : ""}${pipelineSummary ? ` · ${pipelineSummary}` : ""} · 每条任务都关联原影片`
    : center.loading
      ? "正在读取任务，按原影片整理列表…"
      : "无法读取任务状态";

  const toggleSubtitlePipeline = async () => {
    const next = !(subtitlePipeline.data?.paused ?? false);
    setSubtitleBusy(true);
    setSubtitleError(null);
    try {
      await client.setSubtitlePipelinePaused(next);
      invalidate();
      onNotify?.(next ? "字幕管线已暂停，已释放 GPU" : "字幕管线已继续", "success");
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e);
      setSubtitleError(message);
      onNotify?.(message, "error");
    } finally {
      setSubtitleBusy(false);
    }
  };
  const subtitlePaused = subtitlePipeline.data?.paused ?? false;

  const selectTask = (taskId: number) => {
    setSelectedTaskId((current) => (current === taskId ? null : taskId));
  };

  return (
    <section className="flex min-h-full w-full flex-col gap-4 pt-4">
      <header className="flex flex-wrap items-baseline gap-2">
        <h2 className="m-0 text-[17px] font-semibold leading-6">任务</h2>
        <span className="text-[12px] leading-5 text-[var(--muted)]">{summary}</span>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <Button
            disabled={subtitleBusy || subtitlePipeline.loading}
            icon={<Icon className="size-3.5" name="sparkles" />}
            onClick={() => void toggleSubtitlePipeline()}
            size="sm"
            title={
              subtitlePaused
                ? "继续处理排队和已暂停的字幕任务"
                : "立即暂停字幕任务并释放 GPU；已完成片段保留，可随时继续"
            }
            variant={subtitlePaused ? "primary" : "default"}
          >
            {subtitleBusy
              ? subtitlePaused
                ? "继续中…"
                : "暂停中…"
              : subtitlePaused
                ? "继续字幕管线"
                : "暂停字幕管线"}
          </Button>
          <span className="inline-flex items-center gap-1.5 text-[11px] text-[var(--faint)]">
            <span aria-hidden="true" className="size-1.5 rounded-full bg-[var(--accent)]" />
            实时更新
          </span>
        </div>
      </header>
      {subtitleError ? (
        <div
          className="flex items-center gap-2 rounded-[var(--radius)] border border-[var(--danger)]/30 bg-[var(--danger)]/10 px-3 py-2 text-[12px] text-[var(--danger)]"
          role="alert"
        >
          <span className="min-w-0 truncate">{subtitleError}</span>
        </div>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-[220px] flex-1">
          <TaskSearchField onChange={center.setKeyword} value={center.filters.keyword} />
        </div>
        <div className="relative">
          <Button
            aria-expanded={filterOpen}
            aria-label="筛选任务"
            className={cn(
              "h-9 shrink-0 px-3 text-[12px]",
              filterCount > 0 && "border-[var(--accent)] text-[var(--accent-text)]",
            )}
            icon={<Icon className="size-3.5" name="filter" />}
            onClick={() => setFilterOpen((current) => !current)}
          >
            筛选
            {filterCount > 0 ? (
              <span className="ml-1 rounded-full bg-[var(--accent)] px-1.5 text-[10px] text-white tabular-nums">
                {filterCount}
              </span>
            ) : null}
          </Button>
          {filterOpen ? (
            <div
              aria-label="筛选任务"
              className="absolute right-0 top-[calc(100%+8px)] z-30 w-[min(360px,calc(100vw-40px))] rounded-[13px] border border-[var(--border)] bg-[var(--panel)] p-3.5 shadow-[0_20px_60px_rgba(0,0,0,0.45)]"
              role="dialog"
            >
              <div className="mb-3 flex items-center justify-between gap-2">
                <strong className="text-[13px]">筛选任务</strong>
                <Button
                  aria-label="关闭筛选"
                  className="size-7 p-0"
                  icon={<Icon className="size-3.5" name="x" />}
                  onClick={() => setFilterOpen(false)}
                  size="sm"
                  variant="ghost"
                />
              </div>
              <TaskFilterSections
                facets={facets}
                filters={center.filters}
                onToggleStatus={center.toggleStatus}
                onToggleRetryable={center.toggleRetryable}
                onToggleTrigger={center.toggleTrigger}
              />
              <div className="mt-3 flex items-center justify-between gap-2 border-t border-[var(--border)] pt-3">
                <Button
                  disabled={filterCount === 0}
                  onClick={center.clearFilters}
                  size="sm"
                  variant="ghost"
                >
                  清空筛选
                </Button>
                <Button onClick={() => setFilterOpen(false)} size="sm" variant="primary">
                  完成
                </Button>
              </div>
            </div>
          ) : null}
        </div>
        <TaskSortMenu onChange={center.setSort} sort={center.filters.sort} />
      </div>

      <TaskTypeChips
        facets={facets}
        filters={center.filters}
        onClear={center.clearQuickFilters}
        onToggle={center.toggleType}
        onToggleRetryable={center.toggleRetryable}
        total={totalAll}
      />
      <TaskAppliedFilters
        filters={center.filters}
        onClear={center.clearFilters}
        onRemoveKeyword={center.clearKeyword}
        onRemoveRetryable={center.toggleRetryable}
        onRemoveStatus={center.toggleStatus}
        onRemoveTrigger={center.toggleTrigger}
        onRemoveType={center.toggleType}
      />

      {center.error && data ? (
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

      {center.loading && !data ? (
        <TaskCenterLoading />
      ) : center.error && !data ? (
        <TaskCenterError error={center.error} reload={center.reload} />
      ) : !data || items.length === 0 ? (
        <TaskCenterEmpty
          filtered={hasFilter}
          onClearFilters={center.clearFilters}
          onOpenLibrary={onOpenLibrary}
        />
      ) : (
        <div className="flex flex-col gap-3">
          {groups.map((group) => {
            const selectedInGroup =
              selectedItem && group.tasks.some((item) => item.task.id === selectedItem.task.id)
                ? selectedItem
                : null;
            return (
              <section
                className={cn(
                  "rounded-[var(--radius)] border bg-[var(--panel)] p-3.5",
                  selectedInGroup
                    ? "border-[var(--accent)]"
                    : "border-[var(--border)]",
                )}
                key={group.key}
              >
                <TaskVideoGroupHeader group={group} onOpenVideo={onOpen} />
                <div className="mt-3 flex flex-col gap-1.5">
                  {group.tasks.map((item) => (
                    <TaskRow
                      item={item}
                      key={item.task.id}
                      onNotify={onNotify}
                      onSelect={selectTask}
                      selected={selectedItem?.task.id === item.task.id}
                    />
                  ))}
                  {selectedInGroup ? (
                    <TaskInlineDetail
                      detail={detail.data}
                      error={detail.error}
                      key={selectedInGroup.task.id}
                      loading={detail.loading}
                      onClose={() => setSelectedTaskId(null)}
                      onOpenVideo={onOpen}
                      reload={detail.reload}
                      task={selectedInGroup.task}
                      video={selectedInGroup.video}
                    />
                  ) : null}
                </div>
              </section>
            );
          })}
        </div>
      )}

      {data && items.length > 0 ? (
        <div className="flex items-center justify-between gap-3 border-t border-[var(--border)] pt-3 text-[11px] text-[var(--muted)]">
          <span className="tabular-nums">
            已显示 {items.length} / {data.total} 条
          </span>
          {items.length < data.total ? (
            center.loadedLimit >= 1000 ? (
              <span>仅显示前 1000 条，请使用筛选缩小范围</span>
            ) : (
              <Button onClick={center.loadMore} size="sm" variant="default">
                加载更多
              </Button>
            )
          ) : (
            <span>已全部显示</span>
          )}
        </div>
      ) : null}
    </section>
  );
}
