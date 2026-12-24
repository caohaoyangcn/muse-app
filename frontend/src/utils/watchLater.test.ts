import { describe, expect, it } from "vitest";

import { makeVideo } from "../test/fixtures";
import { watchLaterVideos } from "./watchLater";

describe("watchLaterVideos", () => {
  it("keeps only videos added to 稍后再看", () => {
    const queue = watchLaterVideos([
      makeVideo({ id: 1, watchLaterAt: 0 }),
      makeVideo({ id: 2, watchLaterAt: 100 }),
      makeVideo({ id: 3, watchLaterAt: 0 }),
    ]);

    expect(queue.map((video) => video.id)).toEqual([2]);
  });

  it("puts the newest addition first without moving the source list", () => {
    const source = [
      makeVideo({ id: 1, watchLaterAt: 100 }),
      makeVideo({ id: 2, watchLaterAt: 300 }),
      makeVideo({ id: 3, watchLaterAt: 200 }),
    ];

    expect(watchLaterVideos(source).map((video) => video.id)).toEqual([2, 3, 1]);
    expect(source.map((video) => video.id)).toEqual([1, 2, 3]);
  });
});
