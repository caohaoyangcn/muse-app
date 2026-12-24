import type { ViewFilter } from "../types";
import { cn } from "../lib/utils";
import { Button } from "../ui/button";
import { Sidebar as SidebarRoot, SidebarNav, SidebarSection } from "../ui/sidebar";
import { Icon, type MuseIconName } from "../ui/icon";

interface SidebarProps {
  /** Vertical-tab mode turns the sidebar into a fixed 56px icon rail. */
  collapsed?: boolean;
  filter: ViewFilter;
  /** Videos currently in the library, shown next to 全部收藏. */
  totalCount: number;
  /** Playlists including the pinned 稍后再看, shown next to 片单. */
  playlistCount: number;
  /** Distinct actors, shown next to 演员. */
  actorCount: number;
  /** One honest line about the collection's state, pinned to the bottom. */
  footNote?: string;
  onSelect: (filter: ViewFilter) => void;
}

const ROW =
  "relative flex h-8 w-full shrink-0 items-center justify-start gap-2 rounded-[6px] px-2.5 text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)]";
const COLLAPSED_ROW =
  "relative flex size-10 shrink-0 items-center justify-center rounded-[8px] p-0 transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent)]";

function rowClass(active: boolean, collapsed = false) {
  if (collapsed) {
    return cn(
      COLLAPSED_ROW,
      active
        ? "bg-[var(--accent-bg)] text-[var(--text)]"
        : "text-[var(--muted)] hover:bg-[var(--panel-2)] hover:text-[var(--text)]",
    );
  }
  return cn(
    ROW,
    active
      ? "bg-[var(--accent-bg)] text-[var(--text)]"
      : "text-[var(--muted)] hover:bg-[var(--panel-2)] hover:text-[var(--text)]",
  );
}

/** The label that appears to the right of an icon when the rail is collapsed. */
function SideFlyout({ label, count }: { label: string; count?: string }) {
  return (
    <span
      aria-hidden="true"
      className="pointer-events-none absolute left-[calc(100%+10px)] top-1/2 z-[60] inline-flex h-8 -translate-x-1.5 -translate-y-1/2 items-center gap-2 whitespace-nowrap rounded-[8px] border border-[var(--border)] bg-[var(--panel)] px-2.5 text-[12px] leading-none text-[var(--text)] opacity-0 shadow-[0_8px_24px_rgba(0,0,0,0.5)] transition-[opacity,transform] before:absolute before:left-[-5px] before:top-1/2 before:size-2 before:-translate-y-1/2 before:-rotate-45 before:border-l before:border-t before:border-[var(--border)] before:bg-[var(--panel)] before:content-[''] group-hover:translate-x-0 group-hover:opacity-100 group-focus-within:translate-x-0 group-focus-within:opacity-100"
    >
      <span>{label}</span>
      {count != null && count !== "" ? (
        <span className="text-[11px] tabular-nums text-[var(--muted)]">{count}</span>
      ) : null}
    </span>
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
  collapsed = false,
}: {
  icon: MuseIconName;
  label: string;
  active: boolean;
  count?: string;
  onClick: () => void;
  title: string;
  dataTour?: string;
  collapsed?: boolean;
}) {
  if (collapsed) {
    return (
      <div className="group relative flex w-10 shrink-0 justify-center">
        <Button
          aria-current={active ? "page" : undefined}
          aria-label={count != null && count !== "" ? `${label}，${count}` : label}
          className={rowClass(active, true)}
          data-tour={dataTour}
          icon={
            <Icon
              name={icon}
              className={active ? "text-[var(--accent-text)]" : "text-[var(--muted)]"}
            />
          }
          onClick={onClick}
          variant="ghost"
        >
          <span className="sr-only">{label}</span>
        </Button>
        <SideFlyout count={count} label={label} />
      </div>
    );
  }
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
export default function Sidebar({
  collapsed = false,
  filter,
  totalCount,
  playlistCount,
  actorCount,
  footNote,
  onSelect,
}: SidebarProps) {
  return (
    <SidebarRoot
      className={collapsed ? "relative z-[12] w-[56px] items-center overflow-visible px-2 py-2.5" : undefined}
      data-collapsed={collapsed ? "true" : undefined}
      data-tour="sidebar"
    >
      <SidebarNav className="flex min-h-0 flex-1 flex-col">
        {!collapsed ? <SidebarSection className="mt-0 shrink-0">浏览</SidebarSection> : null}
        <NavRow
          collapsed={collapsed}
          icon="star"
          label="全部收藏"
          active={filter.kind === "all"}
          count={String(totalCount)}
          onClick={() => onSelect({ kind: "all" })}
          title="全部收藏"
        />
        <NavRow
          collapsed={collapsed}
          icon="list"
          label="片单"
          active={filter.kind === "playlists" || filter.kind === "watchLater"}
          count={String(playlistCount)}
          onClick={() => onSelect({ kind: "playlists" })}
          title="片单：稍后再看是置顶片单，可新建自定义片单"
        />
        <NavRow
          collapsed={collapsed}
          icon="sparkles"
          label="精彩时刻"
          active={filter.kind === "highlights"}
          onClick={() => onSelect({ kind: "highlights" })}
          title="汇总全库已生成的截图与 1–20 秒循环片段"
        />
        <NavRow
          collapsed={collapsed}
          icon="history"
          label="最近播放"
          active={filter.kind === "recent"}
          onClick={() => onSelect({ kind: "recent" })}
          title="按播放时间分组：1 天内 / 3 天内 / 7 天内 / 14 天内 / 更早"
        />
        <NavRow
          collapsed={collapsed}
          icon="users"
          label="演员"
          active={filter.kind === "actors"}
          count={actorCount > 0 ? String(actorCount) : undefined}
          onClick={() => onSelect({ kind: "actors" })}
          title="按演员浏览出演过的影片"
        />

        {!collapsed ? (
          <SidebarSection className="mt-3 shrink-0">工具</SidebarSection>
        ) : (
          <div aria-hidden="true" className="my-2 h-px w-6 shrink-0 self-center bg-[var(--border)]" />
        )}
        <NavRow
          collapsed={collapsed}
          icon="list-checks"
          label="任务"
          active={filter.kind === "tasks"}
          dataTour="tasks"
          onClick={() => onSelect({ kind: "tasks" })}
          title="统一查看所有后台任务"
        />
        <NavRow
          collapsed={collapsed}
          icon="duplicate"
          label="查重"
          active={filter.kind === "duplicates"}
          onClick={() => onSelect({ kind: "duplicates" })}
          title="同一番号的多个版本：保留一个，其余移入回收站"
        />
        <NavRow
          collapsed={collapsed}
          icon="archive"
          label="归档与回收站"
          active={filter.kind === "trash"}
          onClick={() => onSelect({ kind: "trash" })}
          title="归档的网盘收藏与已移出收藏的影片：可恢复或彻底删除"
        />

        <div className="min-h-0 flex-1" />
        {footNote && collapsed ? (
          <div
            aria-label={footNote}
            className="group relative flex w-10 shrink-0 items-center justify-center"
            role="note"
            tabIndex={0}
          >
            <span className="flex size-10 items-center justify-center rounded-[8px] text-[var(--muted)] hover:bg-[var(--panel-2)] hover:text-[var(--text)]">
              <Icon name="hard-drive" className="size-[17px]" />
            </span>
            <SideFlyout label={footNote} />
          </div>
        ) : footNote ? (
          <div className="flex shrink-0 items-center gap-1.5 px-2 pt-3" title={footNote}>
            <Icon name="hard-drive" className="size-3 text-[var(--muted)]" />
            <span className="truncate text-[11px] text-[var(--muted)]">{footNote}</span>
          </div>
        ) : null}
      </SidebarNav>
    </SidebarRoot>
  );
}
