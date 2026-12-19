import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../../services/client";
import { makeTask } from "../../test/fixtures";
import type { TaskCenterItem, TaskRecord } from "../../types";
import { TaskRow } from "./TaskCenterParts";

let root: Root | null = null;
let host: HTMLElement | null = null;

function stubRetry(retryTask: MuseClient["retryTask"]): void {
  configureClient({ retryTask } as unknown as MuseClient);
}

async function mount(
  item: TaskCenterItem,
  onSelect: (taskId: number) => void,
  onNotify?: (message: string, kind: "success" | "error") => void,
): Promise<HTMLElement> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<TaskRow item={item} onNotify={onNotify} onSelect={onSelect} />);
  });
  return host;
}

function retryButton(container: HTMLElement): HTMLButtonElement {
  const button = Array.from(container.querySelectorAll("button")).find(
    (candidate) => candidate.textContent?.trim() === "重试",
  );
  if (!button) throw new Error("row rendered no retry button");
  return button;
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

afterEach(async () => {
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
});

describe("TaskRow retry action", () => {
  it("retries a failed task without selecting the row or showing misleading progress", async () => {
    const retryTask = vi.fn(async (id: number) => makeTask({ id: id + 100, retryOf: id }));
    const onSelect = vi.fn();
    const onNotify = vi.fn();
    stubRetry(retryTask);
    const task = makeTask({
      id: 11,
      state: "finished",
      outcome: "failed",
      progress: { done: 0, total: 0, failed: 0 },
    });
    const container = await mount({ task }, onSelect, onNotify);

    expect(container.textContent).not.toContain("未开始");
    await act(async () => {
      retryButton(container).click();
      await Promise.resolve();
    });

    expect(retryTask).toHaveBeenCalledWith(11);
    expect(onSelect).not.toHaveBeenCalled();
    expect(onNotify).toHaveBeenCalledWith("已创建新的重试任务", "success");
  });

  it("keeps partial progress visible alongside the retry action", async () => {
    stubRetry(vi.fn());
    const task: TaskRecord = makeTask({
      id: 12,
      state: "finished",
      outcome: "partial",
      progress: { done: 2, total: 5, failed: 1, unit: "位" },
    });
    const container = await mount({ task }, vi.fn());

    expect(container.textContent).toContain("2 / 5 位");
    expect(retryButton(container)).toBeTruthy();
  });
});
