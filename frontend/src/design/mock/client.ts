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
  Playlist,
  PreviewState,
  SubtitleConfig,
  SubtitleDownloadState,
  SubtitleEnvironmentStatus,
  SubtitlePipelineState,
  SubtitleSetupState,
  TaskCenterPage,
  TaskQuery,
  TaskRecord,
  TrashSnapshot,
  Video,
  VideoSubtitleState,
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

type MockPlaylist = {
  id: number;
  name: string;
  createdAt: number;
  updatedAt: number;
  members: { videoId: number; addedAt: number }[];
};

let mockSubtitlePaused = false;
const mockSubtitles = new Map<number, NonNullable<VideoSubtitleState["record"]>>();

function subtitleRecord(videoId: number, status: string): NonNullable<VideoSubtitleState["record"]> {
  const existing = mockSubtitles.get(videoId);
  const now = Date.now();
  const record = {
    videoId,
    status,
    language: "ja",
    hasZh: status === "ready",
    hasAss: status === "ready" && Boolean(existing?.hasAss),
    durationMs: existing?.durationMs ?? 0,
    segmentCount: existing?.segmentCount ?? 0,
    progress: status === "ready" ? 1 : status === "queued" || status === "paused" ? 0 : 0.42,
    createdAt: existing?.createdAt ?? now,
    updatedAt: now,
    sidecarFiles: existing?.sidecarFiles ?? [],
  } as NonNullable<VideoSubtitleState["record"]>;
  mockSubtitles.set(videoId, record);
  return record;
}

function subtitleStateFor(videoId: number): VideoSubtitleState {
  const record = mockSubtitles.get(videoId);
  return record
    ? { record, pipelinePaused: mockSubtitlePaused }
    : { pipelinePaused: mockSubtitlePaused };
}

function subtitlePipelineFor(): SubtitlePipelineState {
  const state: SubtitlePipelineState = {
    paused: mockSubtitlePaused,
    queued: 0,
    running: 0,
    pausedTasks: 0,
    ready: 0,
    partial: 0,
    failed: 0,
  };
  for (const record of mockSubtitles.values()) {
    switch (record.status) {
      case "queued":
      case "running":
        if (mockSubtitlePaused) state.pausedTasks += 1;
        else if (record.status === "queued") state.queued += 1;
        else state.running += 1;
        break;
      case "paused":
        state.pausedTasks += 1;
        break;
      case "ready":
        state.ready += 1;
        break;
      case "partial":
        state.partial += 1;
        break;
      case "failed":
        state.failed += 1;
        break;
      default:
        break;
    }
  }
  return state;
}

const MOCK_SUBTITLE_MODELS = [
  {
    id: "large-v3-turbo",
    label: "Large v3 Turbo",
    description: "速度与识别质量平衡，推荐大多数 NVIDIA GPU 机器使用。",
    sizeBytes: 1617884929,
    recommended: true,
  },
  {
    id: "large-v3",
    label: "Large v3",
    description: "识别质量最高，占用显存与时间明显更多。",
    sizeBytes: 3087284237,
    recommended: false,
  },
  {
    id: "medium",
    label: "Medium",
    description: "低显存或纯 CPU 可用，速度较慢。",
    sizeBytes: 1527906378,
    recommended: false,
  },
  {
    id: "small",
    label: "Small",
    description: "低配 CPU 兜底，速度最快但质量较低。",
    sizeBytes: 483546902,
    recommended: false,
  },
];
const mockInstalledModels = new Set<string>(["large-v3-turbo"]);
const mockModelDownloads = new Map<string, SubtitleDownloadState>();
let mockSubtitleConfig: SubtitleConfig = {
  pythonPath: "",
  modelId: "large-v3-turbo",
  modelDir: "",
  device: "auto",
  computeType: "auto",
  language: "ja",
  translateZh: true,
  writeSidecar: true,
  style: "warm",
  downloadSource: "auto",
  concurrency: 3,
};
const mockSubtitleEnvironment: SubtitleEnvironmentStatus = {
  pythonPath: "runtime\\python\\python.exe",
  source: "bundled",
  available: true,
  version: "1.2.1",
};

function mockSubtitleSetup(): SubtitleSetupState {
  const models = MOCK_SUBTITLE_MODELS.map((model) => {
    const installed = mockInstalledModels.has(model.id);
    const download =
      mockModelDownloads.get(model.id) ??
      ({
        modelId: model.id,
        status: "idle",
        progress: installed ? 1 : 0,
        downloadedBytes: installed ? model.sizeBytes : 0,
        totalBytes: model.sizeBytes,
        updatedAt: Date.now(),
      } satisfies SubtitleDownloadState);
    return {
      ...model,
      installed,
      path: `subtitles/models/${model.id}`,
      download,
    };
  });
  const modelReady =
    mockSubtitleConfig.modelDir.trim() !== "" || mockInstalledModels.has(mockSubtitleConfig.modelId);
  return {
    config: { ...mockSubtitleConfig },
    resolvedModelDir:
      mockSubtitleConfig.modelDir.trim() || `subtitles/models/${mockSubtitleConfig.modelId}`,
    models,
    environment: { ...mockSubtitleEnvironment },
    modelReady,
    modelProblem: modelReady ? undefined : "字幕模型尚未下载",
    ready: modelReady && mockSubtitleEnvironment.available,
    backfillPending: [...mockSubtitles.values()].filter((record) => record.hasZh && !record.hasAss)
      .length,
    backfillReady: true,
  };
}

let playlistClock = 0;
let mockPlaylists: MockPlaylist[] = [
  { id: 1, name: "周末观影", createdAt: 1, updatedAt: 1, members: [{ videoId: 1, addedAt: 2 }, { videoId: 4, addedAt: 1 }] },
  { id: 2, name: "稍后细看", createdAt: 1, updatedAt: 1, members: [{ videoId: 2, addedAt: 1 }] },
  { id: 3, name: "多段作品合集", createdAt: 1, updatedAt: 1, members: [{ videoId: 5, addedAt: 1 }, { videoId: 6, addedAt: 2 }] },
];
let nextPlaylistId = 4;
const activeVideo = (id: number) => videos.find((video) => video.id === id && video.deletedAt === 0);
const playlistView = (playlist: MockPlaylist): Playlist => ({
  id: playlist.id,
  name: playlist.name,
  builtIn: false,
  count: playlist.members.filter((member) => activeVideo(member.videoId)).length,
  createdAt: playlist.createdAt,
  updatedAt: playlist.updatedAt,
});
const playlistFail = (message: string): Promise<never> => Promise.reject(new Error(message));

videos = videos.map((video) =>
  [1, 2, 3].includes(video.id)
    ? { ...video, watchLaterAt: Date.now() - video.id * 60_000 }
    : video,
);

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

  videoSubtitle: (videoId) => Promise.resolve(subtitleStateFor(videoId)),
  enqueueVideoSubtitle: (videoId, force) => {
    void force;
    subtitleRecord(videoId, mockSubtitlePaused ? "paused" : "queued");
    return afterWrite(subtitleStateFor(videoId));
  },
  backfillVideoSubtitle: (videoId) => {
    const existing = mockSubtitles.get(videoId);
    if (!existing || !existing.hasZh) {
      return Promise.reject(new Error("该影片还没有中文字幕，无法回填双语"));
    }
    mockSubtitles.set(videoId, {
      ...existing,
      status: "ready",
      hasAss: true,
      message: "已回填日文并生成中日双语字幕",
      sidecarFiles: ["SSIS-001.ass", "SSIS-001.srt"],
      updatedAt: Date.now(),
    });
    return afterWrite(subtitleStateFor(videoId));
  },
  backfillMissingSubtitles: () => {
    let queued = 0;
    for (const [videoId, record] of mockSubtitles) {
      if (!record.hasZh || record.hasAss) continue;
      mockSubtitles.set(videoId, { ...record, status: "ready", hasAss: true });
      queued += 1;
    }
    return afterWrite(queued);
  },
  cancelVideoSubtitle: (videoId) => {
    subtitleRecord(videoId, "cancelled");
    return afterWrite(undefined);
  },
  deleteVideoSubtitle: (videoId) => {
    mockSubtitles.delete(videoId);
    return afterWrite(undefined);
  },
  subtitlePipelineState: () => Promise.resolve(subtitlePipelineFor()),
  setSubtitlePipelinePaused: (paused) => {
    mockSubtitlePaused = paused;
    for (const record of mockSubtitles.values()) {
      if (paused && (record.status === "queued" || record.status === "running")) {
        subtitleRecord(record.videoId, "paused");
      } else if (!paused && record.status === "paused") {
        subtitleRecord(record.videoId, "queued");
      }
    }
    return afterWrite(subtitlePipelineFor());
  },
  subtitleSetup: () => Promise.resolve(mockSubtitleSetup()),
  setSubtitleConfig: (config) => {
    mockSubtitleConfig = { ...config };
    return afterWrite(undefined);
  },
  probeSubtitleEnvironment: () => Promise.resolve({ ...mockSubtitleEnvironment }),
  startSubtitleModelDownload: (modelId, source) => {
    const total = MOCK_SUBTITLE_MODELS.find((model) => model.id === modelId)?.sizeBytes ?? 0;
    const state: SubtitleDownloadState = {
      modelId,
      status: "downloading",
      progress: 0.42,
      downloadedBytes: Math.round(total * 0.42),
      totalBytes: total,
      currentFile: "model.bin",
      source: source || mockSubtitleConfig.downloadSource,
      updatedAt: Date.now(),
    };
    mockModelDownloads.set(modelId, state);
    return afterWrite(state);
  },
  cancelSubtitleModelDownload: (modelId) => {
    const state: SubtitleDownloadState = {
      modelId,
      status: "idle",
      progress: 0,
      downloadedBytes: 0,
      totalBytes: MOCK_SUBTITLE_MODELS.find((model) => model.id === modelId)?.sizeBytes ?? 0,
      updatedAt: Date.now(),
    };
    mockModelDownloads.set(modelId, state);
    return afterWrite(state);
  },
  deleteSubtitleModel: (modelId) => {
    mockInstalledModels.delete(modelId);
    mockModelDownloads.delete(modelId);
    return afterWrite(undefined);
  },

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

  listPlaylists: () =>
    Promise.resolve([
      {
        id: 0,
        name: "稍后再看",
        builtIn: true,
        count: videos.filter((video) => video.deletedAt === 0 && video.watchLaterAt > 0).length,
        createdAt: 0,
        updatedAt: 0,
      },
      ...mockPlaylists.map(playlistView),
    ]),
  playlistVideos: (playlistId) => {
    if (playlistId === 0) {
      return Promise.resolve(
        videos
          .filter((video) => video.deletedAt === 0 && video.watchLaterAt > 0)
          .sort((a, b) => b.watchLaterAt - a.watchLaterAt || b.id - a.id),
      );
    }
    const playlist = mockPlaylists.find((item) => item.id === playlistId);
    if (!playlist) return playlistFail("playlist not found");
    return Promise.resolve(
      [...playlist.members]
        .sort((a, b) => b.addedAt - a.addedAt || b.videoId - a.videoId)
        .map((member) => activeVideo(member.videoId))
        .filter((video): video is Video => video != null),
    );
  },
  playlistsForVideo: (videoId) => {
    const video = activeVideo(videoId);
    if (!video) return playlistFail("video not found");
    return Promise.resolve([
      ...(video.watchLaterAt > 0 ? [0] : []),
      ...mockPlaylists
        .filter((playlist) => playlist.members.some((member) => member.videoId === videoId))
        .map((playlist) => playlist.id),
    ]);
  },
  createPlaylist: (name) => {
    const value = name.trim();
    if (!value) return playlistFail("playlist name is empty");
    if (Array.from(value).length > 30) return playlistFail("playlist name is too long");
    const lower = value.toLowerCase();
    if (
      lower === "稍后再看" ||
      mockPlaylists.some((playlist) => playlist.name.toLowerCase() === lower)
    ) {
      return playlistFail("playlist name already exists");
    }
    const created: MockPlaylist = {
      id: nextPlaylistId++,
      name: value,
      createdAt: ++playlistClock,
      updatedAt: playlistClock,
      members: [],
    };
    mockPlaylists = [...mockPlaylists, created];
    return afterWrite(playlistView(created));
  },
  renamePlaylist: (id, name) => {
    const playlist = mockPlaylists.find((item) => item.id === id);
    if (!playlist) return playlistFail("playlist not found");
    const value = name.trim();
    if (!value) return playlistFail("playlist name is empty");
    if (Array.from(value).length > 30) return playlistFail("playlist name is too long");
    const lower = value.toLowerCase();
    if (
      lower === "稍后再看" ||
      mockPlaylists.some((item) => item.id !== id && item.name.toLowerCase() === lower)
    ) {
      return playlistFail("playlist name already exists");
    }
    playlist.name = value;
    playlist.updatedAt = ++playlistClock;
    return afterWrite(playlistView(playlist));
  },
  deletePlaylist: (id) => {
    const playlist = mockPlaylists.find((item) => item.id === id);
    if (!playlist) return playlistFail("playlist not found");
    mockPlaylists = mockPlaylists.filter((item) => item.id !== id);
    return afterWrite(undefined);
  },
  setPlaylistMembership: (playlistId, videoIds, member) => {
    if (playlistId === 0) {
      const now = Date.now();
      videos = videos.map((video) =>
        videoIds.includes(video.id) && video.deletedAt === 0
          ? {
              ...video,
              watchLaterAt: member ? video.watchLaterAt || now : 0,
            }
          : video,
      );
      return afterWrite(undefined);
    }
    const playlist = mockPlaylists.find((item) => item.id === playlistId);
    if (!playlist) return playlistFail("playlist not found");
    if (member) {
      for (const videoId of videoIds) {
        if (!activeVideo(videoId) || playlist.members.some((entry) => entry.videoId === videoId)) {
          continue;
        }
        playlist.members.push({ videoId, addedAt: ++playlistClock });
      }
    } else {
      playlist.members = playlist.members.filter((entry) => !videoIds.includes(entry.videoId));
    }
    playlist.updatedAt = ++playlistClock;
    return afterWrite(undefined);
  },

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
