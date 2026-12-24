import { act, useState } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import type { WorkspaceTab } from "../types";
import { VerticalWorkspaceTabs, type WorkspaceTabItem } from "./WorkspaceTabs";

const TABS: WorkspaceTabItem[] = [
  { tab: "library", label: "影片库" },
  { tab: 42, label: "【MUSE-101】盛夏海边，与你" },
];

let root: Root | null = null;
let host: HTMLElement | null = null;

function RailHarness({
  initialWidth,
  onClose,
  onContextMenu,
  onSelect,
  onWidthChange,
}: {
  initialWidth: number;
  onClose: (tab: WorkspaceTab) => void;
  onContextMenu: () => void;
  onSelect: (tab: WorkspaceTab) => void;
  onWidthChange: (width: number) => void;
}) {
  const [width, setWidth] = useState(initialWidth);
  return (
    <VerticalWorkspaceTabs
      active="library"
      onClose={onClose}
      onContextMenu={onContextMenu}
      onSelect={onSelect}
      onWidthChange={(next) => {
        onWidthChange(next);
        setWidth(next);
      }}
      tabs={TABS}
      width={width}
    />
  );
}

function renderRail(width = 280) {
  const onClose = vi.fn();
  const onContextMenu = vi.fn();
  const onSelect = vi.fn();
  const onWidthChange = vi.fn();
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => {
    root?.render(
      <RailHarness
        initialWidth={width}
        onClose={onClose}
        onContextMenu={onContextMenu}
        onSelect={onSelect}
        onWidthChange={onWidthChange}
      />,
    );
  });
  return { host, onClose, onSelect, onWidthChange };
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
      "【MUSE-101】盛夏海边，与你",
    ]);
    expect(tabs[0]?.getAttribute("aria-selected")).toBe("true");
  });

  it("wraps long vertical tab titles and clamps them to two lines", () => {
    const { host } = renderRail(220);
    const second = host.querySelectorAll<HTMLButtonElement>('[role="tab"]')[1];
    if (!second) throw new Error("rail rendered fewer than two tabs");
    const label = [...second.querySelectorAll<HTMLElement>("span")].find(
      (span) => span.childElementCount === 0 && span.textContent === TABS[1].label,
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
    const { host, onWidthChange } = renderRail(280);
    const handle = host.querySelector('[role="separator"]');
    if (!handle) throw new Error("rail rendered no resize handle");

    key(handle, "ArrowRight");
    key(handle, "ArrowRight", true);

    expect(onWidthChange.mock.calls).toEqual([[281], [289]]);
  });

  it("clamps keyboard resizing to the documented 220–420px range", () => {
    const { host, onWidthChange } = renderRail(280);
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
