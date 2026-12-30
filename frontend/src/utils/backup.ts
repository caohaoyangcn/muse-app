import type {
  BackupActiveTask,
  BackupRun,
  BackupState,
  BackupTargetView,
} from "../types";

/**
 * Pure state helpers for 设置 → 备份. The view derives what to render (status
 * banner vs progress, failed vs offline, restore wizard step) from these
 * functions so the logic can be unit-tested without Wails.
 */

export type BackupPageState =
  | "empty"
  | "missing"
  | "offline"
  | "failed"
  | "backing"
  | "default";

/** One of the page states from the interaction draft. */
export function backupPageState(state: BackupState | null): BackupPageState {
  if (!state) return "default";
  if (!state.target) return "empty";
  if (state.active) return "backing";
  if (!isLocalTarget(state.target) && !state.restic.available) return "missing";
  const latest = state.runs[0];
  if (latest && latest.status === "failed") {
    return latest.errorCode === "network" || latest.errorCode === "offline" ? "offline" : "failed";
  }
  return "default";
}

/** Local-folder ZIP targets do not depend on the restic binary. */
export function isLocalTarget(target: BackupTargetView | null | undefined): boolean {
  return target?.kind === "local";
}

export type BackupRestoreStep = "pick" | "progress" | "mode" | "done" | "error";

/** Maps the backend restore phase to the wizard step; null means "no opinion". */
export function restoreStepForPhase(phase: string): BackupRestoreStep | null {
  switch (phase) {
    case "downloading":
    case "verifying":
      return "progress";
    case "ready":
      return "mode";
    case "done":
      return "done";
    case "error":
      return "error";
    default:
      return null;
  }
}

/** 0..100 integer progress for the active backup card. */
export function backupProgressPercent(active: BackupActiveTask | null): number {
  if (!active) return 0;
  if (!Number.isFinite(active.percent)) return 0;
  const clamped = Math.min(1, Math.max(0, active.percent));
  return Math.round(clamped * 100);
}

/** Trigger label shown in the history rows. */
export function backupRunKind(trigger: string): "自动" | "手动" {
  return trigger === "schedule" ? "自动" : "手动";
}

/** First 8 characters of a restic snapshot id. */
export function shortSnapshotId(id: string): string {
  return (id ?? "").trim().slice(0, 8);
}

/** Latest failed run, if the page should show a failure banner. */
export function latestFailedRun(state: BackupState): BackupRun | null {
  const latest = state.runs[0];
  return latest && latest.status === "failed" ? latest : null;
}

/** Latest successful run (used by the success overview card). */
export function latestSuccessRun(state: BackupState): BackupRun | null {
  return state.runs.find((run) => run.status === "succeeded") ?? null;
}

export const BACKUP_SCOPE_META: Record<string, { label: string; description: string }> = {
  db: {
    label: "片库数据库 app.db",
    description:
      "收藏引用、标题与备注、片单与稍后再看、爬取元数据与中文译名、JavDB 评分评论、演员档案、任务历史",
  },
  subtitles: {
    label: "中文字幕成品",
    description: "ASS / SRT / VTT 与元数据；由 GPU 语音识别 + LLM 校对翻译生成",
  },
  covers: {
    label: "刮削封面",
    description: "从外部站点下载并关联到影片的封面",
  },
  avatars: {
    label: "演员头像",
    description: "演员档案头像",
  },
  highlights: {
    label: "精彩时刻",
    description: "保存的精彩时刻图片 / 短片",
  },
};
