// Replaces the Wails runtime inside the design preview.
//
// The real shell injects `window.go` (generated bindings) and `window.runtime`
// (events, drag-and-drop, window controls). A browser has neither, so every
// module that imports them at the top of the file would throw the moment it is
// called. This module answers those calls with inert, correctly-shaped data and
// logs anything it does not know about, which is how a new platform call shows
// up while capturing screens instead of silently breaking a frame.
import type { SubtitleConfig } from "../../types";
import { mockClient } from "./client";
import { VIDEOS } from "./data";

type Stub = (...args: unknown[]) => unknown;

const noop = (): void => {};

const FILE_SCAN_IDLE = {
  running: false,
  total: VIDEOS.length,
  checked: VIDEOS.length,
  removed: 0,
  skipped: 0,
  revived: 0,
  offline: 1,
  remote: 1,
  error: "",
  startedAt: Date.now() - 90_000,
  finishedAt: Date.now() - 88_000,
};

const SERVER_IDLE = {
  running: false,
  urls: [],
  local: "",
  port: 8899,
  key: "",
  error: "not running",
};

const SERVER_RUNNING = {
  running: true,
  urls: ["http://localhost:8899", "http://192.168.1.23:8899"],
  local: "http://192.168.1.23:8899",
  port: 8899,
  key: "muse-design-preview",
};

let mockServerState = { ...SERVER_RUNNING };
let mockJavDBSettings = {
  ratingsEnabled: true,
  commentsEnabled: true,
  backgroundSync: true,
  ruleFilterEnabled: true,
  llmReviewEnabled: true,
};

// The settings-page preview-batch panel reads its snapshot through Wails
// bindings, not through MuseClient, so the design preview keeps a small mutable
// mock here. `?previewBatch=paused|done|off|empty|error|long` picks a starting
// state for screenshots; otherwise it starts in the running state.
type MockPreviewBatchState = {
  status: string;
  auto: boolean;
  total: number;
  checked: number;
  generated: number;
  skipped: number;
  failed: number;
  currentVideoId?: number;
  currentName?: string;
  elapsedMs?: number;
  etaMs?: number;
  error?: string;
};

const previewBatchMode = new URLSearchParams(window.location.search).get("previewBatch");
const previewBatchTotal = VIDEOS.length;
const previewBatchChecked = Math.max(1, Math.floor(previewBatchTotal * 0.3));
const previewBatchCurrent = VIDEOS[previewBatchChecked] ?? VIDEOS[0];

function initialPreviewBatchState(): MockPreviewBatchState {
  switch (previewBatchMode) {
    case "paused":
      return {
        status: "paused",
        auto: true,
        total: previewBatchTotal,
        checked: previewBatchChecked,
        generated: Math.max(0, previewBatchChecked - 1),
        skipped: 1,
        failed: 0,
        currentVideoId: previewBatchCurrent?.id,
        currentName: previewBatchCurrent?.fileName,
        elapsedMs: 18 * 60_000,
      };
    case "done":
      return {
        status: "done",
        auto: true,
        total: previewBatchTotal,
        checked: previewBatchTotal,
        generated: Math.max(0, previewBatchTotal - 1),
        skipped: Math.min(1, previewBatchTotal),
        failed: 0,
        elapsedMs: 26 * 60_000,
      };
    case "off":
      return { status: "off", auto: false, total: 0, checked: 0, generated: 0, skipped: 0, failed: 0 };
    case "empty":
      return { status: "done", auto: true, total: 0, checked: 0, generated: 0, skipped: 0, failed: 0 };
    case "error":
      return {
        status: "error",
        auto: true,
        total: 0,
        checked: 0,
        generated: 0,
        skipped: 0,
        failed: 0,
        error: "读取收藏库失败：数据目录不可写",
      };
    case "long":
      return {
        status: "running",
        auto: true,
        total: 12408,
        checked: 9876,
        generated: 9612,
        skipped: 252,
        failed: 12,
        currentVideoId: previewBatchCurrent?.id,
        currentName:
          "MIDE-998 特别版 4K 修复合集 第一卷 完整无删减导演剪辑双碟装 附带幕后花絮与特典字幕组精校版 最终章 下集 全收录收藏者限定版 附 60 页画册扫描与未公开访谈完整音轨 双版本对照",
        elapsedMs: (12 * 60 + 40) * 60_000,
        etaMs: (3 * 60 + 10) * 60_000,
      };
    default:
      return {
        status: "running",
        auto: true,
        total: previewBatchTotal,
        checked: previewBatchChecked,
        generated: Math.max(0, previewBatchChecked - 1),
        skipped: 1,
        failed: 0,
        currentVideoId: previewBatchCurrent?.id,
        currentName: previewBatchCurrent?.fileName,
        elapsedMs: 18 * 60_000,
        etaMs: 42 * 60_000,
      };
  }
}

let previewBatchState = initialPreviewBatchState();
const previewBatchSnapshot = (): MockPreviewBatchState => ({ ...previewBatchState });
const previewBatchRunning = (): MockPreviewBatchState => {
  if (
    previewBatchState.status === "done" ||
    previewBatchState.status === "error" ||
    previewBatchState.status === "off" ||
    previewBatchState.total === 0
  ) {
    return {
      status: "running",
      auto: true,
      total: previewBatchTotal,
      checked: 0,
      generated: 0,
      skipped: 0,
      failed: 0,
      currentVideoId: VIDEOS[0]?.id,
      currentName: VIDEOS[0]?.fileName,
      elapsedMs: 0,
      etaMs: 0,
      error: undefined,
    };
  }
  return { ...previewBatchState, status: "running", auto: true };
};

type MockLLMSettings = {
  provider: string;
  baseUrl: string;
  model: string;
  hasApiKey: boolean;
  resumeMissing: boolean;
  titleTranslation: boolean;
  subtitlePolish: boolean;
};

let mockLLMSettings: MockLLMSettings = {
  provider: "deepseek",
  baseUrl: "https://api.deepseek.com",
  model: "deepseek-flash",
  hasApiKey: true,
  resumeMissing: true,
  titleTranslation: true,
  subtitlePolish: true,
};

type MockLLMSettingsInput = Partial<MockLLMSettings> & { apiKey?: string };

// ---- 设置 → 备份 (Cloudflare R2 + restic) preview mock ----
// `?backup=empty|backing|failed|offline|missing|long` picks an initial state;
// otherwise the configured/success state is shown. Mutations are kept in
// memory so the settings page and restore wizard can be clicked through.
type MockBackupRun = {
  id: number;
  snapshotId: string;
  trigger: string;
  status: string;
  startedAt: number;
  finishedAt: number;
  addedBytes: number;
  fileCount: number;
  errorCode: string;
  error: string;
};

type MockBackupTarget = {
  kind: string;
  name: string;
  localPath: string;
  accountId: string;
  bucket: string;
  prefix: string;
  accessKeyId: string;
  hasSecret: boolean;
  endpoint: string;
};

type MockBackupState = {
  enabled: boolean;
  intervalHours: number;
  target: MockBackupTarget | null;
  deviceId: string;
  deviceName: string;
  restic: { available: boolean; version: string; path: string; error: string };
  lastSuccessAt: number;
  nextRunAt: number;
  lastTestAt: number;
  lastTestError: string;
  retentionCount: number;
  runs: MockBackupRun[];
  active: {
    taskId: number;
    state: string;
    percent: number;
    done: number;
    total: number;
    unit: string;
    step: string;
    message: string;
  } | null;
  scope: { key: string; count: number; bytes: number }[];
};

const backupMode = new URLSearchParams(window.location.search).get("backup");
const BACKUP_DAY = new Date(2026, 11, 30, 3, 0, 0).getTime();
const BACKUP_HOUR = 60 * 60 * 1000;
const MB = 1024 * 1024;

const MOCK_BACKUP_SCOPE = [
  { key: "db", count: 1, bytes: 7 * MB },
  { key: "subtitles", count: 4011, bytes: 63 * MB },
  { key: "covers", count: 1116, bytes: 172 * MB },
  { key: "avatars", count: 307, bytes: 1.6 * MB },
  { key: "highlights", count: 6, bytes: 13.4 * MB },
];

const MOCK_BACKUP_RUNS: MockBackupRun[] = [
  {
    id: 3,
    snapshotId: "Muse-Backup-20261230T030000Z.zip",
    trigger: "schedule",
    status: "succeeded",
    startedAt: BACKUP_DAY,
    finishedAt: BACKUP_DAY + 18_000,
    addedBytes: Math.round(258 * MB),
    fileCount: 468,
    errorCode: "",
    error: "",
  },
  {
    id: 2,
    snapshotId: "Muse-Backup-20261229T030000Z.zip",
    trigger: "schedule",
    status: "succeeded",
    startedAt: BACKUP_DAY - 24 * BACKUP_HOUR,
    finishedAt: BACKUP_DAY - 24 * BACKUP_HOUR + 20_000,
    addedBytes: Math.round(257 * MB),
    fileCount: 468,
    errorCode: "",
    error: "",
  },
  {
    id: 1,
    snapshotId: "Muse-Backup-20261228T211500Z.zip",
    trigger: "manual",
    status: "succeeded",
    startedAt: BACKUP_DAY - 54 * BACKUP_HOUR,
    finishedAt: BACKUP_DAY - 54 * BACKUP_HOUR + 95_000,
    addedBytes: Math.round(256 * MB),
    fileCount: 468,
    errorCode: "",
    error: "",
  },
];

function mockBackupBase(): MockBackupState {
  const target: MockBackupTarget = {
    kind: "local",
    name: "本地文件夹（ZIP）",
    localPath: "D:\\MuseBackup",
    accountId: "8f3c2a1b9d4e5f60718293a4b5c6d7e8",
    bucket: "muse-backup",
    prefix: "muse-backup",
    accessKeyId: "a1b2c3d4e5f60718293a4b5c6d7e8f90",
    hasSecret: true,
    endpoint: "",
  };
  return {
    enabled: true,
    intervalHours: 24,
    target,
    deviceId: "desktop-driven-id",
    deviceName: "DESKTOP-8F3KQLM",
    restic: { available: true, version: "0.20.0", path: "restic.exe", error: "" },
    lastSuccessAt: BACKUP_DAY + 18_000,
    nextRunAt: BACKUP_DAY + 18_000 + 24 * BACKUP_HOUR,
    lastTestAt: BACKUP_DAY - 6 * BACKUP_HOUR,
    lastTestError: "",
    retentionCount: 7,
    runs: MOCK_BACKUP_RUNS.map((run) => ({ ...run })),
    active: null,
    scope: MOCK_BACKUP_SCOPE.map((item) => ({ ...item })),
  };
}

function initialMockBackupState(): MockBackupState {
  const state = mockBackupBase();
  switch (backupMode) {
    case "empty":
      state.target = null;
      state.runs = [];
      state.lastSuccessAt = 0;
      state.nextRunAt = 0;
      state.lastTestAt = 0;
      break;
    case "backing":
      state.active = {
        taskId: 9,
        state: "running",
        percent: 0.58,
        done: 270,
        total: 468,
        unit: "个文件",
        step: "生成 ZIP",
        message: "58%",
      };
      break;
    case "failed":
      state.runs = [
        {
          id: 4,
          snapshotId: "",
          trigger: "schedule",
          status: "failed",
          startedAt: BACKUP_DAY + 24 * BACKUP_HOUR,
          finishedAt: BACKUP_DAY + 24 * BACKUP_HOUR + 4_000,
          addedBytes: 0,
          fileCount: 0,
          errorCode: "zip",
          error:
            "生成 ZIP 备份失败：无法写入备份文件夹「D:\\MuseBackup」（磁盘空间不足或权限不足）。",
        },
        ...MOCK_BACKUP_RUNS.map((run) => ({ ...run })),
      ];
      state.nextRunAt = BACKUP_DAY + 24 * BACKUP_HOUR + 4_000 + 24 * BACKUP_HOUR;
      break;
    case "offline":
      state.runs = [
        {
          id: 4,
          snapshotId: "",
          trigger: "schedule",
          status: "failed",
          startedAt: BACKUP_DAY + 24 * BACKUP_HOUR,
          finishedAt: BACKUP_DAY + 24 * BACKUP_HOUR + 2_000,
          addedBytes: 0,
          fileCount: 0,
          errorCode: "offline",
          error: "无法访问备份文件夹「E:\\MuseBackup」：请确认磁盘已接入且文件夹可写。",
        },
        ...MOCK_BACKUP_RUNS.map((run) => ({ ...run })),
      ];
      state.target = { ...state.target!, localPath: "E:\\MuseBackup" };
      state.lastTestAt = BACKUP_DAY + 24 * BACKUP_HOUR + 6 * BACKUP_HOUR;
      state.lastTestError = "无法访问备份文件夹「E:\\MuseBackup」：请确认磁盘已接入且文件夹可写。";
      break;
    case "missing":
      state.target = {
        ...state.target!,
        kind: "r2",
        name: "Cloudflare R2",
        localPath: "",
        endpoint:
          "s3:https://8f3c2a1b9d4e5f60718293a4b5c6d7e8.r2.cloudflarestorage.com/muse-backup/muse-backup/desktop-driven-id",
      };
      state.restic = {
        available: false,
        version: "",
        path: "",
        error:
          "未找到 restic 组件：请重新安装 Muse，或把 restic 加入 PATH 后重试。",
      };
      break;
    case "long": {
      const device = "DESKTOP-8F3KQLM-客厅台式机-2024款";
      state.target = {
        ...state.target!,
        name: "本地文件夹（ZIP · 家庭 NAS）",
        localPath: "\\\\NAS\\家庭备份\\影视资料\\Muse\\备份\\2026\\最终归档目录\\MuseBackup",
      };
      state.deviceName = device;
      state.runs = Array.from({ length: 12 }, (_, index) => ({
        id: 100 - index,
        snapshotId: `Muse-Backup-202612${String(30 - index).padStart(2, "0")}T030000Z.zip`,
        trigger: index === 11 ? "manual" : "schedule",
        status: index === 3 ? "failed" : "succeeded",
        startedAt: BACKUP_DAY - index * 24 * BACKUP_HOUR,
        finishedAt: BACKUP_DAY - index * 24 * BACKUP_HOUR + 16_000,
        addedBytes: index === 3 ? 0 : Math.round((255 + (index % 3)) * MB),
        fileCount: 468,
        errorCode: index === 3 ? "offline" : "",
        error:
          index === 3
            ? "无法访问备份文件夹「\\\\NAS\\家庭备份\\影视资料\\Muse\\备份\\2026\\最终归档目录\\MuseBackup」：请确认磁盘已接入且文件夹可写（The network path was not found）。"
            : "",
      }));
      break;
    }
    default:
      break;
  }
  return state;
}

function cleanBackupField(value: unknown): string {
  return String(value ?? "").trim();
}

const mockBackupState = initialMockBackupState();
const mockBackupSnapshot = (): MockBackupState => JSON.parse(JSON.stringify(mockBackupState));

const MOCK_BACKUP_SNAPSHOTS = [
  {
    id: "Muse-Backup-20261230T030000Z.zip",
    shortId: "20261230T030000Z",
    time: BACKUP_DAY,
    hostname: "DESKTOP-8F3KQLM",
    kind: "schedule",
    tags: ["local"],
    sizeBytes: Math.round(258 * MB),
  },
  {
    id: "Muse-Backup-20261229T030000Z.zip",
    shortId: "20261229T030000Z",
    time: BACKUP_DAY - 24 * BACKUP_HOUR,
    hostname: "DESKTOP-8F3KQLM",
    kind: "schedule",
    tags: ["local"],
    sizeBytes: Math.round(257 * MB),
  },
  {
    id: "Muse-Backup-20261228T211500Z.zip",
    shortId: "20261228T211500Z",
    time: BACKUP_DAY - 54 * BACKUP_HOUR,
    hostname: "DESKTOP-8F3KQLM",
    kind: "manual",
    tags: ["local"],
    sizeBytes: Math.round(256 * MB),
  },
];

const RESTORE_IDLE = {
  running: false,
  snapshotId: "",
  phase: "idle",
  percent: 0,
  filesDone: 0,
  filesTotal: 0,
  bytesDone: 0,
  bytesTotal: 0,
  error: "",
  mode: "",
  resultDir: "",
  restartRequired: false,
  ready: false,
};
let mockRestoreState: Record<string, unknown> = { ...RESTORE_IDLE };

const STUBS: Record<string, Stub> = {
  // ---- settings surface ----
  GetTourSeen: () => true, // the guided tour stays closed unless asked for
  GetHiddenTags: () => [],
  SetHiddenTags: noop,
  CheckScrapeConnectivity: () => ({
    proxy: { kind: "system", address: "http://127.0.0.1:7890" },
    sites: [
      { id: "javbus", name: "JavBus", host: "javbus.com", reachable: true, statusCode: 200, latencyMs: 286, error: "" },
      { id: "avmoo", name: "Avmoo", host: "avmoo.shop", reachable: true, statusCode: 412, latencyMs: 412, error: "" },
      { id: "fc2cmadb", name: "FC2CMADB", host: "fc2cmadb.com", reachable: true, statusCode: 200, latencyMs: 348, error: "" },
    ],
  }),
  GetJavDBExtensionInfo: () => ({
    endpoint: "http://127.0.0.1:8899",
    pairingToken: "muse_pk_design_preview",
    paired: true,
    connected: true,
    loggedIn: true,
    lastSeenAt: Date.now(),
    version: "1.4.0",
    ratedCount: 42,
    totalCount: 128,
    waitingCount: 12,
  }),
  GetJavDBSettings: () => ({ ...mockJavDBSettings }),
  SetJavDBSettings: (value: unknown) => {
    mockJavDBSettings = { ...mockJavDBSettings, ...(value as object) };
  },
  RotateJavDBPairingToken: () => "muse_pk_design_preview_rotated",
  SyncJavDB: () => 0,
  GetLLMSettings: () => ({ ...mockLLMSettings }),
  SetLLMSettings: (value: unknown) => {
    const input = value as MockLLMSettingsInput;
    const provider = input.provider === "custom" ? "custom" : "deepseek";
    mockLLMSettings = {
      provider,
      baseUrl:
        provider === "deepseek"
          ? "https://api.deepseek.com"
          : (input.baseUrl ?? mockLLMSettings.baseUrl),
      model:
        provider === "deepseek" ? "deepseek-flash" : (input.model ?? mockLLMSettings.model),
      hasApiKey: Boolean(input.apiKey?.trim()) || mockLLMSettings.hasApiKey,
      resumeMissing: input.resumeMissing ?? mockLLMSettings.resumeMissing,
      titleTranslation: input.titleTranslation ?? mockLLMSettings.titleTranslation,
      subtitlePolish: input.subtitlePolish ?? mockLLMSettings.subtitlePolish,
    };
  },
  TestLLMSettings: () => "邻家的人妻",
  ClearLLMAPIKey: () => {
    mockLLMSettings = { ...mockLLMSettings, hasApiKey: false };
  },
  TranslateMissingTitles: () => 0,
  RetranslateAllTitles: () => 0,
  GetServerPort: () => 8899,
  GetLanAccessKey: () => "muse-design-preview",
  RotateLanAccessKey: () => "muse-design-preview",
  GetTrashRetentionDays: () => 14,
  GetSubtitleSetup: () => mockClient.subtitleSetup(),
  SetSubtitleConfig: (config: unknown) => mockClient.setSubtitleConfig(config as SubtitleConfig),
  ProbeSubtitleEnvironment: (force: unknown) =>
    mockClient.probeSubtitleEnvironment(Boolean(force)),
  StartSubtitleModelDownload: (modelId: unknown, source: unknown) =>
    mockClient.startSubtitleModelDownload(String(modelId), String(source ?? "")),
  CancelSubtitleModelDownload: (modelId: unknown) =>
    mockClient.cancelSubtitleModelDownload(String(modelId)),
  DeleteSubtitleModel: (modelId: unknown) => mockClient.deleteSubtitleModel(String(modelId)),
  GetPreviewBatchState: () => previewBatchSnapshot(),
  SetPreviewBatchAuto: (enabled: unknown) => {
    if (enabled) {
      previewBatchState = previewBatchRunning();
    } else {
      previewBatchState = { status: "off", auto: false, total: 0, checked: 0, generated: 0, skipped: 0, failed: 0 };
    }
    return previewBatchSnapshot();
  },
  PausePreviewBatch: () => {
    if (previewBatchState.status === "running") {
      previewBatchState = { ...previewBatchState, status: "paused" };
    }
    return previewBatchSnapshot();
  },
  ResumePreviewBatch: () => {
    if (previewBatchState.status === "paused") {
      previewBatchState = { ...previewBatchState, status: "running" };
    }
    return previewBatchSnapshot();
  },
  RecheckPreviewBatch: () => {
    previewBatchState = previewBatchRunning();
    return previewBatchSnapshot();
  },
  ServerStatus: () => ({ ...mockServerState }),
  StartServer: () => {
    mockServerState = { ...SERVER_RUNNING };
    return { ...mockServerState };
  },
  StopServer: () => {
    mockServerState = { ...SERVER_IDLE };
  },

  // ---- Backup (local folder ZIP + Cloudflare R2 restic) ----
  GetBackupState: () => mockBackupSnapshot(),
  RecheckBackupRestic: () => {
    mockBackupState.restic = { available: true, version: "0.20.0", path: "restic.exe", error: "" };
    return mockBackupSnapshot();
  },
  SaveBackupTarget: (value: unknown) => {
    const input = value as {
      kind?: string;
      name?: string;
      localPath?: string;
      accountId?: string;
      bucket?: string;
      prefix?: string;
      accessKeyId?: string;
      secretAccessKey?: string;
    };
    const previous = mockBackupState.target;
    const kind = input.kind === "local" ? "local" : "r2";
    const hasSecret = Boolean(input.secretAccessKey?.trim()) || Boolean(previous?.hasSecret);
    const account = cleanBackupField(input.accountId ?? previous?.accountId ?? "");
    const bucket = cleanBackupField(input.bucket ?? previous?.bucket ?? "");
    const prefix = cleanBackupField(input.prefix ?? previous?.prefix ?? "muse-backup");
    mockBackupState.target = {
      kind,
      name: cleanBackupField(
        input.name ?? previous?.name ?? (kind === "local" ? "本地文件夹（ZIP）" : "Cloudflare R2"),
      ),
      localPath: cleanBackupField(input.localPath ?? previous?.localPath ?? ""),
      accountId: account,
      bucket,
      prefix,
      accessKeyId: cleanBackupField(input.accessKeyId ?? previous?.accessKeyId ?? ""),
      hasSecret,
      endpoint:
        kind === "r2"
          ? `s3:https://${account}.r2.cloudflarestorage.com/${bucket}/${prefix}/${mockBackupState.deviceId}`
          : "",
    };
    mockBackupState.lastTestAt = 0;
    mockBackupState.lastTestError = "";
    return mockBackupSnapshot();
  },
  TestBackupTarget: (value: unknown) => {
    const input = value as { kind?: string; localPath?: string; accountId?: string; secretAccessKey?: string };
    if (input.kind === "local") {
      const folder = cleanBackupField(input.localPath);
      if (!folder || folder.includes("bad") || folder.startsWith("E:")) {
        const error = `无法访问备份文件夹「${folder || "—"}」：请确认磁盘已接入且文件夹可写。`;
        mockBackupState.lastTestAt = Date.now();
        mockBackupState.lastTestError = error;
        return { ok: false, latencyMs: 34, error };
      }
      mockBackupState.lastTestAt = Date.now();
      mockBackupState.lastTestError = "";
      return { ok: true, latencyMs: 12, error: "" };
    }
    if (`${input.accountId ?? ""}`.includes("bad") || `${input.secretAccessKey ?? ""}`.includes("bad")) {
      return {
        ok: false,
        latencyMs: 312,
        error:
          "Cloudflare R2 返回 403 AccessDenied：请检查 API 令牌是否拥有该存储桶的 Object Read & Write 权限。",
      };
    }
    mockBackupState.lastTestAt = Date.now();
    mockBackupState.lastTestError = "";
    return { ok: true, latencyMs: 86, error: "" };
  },
  SetBackupSchedule: (enabled: unknown, intervalHours: unknown) => {
    mockBackupState.enabled = Boolean(enabled);
    const hours = Number(intervalHours);
    mockBackupState.intervalHours = [6, 24, 72, 168].includes(hours) ? hours : 24;
    const base = Math.max(mockBackupState.lastSuccessAt, Date.now());
    mockBackupState.nextRunAt = mockBackupState.enabled ? base + mockBackupState.intervalHours * BACKUP_HOUR : 0;
    return mockBackupSnapshot();
  },
  RunBackupNow: () => {
    mockBackupState.active = {
      taskId: 9,
      state: "running",
      percent: 0.58,
      done: 270,
      total: 468,
      unit: "个文件",
      step: "生成 ZIP",
      message: "58%",
    };
  },
  ListBackupSnapshots: () => MOCK_BACKUP_SNAPSHOTS.map((item) => ({ ...item, tags: [...item.tags] })),
  StartBackupRestore: (snapshotId: unknown) => {
    mockRestoreState = {
      running: false,
      snapshotId: String(snapshotId),
      phase: "ready",
      percent: 1,
      filesDone: 468,
      filesTotal: 468,
      bytesDone: 256 * MB,
      bytesTotal: 256 * MB,
      error: "",
      mode: "",
      resultDir: "",
      restartRequired: false,
      ready: true,
    };
    return { ...mockRestoreState };
  },
  GetBackupRestoreState: () => ({ ...mockRestoreState }),
  CancelBackupRestore: () => {
    mockRestoreState = { ...RESTORE_IDLE };
    return { ...mockRestoreState };
  },
  ApplyBackupRestore: (value: unknown) => {
    const request = value as { mode?: string; destination?: string };
    const replace = request.mode === "replace";
    mockRestoreState = {
      ...mockRestoreState,
      phase: "done",
      mode: replace ? "replace" : "export",
      resultDir: replace ? "" : (request.destination ?? ""),
      restartRequired: replace,
      ready: false,
      running: false,
    };
    return { ...mockRestoreState };
  },
  PickBackupRestoreDir: () => "D:\\MuseRestore",
  PickBackupTargetDir: () => "D:\\MuseBackup",

  // ---- library platform calls ----
  RefreshVolumes: () => [],
  RefreshStatus: (...args: unknown[]) =>
    VIDEOS.find((video) => video.id === args[0]) ?? null,
  FileScanStatus: () => FILE_SCAN_IDLE,
  ScanFileStatuses: () => FILE_SCAN_IDLE,
  ListWatchDirs: () => [],
  ListCloudConnections: () => [],
  CloudStorageAvailable: () => false,
  ActorFillStatus: () => ({
    total: 4,
    queued: 0,
    running: 0,
    succeeded: 4,
    notFound: 0,
    failed: 0,
    active: false,
  }),
  StartActorFill: () => 0,
  CheckJavCodes: () => [],
  PickVideoFiles: () => null,
  PickWatchDir: () => "",

  // ---- actions that would leave the preview ----
  OpenVideo: noop,
  OpenContainingFolder: noop,
  CopyPath: noop,
  OpenCloudPage: noop,
};

/**
 * Installs `window.go` / `window.runtime` before React renders. Idempotent: the
 * preview can be re-imported by Vite HMR without stacking stubs.
 */
export function installPlatformStubs(): void {
  const host = window as unknown as {
    go?: { main?: { App?: Record<string, unknown> } };
    runtime?: Record<string, unknown>;
    __museDesignStubs?: boolean;
  };
  if (host.__museDesignStubs) return;
  host.__museDesignStubs = true;

  const app = new Proxy(
    {},
    {
      get(_target, property: string) {
        const stub = STUBS[property];
        if (stub) return (...args: unknown[]) => Promise.resolve(stub(...args));
        return (...args: unknown[]) => {
          console.warn(`[design-preview] 未模拟的平台调用：${property}`, args);
          return Promise.resolve(null);
        };
      },
    },
  ) as Record<string, unknown>;

  host.go = { main: { App: app } };
  host.runtime = {
    // Every event subscription is a no-op that still returns its unsubscribe
    // handle, so `attachBackendEvents` cleans up the way it expects to.
    EventsOn: () => () => {},
    EventsOnMultiple: () => () => {},
    EventsOnce: () => () => {},
    EventsOff: noop,
    EventsOffAll: noop,
    EventsEmit: noop,
    OnFileDrop: noop,
    OnFileDropOff: noop,
    BrowserOpenURL: (url: string) => {
      console.info(`[design-preview] 忽略外链打开：${url}`);
    },
    LogPrint: noop,
    LogTrace: noop,
    LogDebug: noop,
    LogInfo: noop,
    LogWarning: noop,
    LogError: noop,
    LogFatal: noop,
  };
}
