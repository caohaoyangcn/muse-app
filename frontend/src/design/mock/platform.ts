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
