// MuseClient implementation for the LAN web client: every call forwards to the
// JSON endpoints in services/http.ts.
//
// Imported only by the mobile entry (src/mobile/main.tsx). The naming differs
// from the desktop module by design — both are thin, so the mapping lives here
// rather than in the views.
import type { MuseClient } from "./client";
import * as http from "./http";

export const httpClient: MuseClient = {
  listVideos: () => http.listVideos(),
  searchVideos: (keyword) => http.listVideos(keyword),
  listActors: () => http.listActors(),
  videosByActor: (name) => http.videosByActor(name),
  similarVideos: (id, limit) => http.similarVideos(id, limit ?? 0),
  // 浏览器没有为单个演员查档案的端点。演员索引里本来就带着档案，按名字（或已合并的
  // 艺名）在同一份数据里取，省掉一个新端点，代价是这一次多拉一份演员列表。
  actorProfile: async (name) => {
    const actors = await http.listActors();
    return actors.find((a) => a.name === name || a.aliases?.includes(name))?.profile ?? null;
  },
  listHighlights: () => http.listHighlights(),
  listVideoHighlights: (videoId) => http.listVideoHighlights(videoId),
  ensureVideoPreview: (videoId) => http.ensureVideoPreview(videoId),

  videoJav: (id) => http.javDetail(id),
  videoJavTask: (id) => http.javTask(id),
  javdbSnapshot: (id) => http.javDBSnapshot(id),
  listJavTaskOverviews: () => http.listJavTasks(),
  queryTasks: (query) => http.queryTasks(query),
  taskDetail: (id) => http.taskDetail(id),
  pauseTask: (id) => http.pauseTask(id),
  resumeTask: (id) => http.resumeTask(id),
  cancelTask: (id) => http.cancelTask(id),
  retryTask: (id) => http.retryTask(id),
  videoSubtitle: (videoId) => http.videoSubtitle(videoId),
  enqueueVideoSubtitle: (videoId, force) => http.enqueueVideoSubtitle(videoId, force),
  backfillVideoSubtitle: (videoId) => http.backfillVideoSubtitle(videoId),
  backfillMissingSubtitles: () => http.backfillMissingSubtitles(),
  cancelVideoSubtitle: (videoId) => http.cancelVideoSubtitle(videoId),
  deleteVideoSubtitle: (videoId) => http.deleteVideoSubtitle(videoId),
  subtitlePipelineState: () => http.subtitlePipelineState(),
  setSubtitlePipelinePaused: (paused) => http.setSubtitlePipelinePaused(paused),
  subtitleSetup: () => http.subtitleSetup(),
  setSubtitleConfig: (config) => http.setSubtitleConfig(config),
  probeSubtitleEnvironment: (force) => http.probeSubtitleEnvironment(force ?? true),
  startSubtitleModelDownload: (modelId, source) =>
    http.startSubtitleModelDownload(modelId, source ?? ""),
  cancelSubtitleModelDownload: (modelId) => http.cancelSubtitleModelDownload(modelId),
  deleteSubtitleModel: (modelId) => http.deleteSubtitleModel(modelId),

  listJavDuplicates: (includeIgnored) => http.listJavDuplicates(includeIgnored),
  listContentDuplicates: (includeIgnored) => http.listContentDuplicates(includeIgnored),
  contentScanStatus: () => http.contentScanStatus(),

  listTrash: () => http.listTrash(),
  listArchived: () => http.listArchived(),

  listPlaylists: () => http.listPlaylists(),
  playlistVideos: (id) => http.playlistVideos(id),
  playlistsForVideo: (videoId) => http.playlistsForVideo(videoId),
  createPlaylist: (name) => http.createPlaylist(name),
  renamePlaylist: (id, name) => http.renamePlaylist(id, name),
  deletePlaylist: (id) => http.deletePlaylist(id),
  setPlaylistMembership: (playlistId, videoIds, member) =>
    http.setPlaylistMembership(playlistId, videoIds, member),

  updateVideoInfo: (id, title, notes) => http.updateVideoInfo(id, title, notes),
  likeVideo: (id) => http.likeVideo(id),
  clearVideoLikes: (id) => http.clearVideoLikes(id),
  setVideoWatchLater: (id, watchLater) => http.setVideoWatchLater(id, watchLater),
  removeVideo: (id) => http.removeVideo(id),
  restoreVideo: (id) => http.restoreVideo(id),
  deleteVideoPermanently: (id) => http.deleteVideoPermanently(id),
  emptyTrash: () => http.emptyTrash(),
  clearArchivedVideos: () => http.clearArchivedVideos(),
  ignoreJavDuplicate: (key) => http.ignoreJavDuplicate(key),
  ignoreContentDuplicate: (hash) => http.ignoreContentDuplicate(hash),
  reverifyContentDuplicate: (hash) => http.reverifyContentDuplicate(hash),
  confirmContentDuplicate: (hash) => http.confirmContentDuplicate(hash),
  scanContentDuplicates: () => http.scanContentDuplicates(),
};
