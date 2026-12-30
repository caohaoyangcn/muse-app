// Types re-export the Wails-generated models so the bindings stay the single
// source of truth for backend shapes.
import { api, backup, cloud, jav, javdb, main, playlist, server, subtitle, tasks, video, watch } from "../wailsjs/go/models";

export type Video = video.Video;
/** 一个片单：内置置顶的稍后再看（id 0）或用户自定义片单。 */
export type Playlist = playlist.Playlist;
export type AddVideoResult = video.AddVideoResult;
/** 按需生成的悬停 / 长按预览片状态；`mediaPath` 只在 ready 时有值。 */
export type PreviewState = video.PreviewState;
/** 全库预览后台批处理的进度快照（仅桌面设置页展示）。 */
export type PreviewBatchState = video.PreviewBatchState;
/** 一条精彩时刻：时刻截图或时间段循环 GIF，含排队/生成中/完成/失败状态。 */
export type Highlight = video.Highlight;
/** 聚合精彩时刻视图的一条记录：已生成的截图/循环片段及其所属影片。 */
export type HighlightItem = Omit<api.HighlightItem, "convertValues">;
/**
 * 尚未保存的预览：弹窗据此展示真实生成的图，用户确认后才落库。
 * 带着生成时的请求（startMs / endMs），所以「这张图是不是当前输入的那一张」是可判定的。
 */
export type HighlightPreview = video.HighlightPreview;
/** 回收站快照：条目 + 当前保留天数（由后端统一给出，避免客户端各算一套）。 */
export type TrashSnapshot = api.TrashSnapshot;
/** 详情页底部「类似影片」的一项：影片本身、排序分数与推荐理由。 */
export type SimilarVideo = api.SimilarVideo;
export type ServerStartInfo = server.StartInfo;
export type WatchedDir = watch.WatchedDir;
/** 一个只读 WebDAV 网盘连接（不含密码）。 */
export type CloudConnection = cloud.ConnectionView;
export type CloudConnectionInput = cloud.ConnectionInput;
export type CloudEntry = cloud.Entry;
export type CloudTestResult = cloud.TestResult;
export type JavDetail = jav.Detail;
export type JavTask = jav.Task;
export type ActorSummary = jav.ActorSummary;
/** 演员档案：刮削到的头像、生日、身高三围等信息。 */
export type ActorProfile = jav.ActorProfile;
/** 演员档案补全（补全演员信息）的进度。 */
export type ActorFillStatus = jav.ActorFillStatus;
export type JavDuplicateGroup = jav.DuplicateGroup;
// 浏览器扩展查询一个番号在收藏库中的结果：命中的收藏（含回收站条目标记）。
export type JavCodeCheck = jav.JavCodeCheck;
export type JavCodeMatch = jav.JavCodeMatch;
export type JavDBComment = Omit<javdb.Comment, "convertValues">;
export type JavDBSnapshot = Omit<javdb.Snapshot, "convertValues" | "comments"> & {
  comments: JavDBComment[];
};
// 内容重复（部分哈希去重）：同一份字节被收藏了两份。与番号查重是不同维度，两者
// 可以同时命中同一组文件。
export type ContentDuplicateGroup = video.ContentDuplicateGroup;
export type ContentDuplicateMember = video.ContentDuplicateMember;
export type ContentScanStatus = video.ContentScanStatus;
/** 文件检测（手动重跑启动时的“文件是否存在”检查）的运行状态。 */
export type FileScanStatus = video.FileScanStatus;
/** One volume's attachment state as the backend last observed it. */
export type VolumeChange = video.VolumeChange;

/** 单部影片的字幕记录、最新字幕任务与管线暂停状态。 */
export type SubtitleRecord = Omit<subtitle.Record, "convertValues">;
export type VideoSubtitleState = Omit<api.VideoSubtitleState, "convertValues">;
/** 全局字幕管线的一键暂停/继续状态与计数。 */
export type SubtitlePipelineState = Omit<api.SubtitlePipelineState, "convertValues">;
/** 设置 → 字幕：模型懒加载下载与运行环境配置。 */
export type SubtitleConfig = subtitle.Config;
export type SubtitleDownloadState = subtitle.DownloadState;
export type SubtitleEnvironmentStatus = subtitle.EnvironmentStatus;
export type SubtitleModelStatus = Omit<subtitle.ModelStatus, "convertValues">;
export type SubtitleSetupState = Omit<
  api.SubtitleSetupState,
  "convertValues" | "config" | "models" | "environment"
> & {
  config: SubtitleConfig;
  models: SubtitleModelStatus[];
  environment: SubtitleEnvironmentStatus;
};

export type JavTaskOverview = jav.TaskOverview;

/** Unified task control-plane record and its immutable history rows. */
export type TaskRecord = Omit<tasks.Task, "convertValues">;
export type TaskAttempt = Omit<tasks.Attempt, "convertValues">;
export type TaskWorkItem = Omit<tasks.WorkItem, "convertValues">;
export type TaskQuery = Omit<tasks.Query, "convertValues">;
export type TaskCenterItem = Omit<api.TaskCenterItem, "convertValues" | "task"> & {
  task: TaskRecord;
};
export type TaskCenterPage = Omit<api.TaskCenterPage, "convertValues" | "items" | "facets"> & {
  items: TaskCenterItem[];
  facets: TaskCenterFacets;
};
export type TaskCenterFacets = Omit<api.TaskCenterFacets, "convertValues">;
export type TaskCenterDetail = Omit<
  api.TaskCenterDetail,
  "convertValues" | "task" | "attempts" | "workItems"
> & {
  task: TaskRecord;
  attempts: TaskAttempt[];
  workItems: TaskWorkItem[];
};

/** 统一 LLM 配置与用途；API Key 只以 hasApiKey 表示是否已保存，不回传明文。 */
export type LLMSettings = main.LLMSettings;

/** LLM 配置表单；apiKey 留空表示保留已保存的 Key。 */
export type LLMSettingsInput = main.LLMSettingsInput;
export type JavDBSettings = main.JavDBSettings;
export type JavDBExtensionInfo = Omit<main.JavDBExtensionInfo, "convertValues">;

// ---- Cloudflare R2 backup (restic, desktop settings page only) ----
export type BackupTargetView = Omit<backup.TargetView, "convertValues">;
export type BackupTargetInput = Omit<backup.TargetInput, "convertValues">;
export type BackupTestResult = Omit<backup.TestResult, "convertValues">;
export type BackupResticInfo = Omit<backup.ResticInfo, "convertValues">;
export type BackupRun = Omit<backup.Run, "convertValues">;
export type BackupActiveTask = Omit<backup.ActiveTask, "convertValues">;
export type BackupScopeCategory = Omit<backup.ScopeCategory, "convertValues">;
export type BackupState = Omit<
  backup.State,
  "convertValues" | "target" | "active" | "runs" | "scope" | "restic"
> & {
  target?: BackupTargetView | null;
  active?: BackupActiveTask | null;
  restic: BackupResticInfo;
  runs: BackupRun[];
  scope: BackupScopeCategory[];
};
export type BackupSnapshot = Omit<backup.Snapshot, "convertValues">;
export type BackupRestoreState = Omit<backup.RestoreState, "convertValues">;
export type BackupRestoreRequest = Omit<backup.RestoreRequest, "convertValues">;

/** 刮削当前使用的系统代理路由（凭证已由后端脱敏）。 */
export type ScrapeProxyRoute = main.ScrapeProxyRoute;
/** 单个刮削站点的连通测试结果。 */
export type ScrapeSiteStatus = main.ScrapeSiteStatus;
/** 设置 → 刮削与连通 的一次站点测试结果。 */
export type ScrapeConnectivity = Omit<main.ScrapeConnectivity, "convertValues" | "proxy" | "sites"> & {
  proxy: ScrapeProxyRoute;
  sites: ScrapeSiteStatus[];
};

export type VideoStatus = "available" | "missing";
export const STATUS_AVAILABLE: VideoStatus = "available";
export const STATUS_MISSING: VideoStatus = "missing";

// A library view is either all favorites, the unified task center, the
// aggregated actor index, the 查重 (duplicate) worklist, the
// recently-played history, or the search results. Tags/actors/disks are
// conditions on that list, not separate views. An individual actor's film list
// is not a filter — it opens as its own workspace tab.
export type ViewFilter =
  | { kind: "all" }
  | { kind: "watchLater" }
  | { kind: "playlists" }
  | { kind: "highlights" }
  | { kind: "recent" }
  | { kind: "tasks" }
  | { kind: "actors" }
  | { kind: "duplicates" }
  | { kind: "trash" };

// Custom MIME type that carries an actor name when an actor chip is dragged
// onto another chip to merge the two stage names (演员合并).
export const MIME_ACTOR_DRAG = "application/x-actor-drag";

// A workspace view is the library home, one video detail tab (its id), or one
// actor's film list. Actor pages keep a tagged string identity for history and
// scroll restoration, but are opened from actor groups rather than the tab
// strip, so they cannot collide with numeric video ids.
export type ActorTab = `actor:${string}`;
export type WorkspaceTab = "library" | number | ActorTab;

export const actorTabID = (name: string): ActorTab => `actor:${name}`;

/** The actor name an actor tab points at, or null for the other tab kinds. */
export const actorTabName = (tab: WorkspaceTab): string | null =>
  typeof tab === "string" && tab.startsWith("actor:") ? tab.slice("actor:".length) : null;

// Library grid sort options. Sorting happens in the frontend over the fully
// loaded list, so it applies uniformly to every view (all / group / search
// results).
export type SortKey =
  | "javdbRating"
  | "createdAt"
  | "lastOpenedAt"
  | "fileSize"
  | "fileName"
  | "likeCount";
export type SortDir = "asc" | "desc";

// How the library grid renders the video list: thumbnail cards or compact
// rows. The choice is a UI preference persisted in localStorage.
export type ViewMode = "grid" | "list";

// Desktop workspace tab placement. The horizontal strip is the existing
// layout; vertical moves the strip between the icon sidebar and the main pane.
export type WorkspaceTabsOrientation = "horizontal" | "vertical";

// Card size is the target card width in CSS pixels, shared by both view modes:
// the grid renders fixed-width tracks and the list derives its row thumbnail,
// title size and padding from it. The usable range and default are per client
// (desktop vs mobile), so this type deliberately carries no bounds.
export type CardSize = number;
