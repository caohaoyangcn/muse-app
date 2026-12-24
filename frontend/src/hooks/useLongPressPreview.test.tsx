import { act } from "react";
import type { PointerEvent as ReactPointerEvent } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../services/client";
import { makePreviewState } from "../test/fixtures";
import type { PreviewState } from "../types";
import {
  PRESS_CLICK_SUPPRESS_MS,
  PRESS_RING_DELAY_MS,
  PRESS_TRIGGER_MS,
  useLongPressPreview,
  type LongPressPreview,
} from "./useLongPressPreview";

let latest: LongPressPreview | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;
let ensureVideoPreview: ReturnType<typeof vi.fn<(videoId: number) => Promise<PreviewState>>>;

function state(): LongPressPreview {
  if (!latest) throw new Error("the long-press preview hook has not rendered yet");
  return latest;
}

function Probe({
  videoId = 1,
  eligible = true,
  enabled = true,
}: {
  videoId?: number;
  eligible?: boolean;
  enabled?: boolean;
}) {
  latest = useLongPressPreview(videoId, eligible, enabled);
  return null;
}

async function mount(props: { videoId?: number; eligible?: boolean; enabled?: boolean } = {}) {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<Probe {...props} />);
  });
}

async function flush(times = 4): Promise<void> {
  await act(async () => {
    for (let i = 0; i < times; i += 1) await Promise.resolve();
  });
}

async function advance(ms: number): Promise<void> {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

function pointerDown(target: Element | null = null, x = 100, y = 100): void {
  act(() => {
    state().onPointerDown({
      button: 0,
      pointerId: 1,
      clientX: x,
      clientY: y,
      isPrimary: true,
      target,
    } as unknown as ReactPointerEvent<HTMLElement>);
  });
}

function windowPointer(type: "pointermove" | "pointerup" | "pointercancel", x = 100, y = 100): void {
  const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: y });
  Object.defineProperty(event, "pointerId", { value: 1 });
  act(() => {
    window.dispatchEvent(event);
  });
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

beforeEach(() => {
  vi.useFakeTimers();
  ensureVideoPreview = vi.fn<(videoId: number) => Promise<PreviewState>>();
  ensureVideoPreview.mockResolvedValue(
    makePreviewState({ mediaPath: "previews/pv-1.mp4", updatedAt: 9 }),
  );
  configureClient({ ensureVideoPreview } as unknown as MuseClient);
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

describe("useLongPressPreview", () => {
  it("shows the ring at 120ms and triggers the preview at 400ms", async () => {
    await mount();

    pointerDown();
    expect(state().ringVisible).toBe(false);
    await advance(PRESS_RING_DELAY_MS - 1);
    expect(state().ringVisible).toBe(false);

    await advance(1);
    expect(state().ringVisible).toBe(true);
    expect(ensureVideoPreview).not.toHaveBeenCalled();

    await advance(PRESS_TRIGGER_MS - PRESS_RING_DELAY_MS - 1);
    expect(state().ringVisible).toBe(true);
    expect(ensureVideoPreview).not.toHaveBeenCalled();

    await advance(1);
    await flush();
    expect(state().ringVisible).toBe(false);
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);
    expect(state().phase).toBe("ready");
  });

  it("cancels a short press and leaves the click untouched", async () => {
    await mount();

    pointerDown();
    await advance(PRESS_RING_DELAY_MS + 100);
    expect(state().ringVisible).toBe(true);

    windowPointer("pointerup");
    expect(state().ringVisible).toBe(false);
    await advance(PRESS_TRIGGER_MS);
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().consumeClickSuppression()).toBe(false);
  });

  it("stops playback and swallows the click when released after the trigger", async () => {
    await mount();

    pointerDown();
    await advance(PRESS_TRIGGER_MS);
    await flush();
    expect(state().phase).toBe("ready");
    expect(state().mediaURL).toBe("/previews/pv-1.mp4?v=9");

    windowPointer("pointerup");
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();
    expect(state().consumeClickSuppression()).toBe(true);
    expect(state().consumeClickSuppression()).toBe(false);

    await advance(PRESS_CLICK_SUPPRESS_MS + 1);
  });

  it("cancels when the finger moves more than 8px", async () => {
    await mount();

    pointerDown(null, 100, 100);
    await advance(PRESS_RING_DELAY_MS);
    expect(state().ringVisible).toBe(true);

    windowPointer("pointermove", 109, 100);
    expect(state().ringVisible).toBe(false);
    await advance(PRESS_TRIGGER_MS);
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().consumeClickSuppression()).toBe(false);
  });

  it("suppresses the click after holding an unavailable card but shows no ring or request", async () => {
    await mount({ eligible: false });

    pointerDown();
    await advance(PRESS_RING_DELAY_MS);
    expect(state().ringVisible).toBe(false);
    await advance(PRESS_TRIGGER_MS);
    await flush();

    expect(state().ringVisible).toBe(false);
    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().phase).toBe("idle");

    windowPointer("pointerup");
    expect(state().consumeClickSuppression()).toBe(true);
  });

  it("does not preview when reduced motion disables the gesture", async () => {
    await mount({ enabled: false });

    pointerDown();
    await advance(PRESS_TRIGGER_MS);
    await flush();

    expect(state().ringVisible).toBe(false);
    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().phase).toBe("idle");
  });

  it("ignores presses inside the more menu", async () => {
    await mount();
    const menu = document.createElement("button");
    menu.setAttribute("data-preview-ignore", "");
    document.body.appendChild(menu);

    pointerDown(menu);
    await advance(PRESS_TRIGGER_MS);
    await flush();

    expect(state().ringVisible).toBe(false);
    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().consumeClickSuppression()).toBe(false);
    menu.remove();
  });
});
