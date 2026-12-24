import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../services/client";
import { makePreviewState } from "../test/fixtures";
import type { PreviewState } from "../types";
import { HOVER_INTENT_MS, useHoverPreview, type HoverPreview } from "./useHoverPreview";

let latest: HoverPreview | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;
let ensureVideoPreview: ReturnType<typeof vi.fn<(videoId: number) => Promise<PreviewState>>>;

function state(): HoverPreview {
  if (!latest) throw new Error("the hover preview hook has not rendered yet");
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
  latest = useHoverPreview(videoId, eligible, enabled);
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

async function rerender(props: { videoId?: number; eligible?: boolean; enabled?: boolean }) {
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

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

beforeEach(() => {
  vi.useFakeTimers();
  ensureVideoPreview = vi.fn<(videoId: number) => Promise<PreviewState>>();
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

describe("useHoverPreview", () => {
  it("waits 250ms of hover intent before requesting the preview", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState({ status: "pending", mediaPath: "" }));
    await mount();

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS - 1);
    expect(ensureVideoPreview).not.toHaveBeenCalled();

    await advance(1);
    await flush();
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);
    expect(state().phase).toBe("loading");
  });

  it("cancels the request when the pointer leaves before the delay", async () => {
    await mount();

    act(() => state().onMouseEnter());
    await advance(100);
    act(() => state().onMouseLeave());
    await advance(500);
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().phase).toBe("idle");
  });

  it("stops playback immediately on leave and re-requests on the next hover", async () => {
    ensureVideoPreview.mockResolvedValue(
      makePreviewState({ mediaPath: "previews/pv-1.mp4", updatedAt: 7 }),
    );
    await mount();

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS);
    await flush();
    expect(state().phase).toBe("ready");
    expect(state().mediaURL).toBe("/previews/pv-1.mp4?v=7");

    act(() => state().onMouseLeave());
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS);
    await flush();
    expect(ensureVideoPreview).toHaveBeenCalledTimes(2);
    expect(state().phase).toBe("ready");
  });

  it("stops an active preview when the setting or reduced-motion gate turns off", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState());
    await mount({ enabled: true });

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS);
    await flush();
    expect(state().phase).toBe("ready");

    await rerender({ enabled: false });
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS * 2);
    await flush();
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);
  });

  it("never requests previews for ineligible cards", async () => {
    await mount({ eligible: false });

    act(() => state().onMouseEnter());
    await advance(HOVER_INTENT_MS * 2);
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().phase).toBe("idle");
  });
});
