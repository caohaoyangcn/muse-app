import { describe, expect, it } from "vitest";

import { parseRoute, routeHref } from "./router";

describe("task detail route", () => {
  it("round-trips a task id through the URL", () => {
    const route = parseRoute("/tasks/42");
    expect(route).toEqual({ kind: "task", taskId: 42 });
    expect(routeHref(route)).toBe("/tasks/42");
  });

  it("falls back to the library for an invalid task id", () => {
    expect(parseRoute("/tasks/0")).toEqual({ kind: "tab", tab: "library" });
    expect(parseRoute("/tasks/nope")).toEqual({ kind: "tab", tab: "library" });
  });
});

describe("playlist routes", () => {
  it("opens the pinned watch later playlist from the old watch-later URL", () => {
    expect(parseRoute("/watch-later")).toEqual({ kind: "playlist", playlistId: 0 });
  });

  it("round-trips a playlist id through the URL", () => {
    const route = parseRoute("/playlists/12");
    expect(route).toEqual({ kind: "playlist", playlistId: 12 });
    expect(routeHref(route)).toBe("/playlists/12");
  });

  it("routes the merged playlists tab", () => {
    const route = parseRoute("/playlists");
    expect(route).toEqual({ kind: "tab", tab: "playlists" });
    expect(routeHref(route)).toBe("/playlists");
  });
});
