import type {
  SubtitleDownloadState,
  SubtitlePipelineState,
  SubtitleSetupState,
  VideoSubtitleState,
} from "../types";

/** The visual phase of one favorite's subtitle card. */
export type SubtitlePhase =
  | "idle"
  | "queued"
  | "running"
  | "paused"
  | "ready"
  | "partial"
  | "failed";

function clampPercent(value: number): number {
  return Math.max(0, Math.min(100, Math.round(value)));
}

/**
 * Resolves the one state the detail card draws from the durable record and the
 * latest task. An active task always wins: re-generating a ready subtitle must
 * show 识别中, not 已完成.
 */
export function subtitlePhase(state: VideoSubtitleState | null | undefined): SubtitlePhase {
  if (!state) return "idle";
  const task = state.task;
  if (task) {
    switch (task.state) {
      case "running":
      case "cancelling":
        return "running";
      case "queued":
      case "waiting":
        return "queued";
      case "paused":
        return "paused";
      default:
        break;
    }
  }
  const record = state.record;
  if (!record) return "idle";
  switch (record.status) {
    case "queued":
      return "queued";
    case "running":
      return "running";
    case "ready":
      return "ready";
    case "partial":
      return "partial";
    case "failed":
      return "failed";
    default:
      return "idle";
  }
}

/** 0..100 for the progress bar, or null when no progress is known yet. */
export function subtitlePercent(state: VideoSubtitleState | null | undefined): number | null {
  if (!state) return null;
  const task = state.task;
  if (task && task.state !== "finished" && task.progress.total > 0) {
    return clampPercent((task.progress.done / task.progress.total) * 100);
  }
  const record = state.record;
  if (record && record.progress > 0) {
    return clampPercent(record.progress * 100);
  }
  const phase = subtitlePhase(state);
  if (phase === "ready") return 100;
  if (phase === "idle" || phase === "failed") return null;
  return 0;
}

/** The step line, e.g. "语音识别 · 第 1/3 段 · 42%". */
export function subtitleStepLabel(state: VideoSubtitleState | null | undefined): string {
  if (!state) return "";
  const phase = subtitlePhase(state);
  const task = state.task;
  const record = state.record;
  const text =
    (task?.progress.current || "").trim() ||
    (task?.progress.message || "").trim() ||
    (record?.step || "").trim() ||
    (record?.message || "").trim();
  const percent = subtitlePercent(state);
  if (phase === "running" || phase === "queued") {
    const base = text || (phase === "queued" ? "等待 GPU 空闲后开始" : "准备中");
    if (phase === "running" && percent !== null && !base.includes("%")) {
      return `${base} · ${percent}%`;
    }
    return base;
  }
  return text;
}

/** The file names written next to the video (basename only, for display). */
export function subtitleSidecarNames(state: VideoSubtitleState | null | undefined): string[] {
  const files = state?.record?.sidecarFiles ?? [];
  return files
    .map((path) => path.split(/[\\/]/).pop() ?? "")
    .filter((name) => name.length > 0);
}

/** One-line completion summary for the detail card. */
export function subtitleSummary(state: VideoSubtitleState | null | undefined): string {
  const record = state?.record;
  if (!record) return "";
  const count = record.segmentCount;
  const total = count > 0 ? `，共 ${count.toLocaleString("zh-CN")} 条` : "";
  if (record.status === "ready") {
    if (!record.hasZh) return `未生成中文字幕${total}`;
    // Historical records keep HasZh=true after the ASS upgrade but have no
    // bilingual file on disk until backfilled.
    return record.hasAss === false
      ? `已生成中文字幕${total}`
      : `已生成中日双语字幕${total}`;
  }
  if (record.status === "partial") {
    if (!record.hasZh) return `未生成中文字幕${total}`;
    return record.hasAss === false
      ? `已生成中文字幕${total}，部分批次未完成校对与翻译`
      : `已生成中日双语字幕${total}，部分批次未完成校对与翻译`;
  }
  return record.message || "";
}

/** Header summary for the task center's one-click pipeline switch. */
export function subtitlePipelineSummary(state: SubtitlePipelineState | null | undefined): string {
  if (!state) return "";
  if (state.paused) {
    const waiting = state.queued + state.pausedTasks;
    return waiting > 0 ? `字幕管线已暂停 · ${waiting} 条等待继续` : "字幕管线已暂停";
  }
  const active = state.running + state.queued;
  if (active === 0) return "";
  return `字幕管线运行中 · ${state.running} 条运行中${state.queued > 0 ? ` · ${state.queued} 条排队` : ""}`;
}

/** Human-readable model/download size (e.g. 1.6 GB, 420 MB). */
export function formatSubtitleBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 MB";
  if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(bytes >= 10e9 ? 0 : 1)} GB`;
  if (bytes >= 1e6) return `${Math.round(bytes / 1e6)} MB`;
  return `${Math.max(1, Math.round(bytes / 1e3))} KB`;
}

/** True when the custom CTranslate2 directory overrides the catalog selection. */
export function subtitleUsesCustomModelDir(
  setup: SubtitleSetupState | null | undefined,
): boolean {
  return Boolean(setup?.config.modelDir.trim());
}

/** Selected model's active download state, if it is downloading or verifying. */
export function activeSubtitleDownload(
  setup: SubtitleSetupState | null | undefined,
): SubtitleDownloadState | null {
  if (!setup) return null;
  const current = setup.models.find((model) => model.id === setup.config.modelId);
  if (!current) return null;
  const status = current.download.status;
  if (status === "downloading" || status === "verifying") return current.download;
  return null;
}

/** Progress 0..100 for the model download progress bar. */
export function subtitleDownloadPercent(download: SubtitleDownloadState | null | undefined): number {
  if (!download) return 0;
  return clampPercent((download.progress ?? 0) * 100);
}
