import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../services/client";
import { makePreviewState, makeVideo } from "../test/fixtures";
import type { PreviewState } from "../types";
import CollectionPanel from "./CollectionPanel";
import { HOVER_INTENT_MS } from "./useHoverPreview";

let root: Root | null = null;
let host: HTMLElement | null = null;
let ensureVideoPreview: ReturnType<typeof vi.fn<(videoId: number) => Promise<PreviewState>>>;
let play: ReturnType<typeof vi.fn<() => Promise<void>>>;
let pause: ReturnType<typeof vi.fn<() => void>>;

const ITEM = {
  kind: "collection" as const,
  key: "collection:ABC-123",
  code: "ABC-123",
  members: [
    makeVideo({
      id: 101,
      title: "第一集",
      collectionCode: "ABC-123",
      collectionPart: "1",
      thumbnailPath: "thumbs/101.jpg",
    }),
    makeVideo({
      id: 102,
      title: "第二集",
      collectionCode: "ABC-123",
      collectionPart: "2",
      thumbnailPath: "thumbs/102.jpg",
    }),
  ],
};

function mountPanel(members = ITEM.members): void {
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  act(() => {
    root?.render(
      <CollectionPanel
        anchor={{ left: 100, top: 100, bottom: 200 }}
        item={{ ...ITEM, members }}
        onClose={() => {}}
        onContextMenu={() => {}}
        onOpen={() => {}}
        onPlay={() => {}}
        onToggleWatchLater={() => {}}
        scrim={{ left: 0, top: 0, width: 1200, height: 800 }}
      />,
    );
  });
}

function memberCard(videoId: number): Element {
  const card = host?.querySelector(`[data-video-id="${videoId}"]`);
  if (!card) throw new Error(`collection member ${videoId} rendered no card`);
  return card;
}

function hover(card: Element): void {
  act(() => {
    card.dispatchEvent(new MouseEvent("mouseover", { bubbles: true, relatedTarget: document.body }));
  });
}

function leave(card: Element): void {
  act(() => {
    card.dispatchEvent(new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }));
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
  localStorage.clear();
  ensureVideoPreview = vi.fn<(videoId: number) => Promise<PreviewState>>();
  configureClient({ ensureVideoPreview } as unknown as MuseClient);
  play = vi.fn<() => Promise<void>>().mockResolvedValue(undefined);
  pause = vi.fn<() => void>();
  vi.spyOn(HTMLMediaElement.prototype, "play").mockImplementation(play);
  vi.spyOn(HTMLMediaElement.prototype, "pause").mockImplementation(pause);
});

afterEach(async () => {
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe("CollectionPanel member previews", () => {
  it("plays a cached preview when a collection member is hovered", async () => {
    ensureVideoPreview.mockResolvedValue(
      makePreviewState({ mediaPath: "previews/pv-101.mp4", updatedAt: 7 }),
    );
    mountPanel();

    hover(memberCard(101));
    await advance(HOVER_INTENT_MS);
    await flush();

    expect(ensureVideoPreview).toHaveBeenCalledWith(101);
    const video = host?.querySelector("video");
    expect(video?.getAttribute("src")).toBe("/previews/pv-101.mp4?v=7");
  });

  it("shows generation feedback while a collection member's preview is pending", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState({ status: "pending", mediaPath: "" }));
    mountPanel();

    hover(memberCard(102));
    await advance(HOVER_INTENT_MS);
    await flush();

    expect(ensureVideoPreview).toHaveBeenCalledWith(102);
    expect(host?.textContent).toContain("正在生成预览…");
    expect(host?.querySelector("video")).toBeNull();
  });

  it("stops the preview when the pointer leaves a collection member", async () => {
    ensureVideoPreview.mockResolvedValue(makePreviewState());
    mountPanel();

    const card = memberCard(101);
    hover(card);
    await advance(HOVER_INTENT_MS);
    await flush();
    expect(host?.querySelector("video")).not.toBeNull();

    leave(card);
    expect(host?.querySelector("video")).toBeNull();
  });

  it("does not request previews for a missing collection member", async () => {
    mountPanel([makeVideo({ id: 103, title: "缺失的一集", status: "missing" })]);

    hover(memberCard(103));
    await advance(HOVER_INTENT_MS * 2);
    await flush();

    expect(ensureVideoPreview).not.toHaveBeenCalled();
    expect(host?.querySelector("video")).toBeNull();
  });
});
