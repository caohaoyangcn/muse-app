import type { PreviewBatchState } from "../types";

/** What the settings panel should draw for one backend snapshot. */
export type PreviewBatchPhase =
  | "loading"
  | "running"
  | "paused"
  | "done"
  | "empty"
  | "off"
  | "error";

/**
 * Collapse the backend statuses into the panel's visual states. "done" with
 * Total 0 is the empty-library / all-skipped case: the scan finished, but
 * there was nothing to preprocess.
 */
export function previewBatchPhase(state: PreviewBatchState): PreviewBatchPhase {
  switch (state.status) {
    case "error":
      return "error";
    case "running":
      return "running";
    case "paused":
      return "paused";
    case "done":
      return state.total > 0 ? "done" : "empty";
    case "off":
      return "off";
    default:
      return state.auto ? "running" : "off";
  }
}

/** 0–100 integer progress for the panel's bar and percent label. */
export function previewBatchPercent(state: PreviewBatchState): number {
  if (state.total <= 0) return state.status === "done" ? 100 : 0;
  const raw = (state.checked / state.total) * 100;
  return Math.max(0, Math.min(100, Math.round(raw)));
}

/**
 * Format a duration for the batch's elapsed / ETA line. The panel only shows
 * whole minutes: a batch runs for tens of minutes and a ticking seconds value
 * would be noise while the user is doing something else.
 */
export function formatBatchDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms <= 0) return "";
  const minutes = Math.max(1, Math.round(ms / 60_000));
  if (minutes < 60) return `约 ${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest === 0 ? `约 ${hours} 小时` : `约 ${hours} 小时 ${rest} 分钟`;
}

/** Localized count with thousands separators; non-positive values render 0. */
export function formatBatchCount(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return "0";
  return Math.round(value).toLocaleString("zh-CN");
}
