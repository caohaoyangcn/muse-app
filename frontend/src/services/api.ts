import {
  AddVideos,
  AddVideoHighlight,
  AddVideoHighlightFromPreview,
  AddWatchDir,
  AddCloudVideos,
  ArchiveCloudConnection,
  EnableCloudConnection,
  BrowseCloud,
  ClearVideoLikes,
  CloudStorageAvailable,
  DeleteCloudConnection,
  DeleteVideoHighlight,
  DiscardVideoHighlightPreview,
  CopyPath,
  DeleteVideoPermanently,
  EmptyTrash as EmptyTrashBinding,
  EnsureVideoPreview,
  GetPreviewBatchState,
  PausePreviewBatch,
  RecheckPreviewBatch,
  ResumePreviewBatch,
  SetPreviewBatchAuto,
  GetTrashRetentionDays,
  GetServerPort,
  GetHiddenTags,
  GetTourSeen,
  ListCloudConnections,
  ListArchived,
  ClearArchivedVideos,
  ClearArchivedSource,
  OpenCloudPage,
  SaveCloudConnection,
  TestCloudConnection,
  ListVideos,
  ListHighlights,
  ListVideoHighlights,
  PreviewVideoHighlight,
  ListWatchDirs,
  LikeVideo,
  OpenContainingFolder,
  OpenVideo,
  PickVideoFiles,
  PickWatchDir,
  ResetVideoCover,
  SetVideoScrapedCoverAllowed,
  RefreshStatus,
  PurgeExpiredTrash as PurgeExpiredTrashBinding,
  RemoveVideo,
  RemoveWatchDir,
  RestoreVideo,
  RetryVideoHighlight,
  RescanWatchDirs,
  RefreshVolumes,
  RotateLanAccessKey,
  SearchVideos,
  ServerStatus,
  SetVideoWatchLater,
  SetServerPort,
  SetHiddenTags,
  SetTourSeen,
  SetVideoCover,
  StartServer,
  UpdateVideoInfo,
  StopServer,
  VideoJav,
  VideoJavTask,
  JavDBSnapshot as JavDBSnapshotBinding,
  GetJavDBExtensionInfo,
  GetJavDBSettings,
  SetJavDBSettings,
  RotateJavDBPairingToken,
  SyncJavDB,
  SyncVideoJavDB,
  ListJavTaskOverviews,
  ListActors,
  ListTrash as ListTrashBinding,
  ActorProfile as FetchActorProfile,
  ActorFillStatus as FetchActorFillStatus,
  CancelTask,
  PauseTask,
  QueryTasks,
  GetVideoSubtitle,
  EnqueueVideoSubtitle,
  EnqueueVideoSubtitleBackfill,
  BackfillMissingSubtitles,
  CancelVideoSubtitle,
  DeleteVideoSubtitle,
  GetSubtitlePipelineState,
  SetSubtitlePipelinePaused,
  GetSubtitleSetup,
  SetSubtitleConfig,
  ProbeSubtitleEnvironment,
  StartSubtitleModelDownload,
  CancelSubtitleModelDownload,
  DeleteSubtitleModel,
  ResumeTask,
  RetryTask,
  TaskDetail,
  StartActorFill,
  VideosByActor,
  SimilarVideos,
  MergeActors,
  UnmergeActor,
  ListJavDuplicates,
  IgnoreJavDuplicate,
  ListContentDuplicates,
  IgnoreContentDuplicate,
  ReverifyContentDuplicate,
  ConfirmContentDuplicate,
  ScanContentDuplicates,
  ContentScanStatus as ContentScanStatusBinding,
  ScanFileStatuses,
  FileScanStatus as FileScanStatusBinding,
  ScrapeVideoJav,
  ScrapeVideosJav,
  SetVideoJavOverride,
  SetTrashRetentionDays,
  GetLanAccessKey,
  CheckScrapeConnectivity,
  ClearLLMAPIKey,
  GetLLMSettings,
  SetLLMSettings,
  TestLLMSettings,
  TranslateMissingTitles,
  TranslateVideoTitle,
  RetranslateAllTitles,
  CheckJavCodes,
  ListPlaylists,
  PlaylistVideos as ListPlaylistVideos,
  PlaylistsForVideo,
  CreatePlaylist,
  RenamePlaylist as RenamePlaylistBinding,
  DeletePlaylist,
  SetPlaylistMembership,
  ApplyBackupRestore,
  CancelBackupRestore,
  GetBackupRestoreState,
  GetBackupState,
  ListBackupSnapshots,
  PickBackupRestoreDir,
  PickBackupTargetDir,
  RecheckBackupRestic,
  RunBackupNow,
  SaveBackupTarget,
  SetBackupSchedule,
  StartBackupRestore,
  TestBackupTarget,
} from "../../wailsjs/go/main/App";
import type {
  AddVideoResult,
  ActorFillStatus,
  ActorProfile,
  ActorSummary,
  ServerStartInfo,
  SimilarVideo,
  Video,
  WatchedDir,
  JavDetail,
  ScrapeConnectivity,
  JavDBSnapshot,
  JavDBSettings,
  JavDBExtensionInfo,
  JavTask,
  JavTaskOverview,
  LLMSettings,
  LLMSettingsInput,
  CloudConnection,
  CloudConnectionInput,
  CloudEntry,
  CloudTestResult,
  JavDuplicateGroup,
  ContentDuplicateGroup,
  ContentScanStatus,
  FileScanStatus,
  VolumeChange,
  TrashSnapshot,
  JavCodeCheck,
  Playlist,
  Highlight,
  HighlightItem,
  HighlightPreview,
  PreviewBatchState,
  PreviewState,
  SubtitleConfig,
  SubtitleDownloadState,
  SubtitleEnvironmentStatus,
  SubtitlePipelineState,
  SubtitleSetupState,
  VideoSubtitleState,
  TaskCenterDetail,
  TaskCenterPage,
  TaskQuery,
  TaskRecord,
  BackupRestoreRequest,
  BackupRestoreState,
  BackupSnapshot,
  BackupState,
  BackupTargetInput,
  BackupTestResult,
} from "../types";

/**
 * The only place the frontend touches the backend. Everything goes through
 * the generated Wails bindings (spec-v1.md §23).
 */
export const listVideos = (): Promise<Video[]> => ListVideos();

export const searchVideos = (keyword: string): Promise<Video[]> => SearchVideos(keyword);

export const addVideos = (paths: string[]): Promise<AddVideoResult[]> => AddVideos(paths);

/**
 * 把收藏移入回收站（软删除）。记录、缩略图/封面、分组归属与刮削资料都会保留，
 * 可在回收站恢复；源视频文件永远不会被删除。
 */
export const removeVideo = (id: number): Promise<void> => RemoveVideo(id);

/** 回收站条目与当前保留天数。 */
export const listTrash = (): Promise<TrashSnapshot> => ListTrashBinding();

/** 从回收站恢复一条收藏（同 id、同分组、同资料）。 */
export const restoreVideo = (id: number): Promise<void> => RestoreVideo(id);

/** 彻底删除一条回收站收藏：只清数据库记录与生成的图片，不碰源视频。 */
export const deleteVideoPermanently = (id: number): Promise<void> =>
  DeleteVideoPermanently(id);

/** 清空回收站，返回彻底删除的条目数。 */
export const emptyTrash = (): Promise<number> => EmptyTrashBinding();

/** 停用网盘来源并归档其活动收藏，返回归档数量。 */
export const archiveCloudConnection = (id: number): Promise<number> =>
  ArchiveCloudConnection(id);

/** 重新启用网盘来源；不会自动恢复归档条目。 */
export const enableCloudConnection = (id: number): Promise<void> =>
  EnableCloudConnection(id);

/** 长期保留的网盘归档（回收站的 archived 原因）。 */
export const listArchived = (): Promise<Video[]> => ListArchived();

/** 清空全部归档；源网盘文件不会被删除。 */
export const clearArchivedVideos = (): Promise<number> => ClearArchivedVideos();

/** 清空某个来源的归档；源网盘文件不会被删除。 */
export const clearArchivedSource = (sourceId: number): Promise<number> =>
  ClearArchivedSource(sourceId);

/** 立即清理超过保留期的条目，返回清理数量。 */
export const purgeExpiredTrash = (): Promise<number> => PurgeExpiredTrashBinding();

/** 当前保留天数（默认 14）。 */
export const getTrashRetentionDays = (): Promise<number> => GetTrashRetentionDays();

/** 保存保留天数；缩短后会立即清理已超期条目。 */
export const setTrashRetentionDays = (days: number): Promise<void> =>
  SetTrashRetentionDays(days);

// ---- Video info editing (编辑影片信息) ----

export const updateVideoInfo = (id: number, title: string, notes: string): Promise<Video> =>
  UpdateVideoInfo(id, title, notes);

export const setVideoCover = (id: number, atSec: number): Promise<Video> =>
  SetVideoCover(id, atSec);

export const resetVideoCover = (id: number): Promise<Video> => ResetVideoCover(id);

export const setVideoScrapedCoverAllowed = (id: number, allowed: boolean): Promise<Video> =>
  SetVideoScrapedCoverAllowed(id, allowed);

// ---- 精彩时刻 (highlight moments) ----

/**
 * 全库已生成的精彩时刻（按完成时间倒序），每条附带所属影片的读模型。
 */
export const listHighlights = (): Promise<HighlightItem[]> => ListHighlights();

/**
 * 一部影片的全部精彩时刻，**每个状态都返回**：排队、生成中、完成、失败。
 * 失败行由各平台自己决定怎么处理（桌面展示失败卡，手机端过滤掉）。
 */
export const listVideoHighlights = (videoId: number): Promise<Highlight[]> =>
  ListVideoHighlights(videoId);

/** 确保本地影片的悬停 / 长按预览片存在；需要时排队生成，立即返回当前状态。 */
export const ensureVideoPreview = (videoId: number): Promise<PreviewState> =>
  EnsureVideoPreview(videoId);

/** 设置页的全库预览预处理进度快照（纯内存，不读盘）。 */
export const getPreviewBatchState = (): Promise<PreviewBatchState> =>
  GetPreviewBatchState();

/** 保存并立即应用「启动时自动续跑」开关。 */
export const setPreviewBatchAuto = (enabled: boolean): Promise<PreviewBatchState> =>
  SetPreviewBatchAuto(enabled);

/** 暂停正在运行的全库预览预处理，已生成缓存保留。 */
export const pausePreviewBatch = (): Promise<PreviewBatchState> =>
  PausePreviewBatch();

/** 继续已暂停的全库预览预处理。 */
export const resumePreviewBatch = (): Promise<PreviewBatchState> =>
  ResumePreviewBatch();

/** 重新扫描收藏库补预览缺口；复用已有缓存，不删除文件。 */
export const recheckPreviewBatch = (): Promise<PreviewBatchState> =>
  RecheckPreviewBatch();

/**
 * 新增一条精彩时刻：`endMs` 传 0 表示时刻截图，否则生成该时间段的循环 GIF。
 * 只入队并立即返回这条记录，生成由后台 worker 完成。
 */
export const addVideoHighlight = (
  videoId: number,
  startMs: number,
  endMs: number,
): Promise<Highlight> => AddVideoHighlight(videoId, startMs, endMs);

/** 把一条生成失败的精彩时刻重新排队（沿用原开始/结束时间）。 */
export const retryVideoHighlight = (videoId: number, highlightId: number): Promise<void> =>
  RetryVideoHighlight(videoId, highlightId);

/** 删除一条精彩时刻：只删记录与它生成的截图/GIF，源视频文件不会被删除。 */
export const deleteVideoHighlight = (videoId: number, highlightId: number): Promise<void> =>
  DeleteVideoHighlight(videoId, highlightId);

/**
 * 生成一张预览（不落库、不进队列）：用户先看真实效果，再决定是否保存。
 * 截图与 GIF 用的是正式保存时的同一条 ffmpeg 流程，所以预览即所得。
 */
export const previewVideoHighlight = (
  videoId: number,
  startMs: number,
  endMs: number,
): Promise<HighlightPreview> => PreviewVideoHighlight(videoId, startMs, endMs);

/** 保存已确认的预览：直接采纳预览生成的文件，不再重复编码一次。 */
export const addVideoHighlightFromPreview = (
  videoId: number,
  startMs: number,
  endMs: number,
  previewPath: string,
): Promise<Highlight> =>
  AddVideoHighlightFromPreview(videoId, startMs, endMs, previewPath);

/** 放弃预览（关闭弹窗时调用）：只删除预览文件本身。 */
export const discardVideoHighlightPreview = (previewPath: string): Promise<void> =>
  DiscardVideoHighlightPreview(previewPath);

export const videoJav = (id: number): Promise<JavDetail> => VideoJav(id);
export const videoJavTask = (id: number): Promise<JavTask> => VideoJavTask(id);
export const javdbSnapshot = (id: number): Promise<JavDBSnapshot | null> =>
  JavDBSnapshotBinding(id) as Promise<JavDBSnapshot | null>;
export const listJavTaskOverviews = (): Promise<JavTaskOverview[]> => ListJavTaskOverviews();

export const getJavDBExtensionInfo = (): Promise<JavDBExtensionInfo> => GetJavDBExtensionInfo();
export const getJavDBSettings = (): Promise<JavDBSettings> => GetJavDBSettings();
export const setJavDBSettings = (value: JavDBSettings): Promise<void> => SetJavDBSettings(value);
export const rotateJavDBPairingToken = (): Promise<string> => RotateJavDBPairingToken();
export const syncJavDB = (): Promise<number> => SyncJavDB();
export const syncVideoJavDB = (id: number): Promise<void> => SyncVideoJavDB(id);

/** 演员索引：刮削结果中聚合出的演员及其出演影片数。 */
export const listActors = (): Promise<ActorSummary[]> => ListActors();

/** 某个演员出演过的全部影片（含已合并的艺名，按收藏时间倒序）。 */
export const videosByActor = (name: string): Promise<Video[]> => VideosByActor(name);

/**
 * 详情页底部的「类似影片」：按序列、风格标签、演员、厂牌与发行时间打分，
 * limit 传 0（或省略）时用后端默认条数。
 */
export const similarVideos = (id: number, limit = 0): Promise<SimilarVideo[]> =>
  SimilarVideos(id, limit);

/** 某位演员的档案（头像 / 生日 / 身高三围）。还没补全时返回 null。 */
export const actorProfile = (name: string): Promise<ActorProfile | null> =>
  FetchActorProfile(name) as Promise<ActorProfile | null>;

/** 为还没有档案的演员排队「补全演员信息」，返回本次新加入队列的人数。 */
export const startActorFill = (): Promise<number> => StartActorFill();

/** 「补全演员信息」的进度。 */
export const actorFillStatus = (): Promise<ActorFillStatus> =>
  FetchActorFillStatus() as Promise<ActorFillStatus>;

/** 合并两个演员（同一演员的两个艺名）：source → target。 */
export const mergeActors = (source: string, target: string): Promise<void> =>
  MergeActors(source, target);

/** 解除某艺名的合并关系，使其恢复为独立演员。 */
export const unmergeActor = (alias: string): Promise<void> => UnmergeActor(alias);

/**
 * 查重：识别出同一番号被收藏了多个版本的列表。带上下集标记的文件（如
 * abc-123-1 / abc-123-2）视为不同作品，不会出现在这里。默认隐藏已「保留两者」
 * 处理过的分组。
 */
export const listJavDuplicates = (includeIgnored = false): Promise<JavDuplicateGroup[]> =>
  ListJavDuplicates(includeIgnored);

/** 保留重复分组的全部版本（等价于忽略重复提示）。 */
export const ignoreJavDuplicate = (key: string): Promise<void> => IgnoreJavDuplicate(key);

/**
 * 内容重复：同一份字节被收藏了两份（改名、换目录、跨盘备份）。判据是文件内容指纹，
 * 与番号无关，所以没有可靠番号的文件也能被识别；反过来，同一作品的不同压制不会被
 * 判为重复。默认隐藏已「保留全部」处理过的分组。
 */
export const listContentDuplicates = (
  includeIgnored = false,
): Promise<ContentDuplicateGroup[]> => ListContentDuplicates(includeIgnored);

/** 保留内容重复分组的全部拷贝（等价于不再提示这组文件）。 */
export const ignoreContentDuplicate = (hash: string): Promise<void> =>
  IgnoreContentDuplicate(hash);

/** 重新读取一组文件的内容指纹：成员在应用之外被改动后，用它让结论重新可信。 */
export const reverifyContentDuplicate = (hash: string): Promise<void> =>
  ReverifyContentDuplicate(hash);

/**
 * 完整校验：逐字节读取一组文件并比较完整 SHA-256。部分指纹只读首尾各 1 MiB，
 * 这一步才会读整个文件（5 GB 的文件在 USB 机械盘上约需 40 秒），所以只在用户显式
 * 要求时执行，后台一次读一个文件。
 */
export const confirmContentDuplicate = (hash: string): Promise<void> =>
  ConfirmContentDuplicate(hash);

/** 扫描整库的内容指纹（后台执行，状态通过 contentScanStatus 或事件获取）。 */
export const scanContentDuplicates = (): Promise<ContentScanStatus> =>
  ScanContentDuplicates();

/** 内容指纹扫描的当前（或最近一次）状态。 */
export const contentScanStatus = (): Promise<ContentScanStatus> =>
  ContentScanStatusBinding();

export const getVideoSubtitle = (videoId: number): Promise<VideoSubtitleState> =>
  GetVideoSubtitle(videoId);
export const enqueueVideoSubtitle = (
  videoId: number,
  force = false,
): Promise<VideoSubtitleState> => EnqueueVideoSubtitle(videoId, force);
export const backfillVideoSubtitle = (
  videoId: number,
): Promise<VideoSubtitleState> => EnqueueVideoSubtitleBackfill(videoId);
export const backfillMissingSubtitles = (): Promise<number> => BackfillMissingSubtitles();
export const cancelVideoSubtitle = (videoId: number): Promise<void> =>
  CancelVideoSubtitle(videoId);
export const deleteVideoSubtitle = (videoId: number): Promise<void> =>
  DeleteVideoSubtitle(videoId);
export const getSubtitlePipelineState = (): Promise<SubtitlePipelineState> =>
  GetSubtitlePipelineState();
export const setSubtitlePipelinePaused = (
  paused: boolean,
): Promise<SubtitlePipelineState> => SetSubtitlePipelinePaused(paused);

export const getSubtitleSetup = (): Promise<SubtitleSetupState> => GetSubtitleSetup();
export const setSubtitleConfig = (config: SubtitleConfig): Promise<void> =>
  SetSubtitleConfig(config);
export const probeSubtitleEnvironment = (
  force = true,
): Promise<SubtitleEnvironmentStatus> => ProbeSubtitleEnvironment(force);
export const startSubtitleModelDownload = (
  modelId: string,
  source = "",
): Promise<SubtitleDownloadState> => StartSubtitleModelDownload(modelId, source);
export const cancelSubtitleModelDownload = (
  modelId: string,
): Promise<SubtitleDownloadState> => CancelSubtitleModelDownload(modelId);
export const deleteSubtitleModel = (modelId: string): Promise<void> =>
  DeleteSubtitleModel(modelId);

export const queryTasks = (query: TaskQuery): Promise<TaskCenterPage> => QueryTasks(query);
export const taskDetail = (id: number): Promise<TaskCenterDetail> => TaskDetail(id);
export const pauseTask = (id: number): Promise<void> => PauseTask(id);
export const resumeTask = (id: number): Promise<void> => ResumeTask(id);
export const cancelTask = (id: number): Promise<void> => CancelTask(id);
export const retryTask = (id: number): Promise<TaskRecord> => RetryTask(id);
export const scrapeVideoJav = (id: number, force = false): Promise<void> => ScrapeVideoJav(id, force);
export const scrapeVideosJav = (force = false): Promise<number> => ScrapeVideosJav(force);
export const setVideoJavOverride = (id: number, mode: string, code: string): Promise<void> =>
  SetVideoJavOverride(id, mode, code);

/** 给视频点赞：可多次点赞，计数累加。 */
export const likeVideo = (id: number): Promise<Video> => LikeVideo(id);

/** 清空某视频的点赞数（编辑信息窗口内）。 */
export const clearVideoLikes = (id: number): Promise<Video> => ClearVideoLikes(id);

/** 加入或移出稍后再看；加入时间由后端记录并决定队列顺序。 */
export const setVideoWatchLater = (id: number, watchLater: boolean): Promise<Video> =>
  SetVideoWatchLater(id, watchLater);

// ---- Playlists (片单) ----

export const listPlaylists = (): Promise<Playlist[]> => ListPlaylists();
export const playlistVideos = (playlistId: number): Promise<Video[]> =>
  ListPlaylistVideos(playlistId);
export const playlistsForVideo = (videoId: number): Promise<number[]> =>
  PlaylistsForVideo(videoId);
export const createPlaylist = (name: string): Promise<Playlist> => CreatePlaylist(name);
export const renamePlaylist = (id: number, name: string): Promise<Playlist> =>
  RenamePlaylistBinding(id, name);
export const deletePlaylist = (id: number): Promise<void> => DeletePlaylist(id);
export const setPlaylistMembership = (
  playlistId: number,
  videoIds: number[],
  member: boolean,
): Promise<void> => SetPlaylistMembership(playlistId, videoIds, member);

export const openVideo = (id: number): Promise<void> => OpenVideo(id);

export const openContainingFolder = (id: number): Promise<void> => OpenContainingFolder(id);

export const copyPath = (id: number): Promise<void> => CopyPath(id);

export const refreshStatus = (id: number): Promise<Video> => RefreshStatus(id);

/**
 * Re-observe which disks the favorites live on (is the external drive plugged
 * in?). Called once after the library mounts: the read model only carries what
 * the last observation saw, and this is what makes the first screen right.
 */
export const refreshVolumes = (): Promise<VolumeChange[]> => RefreshVolumes();

/**
 * 检测文件：手动重跑启动时执行的“文件是否存在”检查，不必重启应用。后台执行，
 * 进度与结果通过 fileScanStatus 或 video:filescan 事件获取。
 */
export const scanFileStatuses = (): Promise<FileScanStatus> => ScanFileStatuses();

/** 文件检测的当前（或最近一次）状态，包含启动时那次检查的结果。 */
export const fileScanStatus = (): Promise<FileScanStatus> => FileScanStatusBinding();

export const pickVideoFiles = (): Promise<string[] | null> => PickVideoFiles();

// ---- Server mode (局域网访问) ----

export const startServer = (port: number): Promise<ServerStartInfo> => StartServer(port);

export const stopServer = (): Promise<void> => StopServer();

export const serverStatus = (): Promise<ServerStartInfo> => ServerStatus();

/** 局域网访问口令：手机首次访问时输入一次，之后由浏览器会话记住。 */
export const getLanAccessKey = (): Promise<string> => GetLanAccessKey();

/** 更换访问口令；所有已登录设备与已复制的播放地址立即失效。 */
export const rotateLanAccessKey = (): Promise<string> => RotateLanAccessKey();

// ---- Settings (设置) ----
export const getServerPort = (): Promise<number> => GetServerPort();

export const setServerPort = (port: number): Promise<void> => SetServerPort(port);

/** 通过系统代理探测各刮削站点是否可连接；不保存任何代理设置。 */
export const checkScrapeConnectivity = (): Promise<ScrapeConnectivity> =>
  CheckScrapeConnectivity();

// ---- LLM 配置 ----

/** 统一 LLM 配置；未保存过时返回 DeepSeek 默认提供方与模型。 */
export const getLLMSettings = (): Promise<LLMSettings> => GetLLMSettings();

export const setLLMSettings = (input: LLMSettingsInput): Promise<void> =>
  SetLLMSettings(input);

/** 清除已保存的 API Key；片名翻译与字幕润色都会视为未配置。 */
export const clearLLMAPIKey = (): Promise<void> => ClearLLMAPIKey();

/**
 * 用表单里的接口地址、模型与 Key 跑一次真实翻译，返回示例译名。
 * 不会保存任何设置；apiKey 留空时使用已保存的 Key。
 */
export const testLLMSettings = (input: LLMSettingsInput): Promise<string> =>
  TestLLMSettings(input);

/** 为一条收藏排队翻译片名（立即返回，结果通过刮削事件刷新）。 */
export const translateVideoTitle = (videoId: number): Promise<void> =>
  TranslateVideoTitle(videoId);

/** 为所有已刮削但缺少中文译名的收藏排队翻译，返回新入队数量。 */
export const translateMissingTitles = (): Promise<number> => TranslateMissingTitles();

/**
 * 为所有已成功刮削、带标题的收藏重新排队翻译（包括已有译名的），返回新入队数量。
 * 调整提示词或更换模型后用它整库刷新；旧译名会保留到新结果返回。
 */
export const retranslateAllTitles = (): Promise<number> => RetranslateAllTitles();

/**
 * 浏览器扩展查询用：某个番号（JavDB 页面渲染出来的片号）是否已在收藏库中。
 * 与 HTTP 端点 `/api/extension/check` 共用同一个门面方法，所以设置页的「测试连接」
 * 验证的就是扩展真正会走到的那条路径。
 */
export const checkJavCodes = (codes: string[]): Promise<JavCodeCheck[]> =>
  CheckJavCodes(codes);

/** 新手引导是否已经播放过（存在应用数据库里，不随 WebView 配置丢失）。 */
export const getTourSeen = (): Promise<boolean> => GetTourSeen();

export const setTourSeen = (): Promise<void> => SetTourSeen();

/** 侧栏快捷标签里被隐藏的标签；存在数据库里，重建程序后仍然保留。 */
export const getHiddenTags = (): Promise<string[]> => GetHiddenTags();

export const setHiddenTags = (tags: string[]): Promise<void> => SetHiddenTags(tags);

// ---- Folder watch (目录监控) ----

export const listWatchDirs = (): Promise<WatchedDir[]> => ListWatchDirs();

export const addWatchDir = (path: string): Promise<WatchedDir> => AddWatchDir(path);

export const removeWatchDir = (id: number): Promise<void> => RemoveWatchDir(id);

export const pickWatchDir = (): Promise<string> => PickWatchDir();

export const rescanWatchDirs = (): Promise<void> => RescanWatchDirs();

// ---- Cloud sources (WebDAV 网盘) ----

/** 已配置的网盘连接。此读取不访问网络，只返回最后一次观测到的在线状态。 */
export const listCloudConnections = (): Promise<CloudConnection[]> => ListCloudConnections();

export const saveCloudConnection = (
  input: CloudConnectionInput,
): Promise<CloudConnection> => SaveCloudConnection(input);

export const deleteCloudConnection = (id: number): Promise<void> => DeleteCloudConnection(id);

/** 测试地址与凭据；预期失败通过 result.error 返回，而不是抛异常。 */
export const testCloudConnection = (
  input: CloudConnectionInput,
): Promise<CloudTestResult> => TestCloudConnection(input);

/** 浏览一个远程目录（目录在前，文件按名称排序）。 */
export const browseCloud = (id: number, path: string): Promise<CloudEntry[]> =>
  BrowseCloud(id, path);

/** 把选中的远程文件加入收藏。 */
export const addCloudVideos = (
  sourceId: number,
  paths: string[],
): Promise<AddVideoResult[]> => AddCloudVideos(sourceId, paths);

/** 当前平台是否能安全保存密码（Windows DPAPI / macOS 钥匙串）。 */
export const cloudStorageAvailable = (): Promise<boolean> => CloudStorageAvailable();

/** 远程收藏的管理页（OpenList）。Muse 只打开网页，不在内部做写操作。 */
export const openCloudPage = (videoId: number): Promise<void> => OpenCloudPage(videoId);

// ---- Cloudflare R2 backup (restic, desktop only) ----

export const getBackupState = (): Promise<BackupState> => GetBackupState();
export const recheckBackupRestic = (): Promise<BackupState> => RecheckBackupRestic();
export const saveBackupTarget = (input: BackupTargetInput): Promise<BackupState> =>
  SaveBackupTarget(input);
export const testBackupTarget = (input: BackupTargetInput): Promise<BackupTestResult> =>
  TestBackupTarget(input);
export const setBackupSchedule = (
  enabled: boolean,
  intervalHours: number,
): Promise<BackupState> => SetBackupSchedule(enabled, intervalHours);
export const runBackupNow = (): Promise<void> => RunBackupNow();
export const listBackupSnapshots = (): Promise<BackupSnapshot[]> => ListBackupSnapshots();
export const startBackupRestore = (snapshotId: string): Promise<BackupRestoreState> =>
  StartBackupRestore(snapshotId);
export const getBackupRestoreState = (): Promise<BackupRestoreState> => GetBackupRestoreState();
export const cancelBackupRestore = (): Promise<BackupRestoreState> => CancelBackupRestore();
export const applyBackupRestore = (
  request: BackupRestoreRequest,
): Promise<BackupRestoreState> => ApplyBackupRestore(request);
export const pickBackupRestoreDir = (): Promise<string> => PickBackupRestoreDir();
export const pickBackupTargetDir = (): Promise<string> => PickBackupTargetDir();
