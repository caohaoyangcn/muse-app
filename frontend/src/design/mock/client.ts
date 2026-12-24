// Dev-only transport for the design preview.
//
// It implements the same `MuseClient` contract the Wails and HTTP clients do, so
// every view runs unmodified: no `if (preview)` branches leak into components.
// Writes resolve locally and then invoke the real `invalidate()` so the UI takes
// the same refresh path a real backend event would.
import type { MuseClient } from "../../services/client";
import { invalidate } from "../../services/live";
import { taskCanRetry } from "../../utils/taskCenter";
import { videoPreviewEligible } from "../../utils/preview";
import type {
  PreviewState,
  TaskCenterPage,
  TaskQuery,
  TaskRecord,
  TrashSnapshot,
  Video,
} from "../../types";
import {
  ACTORS,
  CONTENT_DUPLICATES,
  HIGHLIGHTS,
  CONTENT_SCAN_STATUS,
  JAV_DUPLICATES,
  JAV_TASK_OVERVIEWS,
  SIMILAR,
  TASK_CENTER_PAGE,
  TRASH_SNAPSHOT,
  VIDEOS,
  javDetailFor,
  taskDetailFor,
} from "./data";

let videos: Video[] = VIDEOS.map((video) => ({ ...video }));
let taskItems = TASK_CENTER_PAGE.items.map((item) => ({
  ...item,
  task: { ...item.task, progress: { ...item.task.progress } },
}));
const previewPendingSince = new Map<number, number>();
const PREVIEW_MOCK_GENERATE_MS = 900;

function taskDisplayStatus(task: TaskRecord): string {
  if (task.state === "finished") return task.outcome || "finished";
  return task.state;
}

function queryTaskPage(query: TaskQuery): TaskCenterPage {
  const keyword = (query.keyword ?? "").trim().toLowerCase();
  let items = taskItems.filter(({ task, video }) => {
    if (query.types?.length && !query.types.includes(task.type)) return false;
    if (query.statuses?.length && !query.statuses.includes(taskDisplayStatus(task))) return false;
    if (query.triggers?.length && !query.triggers.includes(task.trigger)) return false;
    if (query.retryable && !taskCanRetry(task)) return false;
    if (!keyword) return true;
    const text = [
      task.title,
      task.subjectTitle,
      task.progress.current,
      task.error,
      video?.fileName,
      video?.javCode,
      video?.javTitle,
      video?.javTitleZh,
    ]
      .filter(Boolean)
      .join(" ")
      .toLowerCase();
    return text.includes(keyword);
  });
  if (query.sort === "code") {
    items = [...items].sort((left, right) =>
      (left.video?.javCode ?? left.video?.fileName ?? "").localeCompare(
        right.video?.javCode ?? right.video?.fileName ?? "",
      ),
    );
  } else if (query.sort === "failed") {
    items = [...items].sort(
      (left, right) =>
        Number(right.task.outcome === "failed") - Number(left.task.outcome === "failed") ||
        right.task.updatedAt - left.task.updatedAt,
    );
  } else {
    items = [...items].sort((left, right) => right.task.updatedAt - left.task.updatedAt);
  }
  const total = items.length;
  const offset = Math.max(0, query.offset ?? 0);
  const limit = Math.max(1, query.limit ?? 200);
  return {
    ...TASK_CENTER_PAGE,
    items: items.slice(offset, offset + limit),
    total,
  };
}

function patchTask(id: number, changes: Partial<TaskRecord>): TaskRecord {
  taskItems = taskItems.map((item) =>
    item.task.id === id
      ? { ...item, task: { ...item.task, ...changes, updatedAt: Date.now() } }
      : item,
  );
  const found = taskItems.find((item) => item.task.id === id);
  if (!found) throw new Error(`mock: 没有任务 ${id}`);
  return found.task;
}

function byId(id: number): Video {
  const found = videos.find((video) => video.id === id);
  if (!found) throw new Error(`mock: 没有 id=${id} 的收藏`);
  return found;
}

function patch(id: number, changes: Partial<Video>): Video {
  videos = videos.map((video) =>
    video.id === id ? { ...video, ...changes, updatedAt: Date.now() } : video,
  );
  return byId(id);
}

/** Writes go through here so the preview behaves like a live library. */
function afterWrite<T>(value: T): Promise<T> {
  invalidate();
  return Promise.resolve(value);
}

export const mockClient: MuseClient = {
  listVideos: () => Promise.resolve(videos),
  searchVideos: (keyword) => {
    const needle = keyword.trim().toLowerCase();
    if (!needle) return Promise.resolve(videos);
    return Promise.resolve(
      videos.filter((video) =>
        [video.javCode, video.javTitle, video.javTitleZh, video.title, ...video.actors]
          .join(" ")
          .toLowerCase()
          .includes(needle),
      ),
    );
  },
  listActors: () => Promise.resolve(ACTORS),
  listHighlights: () =>
    Promise.resolve(
      Object.entries(HIGHLIGHTS).flatMap(([id, list]) => {
        const video = videos.find((v) => v.id === Number(id) && v.deletedAt === 0);
        if (!video) return [];
        return list
          .filter((h) => h.status === "ready")
          .map((highlight) => ({ highlight, video }));
      }),
    ),
  listVideoHighlights: (videoId) => Promise.resolve(HIGHLIGHTS[videoId] ?? []),
  ensureVideoPreview: (videoId) => {
    const video = videos.find((item) => item.id === videoId);
    if (!video || !videoPreviewEligible(video)) {
      return Promise.resolve({ status: "unavailable" } satisfies PreviewState);
    }
    const now = Date.now();
    const since = previewPendingSince.get(videoId);
    if (since === undefined) {
      previewPendingSince.set(videoId, now);
      return Promise.resolve({ status: "pending" } satisfies PreviewState);
    }
    if (now - since < PREVIEW_MOCK_GENERATE_MS) {
      return Promise.resolve({ status: "pending" } satisfies PreviewState);
    }
    return Promise.resolve({
      status: "ready",
      mediaPath: `previews/pv-${videoId}.mp4`,
      updatedAt: 1_700_000_000_000,
    } satisfies PreviewState);
  },
  videosByActor: (name) =>
    Promise.resolve(videos.filter((video) => video.actors.includes(name))),
  similarVideos: (videoId) =>
    Promise.resolve(SIMILAR.filter((item) => item.video.id !== videoId).slice(0, 4)),
  actorProfile: (name) =>
    Promise.resolve(ACTORS.find((actor) => actor.name === name)?.profile ?? null),

  videoJav: (id) => Promise.resolve(javDetailFor(byId(id))),
  javdbSnapshot: () => Promise.resolve(null),
  videoJavTask: (id) =>
    Promise.resolve(
      JAV_TASK_OVERVIEWS.find((task) => task.videoId === id) ?? null,
    ),
  listJavTaskOverviews: () => Promise.resolve(JAV_TASK_OVERVIEWS),
  queryTasks: (query) => Promise.resolve(queryTaskPage(query)),
  taskDetail: (id) => {
    const item = taskItems.find((row) => row.task.id === id);
    const base = taskDetailFor(id);
    return Promise.resolve(item ? { ...base, task: item.task, video: item.video } : base);
  },
  pauseTask: (id) => {
    patchTask(id, { state: "paused" });
    return afterWrite(undefined);
  },
  resumeTask: (id) => {
    patchTask(id, { state: "queued" });
    return afterWrite(undefined);
  },
  cancelTask: (id) => {
    const current = patchTask(id, {});
    patchTask(id, {
      state: "finished",
      outcome: "cancelled",
      progress: { ...current.progress, message: "已取消" },
    });
    return afterWrite(undefined);
  },
  retryTask: (id) => {
    const original = patchTask(id, {});
    const retried: TaskRecord = {
      ...original,
      id: Math.max(...taskItems.map((item) => item.task.id)) + 1,
      state: "queued",
      outcome: undefined,
      attempts: 0,
      error: undefined,
      errorCode: undefined,
      retryOf: id,
      trigger: "manual",
      createdAt: Date.now(),
      updatedAt: Date.now(),
      startedAt: undefined,
      finishedAt: undefined,
      nextAttemptAt: undefined,
    } as TaskRecord;
    const source = taskItems.find((item) => item.task.id === id);
    if (source) taskItems = [...taskItems, { ...source, task: retried }];
    return afterWrite(retried);
  },

  listJavDuplicates: () => Promise.resolve(JAV_DUPLICATES),
  listContentDuplicates: () => Promise.resolve(CONTENT_DUPLICATES),
  contentScanStatus: () => Promise.resolve(CONTENT_SCAN_STATUS),

  listTrash: () =>
    Promise.resolve({
      ...TRASH_SNAPSHOT,
      videos: TRASH_SNAPSHOT.videos,
    } as unknown as TrashSnapshot),
  listArchived: () => Promise.resolve([]),

  updateVideoInfo: (id, title, notes) =>
    afterWrite(patch(id, { title, notes })),
  likeVideo: (id) => afterWrite(patch(id, { likeCount: byId(id).likeCount + 1 })),
  clearVideoLikes: (id) => afterWrite(patch(id, { likeCount: 0 })),
  setVideoWatchLater: (id, watchLater) =>
    afterWrite(patch(id, { watchLaterAt: watchLater ? (byId(id).watchLaterAt || Date.now()) : 0 })),
  removeVideo: (id) => {
    patch(id, { deletedAt: Date.now() });
    return afterWrite(undefined);
  },
  restoreVideo: (id) => {
    patch(id, { deletedAt: 0 });
    return afterWrite(undefined);
  },
  deleteVideoPermanently: () => afterWrite(undefined),
  emptyTrash: () => afterWrite(0),
  clearArchivedVideos: () => afterWrite(0),
  ignoreJavDuplicate: () => afterWrite(undefined),
  ignoreContentDuplicate: () => afterWrite(undefined),
  reverifyContentDuplicate: () => afterWrite(undefined),
  confirmContentDuplicate: () => afterWrite(undefined),
  scanContentDuplicates: () => afterWrite(CONTENT_SCAN_STATUS),
};
