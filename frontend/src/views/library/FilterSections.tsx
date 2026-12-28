import { useEffect, useMemo, useState } from "react";

import { cn } from "../../lib/utils";
import { Button } from "../../ui/button";
import { Input } from "../../ui/input";
import type { DiskOption } from "../../utils/diskFilter";
import {
  OPTION_PAGE_SIZE,
  diskOptionLabel,
  pageValueOptions,
  type LibraryFilters,
  type ValueOption,
} from "../../utils/libraryFilter";

export type FilterSegment = "tags" | "actors" | "disks" | "subtitles";

const SEGMENT_LABELS: Record<FilterSegment, string> = {
  tags: "标签",
  actors: "演员",
  disks: "硬盘",
  subtitles: "字幕",
};

const DEFAULT_SEGMENTS: readonly FilterSegment[] = ["tags", "actors", "disks", "subtitles"];

/**
 * 筛选的四个分段（标签 / 演员 / 硬盘 / 字幕），桌面弹窗与手机底部抽屉共用。
 *
 * 画布（`收藏库 · 筛选面板`）把条件收成**分段 + 一个搜索框 + 单选列表**，
 * 而不是依次铺开的 chip 墙：520 宽的弹窗里，多块 chip 墙意味着用户要滚很久
 * 才能看到后面的条件；分段让每一段都能一屏看完，搜索框也只服务当前这一段。
 *
 * 已选条件常驻在列表上方（可单个 ×、可整段清除），因为筛选是可逆操作，
 * 用户需要随时看到"我现在筛了什么"。
 */
export function FilterSections({
  open,
  tags,
  actors,
  disks,
  subtitles = [],
  filters,
  segments = DEFAULT_SEGMENTS,
  hiddenTags = [],
  onChange,
  onUnhideTag,
  onClearHiddenTags,
}: {
  /** 重新打开面板时把分段、搜索与展开状态复位。 */
  open: boolean;
  tags: ValueOption[];
  actors: ValueOption[];
  disks: DiskOption[];
  subtitles?: ValueOption[];
  filters: LibraryFilters;
  /** 要展示的条件分段，默认包含全部（标签 / 演员 / 硬盘 / 字幕）。 */
  segments?: readonly FilterSegment[];
  /** 从快捷入口隐藏的标签；仍可在这里恢复。 */
  hiddenTags?: readonly string[];
  onChange: (next: LibraryFilters) => void;
  /** 恢复一个被隐藏的快捷标签。 */
  onUnhideTag?: (tag: string) => void;
  onClearHiddenTags?: () => void;
}) {
  const visibleSegments = useMemo(
    () => segments.map((key) => ({ key, label: SEGMENT_LABELS[key] })),
    [segments],
  );
  const firstSegment = visibleSegments[0]?.key ?? "tags";
  const [segment, setSegment] = useState<FilterSegment>(firstSegment);
  const [keyword, setKeyword] = useState("");
  const [limit, setLimit] = useState(OPTION_PAGE_SIZE);

  useEffect(() => {
    if (!open) return;
    setSegment(firstSegment);
    setKeyword("");
    setLimit(OPTION_PAGE_SIZE);
  }, [open, firstSegment]);

  const options = useMemo<ValueOption[]>(
    () =>
      segment === "tags"
        ? tags
        : segment === "actors"
          ? actors
          : segment === "subtitles"
            ? subtitles
            : [],
    [segment, tags, actors, subtitles],
  );
  const selected =
    segment === "tags"
      ? filters.tags
      : segment === "actors"
        ? filters.actors
        : segment === "subtitles"
          ? filters.subtitles
          : filters.disks;
  const isDisks = segment === "disks";

  const page = useMemo(
    () => (isDisks ? null : pageValueOptions(options, selected, keyword, limit)),
    [isDisks, options, selected, keyword, limit],
  );

  const diskPage = useMemo(() => {
    if (!isDisks) return [] as DiskOption[];
    const needle = keyword.trim().toLowerCase();
    const matched = needle
      ? disks.filter((disk) => diskOptionLabel(disk).toLowerCase().includes(needle))
      : disks;
    return matched.slice(0, limit);
  }, [isDisks, disks, keyword, limit]);

  const setSelected = (values: string[]) => {
    if (segment === "tags") onChange({ ...filters, tags: values });
    else if (segment === "actors") onChange({ ...filters, actors: values });
    else if (segment === "subtitles") onChange({ ...filters, subtitles: values });
    else onChange({ ...filters, disks: values });
  };

  const toggle = (value: string) => {
    setSelected(selected.includes(value) ? selected.filter((v) => v !== value) : [...selected, value]);
  };

  const countOf = (key: FilterSegment) =>
    key === "tags"
      ? filters.tags.length
      : key === "actors"
        ? filters.actors.length
        : key === "subtitles"
          ? filters.subtitles.length
          : filters.disks.length;
  const totalOf = (key: FilterSegment) =>
    key === "tags"
      ? tags.length
      : key === "actors"
        ? actors.length
        : key === "subtitles"
          ? subtitles.length
          : disks.length;

  const matched = isDisks ? diskPage.length : (page?.matched ?? 0);
  const hiddenCount = isDisks ? Math.max(0, disks.length - limit) : (page?.hidden ?? 0);

  return (
    <div className="flex flex-col gap-3">
      {/* 分段：每段带已选数量，右侧是这一段的匹配计数 */}
      <div className="flex items-center gap-1">
        {visibleSegments.map(({ key, label }) => {
          const on = segment === key;
          const n = countOf(key);
          return (
            <Button
              aria-pressed={on}
              className={cn(
                "h-7 shrink-0 gap-1 whitespace-nowrap rounded-md px-2.5 text-[12px]",
                on ? "bg-[var(--card)] font-semibold text-[var(--text)]" : "text-[var(--muted)] hover:text-[var(--text)]",
              )}
              key={key}
              onClick={() => {
                setSegment(key);
                setKeyword("");
                setLimit(OPTION_PAGE_SIZE);
              }}
              variant="ghost"
            >
              {label}
              {n > 0 ? <span className="text-[11px] tabular-nums text-[var(--accent-text)]">{n}</span> : null}
            </Button>
          );
        })}
        <span className="ml-auto shrink-0 text-[11px] text-[var(--faint)]">
          匹配 {isDisks ? diskPage.length : matched} / 共 {totalOf(segment)}
        </span>
      </div>

      <Input
        aria-label={`搜索${SEGMENT_LABELS[segment] ?? ""}`}
        hasClear
        onChange={(event) => {
          setKeyword(event.target.value);
          setLimit(OPTION_PAGE_SIZE);
        }}
        placeholder={`搜索${SEGMENT_LABELS[segment] ?? ""}`}
        type="search"
        value={keyword}
      />

      {/* 已选：常驻在当前段的列表上方 */}
      {selected.length > 0 ? (
        <div className="flex flex-wrap items-center gap-1.5">
          {selected.map((value) => (
            <span
              className="inline-flex items-center gap-1 rounded-full bg-[var(--accent-bg)] py-0.5 pl-2 pr-1 text-[11px] text-[var(--accent-text)]"
              key={value}
            >
              <span className="max-w-[180px] truncate">{value}</span>
              <Button
                aria-label={`取消 ${value}`}
                className="size-4 rounded-full px-0 text-[11px] leading-none"
                onClick={() => setSelected(selected.filter((v) => v !== value))}
                variant="ghost"
              >
                ×
              </Button>
            </span>
          ))}
          <Button
            className="h-6 shrink-0 px-1 text-[11px] text-[var(--muted)]"
            onClick={() => setSelected([])}
            variant="ghost"
          >
            清除已选
          </Button>
        </div>
      ) : null}

      {/* 选项列表 */}
      <div className="flex max-h-[260px] flex-col gap-0.5 overflow-y-auto pr-1">
        {isDisks
          ? diskPage.map((disk) => {
              const label = diskOptionLabel(disk);
              return (
                <OptionRow
                  checked={selected.includes(disk.key)}
                  count={undefined}
                  key={disk.key}
                  label={label}
                  onToggle={() => toggle(disk.key)}
                />
              );
            })
          : (page?.visible ?? []).map((option) => (
              <OptionRow
                checked={selected.includes(option.name)}
                count={option.count}
                key={option.name}
                label={option.name}
                onToggle={() => toggle(option.name)}
              />
            ))}

        {(isDisks ? disks.length : (page?.visible.length ?? 0)) === 0 ? (
          <p className="px-1 py-2 text-[12px] text-[var(--muted)]">
            {keyword.trim() !== ""
              ? `没有匹配「${keyword.trim()}」的${SEGMENT_LABELS[segment]}`
              : segment === "tags"
                ? "还没有标签——刮削成功后会出现在这里"
                : segment === "actors"
                  ? "还没有演员——刮削成功后会出现在这里"
                  : segment === "subtitles"
                    ? "还没有字幕选项"
                    : "没有接入的硬盘"}
          </p>
        ) : null}

        {hiddenCount > 0 ? (
          <Button
            className="h-7 shrink-0 justify-start px-1 text-[11px] text-[var(--accent-text)]"
            onClick={() => setLimit((current) => current + OPTION_PAGE_SIZE)}
            variant="ghost"
          >
            展示更多 {hiddenCount}
          </Button>
        ) : null}
      </div>

      {/* 快捷标签的隐藏管理只属于"标签"这一段 */}
      {segment === "tags" && hiddenTags.length > 0 ? (
        <div className="flex items-center justify-between gap-2 border-t border-[var(--border)] pt-2">
          <span className="text-[11px] text-[var(--muted)]">已从快捷入口隐藏 · {hiddenTags.length}</span>
          <div className="flex items-center gap-1">
            {onUnhideTag
              ? hiddenTags.slice(0, 3).map((tag) => (
                  <Button
                    className="h-6 shrink-0 px-1.5 text-[11px] text-[var(--accent-text)]"
                    key={tag}
                    onClick={() => onUnhideTag(tag)}
                    variant="ghost"
                  >
                    恢复 {tag}
                  </Button>
                ))
              : null}
            {onClearHiddenTags ? (
              <Button
                className="h-6 shrink-0 px-1.5 text-[11px] text-[var(--muted)]"
                onClick={onClearHiddenTags}
                variant="ghost"
              >
                全部恢复
              </Button>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  );
}

/** 一行选项：16 方形复选 + 名称 + 数量。 */
function OptionRow({
  label,
  count,
  checked,
  onToggle,
}: {
  label: string;
  count?: number;
  checked: boolean;
  onToggle: () => void;
}) {
  return (
    <Button
      aria-pressed={checked}
      className={cn(
        "h-8 w-full shrink-0 justify-start gap-2 rounded-md px-2 text-[12px]",
        checked ? "bg-[var(--panel-2)] text-[var(--text)]" : "text-[var(--text)] hover:bg-[var(--panel-2)]",
      )}
      icon={
        <span
          aria-hidden="true"
          className={cn(
            "grid size-4 shrink-0 place-items-center rounded-[4px] border",
            checked ? "border-[var(--accent)] bg-[var(--accent)]" : "border-[var(--border)]",
          )}
        >
          {checked ? <span className="size-2 rounded-[2px] bg-white" /> : null}
        </span>
      }
      onClick={onToggle}
      variant="ghost"
    >
      <span className="min-w-0 flex-1 truncate text-left">{label}</span>
      {count != null ? (
        <span className="shrink-0 text-[11px] tabular-nums text-[var(--faint)]">{count}</span>
      ) : null}
    </Button>
  );
}
