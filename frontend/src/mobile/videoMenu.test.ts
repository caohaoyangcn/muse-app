import { describe, expect, it, vi } from "vitest";

import { makeVideo } from "../test/fixtures";
import { videoMenuItems, type VideoMenuActions } from "./videoMenu";

function menuActions(): VideoMenuActions {
  return {
    onPlay: vi.fn(),
    onChoosePlayer: vi.fn(),
    onDetails: vi.fn(),
    onAddToPlaylist: vi.fn(),
    onToggleWatchLater: vi.fn(),
    onLike: vi.fn(),
    onEdit: vi.fn(),
    onRemove: vi.fn(),
  };
}

describe("videoMenuItems playlist action", () => {
  it("offers 加入片单… from the card menu", () => {
    const video = makeVideo({ watchLaterAt: 0 });
    const actions = menuActions();
    const item = videoMenuItems(video, actions).find(
      (entry) => "label" in entry && entry.label === "加入片单…",
    );

    expect(item).toBeDefined();
    if (item && "onClick" in item) item.onClick?.({} as never);
    expect(actions.onAddToPlaylist).toHaveBeenCalledWith(video);
  });

  it("no longer has a separate watch-later toggle item", () => {
    const video = makeVideo({ watchLaterAt: 100 });
    const labels = videoMenuItems(video, menuActions())
      .filter((entry) => "label" in entry)
      .map((entry) => ("label" in entry ? entry.label : ""));

    expect(labels).not.toContain("移出稍后再看");
    expect(labels).not.toContain("加入稍后再看");
  });
});
