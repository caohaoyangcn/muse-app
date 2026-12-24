import type { ReactNode } from "react";

import type { TaskCenterFacets } from "../../types";
import type {
  TaskCenterFilters,
  TaskSortKey,
  TaskStatusKey,
  TaskTriggerKey,
  TaskTypeKey,
} from "../../utils/taskCenter";
import {
  TASK_SORT_LABEL,
  TASK_STATUS_META,
  TASK_STATUS_ORDER,
  TASK_TRIGGER_LABEL,
  TASK_TRIGGER_ORDER,
  TASK_TYPE_META,
  TASK_TYPE_ORDER,
  taskFilterCount,
  taskTriggerLabel,
} from "../../utils/taskCenter";
import { CheckboxInput, DropdownMenu } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { Icon } from "../../ui/icon";
import { Input } from "../../ui/input";
import { cn } from "../../lib/utils";

export function TaskSearchField({
  value,
  onChange,
}: {
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <div className="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-[9px] border border-[var(--border)] bg-[var(--panel-2)] px-2.5 focus-within:border-[var(--accent)]">
      <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="search" />
      <Input
        aria-label="搜索任务关联影片"
        autoComplete="off"
        className="min-w-0 flex-1 border-0 bg-transparent text-[12px]"
        hasClear
        onChange={(event) => onChange(event.target.value)}
        placeholder="搜索番号、片名或任务"
        spellCheck={false}
        type="search"
        value={value}
        isLabelHidden
      />
    </div>
  );
}

export function TaskTypeChips({
  filters,
  facets,
  total,
  onToggle,
  onClear,
  onToggleRetryable,
}: {
  filters: TaskCenterFilters;
  facets?: TaskCenterFacets;
  total: number;
  onToggle: (type: TaskTypeKey) => void;
  onClear: () => void;
  onToggleRetryable: () => void;
}) {
  return (
    <div className="flex items-center gap-1.5 overflow-x-auto pb-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      <Button
        aria-pressed={filters.types.length === 0 && !filters.retryable}
        className={cn(
          "h-7 shrink-0 rounded-full px-3 text-[11px]",
          filters.types.length === 0 &&
            !filters.retryable &&
            "border-transparent bg-[var(--accent)] text-white hover:bg-[var(--accent)]",
        )}
        onClick={onClear}
        variant="ghost"
      >
        全部 <span className="tabular-nums opacity-70">{total}</span>
      </Button>
      <Button
        aria-pressed={filters.retryable}
        className={cn(
          "h-7 shrink-0 rounded-full border px-3 text-[11px]",
          filters.retryable
            ? "border-transparent bg-[var(--accent)] text-white hover:bg-[var(--accent)]"
            : "bg-[var(--panel-2)] text-[var(--muted)]",
        )}
        onClick={onToggleRetryable}
        variant="ghost"
      >
        <span className="inline-flex items-center gap-1.5">
          <Icon className="size-3.5" name="history" />
          可重试
          <span className="tabular-nums opacity-60">{facets?.retryable ?? 0}</span>
        </span>
      </Button>
      {TASK_TYPE_ORDER.map((type) => {
        const meta = TASK_TYPE_META[type];
        const active = filters.types.includes(type);
        return (
          <Button
            aria-pressed={active}
            className={cn(
              "h-7 shrink-0 rounded-full border px-3 text-[11px]",
              active ? "text-white" : "bg-[var(--panel-2)] text-[var(--muted)]",
            )}
            key={type}
            onClick={() => onToggle(type)}
            style={
              active
                ? { backgroundColor: meta.color, borderColor: meta.color, color: "#111217" }
                : { borderColor: "var(--border)" }
            }
            variant="ghost"
          >
            <span className="inline-flex items-center gap-1.5">
              <span style={{ color: active ? "#111217" : meta.color }} className="inline-flex">
                <Icon className="size-3.5" name={meta.icon} />
              </span>
              {meta.label}
              <span className="tabular-nums opacity-60">{facets?.types?.[type] ?? 0}</span>
            </span>
          </Button>
        );
      })}
    </div>
  );
}

export function TaskSortMenu({
  sort,
  onChange,
}: {
  sort: TaskSortKey;
  onChange: (sort: TaskSortKey) => void;
}) {
  return (
    <DropdownMenu
      button={{
        children: TASK_SORT_LABEL[sort],
        className: "h-9 shrink-0 whitespace-nowrap px-3 text-[12px]",
        label: `排序：${TASK_SORT_LABEL[sort]}`,
      }}
      hasChevron
      items={(["updated_desc", "code", "failed"] as TaskSortKey[]).map((value) => ({
        id: value,
        label: TASK_SORT_LABEL[value],
        onClick: () => onChange(value),
      }))}
      placement="below"
    />
  );
}

export function TaskAppliedFilters({
  filters,
  onRemoveKeyword,
  onRemoveType,
  onRemoveStatus,
  onRemoveTrigger,
  onRemoveRetryable,
  onClear,
  className,
}: {
  filters: TaskCenterFilters;
  onRemoveKeyword: () => void;
  onRemoveType: (value: TaskTypeKey) => void;
  onRemoveStatus: (value: TaskStatusKey) => void;
  onRemoveTrigger: (value: TaskTriggerKey) => void;
  onRemoveRetryable: () => void;
  onClear: () => void;
  className?: string;
}) {
  const count = taskFilterCount(filters);
  if (count === 0) return null;
  return (
    <div
      className={cn(
        "flex min-h-8 flex-wrap items-center gap-1.5 border-y border-[var(--border)] bg-[var(--panel)]/50 py-1.5",
        className,
      )}
    >
      <span className="text-[11px] text-[var(--faint)]">已应用</span>
      {filters.keyword.trim() ? (
        <FilterChip label={`搜索：${filters.keyword.trim()}`} onRemove={onRemoveKeyword} />
      ) : null}
      {filters.retryable ? <FilterChip label="可重试" onRemove={onRemoveRetryable} /> : null}
      {filters.types.map((value) => (
        <FilterChip
          key={`type:${value}`}
          label={TASK_TYPE_META[value].label}
          onRemove={() => onRemoveType(value)}
        />
      ))}
      {filters.statuses.map((value) => (
        <FilterChip
          key={`status:${value}`}
          label={TASK_STATUS_META[value].label}
          onRemove={() => onRemoveStatus(value)}
        />
      ))}
      {filters.triggers.map((value) => (
        <FilterChip
          key={`trigger:${value}`}
          label={`触发：${taskTriggerLabel(value)}`}
          onRemove={() => onRemoveTrigger(value)}
        />
      ))}
      <Button className="h-7 px-2 text-[11px]" onClick={onClear} variant="ghost">
        清空条件
      </Button>
    </div>
  );
}

function FilterChip({ label, onRemove }: { label: string; onRemove: () => void }) {
  return (
    <Button
      aria-label={`移除筛选：${label}`}
      className="h-7 rounded-full border border-[var(--border)] bg-[var(--panel-2)] px-2 text-[11px] text-[var(--text)]"
      onClick={onRemove}
      variant="ghost"
    >
      <span className="inline-flex items-center gap-1">
        {label}
        <Icon className="size-3" name="x" />
      </span>
    </Button>
  );
}

export function TaskFilterSections({
  filters,
  facets,
  onToggleStatus,
  onToggleTrigger,
  onToggleRetryable,
}: {
  filters: TaskCenterFilters;
  facets?: TaskCenterFacets;
  onToggleStatus: (status: TaskStatusKey) => void;
  onToggleTrigger: (trigger: TaskTriggerKey) => void;
  onToggleRetryable: () => void;
}) {
  return (
    <div className="flex flex-col gap-5">
      <FilterSection title="快捷筛选">
        <CheckboxInput
          className="min-h-8"
          description="仅显示失败、部分完成或已取消的任务"
          label={`可重试（${facets?.retryable ?? 0}）`}
          onChange={onToggleRetryable}
          size="sm"
          value={filters.retryable}
        />
      </FilterSection>
      <div className="grid gap-5 sm:grid-cols-2">
        <FilterSection title="任务状态">
          {TASK_STATUS_ORDER.map((status) => (
            <CheckboxInput
              className="min-h-8"
              key={status}
              label={`${TASK_STATUS_META[status].label}（${facets?.statuses?.[status] ?? 0}）`}
              onChange={() => onToggleStatus(status)}
              size="sm"
              value={filters.statuses.includes(status)}
            />
          ))}
        </FilterSection>
        <FilterSection title="触发来源">
          {TASK_TRIGGER_ORDER.map((trigger) => (
            <CheckboxInput
              className="min-h-8"
              key={trigger}
              label={`${TASK_TRIGGER_LABEL[trigger]}（${facets?.triggers?.[trigger] ?? 0}）`}
              onChange={() => onToggleTrigger(trigger)}
              size="sm"
              value={filters.triggers.includes(trigger)}
            />
          ))}
        </FilterSection>
      </div>
    </div>
  );
}

function FilterSection({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="flex flex-col gap-1.5">
      <h3 className="m-0 px-1 text-[11px] font-semibold uppercase tracking-wide text-[var(--faint)]">
        {title}
      </h3>
      {children}
    </section>
  );
}

