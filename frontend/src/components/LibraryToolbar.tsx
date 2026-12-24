
import { Grid2x2, List, Search, Shuffle, SlidersHorizontal } from "lucide-react";

import type { SortDir, SortKey, ViewMode } from "../types";
import { cn } from "../lib/utils";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { DropdownMenu } from "../ui/astryx";
import type { DropdownMenuOption } from "../ui/astryx";
import { MoreMenu } from "../ui/astryx";
import { Icon } from "../ui/icon";

const SORT_LABEL: Record<SortKey, string> = {
  javdbRating: "JavDB 评分",
  createdAt: "添加时间",
  lastOpenedAt: "最近播放",
  fileSize: "文件大小",
  fileName: "文件名",
  likeCount: "点赞数",
};

const SORT_KEYS: SortKey[] = ["javdbRating", "createdAt", "lastOpenedAt", "fileSize", "fileName", "likeCount"];

/**
 * 收藏库的工具栏（画布 `01 · 收藏库`：48 高、**一行**）。
 *
 * 从左到右：标题 + 计数 · 搜索 · 筛选 · 排序 ▾ · 自适应留白 · 网格|列表 · ⋯。
 * 密度滑杆撤掉了——卡片宽由网格的 `minmax(...)` 决定，窗口多宽就排几列，
 * 再给一个手动密度只会让"默认窗口 1 列"的旧问题以另一种形式回来。主区窄于
 * 720px（垂直标签栏拉宽或全局放大）时，操作区自动折行，不产生横向滚动。
 *
 * 排序从"一排 chip"收成一个下拉：五种排序 × 两个方向共十种组合，铺开就是 10 个按钮，
 * 高于一行的预算；方向用点同一项切换，和文件管理器一致。
 */
export default function LibraryToolbar({
  title,
  countText,
  keyword,
  onKeyword,
  searchInputRef,
  filterCount,
  onOpenFilters,
  sortBy,
  sortDir,
  onSortChange,
  canDraw,
  onDraw,
  view,
  onViewChange,
  onReload,
  onClearFilters,
  queueMode = false,
}: {
  title: string;
  countText: string;
  keyword: string;
  onKeyword: (value: string) => void;
  searchInputRef: React.RefObject<HTMLInputElement | null>;
  filterCount: number;
  onOpenFilters: () => void;
  sortBy: SortKey;
  sortDir: SortDir;
  onSortChange: (key: SortKey, dir: SortDir) => void;
  /** 当前筛选里有没有能播放的影片；空池时入口保留但禁用。 */
  canDraw: boolean;
  onDraw: () => void;
  view: ViewMode;
  onViewChange: (view: ViewMode) => void;
  onReload: () => void;
  onClearFilters: () => void;
  /** 稍后再看使用固定队列顺序，不提供排序与随机抽取。 */
  queueMode?: boolean;
}) {
  return (
    <div
      className="sticky top-0 z-[5] -mx-5 mb-2 flex h-12 items-center gap-2 border-b border-[var(--border)] bg-[var(--bg)] px-5 @max-[720px]:h-auto @max-[720px]:flex-wrap @max-[720px]:gap-y-1.5 @max-[720px]:py-2"
      data-tour="library-toolbar"
    >
      <h2 className="m-0 shrink-0 text-[15px] font-semibold leading-6 text-[var(--text)]">{title}</h2>
      <span className="shrink-0 text-[11px] leading-4 text-[var(--muted)]">{countText}</span>

      {/* 搜索框吃掉多余宽度，其它控件固定不收缩：否则窗口一窄，Astryx 的按钮
          会把图标和文字挤成上下两行（「筛」压着「选」）。 */}
      <div className="ml-2 flex h-8 min-w-[120px] max-w-[240px] flex-1 items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
        <Search className="size-4 shrink-0 text-[var(--faint)]" />
        <Input
          ref={searchInputRef}
          aria-label="搜索视频"
          className="min-w-0 flex-1 border-0 bg-transparent text-[12px] text-[var(--text)]"
          hasClear
          onChange={(event) => onKeyword(event.target.value)}
          placeholder={queueMode ? "搜索稍后再看" : "搜索标题、番号或演员"}
          type="search"
          value={keyword}
        />
      </div>

      <div
        className="flex max-w-full shrink-0 flex-wrap items-center gap-2 @max-[720px]:order-5 @max-[720px]:basis-full"
        data-toolbar-actions
      >
        {/* 图标走 `icon` 槽、文字单独一个孩子：Astryx 的 Button 在窄宽度下会把
            "多个孩子"竖排，图标和文字就叠成了上下两行。 */}
        <Button
          aria-label={filterCount === 0 ? "筛选" : `筛选，已选 ${filterCount} 个条件`}
          className="h-8 shrink-0 gap-1.5 whitespace-nowrap px-2.5 text-[12px]"
          icon={<SlidersHorizontal className="size-3.5" />}
          onClick={onOpenFilters}
          variant={filterCount > 0 ? "primary" : "default"}
        >
          <span className="whitespace-nowrap">
            筛选
            {filterCount > 0 ? <span className="ml-1 tabular-nums">{filterCount}</span> : null}
          </span>
        </Button>

        {queueMode ? (
          <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[11px] text-[var(--muted)]">
            <Icon className="size-3.5 text-[var(--accent-text)]" name="clock" />
            固定队列顺序
          </span>
        ) : (
          <>
            <SortAndView
              onSortChange={onSortChange}
              onViewChange={onViewChange}
              sortBy={sortBy}
              sortDir={sortDir}
              view={view}
              withView={false}
            />

            <Button
              aria-label={canDraw ? "抽一部" : "抽一部，当前筛选没有可播放的影片"}
              className={cn(
                "h-8 w-20 shrink-0 gap-1.5 whitespace-nowrap border-[rgba(124,92,255,0.55)] px-0 text-[12px]",
                !canDraw && "opacity-[.45]",
              )}
              disabled={!canDraw}
              icon={<Shuffle className="size-3.5" />}
              onClick={onDraw}
            >
              <span className="whitespace-nowrap">抽一部</span>
            </Button>
          </>
        )}
      </div>

      <div
        className="ml-auto flex items-center gap-1.5 @max-[720px]:order-4"
        data-toolbar-end
      >
        <ViewToggle onViewChange={onViewChange} view={view} />
        <MoreMenu
          items={[
            { id: "reload", label: "重新读取列表", onClick: onReload },
            { id: "clear", label: "清空筛选与搜索", onClick: onClearFilters, isDisabled: filterCount === 0 && keyword === "" },
          ]}
          label="更多"
          size="sm"
          variant="ghost"
        />
      </div>
    </div>
  );
}

/** 排序下拉 + 网格/列表切换。收藏库与演员作品页共用同一套。 */
export function SortAndView({
  sortBy,
  sortDir,
  onSortChange,
  view,
  onViewChange,
  withView = true,
}: {
  sortBy: SortKey;
  sortDir: SortDir;
  onSortChange: (key: SortKey, dir: SortDir) => void;
  view: ViewMode;
  onViewChange: (view: ViewMode) => void;
  /** 收藏库把切换按钮放在行的最右边，所以这里可以只要排序。 */
  withView?: boolean;
}) {
  const sortItems: DropdownMenuOption[] = [
    ...SORT_KEYS.map((key) => ({
      id: key,
      label: `${SORT_LABEL[key]}${key === sortBy ? (sortDir === "asc" ? " ↑" : " ↓") : ""}`,
      onClick: () => {
        if (key === sortBy) onSortChange(key, sortDir === "asc" ? "desc" : "asc");
        else onSortChange(key, key === "fileName" ? "asc" : "desc");
      },
    })),
    { type: "divider" as const },
    {
      id: "toggle-dir",
      label: sortDir === "desc" ? "改为升序" : "改为降序",
      onClick: () => onSortChange(sortBy, sortDir === "asc" ? "desc" : "asc"),
    },
  ];

  return (
    <div className="flex items-center gap-2">
      <DropdownMenu
        button={{
          children: SORT_LABEL[sortBy],
          className: "h-8 shrink-0 whitespace-nowrap px-2.5 text-[12px]",
          label: `排序：${SORT_LABEL[sortBy]}`,
        }}
        hasChevron
        items={sortItems}
        placement="below"
      />
        {withView ? <ViewToggle onViewChange={onViewChange} view={view} /> : null}
    </div>
  );
}

/** 网格 / 列表的分段切换。 */
export function ViewToggle({
  view,
  onViewChange,
}: {
  view: ViewMode;
  onViewChange: (view: ViewMode) => void;
}) {
  return (
    <div className="flex shrink-0 items-center gap-0.5 rounded-md bg-[var(--panel-2)] p-0.5">
      {(
        [
          ["grid", <Grid2x2 className="size-3.5" key="g" />, "网格"],
          ["list", <List className="size-3.5" key="l" />, "列表"],
        ] as const
      ).map(([mode, icon, label]) => (
        <Button
          key={mode}
          aria-label={label}
          aria-pressed={view === mode}
          className={cn(
            "h-6 shrink-0 gap-1 whitespace-nowrap rounded px-2 text-[11px]",
            view === mode
              ? "bg-[var(--card)] text-[var(--text)]"
              : "text-[var(--muted)] hover:text-[var(--text)]",
          )}
          icon={icon}
          onClick={() => onViewChange(mode)}
          variant="ghost"
        >
          <span className="whitespace-nowrap">{label}</span>
        </Button>
      ))}
    </div>
  );
}
