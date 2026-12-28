import { act, type ReactNode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";

import { SubtitleBadge } from "./subtitle-badge";

let root: Root | null = null;
let host: HTMLElement | null = null;

function render(node: ReactNode): HTMLElement {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => root?.render(node));
  return host;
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

describe("SubtitleBadge", () => {
  it("shows the Chinese flag and label when a Chinese subtitle exists", () => {
    const container = render(<SubtitleBadge hasZh />);

    expect(container.textContent).toContain("中文字幕");
    expect(container.querySelector("svg")).not.toBeNull();
  });

  it("stays hidden without a Chinese subtitle", () => {
    const container = render(<SubtitleBadge hasZh={false} />);

    expect(container.textContent).toBe("");
    expect(container.querySelector("svg")).toBeNull();
  });
});
