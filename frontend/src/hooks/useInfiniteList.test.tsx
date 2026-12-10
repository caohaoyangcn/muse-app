import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import {
  DESKTOP_BATCH_SIZE,
  useInfiniteList,
  type InfiniteListOptions,
  type InfiniteListState,
} from "./useInfiniteList";

const TOTAL = 326;

let latest: InfiniteListState | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;
let keySeq = 0;

function freshKey(label: string): string {
  keySeq += 1;
  return `${label}:${keySeq}`;
}

function state(): InfiniteListState {
  if (!latest) throw new Error("the infinite view has not rendered yet");
  return latest;
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(async () => {
  latest = null;
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
  vi.useRealTimers();
});

function List(props: InfiniteListOptions) {
  latest = useInfiniteList(props);
  return null;
}

async function mount(props: InfiniteListOptions): Promise<void> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<List {...props} />);
  });
}

async function rerender(props: InfiniteListOptions): Promise<void> {
  await act(async () => {
    root?.render(<List {...props} />);
  });
}

async function appendBatch(): Promise<void> {
  act(() => {
    state().loadMore();
  });
  expect(state().isLoading).toBe(true);
  await act(async () => {
    vi.advanceTimersByTime(80);
  });
}

describe("useInfiniteList", () => {
  it("renders one batch and keeps the rest behind the sentinel", async () => {
    await mount({ total: TOTAL, listKey: freshKey("first") });

    expect(state().loadedCount).toBe(DESKTOP_BATCH_SIZE);
    expect(state().hasMore).toBe(true);
    expect(state().isLoading).toBe(false);
  });

  it("appends exactly one batch per load and stops at the total", async () => {
    await mount({ total: TOTAL, listKey: freshKey("append") });

    await appendBatch();
    expect(state().loadedCount).toBe(120);
    expect(state().hasMore).toBe(true);

    await appendBatch();
    expect(state().loadedCount).toBe(180);

    while (state().hasMore) await appendBatch();
    expect(state().loadedCount).toBe(TOTAL);
    expect(state().hasMore).toBe(false);

    act(() => {
      state().loadMore();
    });
    expect(state().loadedCount).toBe(TOTAL);
    expect(state().isLoading).toBe(false);
  });

  it("ignores a second load while the first one is still pending", async () => {
    await mount({ total: TOTAL, listKey: freshKey("double") });

    act(() => {
      state().loadMore();
      state().loadMore();
    });
    expect(state().isLoading).toBe(true);
    await act(async () => {
      vi.advanceTimersByTime(80);
    });
    expect(state().loadedCount).toBe(120);
  });

  it("keeps each list's depth and restores it when the user comes back", async () => {
    const wall = freshKey("wall");
    const other = freshKey("other");

    await mount({ total: TOTAL, listKey: wall });
    await appendBatch();
    expect(state().loadedCount).toBe(120);

    await rerender({ total: TOTAL, listKey: other });
    expect(state().loadedCount).toBe(DESKTOP_BATCH_SIZE);

    await rerender({ total: TOTAL, listKey: wall });
    expect(state().loadedCount).toBe(120);
  });

  it("does not erase the remembered depth while the first read is still empty", async () => {
    const list = freshKey("loading");

    await mount({ total: TOTAL, listKey: list });
    await appendBatch();
    expect(state().loadedCount).toBe(120);
    await act(async () => {
      root?.unmount();
    });
    root = null;
    host?.remove();
    host = null;

    await mount({ total: 0, listKey: list });
    expect(state().loadedCount).toBe(0);

    await rerender({ total: TOTAL, listKey: list });
    expect(state().loadedCount).toBe(120);
  });

  it("clamps the loaded window when the list shrank under it", async () => {
    const shrinking = freshKey("shrink");

    await mount({ total: 500, listKey: shrinking });
    await appendBatch();
    await appendBatch();
    expect(state().loadedCount).toBe(180);

    await rerender({ total: 100, listKey: shrinking });
    expect(state().loadedCount).toBe(100);
    expect(state().hasMore).toBe(false);
  });

  it("grows the window until a keyboard selection is rendered", async () => {
    const list = freshKey("reveal");

    await mount({ total: 500, listKey: list, revealIndex: 0 });
    expect(state().loadedCount).toBe(DESKTOP_BATCH_SIZE);

    await rerender({ total: 500, listKey: list, revealIndex: 150 });
    expect(state().loadedCount).toBe(180);

    await rerender({ total: 500, listKey: list, revealIndex: 160 });
    expect(state().loadedCount).toBe(180);
  });

  it("does not override a restored depth with a selection present at mount", async () => {
    const list = freshKey("mount-reveal");

    await mount({ total: 500, listKey: list });
    await appendBatch();
    expect(state().loadedCount).toBe(120);
    await act(async () => {
      root?.unmount();
    });
    root = null;
    host?.remove();
    host = null;

    await mount({ total: 500, listKey: list, revealIndex: 300 });
    expect(state().loadedCount).toBe(120);
  });
});
