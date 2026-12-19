import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../../services/client";
import { makeTask } from "../../test/fixtures";
import type { TaskRecord } from "../../types";
import { TaskRetryButton } from "./TaskActions";

let root: Root | null = null;
let host: HTMLElement | null = null;

function stubRetry(retryTask: MuseClient["retryTask"]): void {
  configureClient({ retryTask } as unknown as MuseClient);
}

async function mount(
  task: TaskRecord,
  onNotify?: (message: string, kind: "success" | "error") => void,
): Promise<HTMLButtonElement | null> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<TaskRetryButton onNotify={onNotify} task={task} />);
  });
  return host.querySelector("button");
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

describe("TaskRetryButton", () => {
  it("creates a fresh task through the retry endpoint and reports success", async () => {
    const retryTask = vi.fn(async (id: number) => makeTask({ id: id + 100, retryOf: id }));
    const onNotify = vi.fn();
    stubRetry(retryTask);
    const button = await mount(
      makeTask({ id: 42, state: "finished", outcome: "failed" }),
      onNotify,
    );
    if (!button) throw new Error("failed task rendered no retry button");

    await act(async () => {
      button.click();
      await Promise.resolve();
    });

    expect(retryTask).toHaveBeenCalledWith(42);
    expect(onNotify).toHaveBeenCalledWith("已创建新的重试任务", "success");
  });

  it("disables the button while the retry request is pending", async () => {
    let resolve: (task: TaskRecord) => void = () => undefined;
    const pending = new Promise<TaskRecord>((done) => {
      resolve = done;
    });
    const retryTask = vi.fn(() => pending);
    stubRetry(retryTask);
    const button = await mount(
      makeTask({ id: 7, state: "finished", outcome: "partial" }),
    );
    if (!button) throw new Error("partial task rendered no retry button");

    act(() => {
      button.click();
    });
    expect(button.getAttribute("aria-disabled")).toBe("true");
    expect(button.textContent).toContain("创建中…");
    act(() => {
      button.click();
    });
    expect(retryTask).toHaveBeenCalledTimes(1);

    await act(async () => {
      resolve(makeTask({ id: 8 }));
      await pending;
    });
    expect(button.getAttribute("aria-disabled")).toBeNull();
    expect(button.textContent).toContain("重试");
  });

  it("hides the action when a finished task succeeded", async () => {
    stubRetry(vi.fn());
    const button = await mount(
      makeTask({ id: 9, state: "finished", outcome: "succeeded" }),
    );

    expect(button).toBeNull();
  });
});
