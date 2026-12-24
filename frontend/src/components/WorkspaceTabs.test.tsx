import { act, useState, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import type { WorkspaceTab } from "../types";
import WorkspaceTabs, {
  VerticalWorkspaceTabs,
  type WorkspaceStripEntry,
} from "./WorkspaceTabs";

const SIMPLE_LABEL = "【MUSE-101】盛夏海边，与你";

const BASE_ENTRIES: WorkspaceStripEntry[] = [
  { kind: "tab", tab: { tab: "library", label: "影片库" } },
  { kind: "tab", tab: { tab: 42, label: SIMPLE_LABEL } },
];

const ACTOR_A = "水野あかり";
const ACTOR_B = "白石みなみ";
const SHARED_LABEL = "【AURA-234】雨后的天台";
const A_ONLY_LABEL = SIMPLE_LABEL;
const B_ONLY_LABEL = "【ABP-321】海风与白衬衫";

function actorEntries({
  actorPageActive = true,
  collapsed = false,
}: {
  actorPageActive?: boolean;
  collapsed?: boolean;
} = {}): WorkspaceStripEntry[] {
  return [
    BASE_ENTRIES[0],
    {
      kind: "group",
      group: {
        id: ACTOR_A,
        label: ACTOR_A,
        actorPageActive,
        collapsed,
        tabs: [
          { tab: 101, label: A_ONLY_LABEL },
          { tab: 102, label: SHARED_LABEL },
        ],
      },
    },
  ];
}

function sharedEntries(): WorkspaceStripEntry[] {
  return [
    BASE_ENTRIES[0],
    {
      kind: "group",
      group: {
        id: ACTOR_A,
        label: ACTOR_A,
        actorPageActive: true,
        collapsed: false,
        tabs: [
          { tab: 201, label: SHARED_LABEL },
          { tab: 202, label: A_ONLY_LABEL },
        ],
      },
    },
    {
      kind: "group",
      group: {
        id: ACTOR_B,
        label: ACTOR_B,
        actorPageActive: false,
        collapsed: false,
        tabs: [
          { tab: 201, label: SHARED_LABEL },
          { tab: 203, label: B_ONLY_LABEL },
        ],
      },
    },
  ];
}

let root: Root | null = null;
let host: HTMLElement | null = null;

function RailHarness({
  initialWidth,
  entries,
  active,
  onClose,
  onContextMenu,
  onOpenActor,
  onSelect,
  onToggleGroup,
  onWidthChange,
}: {
  initialWidth: number;
  entries: WorkspaceStripEntry[];
  active: WorkspaceTab;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: (e: ReactMouseEvent, tab: WorkspaceTab) => void;
  onOpenActor: (actor: string) => void;
  onSelect: (tab: WorkspaceTab) => void;
  onToggleGroup: (groupID: string) => void;
  onWidthChange: (width: number) => void;
}) {
  const [width, setWidth] = useState(initialWidth);
  return (
    <VerticalWorkspaceTabs
      active={active}
      entries={entries}
      onClose={onClose}
      onContextMenu={onContextMenu}
      onOpenActor={onOpenActor}
      onSelect={onSelect}
      onToggleGroup={onToggleGroup}
      onWidthChange={(next) => {
        onWidthChange(next);
        setWidth(next);
      }}
      width={width}
    />
  );
}

function mount(element: ReactNode) {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => {
    root?.render(element);
  });
  return host;
}

function renderRail({
  width = 280,
  entries = BASE_ENTRIES,
  active = "library",
}: {
  width?: number;
  entries?: WorkspaceStripEntry[];
  active?: WorkspaceTab;
} = {}) {
  const onClose = vi.fn();
  const onContextMenu = vi.fn();
  const onOpenActor = vi.fn();
  const onSelect = vi.fn();
  const onToggleGroup = vi.fn();
  const onWidthChange = vi.fn();
  const renderedHost = mount(
    <RailHarness
      active={active}
      entries={entries}
      initialWidth={width}
      onClose={onClose}
      onContextMenu={onContextMenu}
      onOpenActor={onOpenActor}
      onSelect={onSelect}
      onToggleGroup={onToggleGroup}
      onWidthChange={onWidthChange}
    />,
  );
  return { host: renderedHost, onClose, onOpenActor, onSelect, onToggleGroup, onWidthChange };
}

function renderStrip({
  entries = BASE_ENTRIES,
  active = "library",
}: {
  entries?: WorkspaceStripEntry[];
  active?: WorkspaceTab;
} = {}) {
  const onClose = vi.fn();
  const onContextMenu = vi.fn();
  const onOpenActor = vi.fn();
  const onSelect = vi.fn();
  const onToggleGroup = vi.fn();
  const renderedHost = mount(
    <WorkspaceTabs
      active={active}
      entries={entries}
      onClose={onClose}
      onContextMenu={onContextMenu}
      onOpenActor={onOpenActor}
      onSelect={onSelect}
      onToggleGroup={onToggleGroup}
    />,
  );
  return { host: renderedHost, onClose, onOpenActor, onSelect, onToggleGroup };
}

function renderOrientation(
  orientation: "horizontal" | "vertical",
  entries: WorkspaceStripEntry[],
  active: WorkspaceTab = "library",
) {
  if (orientation === "horizontal") {
    const { host: renderedHost, ...handlers } = renderStrip({ entries, active });
    return { host: renderedHost, ...handlers };
  }
  const { host: renderedHost, onClose, onOpenActor, onSelect, onToggleGroup } = renderRail({
    entries,
    active,
  });
  return { host: renderedHost, onClose, onOpenActor, onSelect, onToggleGroup };
}

function key(target: Element, keyName: string, shiftKey = false) {
  act(() => {
    target.dispatchEvent(
      new KeyboardEvent("keydown", { bubbles: true, cancelable: true, key: keyName, shiftKey }),
    );
  });
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

afterEach(() => {
  act(() => root?.unmount());
  root = null;
  host?.remove();
  host = null;
});

describe("VerticalWorkspaceTabs", () => {
  it("keeps the library tab and open tabs in the vertical rail", () => {
    const { host } = renderRail();

    const tabs = [...host.querySelectorAll('[role="tab"]')];
    expect(tabs.map((tab) => tab.textContent?.trim())).toEqual([
      "影片库",
      SIMPLE_LABEL,
    ]);
    expect(tabs[0]?.getAttribute("aria-selected")).toBe("true");
  });

  it("wraps long vertical tab titles and clamps them to two lines", () => {
    const { host } = renderRail({ width: 220 });
    const second = host.querySelectorAll<HTMLButtonElement>('[role="tab"]')[1];
    if (!second) throw new Error("rail rendered fewer than two tabs");
    const label = [...second.querySelectorAll<HTMLElement>("span")].find(
      (span) => span.childElementCount === 0 && span.textContent === SIMPLE_LABEL,
    );
    if (!label) throw new Error("vertical tab rendered no label");

    expect(label.parentElement?.className).toContain("whitespace-normal");
    expect(label.className).toContain("overflow-hidden");
    expect(label.className).toContain("whitespace-normal");
    expect(label.className).toContain("break-words");
    expect(label.style.getPropertyValue("-webkit-box-orient")).toBe("vertical");
    expect(label.style.getPropertyValue("-webkit-line-clamp")).toBe("2");
  });

  it("steps the rail width with arrow keys, including Shift acceleration", () => {
    const { host, onWidthChange } = renderRail({ width: 280 });
    const handle = host.querySelector('[role="separator"]');
    if (!handle) throw new Error("rail rendered no resize handle");

    key(handle, "ArrowRight");
    key(handle, "ArrowRight", true);

    expect(onWidthChange.mock.calls).toEqual([[281], [289]]);
  });

  it("clamps keyboard resizing to the documented 220–420px range", () => {
    const { host, onWidthChange } = renderRail({ width: 280 });
    const handle = host.querySelector('[role="separator"]');
    if (!handle) throw new Error("rail rendered no resize handle");

    key(handle, "Home");
    key(handle, "End");

    expect(onWidthChange.mock.calls).toEqual([[220], [420]]);
  });

  it("selects a tab on click and closes it on middle click", () => {
    const { host, onClose, onSelect } = renderRail();
    const targetTab: WorkspaceTab = 42;
    const second = host.querySelectorAll<HTMLButtonElement>('[role="tab"]')[1];
    if (!second) throw new Error("rail rendered fewer than two tabs");

    act(() => second.click());
    act(() => {
      second.dispatchEvent(new MouseEvent("auxclick", { bubbles: true, button: 1 }));
    });

    expect(onSelect).toHaveBeenCalledWith(targetTab);
    expect(onClose).toHaveBeenCalledWith(targetTab);
  });
});

describe("WorkspaceTabs", () => {
  it("selects a tab on click and closes it on middle click", () => {
    const { host, onClose, onSelect } = renderStrip();
    const target = host.querySelector<HTMLButtonElement>('[data-tab-value="42"]');
    if (!target) throw new Error("strip rendered no video tab");

    act(() => target.click());
    act(() => {
      target.dispatchEvent(new MouseEvent("auxclick", { bubbles: true, button: 1 }));
    });

    expect(onSelect).toHaveBeenCalledWith(42);
    expect(onClose).toHaveBeenCalledWith(42);
  });
});

function groupElement(host: HTMLElement, actor: string): Element {
  const group = host.querySelector(`[data-group-id="${actor}"]`);
  if (!group) throw new Error(`rendered no ${actor} group`);
  return group;
}

function groupHeader(group: Element): HTMLButtonElement {
  const header = group.querySelector<HTMLButtonElement>("button[aria-expanded]");
  if (!header) throw new Error("actor group rendered no toggle header");
  return header;
}

function groupActorEntry(group: Element): HTMLButtonElement {
  const entry = group.querySelector<HTMLButtonElement>("button[aria-pressed]");
  if (!entry) throw new Error("actor group rendered no actor page entry");
  return entry;
}

function groupMemberTabs(group: Element): HTMLButtonElement[] {
  return [
    ...group.querySelectorAll<HTMLButtonElement>(
      'button[data-tab-value], button[role="tab"]',
    ),
  ];
}

describe.each(["horizontal", "vertical"] as const)("%s actor tab groups", (orientation) => {
  it("opens the actor page from the actor name instead of a standalone tab", () => {
    const { host, onOpenActor } = renderOrientation(orientation, actorEntries());
    const group = groupElement(host, ACTOR_A);
    const entry = groupActorEntry(group);

    expect(host.querySelector(`[role="tab"][aria-label="${ACTOR_A}"]`)).toBeNull();
    expect(host.querySelector(`[data-tab-value="actor:${ACTOR_A}"]`)).toBeNull();
    expect(entry.textContent?.trim()).toBe(ACTOR_A);
    expect(entry.getAttribute("aria-pressed")).toBe("true");

    act(() => entry.click());
    expect(onOpenActor).toHaveBeenCalledWith(ACTOR_A);
  });

  it("keeps the actor name and right-aligned film count in the group head", () => {
    const { host } = renderOrientation(orientation, actorEntries());
    const group = groupElement(host, ACTOR_A);
    const toggle = groupHeader(group);

    expect(groupActorEntry(group).textContent?.trim()).toBe(ACTOR_A);
    expect(toggle.textContent?.replace(/\s+/g, "")).toBe("2部");
    expect(toggle.getAttribute("aria-label")).toContain(`${ACTOR_A} 标签组`);
  });

  it("leaves the actor name unhighlighted after its page is left", () => {
    const { host } = renderOrientation(
      orientation,
      actorEntries({ actorPageActive: false }),
    );
    const entry = groupActorEntry(groupElement(host, ACTOR_A));

    expect(entry.getAttribute("aria-pressed")).toBe("false");
    expect(entry.textContent?.trim()).toBe(ACTOR_A);
  });

  it("hides member films when collapsed but keeps the actor name entry", () => {
    const { host } = renderOrientation(orientation, actorEntries({ collapsed: true }));
    const group = groupElement(host, ACTOR_A);

    expect(groupHeader(group).getAttribute("aria-expanded")).toBe("false");
    expect(group.textContent).not.toContain("MUSE-101");
    expect(group.textContent).not.toContain("AURA-234");
    expect(groupActorEntry(group).textContent?.trim()).toBe(ACTOR_A);
  });

  it("renders a shared film under every matching actor group", () => {
    const { host, onSelect } = renderOrientation(orientation, sharedEntries());
    const firstGroup = groupElement(host, ACTOR_A);
    const secondGroup = groupElement(host, ACTOR_B);

    expect(groupMemberTabs(firstGroup)).toHaveLength(2);
    expect(groupMemberTabs(secondGroup)).toHaveLength(2);
    for (const group of [firstGroup, secondGroup]) {
      const shared = groupMemberTabs(group).find(
        (tab) => tab.getAttribute("aria-label") === SHARED_LABEL,
      );
      expect(shared).toBeTruthy();
    }

    const sharedInSecondGroup = groupMemberTabs(secondGroup).find(
      (tab) => tab.getAttribute("aria-label") === SHARED_LABEL,
    );
    act(() => sharedInSecondGroup?.click());
    expect(onSelect).toHaveBeenCalledWith(201);
  });

  it("toggles collapse from the count/chevron button without opening the actor page", () => {
    const { host, onOpenActor, onToggleGroup, onClose } = renderOrientation(
      orientation,
      actorEntries(),
    );
    const toggle = groupHeader(groupElement(host, ACTOR_A));

    act(() => toggle.click());

    expect(onToggleGroup).toHaveBeenCalledWith(ACTOR_A);
    expect(onOpenActor).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
  });
});
