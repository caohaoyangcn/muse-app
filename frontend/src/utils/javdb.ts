import type { JavDBSnapshot } from "../types";

export type JavDBCommentsState =
  | "not_synced"
  | "pending"
  | "waiting_extension"
  | "login_required"
  | "blocked"
  | "failed"
  | "ready"
  | "empty"
  | "filtered_empty"
  | "disabled";

/** Collapse the durable snapshot and the current job into the one state the UI explains. */
export function javdbCommentsState(snapshot: JavDBSnapshot | null): JavDBCommentsState {
  if (!snapshot) return "not_synced";
  if (
    snapshot.syncStatus === "login_required" ||
    snapshot.commentsStatus === "login_required" ||
    snapshot.errorCode === "login_required"
  ) {
    return "login_required";
  }
  if (snapshot.commentsStatus === "blocked" || snapshot.errorCode === "blocked") {
    return "blocked";
  }
  if (snapshot.syncStatus === "failed" || snapshot.commentsStatus === "failed") {
    return "failed";
  }
  if (snapshot.waiting) return "waiting_extension";
  if (snapshot.comments.length > 0) return "ready";
  switch (snapshot.commentsStatus) {
    case "ready":
      return "ready";
    case "empty":
      return "empty";
    case "filtered_empty":
      return "filtered_empty";
    case "disabled":
      return "disabled";
    case "failed":
      return "failed";
    case "blocked":
      return "blocked";
    case "login_required":
      return "login_required";
    default:
      return "pending";
  }
}

export function javdbCommentStateLabel(state: JavDBCommentsState): string {
  switch (state) {
    case "not_synced":
      return "未同步";
    case "pending":
      return "等待同步";
    case "waiting_extension":
      return "等待访问";
    case "login_required":
      return "需要登录";
    case "blocked":
    case "failed":
      return "同步失败";
    case "ready":
      return "已同步";
    case "empty":
      return "暂无评论";
    case "filtered_empty":
      return "评论已过滤";
    case "disabled":
      return "评论已关闭";
  }
}

export function javdbCommentStateTone(
  state: JavDBCommentsState,
): "neutral" | "warning" | "success" | "error" {
  switch (state) {
    case "waiting_extension":
    case "login_required":
    case "blocked":
    case "failed":
      return state === "blocked" || state === "failed" ? "error" : "warning";
    case "ready":
    case "empty":
    case "filtered_empty":
      return "success";
    default:
      return "neutral";
  }
}

export function javdbRatingStatus(snapshot: JavDBSnapshot | null): string {
  if (!snapshot) return "尚未同步";
  if (snapshot.errorCode === "login_required") return "需要登录 JavDB";
  if (snapshot.syncStatus === "login_required") return "需要登录 JavDB";
  if (snapshot.syncStatus === "failed") {
    return snapshot.rating > 0 ? "上次同步失败，已保留现有评分" : "获取失败";
  }
  if (snapshot.rating > 0 && snapshot.ratingSyncedAt > 0) {
    return `通过浏览器扩展同步 · ${formatJavDBTime(snapshot.ratingSyncedAt)}`;
  }
  if (snapshot.waiting) return "等待打开 JavDB 页面";
  return "暂无评分";
}

export function javdbSyncedLabel(timestamp: number): string {
  return timestamp > 0 ? formatJavDBTime(timestamp) : "";
}

function formatJavDBTime(timestamp: number): string {
  const date = new Date(timestamp);
  if (Number.isNaN(date.getTime())) return "";
  const pad = (value: number) => String(value).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
