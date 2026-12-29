// The data contract between views and the backend.
//
// Two transports exist for the same Go façade (`api.Library`): the desktop app
// calls generated Wails bindings, the LAN web client speaks JSON over HTTP.
// Views must not care which one they are running on, so they call `client.*`
// and the entry module decides what sits behind it:
//
//   main.tsx          configureClient(wailsClient)
//   mobile/main.tsx   configureClient(httpClient)
//
// Only capabilities that *both* clients can perform belong here. Anything a
// browser cannot do (file pickers, cover frame selection, cloud drive setup,
// server control, launching a local player) stays in the platform module and is
// imported directly by platform code; the shared contract lives here.
import type {
  ActorProfile,
  ActorSummary,
  ContentDuplicateGroup,
  ContentScanStatus,
  Highlight,
  HighlightItem,
  JavDetail,
  JavDBSnapshot,
  JavDuplicateGroup,
  JavTask,
  JavTaskOverview,
  Playlist,
  PreviewState,
  SimilarVideo,
  SubtitleConfig,
  SubtitleDownloadState,
  SubtitleEnvironmentStatus,
  SubtitlePipelineState,
  SubtitleSetupState,
  TaskCenterDetail,
  TaskCenterPage,
  TaskQuery,
  TaskRecord,
  TrashSnapshot,
  VideoSubtitleState,
  Video,
} from "../types";

export interface MuseClient {
  // ---- library reads ----
  listVideos(): Promise<Video[]>;
  searchVideos(keyword: string): Promise<Video[]>;
  listActors(): Promise<ActorSummary[]>;
  videosByActor(name: string): Promise<Video[]>;
  /** 详情页底部的「类似影片」：按相似度排序，limit 省略时由后端决定条数。 */
  similarVideos(videoId: number, limit?: number): Promise<SimilarVideo[]>;
  /** 某位演员的档案（头像 / 生日 / 身高三围）；还没补全时为 null。 */
  actorProfile(name: string): Promise<ActorProfile | null>;
  /** 全库已生成的精彩时刻（按完成时间倒序），附带所属影片读模型。 */
  listHighlights(): Promise<HighlightItem[]>;
  /**
   * 一部影片的全部精彩时刻，**每个状态都返回**（排队 / 生成中 / 完成 / 失败）。
   *
   * 失败行要不要出现是平台自己的事：桌面端展示失败卡并提供重试，手机端没有写
   * 入口，用 `mobileVisibleHighlights` 自己过滤掉 failed。
   */
  listVideoHighlights(videoId: number): Promise<Highlight[]>;
  /**
   * 确保一部影片的悬停 / 长按预览片可用：缓存命中立即返回 ready，否则入队并返回
   * pending，由调用方按需轮询。属于静默内存队列，不进入统一任务中心。
   */
  ensureVideoPreview(videoId: number): Promise<PreviewState>;

  // ---- scrape reads ----
  videoJav(id: number): Promise<JavDetail | null>;
  videoJavTask(id: number): Promise<JavTask | null>;
  javdbSnapshot(id: number): Promise<JavDBSnapshot | null>;
  listJavTaskOverviews(): Promise<JavTaskOverview[]>;

  // ---- unified task center ----
  queryTasks(query: TaskQuery): Promise<TaskCenterPage>;
  taskDetail(id: number): Promise<TaskCenterDetail>;
  pauseTask(id: number): Promise<void>;
  resumeTask(id: number): Promise<void>;
  cancelTask(id: number): Promise<void>;
  retryTask(id: number): Promise<TaskRecord>;

  // ---- subtitle pipeline ----
  videoSubtitle(videoId: number): Promise<VideoSubtitleState>;
  enqueueVideoSubtitle(videoId: number, force?: boolean): Promise<VideoSubtitleState>;
  /** 把已有中文字幕翻译回日文，生成双语 ASS（不重新识别）。 */
  backfillVideoSubtitle(videoId: number): Promise<VideoSubtitleState>;
  /** 为所有缺双语 ASS 的历史中文字幕排队回填，返回排队数量。 */
  backfillMissingSubtitles(): Promise<number>;
  cancelVideoSubtitle(videoId: number): Promise<void>;
  deleteVideoSubtitle(videoId: number): Promise<void>;
  subtitlePipelineState(): Promise<SubtitlePipelineState>;
  setSubtitlePipelinePaused(paused: boolean): Promise<SubtitlePipelineState>;
  subtitleSetup(): Promise<SubtitleSetupState>;
  setSubtitleConfig(config: SubtitleConfig): Promise<void>;
  probeSubtitleEnvironment(force?: boolean): Promise<SubtitleEnvironmentStatus>;
  startSubtitleModelDownload(modelId: string, source?: string): Promise<SubtitleDownloadState>;
  cancelSubtitleModelDownload(modelId: string): Promise<SubtitleDownloadState>;
  deleteSubtitleModel(modelId: string): Promise<void>;

  // ---- duplicate reads ----
  listJavDuplicates(includeIgnored?: boolean): Promise<JavDuplicateGroup[]>;
  listContentDuplicates(includeIgnored?: boolean): Promise<ContentDuplicateGroup[]>;
  contentScanStatus(): Promise<ContentScanStatus>;

  // ---- trash and archive ----
  listTrash(): Promise<TrashSnapshot>;
  listArchived(): Promise<Video[]>;

  // ---- playlists ----
  /** 置顶的稍后再看（id 0）排第一，其后是自定义片单。 */
  listPlaylists(): Promise<Playlist[]>;
  /** 片单内仍有效的影片，最新加入在前；id 0 是稍后再看。 */
  playlistVideos(playlistId: number): Promise<Video[]>;
  /** 一部影片当前所属的片单 id（含 0 稍后再看）。 */
  playlistsForVideo(videoId: number): Promise<number[]>;
  createPlaylist(name: string): Promise<Playlist>;
  renamePlaylist(id: number, name: string): Promise<Playlist>;
  deletePlaylist(id: number): Promise<void>;
  /** 把一组影片加入 / 移出一个片单；id 0 即稍后再看。 */
  setPlaylistMembership(playlistId: number, videoIds: number[], member: boolean): Promise<void>;

  // ---- writes ----
  updateVideoInfo(id: number, title: string, notes: string): Promise<Video>;
  likeVideo(id: number): Promise<Video>;
  clearVideoLikes(id: number): Promise<Video>;
  setVideoWatchLater(id: number, watchLater: boolean): Promise<Video>;
  removeVideo(id: number): Promise<void>;
  restoreVideo(id: number): Promise<void>;
  deleteVideoPermanently(id: number): Promise<void>;
  emptyTrash(): Promise<number>;
  clearArchivedVideos(): Promise<number>;
  ignoreJavDuplicate(key: string): Promise<void>;
  ignoreContentDuplicate(hash: string): Promise<void>;
  reverifyContentDuplicate(hash: string): Promise<void>;
  confirmContentDuplicate(hash: string): Promise<void>;
  scanContentDuplicates(): Promise<ContentScanStatus>;
}

let impl: MuseClient | null = null;

/**
 * Binds the transport for this client. Called once from the entry module before
 * anything renders; a second call replaces the previous binding.
 */
export function configureClient(next: MuseClient): void {
  impl = next;
}

function bound(): MuseClient {
  if (!impl) {
    throw new Error(
      "Muse client 未配置：入口模块必须在渲染前调用 configureClient()。",
    );
  }
  return impl;
}

/**
 * The active transport. Each member is a stable function reference so it can be
 * passed straight to `useLiveQuery` without re-triggering reads on re-render.
 */
export const client: MuseClient = {
  listVideos: () => bound().listVideos(),
  searchVideos: (keyword) => bound().searchVideos(keyword),
  listActors: () => bound().listActors(),
  videosByActor: (name) => bound().videosByActor(name),
  similarVideos: (videoId, limit) => bound().similarVideos(videoId, limit),
  actorProfile: (name) => bound().actorProfile(name),
  listHighlights: () => bound().listHighlights(),
  listVideoHighlights: (videoId) => bound().listVideoHighlights(videoId),
  ensureVideoPreview: (videoId) => bound().ensureVideoPreview(videoId),

  videoJav: (id) => bound().videoJav(id),
  videoJavTask: (id) => bound().videoJavTask(id),
  javdbSnapshot: (id) => bound().javdbSnapshot(id),
  listJavTaskOverviews: () => bound().listJavTaskOverviews(),
  queryTasks: (query) => bound().queryTasks(query),
  taskDetail: (id) => bound().taskDetail(id),
  pauseTask: (id) => bound().pauseTask(id),
  resumeTask: (id) => bound().resumeTask(id),
  cancelTask: (id) => bound().cancelTask(id),
  retryTask: (id) => bound().retryTask(id),
  videoSubtitle: (videoId) => bound().videoSubtitle(videoId),
  enqueueVideoSubtitle: (videoId, force) => bound().enqueueVideoSubtitle(videoId, force),
  backfillVideoSubtitle: (videoId) => bound().backfillVideoSubtitle(videoId),
  backfillMissingSubtitles: () => bound().backfillMissingSubtitles(),
  cancelVideoSubtitle: (videoId) => bound().cancelVideoSubtitle(videoId),
  deleteVideoSubtitle: (videoId) => bound().deleteVideoSubtitle(videoId),
  subtitlePipelineState: () => bound().subtitlePipelineState(),
  setSubtitlePipelinePaused: (paused) => bound().setSubtitlePipelinePaused(paused),
  subtitleSetup: () => bound().subtitleSetup(),
  setSubtitleConfig: (config) => bound().setSubtitleConfig(config),
  probeSubtitleEnvironment: (force) => bound().probeSubtitleEnvironment(force),
  startSubtitleModelDownload: (modelId, source) =>
    bound().startSubtitleModelDownload(modelId, source),
  cancelSubtitleModelDownload: (modelId) => bound().cancelSubtitleModelDownload(modelId),
  deleteSubtitleModel: (modelId) => bound().deleteSubtitleModel(modelId),

  listJavDuplicates: (includeIgnored) => bound().listJavDuplicates(includeIgnored),
  listContentDuplicates: (includeIgnored) => bound().listContentDuplicates(includeIgnored),
  contentScanStatus: () => bound().contentScanStatus(),

  listTrash: () => bound().listTrash(),
  listArchived: () => bound().listArchived(),

  listPlaylists: () => bound().listPlaylists(),
  playlistVideos: (playlistId) => bound().playlistVideos(playlistId),
  playlistsForVideo: (videoId) => bound().playlistsForVideo(videoId),
  createPlaylist: (name) => bound().createPlaylist(name),
  renamePlaylist: (id, name) => bound().renamePlaylist(id, name),
  deletePlaylist: (id) => bound().deletePlaylist(id),
  setPlaylistMembership: (playlistId, videoIds, member) =>
    bound().setPlaylistMembership(playlistId, videoIds, member),

  updateVideoInfo: (id, title, notes) => bound().updateVideoInfo(id, title, notes),
  likeVideo: (id) => bound().likeVideo(id),
  clearVideoLikes: (id) => bound().clearVideoLikes(id),
  setVideoWatchLater: (id, watchLater) => bound().setVideoWatchLater(id, watchLater),
  removeVideo: (id) => bound().removeVideo(id),
  restoreVideo: (id) => bound().restoreVideo(id),
  deleteVideoPermanently: (id) => bound().deleteVideoPermanently(id),
  emptyTrash: () => bound().emptyTrash(),
  clearArchivedVideos: () => bound().clearArchivedVideos(),
  ignoreJavDuplicate: (key) => bound().ignoreJavDuplicate(key),
  ignoreContentDuplicate: (hash) => bound().ignoreContentDuplicate(hash),
  reverifyContentDuplicate: (hash) => bound().reverifyContentDuplicate(hash),
  confirmContentDuplicate: (hash) => bound().confirmContentDuplicate(hash),
  scanContentDuplicates: () => bound().scanContentDuplicates(),
};
