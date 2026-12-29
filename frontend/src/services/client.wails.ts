// MuseClient implementation for the desktop app: every call forwards to the
// generated Wails bindings through services/api.ts.
//
// Imported only by the desktop entry (src/main.tsx), so the Wails-specific
// module graph never reaches the LAN web bundle.
import type { MuseClient } from "./client";
import * as api from "./api";

export const wailsClient: MuseClient = {
  listVideos: () => api.listVideos(),
  searchVideos: (keyword) => api.searchVideos(keyword),
  listActors: () => api.listActors(),
  videosByActor: (name) => api.videosByActor(name),
  similarVideos: (id, limit) => api.similarVideos(id, limit ?? 0),
  actorProfile: (name) => api.actorProfile(name),
  listHighlights: () => api.listHighlights(),
  listVideoHighlights: (videoId) => api.listVideoHighlights(videoId),
  ensureVideoPreview: (videoId) => api.ensureVideoPreview(videoId),

  videoJav: (id) => api.videoJav(id),
  videoJavTask: (id) => api.videoJavTask(id),
  javdbSnapshot: (id) => api.javdbSnapshot(id),
  listJavTaskOverviews: () => api.listJavTaskOverviews(),
  queryTasks: (query) => api.queryTasks(query),
  taskDetail: (id) => api.taskDetail(id),
  pauseTask: (id) => api.pauseTask(id),
  resumeTask: (id) => api.resumeTask(id),
  cancelTask: (id) => api.cancelTask(id),
  retryTask: (id) => api.retryTask(id),
  videoSubtitle: (videoId) => api.getVideoSubtitle(videoId),
  enqueueVideoSubtitle: (videoId, force) => api.enqueueVideoSubtitle(videoId, force),
  backfillVideoSubtitle: (videoId) => api.backfillVideoSubtitle(videoId),
  backfillMissingSubtitles: () => api.backfillMissingSubtitles(),
  cancelVideoSubtitle: (videoId) => api.cancelVideoSubtitle(videoId),
  deleteVideoSubtitle: (videoId) => api.deleteVideoSubtitle(videoId),
  subtitlePipelineState: () => api.getSubtitlePipelineState(),
  setSubtitlePipelinePaused: (paused) => api.setSubtitlePipelinePaused(paused),
  subtitleSetup: () => api.getSubtitleSetup(),
  setSubtitleConfig: (config) => api.setSubtitleConfig(config),
  probeSubtitleEnvironment: (force) => api.probeSubtitleEnvironment(force ?? true),
  startSubtitleModelDownload: (modelId, source) =>
    api.startSubtitleModelDownload(modelId, source ?? ""),
  cancelSubtitleModelDownload: (modelId) => api.cancelSubtitleModelDownload(modelId),
  deleteSubtitleModel: (modelId) => api.deleteSubtitleModel(modelId),

  listJavDuplicates: (includeIgnored) => api.listJavDuplicates(includeIgnored),
  listContentDuplicates: (includeIgnored) => api.listContentDuplicates(includeIgnored),
  contentScanStatus: () => api.contentScanStatus(),

  listTrash: () => api.listTrash(),
  listArchived: () => api.listArchived(),

  listPlaylists: () => api.listPlaylists(),
  playlistVideos: (id) => api.playlistVideos(id),
  playlistsForVideo: (videoId) => api.playlistsForVideo(videoId),
  createPlaylist: (name) => api.createPlaylist(name),
  renamePlaylist: (id, name) => api.renamePlaylist(id, name),
  deletePlaylist: (id) => api.deletePlaylist(id),
  setPlaylistMembership: (playlistId, videoIds, member) =>
    api.setPlaylistMembership(playlistId, videoIds, member),

  updateVideoInfo: (id, title, notes) => api.updateVideoInfo(id, title, notes),
  likeVideo: (id) => api.likeVideo(id),
  clearVideoLikes: (id) => api.clearVideoLikes(id),
  setVideoWatchLater: (id, watchLater) => api.setVideoWatchLater(id, watchLater),
  removeVideo: (id) => api.removeVideo(id),
  restoreVideo: (id) => api.restoreVideo(id),
  deleteVideoPermanently: (id) => api.deleteVideoPermanently(id),
  emptyTrash: () => api.emptyTrash(),
  clearArchivedVideos: () => api.clearArchivedVideos(),
  ignoreJavDuplicate: (key) => api.ignoreJavDuplicate(key),
  ignoreContentDuplicate: (hash) => api.ignoreContentDuplicate(hash),
  reverifyContentDuplicate: (hash) => api.reverifyContentDuplicate(hash),
  confirmContentDuplicate: (hash) => api.confirmContentDuplicate(hash),
  scanContentDuplicates: () => api.scanContentDuplicates(),
};
