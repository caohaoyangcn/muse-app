import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { LoopingClip } from "./clip";

let root: Root | null = null;
let host: HTMLElement | null = null;
let play: ReturnType<typeof vi.fn<() => Promise<void>>>;
let pause: ReturnType<typeof vi.fn<() => void>>;

function render(active: boolean, extra: { showPlayButton?: boolean; onBlockedChange?: (blocked: boolean) => void } = {}) {
  act(() => {
    root?.render(
      <LoopingClip
        active={active}
        src="/previews/pv-1.mp4?v=1"
        label="预览"
        showPlayButton={extra.showPlayButton ?? true}
        onBlockedChange={extra.onBlockedChange}
      />,
    );
  });
}

async function flush(): Promise<void> {
  await act(async () => {
    for (let i = 0; i < 3; i += 1) await Promise.resolve();
  });
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

beforeEach(() => {
  play = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
  pause = vi.fn<() => void>();
  vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(play);
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(pause);
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
});

afterEach(() => {
  act(() => root?.unmount());
  root = null;
  host?.remove();
  host = null;
  vi.restoreAllMocks();
});

describe("LoopingClip", () => {
  it("pauses and rewinds while inactive, and plays only once active", () => {
    render(false);
    expect(play).not.toHaveBeenCalled();
    expect(pause).toHaveBeenCalled();

    render(true);
    expect(play).toHaveBeenCalledTimes(1);

    const video = host?.querySelector("video");
    if (!video) throw new Error("LoopingClip rendered no video");
    video.currentTime = 4;
    render(false);
    expect(pause).toHaveBeenCalled();
    expect(video.currentTime).toBe(0);
  });

  it("reports a rejected autoplay without showing playback controls when disabled", async () => {
    play.mockRejectedValueOnce(new Error("blocked"));
    const blocked = vi.fn();
    render(true, { onBlockedChange: blocked, showPlayButton: false });
    await flush();

    expect(blocked).toHaveBeenCalledWith(true);
    expect(host?.querySelector('[aria-label="播放片段"]')).toBeNull();
  });
});
