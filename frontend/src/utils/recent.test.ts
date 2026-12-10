import { describe, expect, it } from "vitest";

import { takeRecentWindow, type RecentPlayedItemGroup } from "./recent";

function groups(...sizes: number[]): RecentPlayedItemGroup<string>[] {
  return sizes.map((size, index) => ({
    key: index === 0 ? "1d" : index === 1 ? "3d" : "7d",
    label: `group ${index}`,
    videoCount: size,
    items: Array.from({ length: size }, (_, item) => `${index}:${item}`),
  }));
}

describe("takeRecentWindow", () => {
  it("spans the loaded window across date groups instead of paginating each group", () => {
    const visible = takeRecentWindow(groups(2, 4, 3), 5);

    expect(visible.map((group) => group.items.length)).toEqual([2, 3]);
    expect(visible[1].items).toEqual(["1:0", "1:1", "1:2"]);
  });

  it("shows the newest groups fully and drops groups past the window", () => {
    const visible = takeRecentWindow(groups(2, 4, 3), 6);

    expect(visible.map((group) => group.key)).toEqual(["1d", "3d"]);
    expect(visible[1].items).toHaveLength(4);
  });

  it("returns every group once the window covers the history", () => {
    const visible = takeRecentWindow(groups(2, 4, 3), 99);

    expect(visible).toHaveLength(3);
    expect(visible[2].videoCount).toBe(3);
  });

  it("renders no headings before the first batch is loaded", () => {
    expect(takeRecentWindow(groups(2, 4), 0)).toEqual([]);
  });
});
