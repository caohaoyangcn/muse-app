import { useRef, useState, type KeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent } from "react";
import type { ActorTab, WorkspaceTab } from "../types";
import { cn } from "../lib/utils";
import { Button } from "../ui/button";
import { Tab, TabList } from "../ui/astryx";
import { clampWorkspaceRailWidth, WORKSPACE_RAIL_WIDTH } from "../utils/workspacePrefs";

/** One rendered tab in the strip: its identity, label and optional actor group. */
export interface WorkspaceTabItem {
  tab: WorkspaceTab;
  label: string;
  /** Actor group this tab belongs to; only used to keep the group's colour. */
  groupLabel?: string;
}

/** Chrome's tab-group palette, tuned for the app's dark surface. */
interface GroupColor {
  solid: string;
  border: string;
}

const GROUP_COLORS: GroupColor[] = [
  { solid: "#1a73e8", border: "rgba(90,155,255,0.55)" },
  { solid: "#d93025", border: "rgba(255,110,100,0.55)" },
  { solid: "#f9ab00", border: "rgba(249,171,0,0.55)" },
  { solid: "#1e8e3e", border: "rgba(80,200,120,0.55)" },
  { solid: "#d01884", border: "rgba(255,100,190,0.55)" },
  { solid: "#9334e6", border: "rgba(190,130,255,0.55)" },
  { solid: "#0e9fb5", border: "rgba(60,220,240,0.55)" },
  { solid: "#d9650a", border: "rgba(255,170,90,0.55)" },
  { solid: "#5f6368", border: "rgba(160,165,175,0.5)" },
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
 * The workspace tab strip, on Astryx `TabList`.
 *
 * One flat strip: actor groups keep their colour as a small leading dot, but
 * no longer have a collapsible container. Tabs close through the right-click
 * menu (close / close others / close right) and a middle click; there is no
 * per-tab close button because `Tab` is one button and its `endContent` may
 * not contain interactive elements.
 */
export default function WorkspaceTabs({
  tabs,
  active,
  onSelect,
  onClose,
  onContextMenu,
}: {
  tabs: WorkspaceTabItem[];
  active: WorkspaceTab;
  onSelect: (tab: WorkspaceTab) => void;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: (e: ReactMouseEvent, tab: WorkspaceTab) => void;
}) {
  return (
    <TabList
      aria-label="工作区标签"
      className="min-h-10 shrink-0 bg-[var(--panel)] px-3"
      hasDivider
      onChange={(value) => onSelect(tabFromValue(value))}
      size="md"
      value={String(active)}
    >
      {tabs.map(({ tab, label, groupLabel }) => {
        const color = groupLabel == null ? null : groupColor(groupLabel);
        return (
          <Tab
            aria-label={label}
            icon={
              color ? (
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-full border"
                  style={{ borderColor: color.border }}
                />
              ) : undefined
            }
            key={String(tab)}
            label={visibleLabel(label)}
            onAuxClick={(event) => {
              if (event.button !== 1) return;
              event.preventDefault();
              onClose(tab);
            }}
            onContextMenu={(event) => onContextMenu(event, tab)}
            selectedIcon={
              color ? (
                <span
                  aria-hidden="true"
                  className="size-2 shrink-0 rounded-full"
                  style={{ backgroundColor: color.solid }}
                />
              ) : undefined
            }
            value={String(tab)}
          />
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
  tabs,
  active,
  width,
  onWidthChange,
  onSelect,
  onClose,
  onContextMenu,
}: {
  tabs: WorkspaceTabItem[];
  active: WorkspaceTab;
  width: number;
  onWidthChange: (width: number) => void;
  onSelect: (tab: WorkspaceTab) => void;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: (e: ReactMouseEvent, tab: WorkspaceTab) => void;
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
        {tabs.map(({ tab, label, groupLabel }) => {
          const selected = tab === active;
          const color = groupLabel == null ? null : groupColor(groupLabel);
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
              key={String(tab)}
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
              <span className="flex min-w-0 flex-1 items-start gap-2 whitespace-normal">
                <span className="flex w-2 shrink-0 justify-center pt-[5px]">
                  {color ? (
                    <span
                      aria-hidden="true"
                      className={cn("size-2 rounded-full", selected ? "" : "border")}
                      style={
                        selected
                          ? { backgroundColor: color.solid }
                          : { borderColor: color.border }
                      }
                    />
                  ) : null}
                </span>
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
