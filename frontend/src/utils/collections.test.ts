import { describe, expect, it } from "vitest";

import {
  collectionTotals,
  groupVideos,
  itemCode,
  itemVideos,
  partLabel,
  videoKey,
} from "./collections";
import { makeVideo } from "../test/fixtures";

const part = (code: string, partValue: string, overrides = {}) =>
  makeVideo({ collectionCode: code, collectionPart: partValue, ...overrides });

describe("groupVideos", () => {
  it("folds a work's episodes into one collection at the first member's slot", () => {
    const items = groupVideos([
      makeVideo({ id: 1, fileName: "other.mp4" }),
      part("ABC-123", "2", { id: 2 }),
      part("ABC-123", "1", { id: 3 }),
      makeVideo({ id: 4, fileName: "third.mp4" }),
    ]);

    expect(items.map((item) => item.key)).toEqual([
      videoKey(1),
      "collection:ABC-123",
      videoKey(4),
    ]);
    const collection = items[1];
    expect(collection.kind).toBe("collection");
    if (collection.kind !== "collection") return;
    expect(collection.members.map((v) => v.id)).toEqual([3, 2]);
  });

  it("does not group videos without a work code", () => {
    const items = groupVideos([
      makeVideo({ id: 1, fileName: "abc-123-1.mp4" }),
      makeVideo({ id: 2, fileName: "abc-123-2.mp4" }),
    ]);
    expect(items.map((item) => item.kind)).toEqual(["video", "video"]);
  });

  it("keeps a single visible member as a plain video (filter matched one episode)", () => {
    const items = groupVideos([part("ABC-123", "2", { id: 7 })]);
    expect(items).toHaveLength(1);
    expect(items[0].kind).toBe("video");
    expect(items[0].key).toBe(videoKey(7));
  });

  it("puts the bare copy first, then parts, then copies of the same part side by side", () => {
    const items = groupVideos([
      part("XYZ-777", "2", { id: 2 }),
      part("XYZ-777", "", { id: 5 }),
      part("XYZ-777", "1", { id: 1 }),
      part("XYZ-777", "2", { id: 9 }),
    ]);
    const collection = items[0];
    expect(collection.kind).toBe("collection");
    if (collection.kind !== "collection") return;
    expect(collection.members.map((v) => v.id)).toEqual([5, 1, 2, 9]);
  });

  it("orders numeric parts numerically and letter parts alphabetically", () => {
    const items = groupVideos([
      part("ABC-123", "10", { id: 10 }),
      part("ABC-123", "2", { id: 2 }),
      part("ABC-123", "A", { id: 20 }),
      part("ABC-123", "B", { id: 21 }),
    ]);
    const collection = items[0];
    if (collection.kind !== "collection") throw new Error("expected a collection");
    expect(collection.members.map((v) => v.collectionPart)).toEqual(["2", "10", "A", "B"]);
  });
});

describe("collection helpers", () => {
  it("labels a bare copy as the whole work", () => {
    expect(partLabel("")).toBe("全集");
    expect(partLabel("2")).toBe("第 2 集");
    expect(partLabel("A")).toBe("第 A 集");
  });

  it("exposes the item's code and files", () => {
    const items = groupVideos([part("ABC-123", "1", { id: 1 }), part("ABC-123", "2", { id: 2 })]);
    expect(itemCode(items[0])).toBe("ABC-123");
    expect(itemVideos(items[0]).map((v) => v.id)).toEqual([1, 2]);
  });

  it("sums count, duration and size", () => {
    const totals = collectionTotals([
      makeVideo({ durationMs: 1000, fileSize: 10 }),
      makeVideo({ durationMs: 2000, fileSize: 20 }),
    ]);
    expect(totals).toEqual({ count: 2, durationMs: 3000, fileSize: 30 });
  });
});
