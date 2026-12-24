import {
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent,
} from "react";
import type { ActorTab, WorkspaceTab } from "../types";
import { cn } from "../lib/utils";
import { Button } from "../ui/button";
import { Icon } from "../ui/icon";
import { Tab, TabList } from "../ui/astryx";
import { clampWorkspaceRailWidth, WORKSPACE_RAIL_WIDTH } from "../utils/workspacePrefs";

/** One rendered tab in the strip: its identity and label. */
export interface WorkspaceTabItem {
  tab: WorkspaceTab;
  label: string;
}

/** One actor group in the strip. Its actor page is opened from the group head. */
export interface WorkspaceTabGroupItem {
  id: string;
  label: string;
  tabs: WorkspaceTabItem[];
  actorPageActive: boolean;
  collapsed: boolean;
}

/** A top-level strip entry: either a standalone tab or a collapsible group. */
export type WorkspaceStripEntry =
  | { kind: "tab"; tab: WorkspaceTabItem }
  | { kind: "group"; group: WorkspaceTabGroupItem };

/** Chrome's tab-group palette, tuned for the app's dark surface. */
interface GroupColor {
  solid: string;
  border: string;
  tint: string;
  ink: string;
  badge: string;
}

const GROUP_COLORS: GroupColor[] = [
  {
    solid: "#1a73e8",
    border: "rgba(90,155,255,0.55)",
    tint: "rgba(26,115,232,0.16)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
  {
    solid: "#d93025",
    border: "rgba(255,110,100,0.55)",
    tint: "rgba(217,48,37,0.16)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
  {
    solid: "#f9ab00",
    border: "rgba(249,171,0,0.58)",
    tint: "rgba(249,171,0,0.15)",
    ink: "#1b1b1f",
    badge: "rgba(0,0,0,0.16)",
  },
  {
    solid: "#1e8e3e",
    border: "rgba(80,200,120,0.55)",
    tint: "rgba(30,142,62,0.16)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
  {
    solid: "#d01884",
    border: "rgba(255,100,190,0.55)",
    tint: "rgba(208,24,132,0.16)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
  {
    solid: "#9334e6",
    border: "rgba(190,130,255,0.55)",
    tint: "rgba(147,52,230,0.16)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
  {
    solid: "#0e9fb5",
    border: "rgba(60,220,240,0.55)",
    tint: "rgba(14,159,181,0.16)",
    ink: "#1b1b1f",
    badge: "rgba(0,0,0,0.16)",
  },
  {
    solid: "#d9650a",
    border: "rgba(255,170,90,0.55)",
    tint: "rgba(217,101,10,0.16)",
    ink: "#1b1b1f",
    badge: "rgba(0,0,0,0.16)",
  },
  {
    solid: "#5f6368",
    border: "rgba(160,165,175,0.5)",
    tint: "rgba(95,99,104,0.18)",
    ink: "#fff",
    badge: "rgba(255,255,255,0.22)",
  },
];

/**
 * Chrome assigns a colour when a group is created. These groups are automatic,
 * so the colour is derived from the canonical actor name instead: the same
 * actor always gets the same colour, and adding another group does not reshuffle
 * the existing ones.
 */
function groupColor(name: string): GroupColor {
  let hash = 0;
  for (let i = 0; i < name.length; i += 1) {
    hash = (hash * 31 + name.charCodeAt(i)) >>> 0;
  }
  return GROUP_COLORS[hash % GROUP_COLORS.length];
}

type GroupStyle = CSSProperties & {
  "--group-solid": string;
  "--group-border": string;
  "--group-tint": string;
  "--group-ink": string;
  "--group-badge": string;
  "--group-capsule": string;
  "--group-capsule-hover": string;
  "--group-capsule-border": string;
};

function groupStyle(name: string): GroupStyle {
  const color = groupColor(name);
  const darkInk = color.ink === "#1b1b1f";
  const capsule = darkInk ? "rgba(255,255,255,0.22)" : "rgba(255,255,255,0.16)";
  const capsuleHover = darkInk ? "rgba(255,255,255,0.32)" : "rgba(255,255,255,0.26)";
  const capsuleBorder = darkInk ? "rgba(255,255,255,0.34)" : "rgba(255,255,255,0.24)";
  return {
    "--group-solid": color.solid,
    "--group-border": color.border,
    "--group-tint": color.tint,
    "--group-ink": color.ink,
    "--group-badge": color.badge,
    "--group-capsule": capsule,
    "--group-capsule-hover": capsuleHover,
    "--group-capsule-border": capsuleBorder,
  };
}

function groupToggleLabel(group: WorkspaceTabGroupItem): string {
  return `${group.label} 标签组，${group.tabs.length} 部影片，${group.collapsed ? "已折叠" : "已展开"}`;
}

function groupToggleTitle(group: WorkspaceTabGroupItem): string {
  return `${group.label} · ${group.tabs.length} 部影片 · 点击${group.collapsed ? "展开" : "折叠"}`;
}

function GroupHeadButtons({
  group,
  onOpenActor,
  onToggleGroup,
  actorButtonClassName,
  actorCapsuleClassName,
  actorLabelClassName,
  toggleButtonClassName,
}: {
  group: WorkspaceTabGroupItem;
  onOpenActor: (groupID: string) => void;
  onToggleGroup: (groupID: string) => void;
  actorButtonClassName: string;
  actorCapsuleClassName: string;
  actorLabelClassName: string;
  toggleButtonClassName: string;
}) {
  return (
    <>
      <Button
        aria-label={`打开 ${group.label} 演员页`}
        aria-pressed={group.actorPageActive}
        className={cn(
          "group/actor inline-flex shrink items-center justify-start rounded-full p-0 font-semibold",
          actorButtonClassName,
        )}
        onClick={() => onOpenActor(group.id)}
        style={{ backgroundColor: "transparent", color: "inherit" }}
        title={`打开 ${group.label} 演员页`}
        variant="ghost"
      >
        <span
          className={cn(
            "inline-flex h-full min-w-0 max-w-full items-center rounded-full border border-transparent transition-colors group-hover/actor:border-[var(--group-capsule-border)] group-hover/actor:bg-[var(--group-capsule-hover)]",
            actorCapsuleClassName,
            group.actorPageActive &&
              "border-[var(--group-capsule-border)] bg-[var(--group-capsule-hover)]",
          )}
        >
          <span
            className={cn(
              "min-w-0 overflow-hidden text-ellipsis whitespace-nowrap",
              actorLabelClassName,
            )}
          >
            {group.label}
          </span>
        </span>
      </Button>
      <Button
        aria-expanded={!group.collapsed}
        aria-label={groupToggleLabel(group)}
        className={cn(
          "ml-auto inline-flex shrink-0 items-center justify-end gap-1.5 rounded-[6px] p-0 text-[11px] font-semibold whitespace-nowrap hover:brightness-110",
          toggleButtonClassName,
        )}
        onClick={() => onToggleGroup(group.id)}
        style={{ backgroundColor: "transparent", color: "inherit" }}
        title={groupToggleTitle(group)}
        variant="ghost"
      >
        <span className="inline-flex h-4 shrink-0 items-center rounded-full bg-[var(--group-badge)] px-1.5 text-[10px] font-medium leading-none tabular-nums">
          {group.tabs.length} 部
        </span>
        <Icon
          className={cn("shrink-0 transition-transform duration-150", group.collapsed && "-rotate-90")}
          name="chevron-down"
          size="xsm"
        />
      </Button>
    </>
  );
}

/** `TabList` values are strings; actor tabs already carry a unique prefix. */
function tabFromValue(value: string): WorkspaceTab {
  if (value === "library") return "library";
  if (value.startsWith("actor:")) return value as ActorTab;
  return Number(value);
}

/**
 * Astryx's Tab renders its label unclipped (the label doubles as the width
 * sizer), so a long video name would widen the whole strip. Truncate the
 * visible text here and keep the full name on `aria-label`.
 */
function visibleLabel(label: string): string {
  const MAX = 18;
  return label.length > MAX ? `${label.slice(0, MAX - 1)}…` : label;
}

/**
 * The horizontal workspace tab strip, on Astryx `TabList`.
 *
 * Actor pages are opened from their group head and are never rendered as
 * standalone tabs. Group members are `Tab`s, so keyboard roving and selection
 * keep working; the count/chevron button only toggles that group's collapse
 * state. Tabs close through the right-click menu and middle click, as before.
 */
export default function WorkspaceTabs({
  entries,
  active,
  onSelect,
  onClose,
  onContextMenu,
  onOpenActor,
  onToggleGroup,
}: {
  entries: WorkspaceStripEntry[];
  active: WorkspaceTab;
  onSelect: (tab: WorkspaceTab) => void;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: (e: ReactMouseEvent, tab: WorkspaceTab) => void;
  onOpenActor: (actor: string) => void;
  onToggleGroup: (groupID: string) => void;
}) {
  const renderTab = (item: WorkspaceTabItem, key: string) => {
    const { tab, label } = item;
    return (
      <Tab
        aria-label={label}
        key={key}
        label={visibleLabel(label)}
        onAuxClick={(event) => {
          if (event.button !== 1) return;
          event.preventDefault();
          onClose(tab);
        }}
        onContextMenu={(event) => onContextMenu(event, tab)}
        value={String(tab)}
      />
    );
  };

  return (
    <TabList
      aria-label="工作区标签"
      className="min-h-10 shrink-0 bg-[var(--panel)] px-3"
      hasDivider
      onChange={(value) => onSelect(tabFromValue(value))}
      size="md"
      value={String(active)}
    >
      {entries.map((entry) => {
        if (entry.kind === "tab") {
          return renderTab(entry.tab, `tab:${String(entry.tab.tab)}`);
        }

        const { group } = entry;
        const color = groupColor(group.id);
        const groupActive =
          group.actorPageActive || group.tabs.some((item) => item.tab === active);
        return (
          <div
            className={cn(
              "flex h-[34px] shrink-0 items-center self-center rounded-[10px] border [&_.astryx-tab-indicator]:hidden",
              group.collapsed
                ? "gap-0 border-transparent p-0"
                : "gap-0.5 border-[var(--group-border)] bg-[var(--group-tint)] p-0.5",
              !group.collapsed && groupActive && "border-[var(--group-solid)]",
            )}
            data-group-id={group.id}
            key={`group:${group.id}`}
            style={groupStyle(group.id)}
          >
            <div
              className="flex h-7 min-w-[168px] max-w-[248px] shrink-0 items-center gap-1.5 rounded-[8px] px-[3px] pr-1"
              style={{
                backgroundColor: color.solid,
                color: color.ink,
                ...(group.collapsed && groupActive
                  ? { boxShadow: "0 0 0 1px var(--bg), 0 0 0 3px var(--group-solid)" }
                  : undefined),
              }}
            >
              <GroupHeadButtons
                actorButtonClassName="h-[22px] min-h-[22px] max-w-[140px] text-[11px]"
                actorCapsuleClassName="px-1.5"
                actorLabelClassName=""
                group={group}
                onOpenActor={onOpenActor}
                onToggleGroup={onToggleGroup}
                toggleButtonClassName="h-7 min-h-7 px-1"
              />
            </div>
            {!group.collapsed
              ? group.tabs.map((item) => {
                  const selected = item.tab === active;
                  return (
                    <Tab
                      aria-label={item.label}
                      className={cn(
                        "h-7 min-h-7 max-w-[238px] rounded-[7px] px-2.5 text-[12.5px]",
                        selected &&
                          "bg-[rgba(255,255,255,0.11)] font-medium text-[var(--text)]",
                      )}
                      key={`${group.id}:${String(item.tab)}`}
                      label={visibleLabel(item.label)}
                      onAuxClick={(event) => {
                        if (event.button !== 1) return;
                        event.preventDefault();
                        onClose(item.tab);
                      }}
                      onContextMenu={(event) => onContextMenu(event, item.tab)}
                      style={
                        selected
                          ? {
                              boxShadow:
                                "inset 0 -2px 0 var(--group-solid), inset 0 0 0 1px rgba(255,255,255,0.07)",
                            }
                          : undefined
                      }
                      value={String(item.tab)}
                    />
                  );
                })
              : null}
          </div>
        );
      })}
    </TabList>
  );
}

/**
 * Vertical workspace tab rail for the compact sidebar layout. The rail keeps
 * its width even with only the library tab, and dragging its right edge moves
 * the pointer-driven width through the same clamped value as the keyboard
 * controls. The main grid is automatic, so column counts follow that width live.
 */
export function VerticalWorkspaceTabs({
  entries,
  active,
  width,
  onWidthChange,
  onSelect,
  onClose,
  onContextMenu,
  onOpenActor,
  onToggleGroup,
}: {
  entries: WorkspaceStripEntry[];
  active: WorkspaceTab;
  width: number;
  onWidthChange: (width: number) => void;
  onSelect: (tab: WorkspaceTab) => void;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: (e: ReactMouseEvent, tab: WorkspaceTab) => void;
  onOpenActor: (actor: string) => void;
  onToggleGroup: (groupID: string) => void;
}) {
  const dragRef = useRef<{ pointerId: number; startX: number; startWidth: number } | null>(null);
  const [dragging, setDragging] = useState(false);

  const finishDrag = (event: PointerEvent<HTMLDivElement>) => {
    if (dragRef.current?.pointerId !== event.pointerId) return;
    dragRef.current = null;
    setDragging(false);
    if (
      typeof event.currentTarget.hasPointerCapture === "function" &&
      event.currentTarget.hasPointerCapture(event.pointerId)
    ) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
  };

  const handlePointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    dragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startWidth: width,
    };
    setDragging(true);
    if (typeof event.currentTarget.setPointerCapture === "function") {
      event.currentTarget.setPointerCapture(event.pointerId);
    }
  };

  const handlePointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    onWidthChange(clampWorkspaceRailWidth(drag.startWidth + event.clientX - drag.startX));
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    let next: number | null = null;
    if (event.key === "ArrowLeft") next = width - (event.shiftKey ? 8 : 1);
    else if (event.key === "ArrowRight") next = width + (event.shiftKey ? 8 : 1);
    else if (event.key === "Home") next = WORKSPACE_RAIL_WIDTH.min;
    else if (event.key === "End") next = WORKSPACE_RAIL_WIDTH.max;
    if (next == null) return;
    event.preventDefault();
    const clamped = clampWorkspaceRailWidth(next);
    if (clamped !== width) onWidthChange(clamped);
  };

  const renderTab = (item: WorkspaceTabItem, key: string) => {
    const { tab, label } = item;
    const selected = tab === active;
    return (
      <Button
        aria-label={label}
        aria-selected={selected}
        className={cn(
          "relative h-auto min-h-10 w-full shrink-0 items-start justify-start gap-2 rounded-[8px] px-2.5 py-2 text-left text-[13px] font-normal transition-colors",
          selected
            ? "bg-[var(--accent-bg)] font-semibold text-[var(--text)] before:absolute before:bottom-2 before:left-0 before:top-2 before:w-0.5 before:rounded-full before:bg-[var(--accent)] before:content-['']"
            : "text-[var(--muted)] hover:bg-[var(--panel-2)] hover:text-[var(--text)]",
        )}
        key={key}
        onClick={() => onSelect(tab)}
        onAuxClick={(event) => {
          if (event.button !== 1) return;
          event.preventDefault();
          onClose(tab);
        }}
        onContextMenu={(event) => onContextMenu(event, tab)}
        role="tab"
        title={label}
        variant="ghost"
      >
        <span className="flex min-w-0 flex-1 items-start whitespace-normal">
          <span
            className="min-w-0 flex-1 overflow-hidden whitespace-normal break-words text-left text-[13px] leading-[18px]"
            style={{
              display: "-webkit-box",
              WebkitBoxOrient: "vertical",
              WebkitLineClamp: 2,
            }}
          >
            {label}
          </span>
        </span>
      </Button>
    );
  };

  return (
    <aside
      aria-label="工作区标签"
      className="relative flex min-h-0 shrink-0 flex-col border-r border-[var(--border)] bg-[var(--panel)]"
      style={{ flexBasis: width, width }}
    >
      <div
        aria-label="工作区标签"
        aria-orientation="vertical"
        className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-x-hidden overflow-y-auto px-2.5 pb-3.5 pt-2"
        role="tablist"
      >
        {entries.map((entry) => {
          if (entry.kind === "tab") {
            return renderTab(entry.tab, `tab:${String(entry.tab.tab)}`);
          }

          const { group } = entry;
          const color = groupColor(group.id);
          const groupActive =
            group.actorPageActive || group.tabs.some((item) => item.tab === active);
          return (
            <div
              className={cn(
                "mb-1 flex shrink-0 flex-col rounded-[10px] border",
                group.collapsed
                  ? "gap-0 border-transparent p-0"
                  : "gap-[3px] border-[var(--group-border)] bg-[var(--group-tint)] p-[5px]",
                !group.collapsed && groupActive && "border-[var(--group-solid)]",
              )}
              data-group-id={group.id}
              key={`group:${group.id}`}
              role="presentation"
              style={groupStyle(group.id)}
            >
              <div
                className="flex min-h-8 w-full shrink-0 items-center gap-1.5 rounded-[8px] px-1.5"
                style={{
                  backgroundColor: color.solid,
                  color: color.ink,
                  ...(group.collapsed && groupActive
                    ? { boxShadow: "0 0 0 1px var(--bg), 0 0 0 3px var(--group-solid)" }
                    : undefined),
                }}
              >
                <GroupHeadButtons
                  actorButtonClassName="h-[26px] min-h-[26px] max-w-[calc(100%-76px)] text-[12px]"
                  actorCapsuleClassName="px-2"
                  actorLabelClassName=""
                  group={group}
                  onOpenActor={onOpenActor}
                  onToggleGroup={onToggleGroup}
                  toggleButtonClassName="h-8 min-h-8 px-1"
                />
              </div>
              {!group.collapsed && group.tabs.length > 0 ? (
                <div className="ml-2 flex flex-col gap-0.5 border-l border-[var(--group-border)] pl-[7px]">
                  {group.tabs.map((item) => {
                    const selected = item.tab === active;
                    return (
                      <Button
                        aria-label={item.label}
                        aria-selected={selected}
                        className={cn(
                          "relative h-auto min-h-9 w-full shrink-0 items-start justify-start rounded-[7px] px-2.5 py-2 text-left text-[13px] font-normal transition-colors",
                          selected
                            ? "bg-[rgba(255,255,255,0.095)] font-semibold text-[var(--text)]"
                            : "text-[var(--muted)] hover:bg-[rgba(255,255,255,0.05)] hover:text-[var(--text)]",
                        )}
                        key={`${group.id}:${String(item.tab)}`}
                        onClick={() => onSelect(item.tab)}
                        onAuxClick={(event) => {
                          if (event.button !== 1) return;
                          event.preventDefault();
                          onClose(item.tab);
                        }}
                        onContextMenu={(event) => onContextMenu(event, item.tab)}
                        role="tab"
                        style={
                          selected
                            ? { boxShadow: "inset 2px 0 0 var(--group-solid)" }
                            : undefined
                        }
                        title={item.label}
                        variant="ghost"
                      >
                        <span
                          className="min-w-0 flex-1 overflow-hidden whitespace-normal break-words text-left text-[13px] leading-[18px]"
                          style={{
                            display: "-webkit-box",
                            WebkitBoxOrient: "vertical",
                            WebkitLineClamp: 2,
                          }}
                        >
                          {item.label}
                        </span>
                      </Button>
                    );
                  })}
                </div>
              ) : null}
            </div>
          );
        })}
      </div>

      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 bottom-0 h-[18px] bg-gradient-to-t from-[var(--panel)] to-transparent"
      />

      <div
        aria-label="调整标签栏宽度"
        aria-orientation="vertical"
        aria-valuemax={WORKSPACE_RAIL_WIDTH.max}
        aria-valuemin={WORKSPACE_RAIL_WIDTH.min}
        aria-valuenow={width}
        aria-valuetext={`${width} 像素`}
        className={cn(
          "group absolute inset-y-0 -right-1 z-20 flex w-2 cursor-col-resize items-center justify-center rounded-md focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-[var(--accent-text)]",
          "before:h-8 before:w-[3px] before:rounded-full before:bg-[#464653] before:transition-[height,background] before:content-['']",
          "hover:before:h-12 hover:before:bg-[var(--accent)] focus-visible:before:h-12 focus-visible:before:bg-[var(--accent)]",
          dragging && "before:h-12 before:bg-[var(--accent)]",
        )}
        onKeyDown={handleKeyDown}
        onLostPointerCapture={(event) => {
          if (dragRef.current?.pointerId !== event.pointerId) return;
          dragRef.current = null;
          setDragging(false);
        }}
        onPointerCancel={finishDrag}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={finishDrag}
        role="separator"
        tabIndex={0}
      >
        <span
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute left-3 top-1/2 z-30 -translate-y-1/2 whitespace-nowrap rounded-full border border-[var(--border)] bg-[var(--panel)] px-2 py-1 text-[11px] tabular-nums text-[var(--text)] shadow-[0_6px_18px_rgba(0,0,0,0.45)] transition-[opacity,transform]",
            dragging
              ? "translate-x-0 opacity-100"
              : "-translate-x-1 opacity-0 group-hover:translate-x-0 group-hover:opacity-100 group-focus-visible:translate-x-0 group-focus-visible:opacity-100",
          )}
        >
          {width} px
        </span>
      </div>
    </aside>
  );
}
