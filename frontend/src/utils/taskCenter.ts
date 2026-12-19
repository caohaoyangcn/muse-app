import type { TaskCenterItem, TaskQuery, TaskRecord, Video } from "../types";
import { formatDuration } from "./format";
import { videoDisplayName } from "./videoName";

export type TaskTypeKey =
  | "scrape"
  | "title_translation"
  | "actor_fill"
  | "content_scan"
  | "file_scan"
  | "highlight";

export type TaskStatusKey =
  | "queued"
  | "running"
  | "paused"
  | "cancelling"
  | "succeeded"
  | "partial"
  | "failed"
  | "cancelled";

export type TaskTriggerKey = "manual" | "startup" | "watcher" | "rule";
export type TaskSortKey = "updated_desc" | "code" | "failed";

export interface TaskCenterFilters {
  keyword: string;
  types: TaskTypeKey[];
  statuses: TaskStatusKey[];
  triggers: TaskTriggerKey[];
  sort: TaskSortKey;
}

export const EMPTY_TASK_FILTERS: TaskCenterFilters = {
  keyword: "",
  types: [],
  statuses: [],
  triggers: [],
  sort: "updated_desc",
};

type TaskTypeMeta = {
  label: string;
  taskName: string;
  icon: "link" | "tag" | "users" | "hash" | "folder" | "sparkles" | "list";
  color: string;
  background: string;
  border: string;
  steps: [string, string, string];
};

export const TASK_TYPE_ORDER: TaskTypeKey[] = [
  "scrape",
  "title_translation",
  "actor_fill",
  "content_scan",
  "file_scan",
  "highlight",
];

export const TASK_TYPE_META: Record<TaskTypeKey, TaskTypeMeta> = {
  scrape: {
    label: "刮削",
    taskName: "刮削影片信息",
    icon: "link",
    color: "#67a8ff",
    background: "rgba(103, 168, 255, 0.12)",
    border: "rgba(103, 168, 255, 0.24)",
    steps: ["解析番号", "读取刮削数据源", "写入收藏库"],
  },
  title_translation: {
    label: "片名翻译",
    taskName: "翻译中文片名",
    icon: "tag",
    color: "#b3a2ff",
    background: "rgba(124, 92, 255, 0.14)",
    border: "rgba(124, 92, 255, 0.28)",
    steps: ["读取原标题", "调用翻译接口", "写入中文译名"],
  },
  actor_fill: {
    label: "演员资料",
    taskName: "补全演员资料",
    icon: "users",
    color: "#7ad9a2",
    background: "rgba(122, 217, 162, 0.12)",
    border: "rgba(122, 217, 162, 0.24)",
    steps: ["读取演员名", "查询演员资料", "保存头像与档案"],
  },
  content_scan: {
    label: "内容指纹",
    taskName: "计算内容指纹",
    icon: "hash",
    color: "#e0b64f",
    background: "rgba(224, 182, 79, 0.12)",
    border: "rgba(224, 182, 79, 0.24)",
    steps: ["读取文件信息", "计算部分指纹", "写入指纹记录"],
  },
  file_scan: {
    label: "文件检测",
    taskName: "检测源文件状态",
    icon: "folder",
    color: "#e0b64f",
    background: "rgba(224, 182, 79, 0.12)",
    border: "rgba(224, 182, 79, 0.24)",
    steps: ["读取影片路径", "检查源文件状态", "更新可用状态"],
  },
  highlight: {
    label: "精彩时刻",
    taskName: "生成精彩时刻",
    icon: "sparkles",
    color: "#e88fb5",
    background: "rgba(232, 143, 181, 0.12)",
    border: "rgba(232, 143, 181, 0.24)",
    steps: ["校验时间点", "提取画面", "保存生成文件"],
  },
};

export const TASK_STATUS_ORDER: TaskStatusKey[] = [
  "queued",
  "running",
  "paused",
  "cancelling",
  "succeeded",
  "partial",
  "failed",
  "cancelled",
];

type BadgeVariant = "neutral" | "purple" | "success" | "warning" | "error";

export const TASK_STATUS_META: Record<
  TaskStatusKey,
  { label: string; variant: BadgeVariant; color: string }
> = {
  queued: { label: "排队中", variant: "neutral", color: "#9b9ba5" },
  running: { label: "运行中", variant: "purple", color: "#a897ff" },
  paused: { label: "已暂停", variant: "warning", color: "#e0b64f" },
  cancelling: { label: "取消中", variant: "warning", color: "#e0b64f" },
  succeeded: { label: "已完成", variant: "success", color: "#7ad9a2" },
  partial: { label: "部分完成", variant: "warning", color: "#e0b64f" },
  failed: { label: "失败", variant: "error", color: "#e5534b" },
  cancelled: { label: "已取消", variant: "neutral", color: "#9b9ba5" },
};

export const TASK_TRIGGER_ORDER: TaskTriggerKey[] = ["manual", "startup", "watcher", "rule"];

export const TASK_TRIGGER_LABEL: Record<TaskTriggerKey, string> = {
  manual: "手动",
  startup: "启动扫描",
  watcher: "目录监控",
  rule: "自动规则",
};

export const TASK_SORT_LABEL: Record<TaskSortKey, string> = {
  updated_desc: "最近更新",
  code: "按番号",
  failed: "失败优先",
};

export function taskTypeMeta(type: string): TaskTypeMeta {
  return TASK_TYPE_META[type as TaskTypeKey] ?? {
    label: type || "任务",
    taskName: "后台任务",
    icon: "list",
    color: "#9b9ba5",
    background: "rgba(155, 155, 165, 0.12)",
    border: "rgba(155, 155, 165, 0.24)",
    steps: ["等待执行", "处理任务", "保存结果"],
  };
}

export function taskDisplayStatus(task: TaskRecord): TaskStatusKey {
  if (task.state === "finished") {
    switch (task.outcome) {
      case "succeeded":
      case "partial":
      case "failed":
      case "cancelled":
        return task.outcome;
      default:
        return "succeeded";
    }
  }
  switch (task.state) {
    case "queued":
    case "running":
    case "paused":
    case "cancelling":
      return task.state;
    default:
      return "queued";
  }
}

export function taskStatusMeta(task: TaskRecord) {
  return TASK_STATUS_META[taskDisplayStatus(task)];
}

export function taskTriggerLabel(trigger: string): string {
  return TASK_TRIGGER_LABEL[trigger as TaskTriggerKey] ?? trigger;
}

export function taskCanPause(task: TaskRecord): boolean {
  if (task.type !== "content_scan" && task.type !== "highlight") return false;
  return task.state === "queued" || task.state === "running";
}

export function taskCanResume(task: TaskRecord): boolean {
  return task.state === "paused";
}

export function taskCanCancel(task: TaskRecord): boolean {
  return task.state === "queued" || task.state === "running" || task.state === "paused";
}

export function taskCanRetry(task: TaskRecord): boolean {
  return (
    task.state === "finished" &&
    task.outcome !== "succeeded" &&
    task.outcome !== undefined
  );
}

export function taskProgressPercent(task: TaskRecord): number | null {
  if (task.progress.total > 0) {
    return Math.max(0, Math.min(100, Math.round((task.progress.done / task.progress.total) * 100)));
  }
  if (task.state === "finished" && task.outcome === "succeeded") return 100;
  return null;
}

export function taskProgressText(task: TaskRecord): string {
  if (task.progress.total > 0) {
    const unit = task.progress.unit ? ` ${task.progress.unit}` : "";
    return `${task.progress.done} / ${task.progress.total}${unit}`;
  }
  const percent = taskProgressPercent(task);
  if (percent !== null) return `${percent}%`;
  return "未开始";
}

export function taskCurrentText(task: TaskRecord): string {
  const current = task.progress.current?.trim() || task.progress.message?.trim();
  if (current) return current;
  if (task.state === "queued") {
    if (task.nextAttemptAt) return "等待重试时间到达";
    return "等待执行器调度";
  }
  if (task.state === "paused") return "已暂停，等待继续";
  if (task.state === "cancelling") return "正在等待执行器安全停止";
  if (task.state === "finished") {
    if (task.outcome === "succeeded") return "任务已完成";
    if (task.outcome === "partial") return "部分完成，可重试剩余内容";
    if (task.outcome === "cancelled") return "任务已取消";
    return task.error || "任务执行失败";
  }
  return "执行器正在处理";
}

export function buildTaskQuery(
  filters: TaskCenterFilters,
  limit: number,
  offset = 0,
): TaskQuery {
  return {
    keyword: filters.keyword.trim() || undefined,
    types: filters.types.length ? filters.types : undefined,
    statuses: filters.statuses.length ? filters.statuses : undefined,
    triggers: filters.triggers.length ? filters.triggers : undefined,
    sort: filters.sort,
    limit,
    offset,
  };
}

export function taskFilterCount(filters: TaskCenterFilters): number {
  return (
    filters.types.length +
    filters.statuses.length +
    filters.triggers.length +
    (filters.keyword.trim() ? 1 : 0)
  );
}

export function totalTaskCount(facets?: { statuses?: Record<string, number> } | null): number {
  return Object.values(facets?.statuses ?? {}).reduce((sum, count) => sum + count, 0);
}

export interface TaskVideoGroup {
  key: string;
  video?: Video;
  videoId?: number;
  code: string;
  title: string;
  subtitle: string;
  updatedAt: number;
  tasks: TaskCenterItem[];
}

export function groupTasksByVideo(items: TaskCenterItem[]): TaskVideoGroup[] {
  const groups = new Map<string, TaskVideoGroup>();
  for (const item of items) {
    const { task, video } = item;
    const key =
      task.videoId && task.videoId > 0
        ? `video:${task.videoId}`
        : `subject:${task.subjectKind ?? "library"}:${task.subjectId ?? "all"}`;
    let group = groups.get(key);
    if (!group) {
      const code = video
        ? video.javCode || video.collectionCode || video.fileName
        : task.subjectKind === "actor"
          ? "演员"
          : "资料库";
      const title = video
        ? videoDisplayName(video)
        : task.subjectTitle || task.subjectId || task.title;
      const meta: string[] = [];
      if (video) {
        const duration = formatDuration(video.durationMs);
        if (duration) meta.push(duration);
        if (video.actors?.length) meta.push(video.actors.slice(0, 2).join(" / "));
      }
      group = {
        key,
        video,
        videoId: task.videoId,
        code,
        title,
        subtitle: meta.join(" · "),
        updatedAt: task.updatedAt,
        tasks: [],
      };
      groups.set(key, group);
    }
    group.tasks.push(item);
    group.updatedAt = Math.max(group.updatedAt, task.updatedAt);
  }
  // Preserve the backend's sorted item order: the first row of a group decides
  // where the group appears, and rows inside a group keep that same ordering.
  return [...groups.values()];
}

export function taskVideoLabel(video?: Video, fallback?: TaskRecord): string {
  if (video) return video.javCode || video.collectionCode || video.fileName;
  if (fallback?.videoId) return `原影片 #${fallback.videoId}`;
  return fallback?.subjectTitle || fallback?.subjectId || "无原影片";
}
