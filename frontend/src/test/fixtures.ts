import type {
  Highlight,
  HighlightItem,
  HighlightPreview,
  PreviewBatchState,
  PreviewState,
  TaskRecord,
  Video,
} from "../types";

/**
 * Test fixtures for the view-model layer.
 *
 * `makeVideo` starts from a complete, unremarkable favorite and every test
 * overrides only the fields it is about. A partial default would make each test
 * restate the same eight unrelated fields, and a shape change in `video.Video`
 * would break dozens of assertions instead of one constructor.
 */
export function makeVideo(overrides: Partial<Video> = {}): Video {
  return {
    id: 1,
    path: "D:\\library\\sample.mp4",
    fileName: "sample.mp4",
    fileSize: 1024 * 1024 * 1024,
    durationMs: 7_423_420,
    width: 1920,
    height: 1080,
    frameRate: 23.976,
    bitrate: 8_000_000,
    videoCodec: "h264",
    audioCodec: "aac",
    thumbnailPath: "",
    createdAt: 1_700_000_000_000,
    updatedAt: 1_700_000_000_000,
    lastOpenedAt: 0,
    watchLaterAt: 0,
    status: "available",
    volumeOffline: false,
    volumeRoot: "D:\\",
    title: "",
    notes: "",
    javCode: "",
    collectionCode: "",
    collectionPart: "",
    javTitle: "",
    javTitleZh: "",
    actors: [],
    tags: [],
    javdbRating: 0,
    javdbRatingCount: 0,
    mosaicRestored: false,
    customCoverAt: 0,
    likeCount: 0,
    coverSource: "thumbnail",
    scrapedCoverPath: "",
    allowScrapedCover: false,
    contentHash: "",
    hashVersion: 0,
    sourceId: 0,
    remotePath: "",
    sourceName: "",
    sourceOffline: false,
    sourceEnabled: false,
    backedUp: false,
    hasZh: false,
    cloudUrl: "",
    deletedAt: 0,
    deleteReason: "",
    archiveSourceName: "",
    ...overrides,
  };
}

/**
 * One 精彩时刻 row. Defaults to a finished 1:30 screenshot: the commonest row on
 * screen, so a test about the range rules or the failure states only states the
 * fields it is actually about.
 */
export function makeHighlight(overrides: Partial<Highlight> = {}): Highlight {
  return {
    id: 1,
    videoId: 1,
    kind: "moment",
    startMs: 90_000,
    endMs: 0,
    mediaPath: "highlights/h-1-1700000000000000000-1.jpg",
    status: "ready",
    error: "",
    createdAt: 1_700_000_000_000,
    updatedAt: 1_700_000_000_000,
    finishedAt: 1_700_000_000_000,
    ...overrides,
  };
}

/**
 * One unsaved preview of a 5 s range. The request it was rendered for is part of
 * the record, which is what lets a form tell "this is my current input" from
 * "this is what I typed a moment ago".
 */
export function makeHighlightPreview(overrides: Partial<HighlightPreview> = {}): HighlightPreview {
  return {
    path: "preview/p-1-90000-95000-1700000000000000000-1.gif",
    kind: "range",
    startMs: 90_000,
    endMs: 95_000,
    bytes: 1_200_000,
    fps: 50,
    ...overrides,
  };
}

/** One on-demand hover / long-press preview state, ready by default. */
export function makePreviewState(overrides: Partial<PreviewState> = {}): PreviewState {
  return {
    status: "ready",
    mediaPath: "previews/pv-1.mp4",
    updatedAt: 1_700_000_000_000,
    ...overrides,
  };
}

/** One background full-library preview-batch snapshot, running with progress. */
export function makePreviewBatchState(
  overrides: Partial<PreviewBatchState> = {},
): PreviewBatchState {
  return {
    status: "running",
    auto: true,
    total: 1423,
    checked: 335,
    generated: 312,
    skipped: 20,
    failed: 3,
    currentVideoId: 42,
    currentName: "sample.mp4",
    elapsedMs: 18 * 60_000,
    etaMs: 42 * 60_000,
    ...overrides,
  };
}

/** One entry returned by the library-wide 精彩时刻 gallery endpoint. */
export function makeHighlightItem(
  highlightOverrides: Partial<Highlight> = {},
  videoOverrides: Partial<Video> = {},
): HighlightItem {
  const video = makeVideo(videoOverrides);
  return {
    highlight: makeHighlight({ videoId: video.id, ...highlightOverrides }),
    video,
  };
}

/** One unified background task, queued by default. */
export function makeTask(overrides: Partial<TaskRecord> = {}): TaskRecord {
  return {
    id: 1,
    type: "scrape",
    title: "刮削影片信息",
    trigger: "manual",
    priority: 0,
    executor: "scrape",
    state: "queued",
    progress: { done: 0, total: 0, failed: 0 },
    attempts: 0,
    maxAttempts: 4,
    createdAt: 1_700_000_000_000,
    updatedAt: 1_700_000_000_000,
    ...overrides,
  };
}
