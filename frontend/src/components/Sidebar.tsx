import type { ViewFilter } from "../types";
import { cn } from "../lib/utils";
import { Button } from "../ui/button";
import { Sidebar as SidebarRoot, SidebarNav, SidebarSection } from "../ui/sidebar";
import { Icon, type MuseIconName } from "../ui/icon";

interface SidebarProps {
  filter: ViewFilter;
  /** Videos currently in the library, shown next to 全部收藏. */
  totalCount: number;
  /** Videos explicitly queued in 稍后再看. */
  watchLaterCount: number;
  /** Distinct actors, shown next to 演员. */
  actorCount: number;
  /** One honest line about the collection's state, pinned to the bottom. */
  footNote?: string;
  onSelect: (filter: ViewFilter) => void;
}

const ROW =
  "relative flex h-8 w-full shrink-0 items-center justify-start gap-2 rounded-[6px] px-2.5 text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)]";

function rowClass(active: boolean) {
  return cn(
    ROW,
    active
      ? "bg-[var(--accent-bg)] text-[var(--text)]"
      : "text-[var(--muted)] hover:bg-[var(--panel-2)] hover:text-[var(--text)]",
  );
}

/** One static entry. `count` is the only trailing value the sidebar shows. */
function NavRow({
  icon,
  label,
  active,
  count,
  onClick,
  title,
  dataTour,
}: {
  icon: MuseIconName;
  label: string;
  active: boolean;
  count?: string;
  onClick: () => void;
  title: string;
  dataTour?: string;
}) {
  return (
    <Button
      aria-current={active ? "page" : undefined}
      className={rowClass(active)}
      data-tour={dataTour}
      icon={
        <Icon
          name={icon}
          className={active ? "text-[var(--accent-text)]" : "text-[var(--muted)]"}
        />
      }
      onClick={onClick}
      title={title}
      variant="ghost"
    >
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <span className={cn("min-w-0 flex-1 truncate text-left", active && "font-semibold")}>{label}</span>
        {count != null && count !== "" ? (
          <span
            className={cn(
              "shrink-0 text-[11px] tabular-nums",
              active ? "text-[var(--accent-text)]" : "text-[var(--muted)]",
            )}
          >
            {count}
          </span>
        ) : null}
      </div>
    </Button>
  );
}

/**
 * Left navigation in two zones: 浏览 (smart views) and 工具 (maintenance).
 *
 * Tags used to live here as a third zone; the second review removed them —
 * hundreds of scraped tags buried the tools, and the filter panel owns search
 * over the complete list. 刮削任务 and 后台任务 merged into one 任务 entry for
 * the same reason the task page merged: users did not know which queue a job
 * was in.
 */
export default function Sidebar({ filter, totalCount, watchLaterCount, actorCount, footNote, onSelect }: SidebarProps) {
  return (
    <SidebarRoot data-tour="sidebar">
      <SidebarNav className="flex min-h-0 flex-1 flex-col">
        <SidebarSection className="mt-0 shrink-0">浏览</SidebarSection>
        <NavRow
          icon="star"
          label="全部收藏"
          active={filter.kind === "all"}
          count={String(totalCount)}
          onClick={() => onSelect({ kind: "all" })}
          title="全部收藏"
        />
        <NavRow
          icon="clock"
          label="稍后再看"
          active={filter.kind === "watchLater"}
          count={String(watchLaterCount)}
          onClick={() => onSelect({ kind: "watchLater" })}
          title="按加入时间倒序查看稍后再看的影片"
        />
        <NavRow
          icon="sparkles"
          label="精彩时刻"
          active={filter.kind === "highlights"}
          onClick={() => onSelect({ kind: "highlights" })}
          title="汇总全库已生成的截图与 1–20 秒循环片段"
        />
        <NavRow
          icon="history"
          label="最近播放"
          active={filter.kind === "recent"}
          onClick={() => onSelect({ kind: "recent" })}
          title="按播放时间分组：1 天内 / 3 天内 / 7 天内 / 14 天内 / 更早"
        />
        <NavRow
          icon="users"
          label="演员"
          active={filter.kind === "actors"}
          count={actorCount > 0 ? String(actorCount) : undefined}
          onClick={() => onSelect({ kind: "actors" })}
          title="按演员浏览出演过的影片"
        />

        <SidebarSection className="mt-3 shrink-0">工具</SidebarSection>
        <NavRow
          icon="list-checks"
          label="任务"
          active={filter.kind === "tasks"}
          dataTour="tasks"
          onClick={() => onSelect({ kind: "tasks" })}
          title="统一查看所有后台任务"
        />
        <NavRow
          icon="duplicate"
          label="查重"
          active={filter.kind === "duplicates"}
          onClick={() => onSelect({ kind: "duplicates" })}
          title="同一番号的多个版本：保留一个，其余移入回收站"
        />
        <NavRow
          icon="archive"
          label="归档与回收站"
          active={filter.kind === "trash"}
          onClick={() => onSelect({ kind: "trash" })}
          title="归档的网盘收藏与已移出收藏的影片：可恢复或彻底删除"
        />

        <div className="min-h-0 flex-1" />
        {footNote ? (
          <div className="flex shrink-0 items-center gap-1.5 px-2 pt-3" title={footNote}>
            <Icon name="hard-drive" className="size-3 text-[var(--muted)]" />
            <span className="truncate text-[11px] text-[var(--muted)]">{footNote}</span>
          </div>
        ) : null}
      </SidebarNav>
    </SidebarRoot>
  );
}
