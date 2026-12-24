import { beforeEach, describe, expect, it } from "vitest";

import {
  applyGridZoom,
  DEFAULT_GRID_ZOOM,
  GRID_CARD_BASE_WIDTH,
  GRID_GAP_BASE,
  GRID_ZOOM_LEVELS,
  readGridZoom,
  stepGridZoom,
  writeGridZoom,
} from "./gridZoom";

beforeEach(() => {
  localStorage.clear();
  document.documentElement.style.removeProperty("--grid-card-width");
  document.documentElement.style.removeProperty("--grid-gap");
});

describe("grid zoom", () => {
  it("defaults to 100% when no preference is stored", () => {
    expect(readGridZoom()).toBe(DEFAULT_GRID_ZOOM);
  });

  it("round-trips every supported zoom level", () => {
    for (const level of GRID_ZOOM_LEVELS) {
      writeGridZoom(level);
      expect(readGridZoom()).toBe(level);
    }
  });

  it("ignores malformed stored values", () => {
    localStorage.setItem("muse.gridZoom", "huge");
    expect(readGridZoom()).toBe(DEFAULT_GRID_ZOOM);

    localStorage.setItem("muse.gridZoom", "1.33");
    expect(readGridZoom()).toBe(DEFAULT_GRID_ZOOM);
  });

  it("steps through levels and stops at both ends", () => {
    let level = GRID_ZOOM_LEVELS[GRID_ZOOM_LEVELS.length - 1];
    expect(stepGridZoom(level, 1)).toBe(level);

    level = GRID_ZOOM_LEVELS[0];
    expect(stepGridZoom(level, -1)).toBe(level);

    expect(stepGridZoom(1, 1)).toBe(1.1);
    expect(stepGridZoom(1, -1)).toBe(0.9);
  });

  it("publishes the scaled card width and gap for CSS", () => {
    applyGridZoom(1.25);

    expect(document.documentElement.style.getPropertyValue("--grid-card-width")).toBe(
      `${Math.round(GRID_CARD_BASE_WIDTH * 1.25)}px`,
    );
    expect(document.documentElement.style.getPropertyValue("--grid-gap")).toBe(
      `${Math.round(GRID_GAP_BASE * 1.25)}px`,
    );
  });
});
