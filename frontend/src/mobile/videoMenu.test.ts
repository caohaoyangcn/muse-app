import { describe, expect, it, vi } from "vitest";

import { makeVideo } from "../test/fixtures";
import { videoMenuItems, type VideoMenuActions } from "./videoMenu";

function menuActions(): VideoMenuActions {
  return {
    onPlay: vi.fn(),
    onChoosePlayer: vi.fn(),
    onDetails: vi.fn(),
    onToggleWatchLater: vi.fn(),
    onLike: vi.fn(),
    onEdit: vi.fn(),
    onRemove: vi.fn(),
  };
}

function watchLaterItem(video: ReturnType<typeof makeVideo>, actions: VideoMenuActions) {
  const label = video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看";
  return videoMenuItems(video, actions).find(
    (item) => "label" in item && item.label === label,
  );
}

describe("videoMenuItems watch later action", () => {
  it("offers to add a video that is not queued", () => {
    const video = makeVideo({ watchLaterAt: 0 });
    const actions = menuActions();
    const item = watchLaterItem(video, actions);

    expect(item).toBeDefined();
    if (item && "onClick" in item) item.onClick?.({} as never);
    expect(actions.onToggleWatchLater).toHaveBeenCalledWith(video);
  });

  it("offers to remove a video that is already queued", () => {
    const video = makeVideo({ watchLaterAt: 100 });
    const actions = menuActions();
    const item = watchLaterItem(video, actions);

    expect(item).toBeDefined();
    if (item && "onClick" in item) item.onClick?.({} as never);
    expect(actions.onToggleWatchLater).toHaveBeenCalledWith(video);
  });
});
