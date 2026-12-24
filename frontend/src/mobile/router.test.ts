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

describe("watch later route", () => {
  it("round-trips the watch later queue through the URL", () => {
    const route = parseRoute("/watch-later");
    expect(route).toEqual({ kind: "tab", tab: "watchLater" });
    expect(routeHref(route)).toBe("/watch-later");
  });
});
