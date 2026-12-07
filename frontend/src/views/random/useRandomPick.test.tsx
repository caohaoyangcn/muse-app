import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it } from "vitest";

import type { Video } from "../../types";
import { useRandomPick } from "./useRandomPick";

let latest: ReturnType<typeof useRandomPick<Video>> | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;

function state(): ReturnType<typeof useRandomPick<Video>> {
  if (!latest) throw new Error("the hook has not rendered yet");
  return latest;
}

function video(id: number): Video {
  return { id } as Video;
}

function Probe({ pool }: { pool: Video[] }) {
  latest = useRandomPick(pool);
  return null;
}

async function mount(pool: Video[]): Promise<void> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<Probe pool={pool} />);
  });
}

async function rerender(pool: Video[]): Promise<void> {
  await act(async () => {
    root?.render(<Probe pool={pool} />);
  });
}

function draw(): Video | null {
  let picked: Video | null = null;
  act(() => {
    picked = state().draw();
  });
  return picked;
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

afterEach(async () => {
  latest = null;
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
});

describe("useRandomPick", () => {
  it("空池抽不出东西", async () => {
    await mount([]);

    expect(draw()).toBeNull();
    expect(state().current).toBeNull();
    expect(state().remaining).toBe(0);
  });

  it("单元素池每次都能抽到它", async () => {
    await mount([video(7)]);

    expect(draw()?.id).toBe(7);
    expect(state().current?.id).toBe(7);
    expect(state().remaining).toBe(0);

    expect(draw()?.id).toBe(7);
    expect(state().remaining).toBe(0);
  });

  it("同一轮内不重复，抽完自动重开", async () => {
    await mount([video(1), video(2), video(3)]);
    const seen = new Set<number>();

    for (let i = 0; i < 3; i++) {
      const picked = draw();
      expect(picked).not.toBeNull();
      seen.add(picked!.id);
    }

    expect([...seen].sort()).toEqual([1, 2, 3]);
    expect(state().remaining).toBe(0);

    expect([1, 2, 3]).toContain(draw()?.id);
    expect(state().remaining).toBe(2);
  });

  it("换池后清空本轮和当前结果", async () => {
    await mount([video(1), video(2), video(3)]);
    draw();
    draw();
    expect(state().remaining).toBe(1);

    await rerender([video(1), video(2), video(3), video(4)]);

    expect(state().current).toBeNull();
    expect(state().remaining).toBe(4);
    expect([1, 2, 3, 4]).toContain(draw()?.id);
  });

  it("只改排序不算换池", async () => {
    await mount([video(1), video(2), video(3)]);
    draw();
    const current = state().current?.id;
    expect(state().remaining).toBe(2);

    await rerender([video(3), video(2), video(1)]);

    expect(state().current?.id).toBe(current);
    expect(state().remaining).toBe(2);
  });
});
