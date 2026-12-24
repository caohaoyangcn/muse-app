import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../services/client";
import { makePreviewState } from "../test/fixtures";
import type { PreviewState } from "../types";
import {
  PREVIEW_POLL_MS,
  PREVIEW_POLL_TIMEOUT_MS,
  usePreviewRequest,
  type PreviewRequest,
} from "./usePreviewRequest";

let latest: PreviewRequest | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;
let ensureVideoPreview: ReturnType<typeof vi.fn<(videoId: number) => Promise<PreviewState>>>;

function state(): PreviewRequest {
  if (!latest) throw new Error("the preview request hook has not rendered yet");
  return latest;
}

function Probe({ videoId, eligible = true }: { videoId: number; eligible?: boolean }) {
  latest = usePreviewRequest(videoId, eligible);
  return null;
}

async function mount(videoId: number, eligible = true): Promise<void> {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<Probe eligible={eligible} videoId={videoId} />);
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

function activate(): void {
  act(() => {
    state().activate();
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

describe("usePreviewRequest", () => {
  it("shows a cached preview as soon as the backend reports ready", async () => {
    ensureVideoPreview.mockResolvedValue(
      makePreviewState({ mediaPath: "previews/pv-1.mp4", updatedAt: 123 }),
    );
    await mount(1);

    activate();
    await flush();

    expect(state().phase).toBe("ready");
    expect(state().mediaURL).toBe("/previews/pv-1.mp4?v=123");
  });

  it("polls a pending preview every 400ms until it becomes ready", async () => {
    ensureVideoPreview
      .mockResolvedValueOnce(makePreviewState({ status: "pending", mediaPath: "" }))
      .mockResolvedValueOnce(makePreviewState({ status: "pending", mediaPath: "" }))
      .mockResolvedValueOnce(
        makePreviewState({ mediaPath: "previews/pv-1.mp4", updatedAt: 456 }),
      );
    await mount(1);

    activate();
    await flush();
    expect(state().phase).toBe("loading");
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);

    await advance(PREVIEW_POLL_MS - 1);
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);

    await advance(1);
    await flush();
    expect(ensureVideoPreview).toHaveBeenCalledTimes(2);
    expect(state().phase).toBe("loading");

    await advance(PREVIEW_POLL_MS);
    await flush();
    expect(ensureVideoPreview).toHaveBeenCalledTimes(3);
    expect(state().phase).toBe("ready");
    expect(state().mediaURL).toBe("/previews/pv-1.mp4?v=456");
  });

  it("falls back to the cover silently when the preview is unavailable or errors", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState({ status: "unavailable" }));
    await mount(1);
    activate();
    await flush();
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();

    ensureVideoPreview.mockRejectedValue(new Error("network down"));
    activate();
    await flush();
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();
  });

  it("stops waiting at 25 seconds when generation never finishes", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState({ status: "pending", mediaPath: "" }));
    await mount(1);

    activate();
    await flush();
    expect(state().phase).toBe("loading");

    await advance(PREVIEW_POLL_TIMEOUT_MS);
    await flush();
    expect(state().phase).toBe("idle");

    const calls = ensureVideoPreview.mock.calls.length;
    await advance(PREVIEW_POLL_MS * 2);
    expect(ensureVideoPreview).toHaveBeenCalledTimes(calls);
  });

  it("ignores an in-flight response after the pointer leaves", async () => {
    let resolve!: (value: PreviewState) => void;
    ensureVideoPreview.mockReturnValue(
      new Promise<PreviewState>((done) => {
        resolve = done;
      }),
    );
    await mount(1);

    activate();
    expect(state().phase).toBe("loading");

    act(() => {
      state().stop();
    });
    expect(state().phase).toBe("idle");

    await act(async () => {
      resolve(makePreviewState({ mediaPath: "previews/pv-1.mp4" }));
      await Promise.resolve();
    });
    await flush();
    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();

    await advance(PREVIEW_POLL_MS * 2);
    expect(ensureVideoPreview).toHaveBeenCalledTimes(1);
  });

  it("keeps only one card previewing at a time", async () => {
    ensureVideoPreview.mockImplementation(async (videoId) =>
      makePreviewState({ mediaPath: `previews/pv-${videoId}.mp4`, updatedAt: videoId }),
    );
    const otherHost = document.createElement("div");
    document.body.appendChild(otherHost);
    const otherRoot = createRoot(otherHost);
    let second: PreviewRequest | null = null;
    function secondState(): PreviewRequest {
      if (!second) throw new Error("the second preview request has not rendered yet");
      return second;
    }
    function SecondProbe() {
      second = usePreviewRequest(2, true);
      return null;
    }

    await mount(1);
    activate();
    await flush();
    expect(state().phase).toBe("ready");

    await act(async () => {
      otherRoot.render(<SecondProbe />);
    });
    act(() => {
      secondState().activate();
    });
    await flush();

    expect(state().phase).toBe("idle");
    expect(state().mediaURL).toBeNull();
    expect(secondState().phase).toBe("ready");

    await act(async () => {
      otherRoot.unmount();
    });
    otherHost.remove();
  });

  it("does not request previews for an ineligible video", async () => {
    await mount(1, false);

    activate();
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(state().phase).toBe("idle");
  });
});
