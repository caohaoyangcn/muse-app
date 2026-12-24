// Per-device card-grid scale. The desktop shell owns the value and publishes
// the resulting pixel size to CSS, so every desktop grid (library, recently
// played, actor films) follows the same scale without prop threading.
const GRID_ZOOM_STORAGE = "muse.gridZoom";

export const GRID_ZOOM_LEVELS = [0.8, 0.9, 1, 1.1, 1.25, 1.5] as const;
export type GridZoomLevel = (typeof GRID_ZOOM_LEVELS)[number];

export const DEFAULT_GRID_ZOOM: GridZoomLevel = 1;
export const GRID_CARD_BASE_WIDTH = 340;
export const GRID_GAP_BASE = 16;

function isGridZoomLevel(value: number): value is GridZoomLevel {
  return (GRID_ZOOM_LEVELS as readonly number[]).includes(value);
}

export function readGridZoom(): GridZoomLevel {
  try {
    const stored = Number(localStorage.getItem(GRID_ZOOM_STORAGE));
    return isGridZoomLevel(stored) ? stored : DEFAULT_GRID_ZOOM;
  } catch {
    return DEFAULT_GRID_ZOOM;
  }
}

export function writeGridZoom(level: GridZoomLevel): void {
  try {
    localStorage.setItem(GRID_ZOOM_STORAGE, String(level));
  } catch {
    /* storage unavailable; the zoom still applies for this session */
  }
}

/** Publish the scaled card width and gap as inherited CSS custom properties. */
export function applyGridZoom(level: GridZoomLevel): void {
  document.documentElement.style.setProperty(
    "--grid-card-width",
    `${Math.round(GRID_CARD_BASE_WIDTH * level)}px`,
  );
  document.documentElement.style.setProperty(
    "--grid-gap",
    `${Math.round(GRID_GAP_BASE * level)}px`,
  );
}

export function stepGridZoom(current: GridZoomLevel, direction: -1 | 1): GridZoomLevel {
  const index = GRID_ZOOM_LEVELS.indexOf(current);
  const from = index < 0 ? GRID_ZOOM_LEVELS.indexOf(DEFAULT_GRID_ZOOM) : index;
  const next = Math.min(GRID_ZOOM_LEVELS.length - 1, Math.max(0, from + direction));
  return GRID_ZOOM_LEVELS[next];
}
