import type { WorkspaceTabsOrientation } from "../types";

// Desktop workspace-tab preferences. They are per-device UI choices with no
// LAN meaning, so localStorage is the right store: a blocked or full store
// falls back to the horizontal layout instead of breaking the shell.

const ORIENTATION_STORAGE = "muse.workspaceTabs.orientation";
const RAIL_WIDTH_STORAGE = "muse.workspaceTabs.railWidth";

export const WORKSPACE_RAIL_WIDTH = {
  min: 220,
  max: 420,
  defaultValue: 280,
} as const;

// The compact vertical layout fits four cards at the default 1440px window
// while still leaving enough room for the tab labels. Horizontal mode keeps
// VideoGrid's existing 262px minimum.
export const VERTICAL_GRID_MIN_CARD_WIDTH = 226;

/** Round and clamp a rail width; malformed input falls back to 280. */
export function clampWorkspaceRailWidth(width: number): number {
  if (!Number.isFinite(width)) return WORKSPACE_RAIL_WIDTH.defaultValue;
  return Math.min(
    WORKSPACE_RAIL_WIDTH.max,
    Math.max(WORKSPACE_RAIL_WIDTH.min, Math.round(width)),
  );
}

export function readWorkspaceOrientation(): WorkspaceTabsOrientation {
  try {
    const raw = localStorage.getItem(ORIENTATION_STORAGE);
    return raw === "vertical" || raw === "horizontal" ? raw : "horizontal";
  } catch {
    return "horizontal";
  }
}

export function writeWorkspaceOrientation(value: WorkspaceTabsOrientation): void {
  try {
    localStorage.setItem(ORIENTATION_STORAGE, value);
  } catch {
    /* storage unavailable; the choice just won't persist */
  }
}

export function readWorkspaceRailWidth(): number {
  try {
    const raw = localStorage.getItem(RAIL_WIDTH_STORAGE);
    if (raw == null || raw.trim() === "") return WORKSPACE_RAIL_WIDTH.defaultValue;
    return clampWorkspaceRailWidth(Number(raw));
  } catch {
    return WORKSPACE_RAIL_WIDTH.defaultValue;
  }
}

export function writeWorkspaceRailWidth(width: number): void {
  try {
    localStorage.setItem(RAIL_WIDTH_STORAGE, String(clampWorkspaceRailWidth(width)));
  } catch {
    /* storage unavailable; the choice just won't persist */
  }
}
