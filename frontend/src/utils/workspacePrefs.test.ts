import { beforeEach, describe, expect, it } from "vitest";

import {
  clampWorkspaceRailWidth,
  readWorkspaceOrientation,
  readWorkspaceRailWidth,
  WORKSPACE_RAIL_WIDTH,
  writeWorkspaceOrientation,
  writeWorkspaceRailWidth,
} from "./workspacePrefs";

beforeEach(() => {
  localStorage.clear();
});

describe("workspace preferences", () => {
  it("defaults to the existing horizontal strip and 280px rail", () => {
    expect(readWorkspaceOrientation()).toBe("horizontal");
    expect(readWorkspaceRailWidth()).toBe(WORKSPACE_RAIL_WIDTH.defaultValue);
  });

  it("round-trips the user's orientation and rail width", () => {
    writeWorkspaceOrientation("vertical");
    writeWorkspaceRailWidth(350);

    expect(readWorkspaceOrientation()).toBe("vertical");
    expect(readWorkspaceRailWidth()).toBe(350);
  });

  it("clamps hand-edited rail widths to the draggable range", () => {
    expect(clampWorkspaceRailWidth(120)).toBe(WORKSPACE_RAIL_WIDTH.min);
    expect(clampWorkspaceRailWidth(900)).toBe(WORKSPACE_RAIL_WIDTH.max);
    expect(clampWorkspaceRailWidth(Number.NaN)).toBe(WORKSPACE_RAIL_WIDTH.defaultValue);
    expect(clampWorkspaceRailWidth(327.6)).toBe(328);
  });

  it("ignores unknown stored values instead of breaking the layout", () => {
    localStorage.setItem("muse.workspaceTabs.orientation", "diagonal");
    localStorage.setItem("muse.workspaceTabs.railWidth", "wide");

    expect(readWorkspaceOrientation()).toBe("horizontal");
    expect(readWorkspaceRailWidth()).toBe(WORKSPACE_RAIL_WIDTH.defaultValue);
  });
});
