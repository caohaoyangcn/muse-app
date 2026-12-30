import { useCallback, useEffect, useMemo, useState } from "react";
import { client, getSubtitleSetup, setSubtitleConfig, probeSubtitleEnvironment, startSubtitleModelDownload, cancelSubtitleModelDownload, deleteSubtitleModel, getJavDBExtensionInfo, getJavDBSettings, setJavDBSettings, rotateJavDBPairingToken, syncJavDB, getServerPort, serverStatus, stopServer, setServerPort, listWatchDirs, addWatchDir, removeWatchDir, pickWatchDir, rescanWatchDirs, getLanAccessKey, rotateLanAccessKey, getLLMSettings, setLLMSettings, clearLLMAPIKey, testLLMSettings, translateMissingTitles, retranslateAllTitles, getTrashRetentionDays, setTrashRetentionDays, purgeExpiredTrash, scrapeVideosJav, checkScrapeConnectivity, listCloudConnections, archiveCloudConnection, enableCloudConnection, saveCloudConnection, deleteCloudConnection, testCloudConnection, cloudStorageAvailable } from "../services/desktop";
import type {
  CloudConnection,
  CloudConnectionInput,
  CloudTestResult,
  JavDBExtensionInfo,
  LLMSettings,
  LLMSettingsInput,
  SubtitleConfig,
  SubtitleEnvironmentStatus,
  SubtitleModelStatus,
  JavDBSettings,
  ScrapeConnectivity,
  ScrapeProxyRoute,
  ServerStartInfo,
  WorkspaceTabsOrientation,
  WatchedDir,
} from "../types";
import qrcode from "qrcode-generator";
import { BrowserOpenURL } from "../../wailsjs/runtime";
import { invalidate } from "../services/live";
import ConfirmDialog from "../components/ConfirmDialog";
import BackupSection from "../components/BackupSection";
import PreviewBatchPanel from "../components/PreviewBatchPanel";
import { Badge, Banner, CheckboxInput, ProgressBar, Selector, Spinner, Switch } from "../ui/astryx";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { Disclosure } from "../ui/disclosure";
import { useHoverPreviewPref } from "../hooks/useHoverPreviewPref";
import { writeHoverPreviewEnabled } from "../utils/hoverPreviewPref";
import { cn } from "../lib/utils";
import { ArrowRight, Captions, Check, Cloud, CloudUpload, Compass, FolderSearch, Globe, Keyboard, Languages, LayoutPanelLeft, Puzzle, Server, Sparkles, Trash2 } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { WORKSPACE_RAIL_WIDTH } from "../utils/workspacePrefs";
import { formatSubtitleBytes, subtitleDownloadPercent, subtitleUsesCustomModelDir } from "../utils/subtitle";
import {
  SUBTITLE_STYLE_FONT,
  SUBTITLE_STYLE_SAMPLE,
  SUBTITLE_STYLES,
  type SubtitleStyleOption,
} from "../utils/subtitleStyles";
import { formatDateTime } from "../utils/datetime";
import { lanAccessURL, mobileAccessURL } from "../utils/lan";

type SectionKey = "guide" | "appearance" | "server" | "watch" | "trash" | "cloud" | "backup" | "scrape" | "llm" | "translation" | "subtitle" | "extension";

const DEFAULT_PORT = 8899;
const DEFAULT_TRASH_RETENTION_DAYS = 14;

// The submenu, in reading order. The first entry is where a new user should
// land: a one-page orientation plus a replay of the tour.
// 画布 `设置 · 通用` 的口径：分类带图标，文字 13，选中项是整行的 accent 胶囊。
const NAV: { key: SectionKey; label: string; icon: LucideIcon }[] = [
  { key: "guide", label: "新手引导", icon: Compass },
  { key: "appearance", label: "界面", icon: LayoutPanelLeft },
  { key: "server", label: "局域网访问", icon: Server },
  { key: "watch", label: "目录监控", icon: FolderSearch },
  { key: "trash", label: "回收站", icon: Trash2 },
  { key: "cloud", label: "网盘（可选）", icon: Cloud },
  { key: "backup", label: "备份", icon: CloudUpload },
  { key: "scrape", label: "刮削与连通", icon: Globe },
  { key: "llm", label: "LLM 配置", icon: Sparkles },
  { key: "translation", label: "片名翻译", icon: Languages },
  { key: "subtitle", label: "字幕", icon: Captions },
  { key: "extension", label: "JavDB 与评论", icon: Puzzle },
];

/**
 * Settings page with a left submenu / right detail layout. Besides the LAN
 * server port, it exposes the folder-watch list (目录监控) whose video files
 * are auto-imported into the favorites.
 *
 * The active submenu is controlled by the shell so the guided tour can open
 * 目录监控 / 刮削与连通 itself, and leave the user on a usable page afterwards.
 */
export default function Settings({
  onClose,
  onStartTour,
  onWorkspaceOrientationChange,
  section,
  onSectionChange,
  workspaceOrientation,
  workspaceRailWidth,
}: {
  onClose: () => void;
  onStartTour: () => void;
  onWorkspaceOrientationChange: (orientation: WorkspaceTabsOrientation) => void;
  section: string;
  onSectionChange: (section: string) => void;
  workspaceOrientation: WorkspaceTabsOrientation;
  workspaceRailWidth: number;
}) {
  // A section name from outside this page (the tour, a future deep link) is
  // only trusted when it is one this page can render; anything else lands on
  // the orientation page rather than an empty pane.
  const active: SectionKey = NAV.some((item) => item.key === section)
    ? (section as SectionKey)
    : "guide";

  return (
    <div className="flex h-full flex-col">
      <header className="flex items-center gap-3 border-b border-[var(--border)] bg-[var(--panel)] px-5 py-3">
        <h1 className="m-0 text-[17px] font-semibold tracking-[0.2px]">设置</h1>
        <Button className="ml-auto" onClick={onClose} aria-label="返回">
          ← 返回
        </Button>
      </header>
      <div className="flex min-h-0 flex-1">
        <nav
          data-tour="settings-nav"
          className="flex w-[200px] shrink-0 flex-col gap-0.5 border-r border-[var(--border)] bg-[var(--panel)] p-2.5"
          aria-label="设置分类"
        >
          {NAV.map((item) => (
            <Button
              key={item.key}
              variant="ghost"
              data-tour={`settings-${item.key}`}
              icon={<item.icon className="size-4 shrink-0" />}
              className={cn(
                "h-8 shrink-0 justify-start gap-2 rounded-md px-2 text-[13px]",
                active === item.key
                  ? "bg-[var(--accent-bg)] font-medium text-[var(--text)]"
                  : "text-[var(--muted)] hover:text-[var(--text)]",
              )}
              onClick={() => onSectionChange(item.key)}
              aria-current={active === item.key ? "page" : undefined}
            >
              {item.label}
            </Button>
          ))}
        </nav>
        <main className="min-w-0 flex-1 overflow-y-auto p-6 pb-8">
          {active === "guide" && <GuideSection onStartTour={onStartTour} />}
          {active === "appearance" && (
            <AppearanceSection
              onOrientationChange={onWorkspaceOrientationChange}
              orientation={workspaceOrientation}
              railWidth={workspaceRailWidth}
            />
          )}
          {active === "server" && <ServerSection />}
          {active === "watch" && <WatchSection />}
          {active === "trash" && <TrashSection />}
          {active === "cloud" && <CloudSection />}
          {active === "backup" && <BackupSection />}
          {active === "scrape" && <ScrapeSection />}
          {active === "llm" && <LLMConfigSection />}
          {active === "translation" && (
            <TitleTranslationSection onOpenLLMConfig={() => onSectionChange("llm")} />
          )}
          {active === "subtitle" && (
            <SubtitleSettingsSection onOpenLLMConfig={() => onSectionChange("llm")} />
          )}
          {active === "extension" && <ExtensionSection />}
        </main>
      </div>
    </div>
  );
}

/**
 * 新手引导: what the app is for, the two operations worth learning first, and a
 * replay. It is deliberately short — the tour does the walking, this page is
 * the place to come back to when the tour is long gone.
 */
function GuideSection({ onStartTour }: { onStartTour: () => void }) {
  return (
    <section className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">新手引导</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        用一两分钟把界面和常用操作过一遍。引导会依次指给你看标签筛选、添加视频、刮削、手机访问，
        以及目录监控和刮削连通这两处新手最容易卡住的地方。
      </p>

      <div className="flex flex-wrap items-center gap-3">
        <Button className="whitespace-nowrap" variant="primary" onClick={onStartTour}>
          重新播放新手引导
          <ArrowRight className="h-4 w-4 shrink-0" />
        </Button>
        <span className="text-[12px] text-[var(--muted)]">随时可以按 Esc 退出</span>
      </div>

      <div className="mt-6 max-w-[560px] rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
        <h3 className="m-0 mb-2.5 flex items-center gap-2 text-[14px] font-semibold leading-5">
          <Keyboard className="h-4 w-4 text-[var(--accent)]" aria-hidden />
          常用快捷键
        </h3>
        <dl className="m-0 grid gap-2 text-[12px]">
          <Shortcut keys="Ctrl + F" action="把光标放进搜索框" />
          <Shortcut keys="Ctrl + + / -" action="缩放整个界面（Ctrl + 0 重置）" />
          <Shortcut keys="Alt + 滚轮" action="在宫格上放大 / 缩小卡片" />
          <Shortcut keys="Enter" action="打开当前卡片的详情" />
          <Shortcut keys="空格" action="编辑当前卡片的信息" />
          <Shortcut keys="Alt + ← / →" action="后退 / 前进（在工作区标签之间切换）" />
          <Shortcut keys="Esc" action="关闭弹窗、菜单或新手引导" />
        </dl>
      </div>

      <p className="mb-0 mt-5 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        整个引导只在第一次打开应用时自动出现一次；之后想重看，回到这里点上面的按钮就行。
      </p>
    </section>
  );
}

function Shortcut({ keys, action }: { keys: string; action: string }) {
  return (
    <div className="flex items-center gap-3">
      <dt className="shrink-0">
        <kbd className="rounded-[5px] border border-[var(--border)] bg-[var(--panel-2)] px-2 py-0.5 font-sans text-xs text-[var(--text)]">
          {keys}
        </kbd>
      </dt>
      <dd className="m-0 text-[var(--muted)]">{action}</dd>
    </div>
  );
}

/** Settings → 界面: desktop workspace tab direction, saved per device. */
function AppearanceSection({
  orientation,
  railWidth,
  onOrientationChange,
}: {
  orientation: WorkspaceTabsOrientation;
  railWidth: number;
  onOrientationChange: (orientation: WorkspaceTabsOrientation) => void;
}) {
  const hoverPreviewEnabled = useHoverPreviewPref();

  return (
    <section className="max-w-[820px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">界面</h2>
      <p className="mb-5 mt-1 max-w-[600px] text-[12px] leading-5 text-[var(--muted)]">
        调整桌面端的工作区标签栏布局。设置会立即生效并保存在本机，不影响局域网移动端。
      </p>

      <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
        <div className="flex items-start justify-between gap-4">
          <div>
            <h3 className="m-0 text-[14px] font-semibold leading-5">工作区标签栏方向</h3>
            <p className="mb-0 mt-1 max-w-[520px] text-[12px] leading-5 text-[var(--muted)]">
              标签栏显示当前打开的影片库、影片详情与演员页。选择垂直可在侧边栏与主界面之间显示更宽的两行标题。
            </p>
          </div>
          <span className="inline-flex h-6 shrink-0 items-center gap-1 rounded-full bg-[rgba(122,217,162,0.12)] px-2 text-[11px] text-[var(--success)]">
            <Check aria-hidden="true" className="size-3" />
            已保存
          </span>
        </div>

        <div className="mt-4 grid gap-3 sm:grid-cols-2">
          <OrientationOption
            description="位于顶栏下方，与现有布局一致；侧边栏保持 240px 完整宽度，标签标题单行显示。"
            onSelect={onOrientationChange}
            selected={orientation === "horizontal"}
            title="水平（默认）"
            value="horizontal"
          />
          <OrientationOption
            description="位于侧边栏与主界面之间；侧边栏固定为 56px 图标栏（不提供展开）；标签栏默认 280px，可拖拽右边线调宽。"
            onSelect={onOrientationChange}
            selected={orientation === "vertical"}
            title="垂直（新）"
            value="vertical"
          />
        </div>

        <p className="mb-0 mt-3.5 border-t border-[var(--border)] pt-3 text-[11px] leading-[18px] text-[var(--muted)]">
          垂直模式下侧边栏固定为 56px 图标栏，悬停或键盘聚焦时显示标签名与计数。标签栏右侧分隔线可拖拽（{WORKSPACE_RAIL_WIDTH.min}–{WORKSPACE_RAIL_WIDTH.max}px），主区域网格列数随宽度实时调整；当前栏宽 {railWidth}px。此设置与栏宽保存在本机，不随局域网访问发送到移动端。
        </p>
      </div>

      <div className="mt-4 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
        <div className="flex items-start justify-between gap-6">
          <div>
            <div className="flex items-center gap-2">
              <h3 className="m-0 text-[14px] font-semibold leading-5">悬停自动预览</h3>
              <span
                className={cn(
                  "inline-flex h-[22px] items-center rounded-full px-2 text-[11px] leading-none",
                  hoverPreviewEnabled
                    ? "bg-[rgba(122,217,162,0.12)] text-[var(--success)]"
                    : "bg-[rgba(155,155,165,0.14)] text-[var(--muted)]",
                )}
              >
                {hoverPreviewEnabled ? "已开启" : "已关闭"}
              </span>
            </div>
            <p className="mb-0 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
              鼠标在收藏库卡片上停留 0.25 秒后，自动播放约 15 秒的静音循环预览；首次悬停需要生成，之后直接命中缓存。
            </p>
          </div>
          <Switch
            className="shrink-0"
            isLabelHidden
            label="悬停自动预览"
            onChange={writeHoverPreviewEnabled}
            size="md"
            value={hoverPreviewEnabled}
          />
        </div>
        <p className="mb-0 mt-3.5 border-t border-[var(--border)] pt-3 text-[11px] leading-[18px] text-[var(--muted)]">
          预览片是本地生成的派生文件，位于数据目录 <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px] text-[var(--text)]">previews/</code>，只读取源视频，不会改动源文件。关闭后悬停只保留封面、▶ 与现有元信息浮层；系统开启「减少动态效果」时也不会自动播放。此设置只保存在本机，不影响局域网移动端；移动端长按封面预览不受此开关影响。
        </p>
      </div>

      <PreviewBatchPanel />
    </section>
  );
}

function OrientationOption({
  value,
  title,
  description,
  selected,
  onSelect,
}: {
  value: WorkspaceTabsOrientation;
  title: string;
  description: string;
  selected: boolean;
  onSelect: (orientation: WorkspaceTabsOrientation) => void;
}) {
  return (
    <Button
      aria-label={title}
      aria-pressed={selected}
      className={cn(
        "h-auto w-full justify-start whitespace-normal rounded-[var(--radius)] border px-3 py-3 text-left",
        selected
          ? "border-[var(--accent)] bg-[rgba(124,92,255,0.08)] shadow-[0_0_0_1px_rgba(124,92,255,0.32)]"
          : "border-[var(--border)] bg-[var(--bg)] hover:border-[#43434f]",
      )}
      onClick={() => onSelect(value)}
      variant="ghost"
    >
      <span className="flex w-full flex-col items-stretch text-left">
        <OrientationPreview orientation={value} />
        <span className="mt-2.5 flex items-center gap-1.5 text-[13px] font-medium text-[var(--text)]">
          <span
            className={cn(
              "grid size-3.5 shrink-0 place-items-center rounded-full border-[1.5px]",
              selected ? "border-[var(--accent)]" : "border-[#595964]",
            )}
          >
            {selected ? <span className="size-2 rounded-full bg-[var(--accent)]" /> : null}
          </span>
          {title}
        </span>
        <span className="mt-1 block text-[11px] leading-[17px] text-[var(--muted)]">{description}</span>
      </span>
    </Button>
  );
}

function OrientationPreview({ orientation }: { orientation: WorkspaceTabsOrientation }) {
  const horizontal = orientation === "horizontal";
  return (
    <span
      aria-hidden="true"
      className="flex h-24 w-full flex-col overflow-hidden rounded-[8px] border border-[var(--border)] bg-[var(--bg)]"
    >
      <span className="h-3 shrink-0 border-b border-[var(--border)] bg-[var(--panel)]" />
      {horizontal ? (
        <span className="flex h-2.5 shrink-0 items-center gap-1 border-b border-[var(--border)] bg-[var(--panel)] px-1.5">
          <span className="h-[3px] w-[18px] rounded bg-[var(--accent)]" />
          <span className="h-[3px] w-[18px] rounded bg-[var(--muted)] opacity-55" />
          <span className="h-[3px] w-[18px] rounded bg-[var(--muted)] opacity-55" />
        </span>
      ) : null}
      <span className="flex min-h-0 flex-1">
        <span
          className={cn(
            "shrink-0 border-r border-[var(--border)] bg-[var(--panel)]",
            horizontal ? "w-1/4" : "w-[13%]",
          )}
        />
        {!horizontal ? (
          <span className="flex w-[27%] shrink-0 flex-col gap-1 border-r border-[var(--border)] bg-[var(--panel)] px-1 py-1.5">
            <span className="h-1 rounded bg-[var(--accent)] opacity-95" />
            <span className="h-1 rounded bg-[var(--muted)] opacity-45" />
            <span className="h-1 rounded bg-[var(--muted)] opacity-45" />
          </span>
        ) : null}
        <span className="grid flex-1 grid-cols-2 content-start gap-1 p-1.5">
          <span className="h-[22px] rounded bg-[var(--card)]" />
          <span className="h-[22px] rounded bg-[var(--card)]" />
          <span className="h-[22px] rounded bg-[var(--card)]" />
          <span className="h-[22px] rounded bg-[var(--card)]" />
        </span>
      </span>
    </span>
  );
}

function ServerSection() {
  const [port, setPort] = useState<string>("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [status, setStatus] = useState<ServerStartInfo | null>(null);
  const [stopping, setStopping] = useState(false);
  const [linkCopied, setLinkCopied] = useState(false);
  const [linkError, setLinkError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [statusError, setStatusError] = useState("");

  const [accessKey, setAccessKey] = useState("");
  const [revealKey, setRevealKey] = useState(false);
  const [keyCopied, setKeyCopied] = useState(false);
  const [keyNotice, setKeyNotice] = useState<string | null>(null);
  const [keyError, setKeyError] = useState<string | null>(null);
  const [rotating, setRotating] = useState(false);
  const [confirmRotate, setConfirmRotate] = useState(false);

  const load = useCallback(async () => {
    try {
      const [current, nextStatus, key] = await Promise.all([
        getServerPort(),
        serverStatus(),
        getLanAccessKey(),
      ]);
      setPort(String(current));
      setStatus(nextStatus);
      setStatusError(nextStatus?.error && nextStatus.error !== "not running" ? nextStatus.error : "");
      setAccessKey(key ?? "");
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const running = status?.running ?? false;
  const lanURL = lanAccessURL(status?.urls);
  const keyForURL = accessKey || status?.key || "";
  const loginURL = useMemo(() => mobileAccessURL(lanURL, keyForURL), [lanURL, keyForURL]);
  const qrValue = running && lanURL && keyForURL ? loginURL : "";

  const save = async () => {
    const value = Number.parseInt(port.trim(), 10);
    if (!Number.isInteger(value) || value < 1 || value > 65535) {
      setError("请输入 1-65535 之间的端口号");
      return;
    }
    setError(null);
    setSaved(false);
    setSaving(true);
    try {
      await setServerPort(value);
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const refreshQr = async () => {
    setLinkError(null);
    setLinkCopied(false);
    try {
      const [nextStatus, key] = await Promise.all([serverStatus(), getLanAccessKey()]);
      setStatus(nextStatus);
      setStatusError(nextStatus?.error && nextStatus.error !== "not running" ? nextStatus.error : "");
      setAccessKey(key ?? "");
    } catch (e) {
      setLinkError(String(e));
    }
  };

  const stopLan = async () => {
    setStopping(true);
    setLinkError(null);
    try {
      await stopServer();
      const nextStatus = await serverStatus();
      setStatus(nextStatus);
      setStatusError(nextStatus?.error && nextStatus.error !== "not running" ? nextStatus.error : "");
    } catch (e) {
      setLinkError(String(e));
    } finally {
      setStopping(false);
    }
  };

  const copyLink = async (value: string) => {
    if (!value) return;
    setLinkError(null);
    try {
      await navigator.clipboard.writeText(value);
      setLinkCopied(true);
      window.setTimeout(() => setLinkCopied(false), 1500);
    } catch {
      setLinkError("复制链接失败，请手动选择文本复制。");
    }
  };

  const copyKey = async () => {
    try {
      await navigator.clipboard.writeText(accessKey);
      setKeyCopied(true);
      window.setTimeout(() => setKeyCopied(false), 1500);
    } catch {
      setKeyError("复制失败，请点击「显示」后手动选择口令");
    }
  };

  const rotate = async () => {
    setConfirmRotate(false);
    setRotating(true);
    setKeyError(null);
    setKeyNotice(null);
    setLinkCopied(false);
    try {
      const next = await rotateLanAccessKey();
      setAccessKey(next);
      setRevealKey(true);
      setKeyNotice("已更换口令。所有手机和已复制的播放地址需要重新输入新口令。");
    } catch (e) {
      setKeyError(String(e));
    } finally {
      setRotating(false);
    }
  };

  const statusBanner = !running ? (
    statusError ? (
      <Banner description={statusError} status="error" title="局域网服务启动失败" />
    ) : (
      <Banner
        description="点击应用顶部的「局域网访问」启动服务后，这里会显示二维码和访问链接。"
        status="warning"
        title="局域网服务当前未启动"
      />
    )
  ) : !lanURL ? (
    <Banner
      description="请确认电脑已连接 Wi-Fi / 网线，并且没有只拿到 VPN 或 APIPA 地址（169.254.x.x）。修复后重新启动局域网访问。"
      status="warning"
      title="未找到可与手机互通的局域网 IP"
    />
  ) : statusError ? (
    <Banner description={statusError} status="error" title="局域网服务异常" />
  ) : null;

  return (
    <section className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">局域网访问</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        应用启动时会自动开启局域网 Web 服务器。手机与电脑连接同一个 Wi-Fi 后，扫描二维码或打开带口令的链接即可浏览收藏。
        服务器使用固定端口，修改端口后需重新启动服务器才生效。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取局域网服务状态中…" size="sm" />
          正在读取局域网服务状态…
        </div>
      ) : (
        <div className="flex max-w-[760px] flex-col gap-3.5">
          {statusBanner}

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">手机扫码打开</h3>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              二维码里包含当前局域网地址和访问口令，手机扫码后自动登录；也可以复制链接发到手机。
            </p>
            <div className="mt-3 flex flex-wrap items-start gap-[18px]">
              {qrValue ? (
                <>
                  <AccessQrCode value={qrValue} />
                  <div className="min-w-[220px] flex-1">
                    <div className="text-[12px] font-medium">手机访问链接</div>
                    <div className="mt-1.5 flex items-center gap-2">
                      <code className="min-w-0 flex-1 truncate rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel-2)] px-2.5 py-2 font-mono text-[11px] text-[var(--text)]">
                        {qrValue}
                      </code>
                      <Button
                        className="shrink-0 whitespace-nowrap"
                        onClick={() => void copyLink(qrValue)}
                        size="sm"
                      >
                        {linkCopied ? "已复制 ✓" : "复制链接"}
                      </Button>
                    </div>
                    <p className="mb-0 mt-2 text-[11px] leading-[1.6] text-[var(--faint)]">
                      链接中的口令与下方「访问口令」相同；更换口令后二维码和旧链接都会失效。
                    </p>
                    {linkError && <p className="mb-0 mt-2 text-[11px] leading-[1.6] text-[var(--danger)]">{linkError}</p>}
                    <div className="mt-2.5 flex flex-wrap gap-2">
                      <Button onClick={() => void refreshQr()} size="sm">
                        刷新二维码
                      </Button>
                      <Button disabled={stopping} onClick={() => void stopLan()} size="sm">
                        {stopping ? "停止中…" : "停止局域网访问"}
                      </Button>
                    </div>
                  </div>
                </>
              ) : (
                <div className="flex size-[164px] shrink-0 items-center justify-center rounded-[10px] border border-dashed border-[var(--border)] bg-[var(--panel-2)] p-5 text-center text-[11px] leading-5 text-[var(--faint)]">
                  {running
                    ? lanURL
                      ? "正在读取访问口令…"
                      : "未找到可用局域网地址"
                    : "启动局域网服务后生成二维码"}
                </div>
              )}
            </div>
          </section>

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">手机打不开时的 3 个检查项</h3>
            <ol className="mb-0 mt-2 list-decimal space-y-1 pl-5 text-[12px] leading-[1.85] text-[var(--muted)] marker:text-[var(--warning)]">
              <li>
                <strong className="font-medium text-[var(--text)]">Windows 防火墙是否放行</strong>
                ：右键 Muse.exe →「以管理员身份运行」一次，让应用自动添加放行规则；也可以在 Windows 安全中心手动允许 Muse。
              </li>
              <li>
                <strong className="font-medium text-[var(--text)]">手机和电脑是否在同一 Wi-Fi</strong>
                ：确认路由器没有开启「访客网络」或「AP 隔离」。
              </li>
              <li>
                <strong className="font-medium text-[var(--text)]">手机侧代理 / VPN</strong>
                ：关闭手机 VPN、私有 DNS 和代理；并确认浏览器打开的是当前顶部显示的地址与端口。
              </li>
            </ol>
          </section>

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">固定端口与访问口令</h3>

            <div className="mt-3.5">
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="server-port">
                固定端口
              </label>
              <div className="flex flex-wrap items-center gap-2.5">
                <div className="w-[150px] shrink-0">
                  <Input
                    id="server-port"
                    className="w-full"
                    type="number"
                    min={1}
                    max={65535}
                    inputMode="numeric"
                    value={port}
                    onChange={(e) => {
                      setPort(e.target.value);
                      setSaved(false);
                    }}
                    placeholder="例：8899"
                    disabled={running}
                  />
                </div>
                <Button
                  className="shrink-0 whitespace-nowrap"
                  variant="primary"
                  onClick={() => void save()}
                  disabled={saving || running}
                >
                  {saving ? "保存中…" : "保存"}
                </Button>
                <Button
                  className="shrink-0 whitespace-nowrap"
                  onClick={() => {
                    setPort(String(DEFAULT_PORT));
                    setSaved(false);
                  }}
                  disabled={running}
                >
                  恢复默认
                </Button>
              </div>
              {running ? (
                <p className="mb-0 mt-2 text-[12px] leading-5 text-[#e0b64f]">
                  服务器正在运行，请先停止后再修改端口。
                </p>
              ) : (
                <p className="mb-0 mt-2 text-[12px] leading-5 text-[var(--muted)]">默认端口为 8899。</p>
              )}
              {saved && <p className="mb-0 mt-2 text-[12px] text-[#7ad9a2]">已保存 ✓</p>}
              {error && <p className="mb-0 mt-2 break-words text-[12px] text-[var(--danger)]">{error}</p>}
            </div>

            <div className="mt-4 border-t border-[var(--border)] pt-4">
              <div className="text-[12px] font-medium">访问口令</div>
              <p className="mb-3 mt-1 max-w-[520px] text-[12px] leading-5 text-[var(--muted)]">
                浏览、串流、缩略图和所有写操作都需要这个口令。手机首次打开时输入一次，之后由浏览器记住；口令只在这台电脑上显示。
              </p>
              <div className="flex flex-wrap items-center gap-2.5">
                <code className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2 font-mono text-sm tracking-[0.08em]">
                  {accessKey
                    ? revealKey
                      ? groupedKey(accessKey)
                      : "••••-••••-••••-••••"
                    : "加载中…"}
                </code>
                <Button onClick={() => setRevealKey((value) => !value)} disabled={!accessKey}>
                  {revealKey ? "隐藏" : "显示"}
                </Button>
                <Button onClick={() => void copyKey()} disabled={!accessKey}>
                  {keyCopied ? "已复制 ✓" : "复制"}
                </Button>
                <Button
                  variant="danger"
                  onClick={() => setConfirmRotate(true)}
                  disabled={!accessKey || rotating}
                >
                  {rotating ? "更换中…" : "更换口令"}
                </Button>
              </div>
              {keyNotice && <p className="mb-0 mt-2.5 text-[13px] text-[#7ad9a2]">{keyNotice}</p>}
              {keyError && <p className="mb-0 mt-2.5 text-[13px] text-[var(--danger)]">{keyError}</p>}
              <p className="mb-0 mt-2.5 text-[12px] leading-5 text-[var(--muted)]">
                轮换后所有设备与已复制的播放地址立即失效，适合怀疑口令外泄时使用。
              </p>
            </div>
          </section>
        </div>
      )}

      {confirmRotate && (
        <ConfirmDialog
          title="更换访问口令"
          message="所有手机、平板和已复制的播放地址会立即失效，需要在下次访问时输入新口令。确定更换？"
          confirmLabel="更换口令"
          cancelLabel="取消"
          danger
          onConfirm={() => void rotate()}
          onCancel={() => setConfirmRotate(false)}
        />
      )}
    </section>
  );
}

/** Renders the LAN login URL as a scannable QR code (white quiet zone for dark UI). */
function AccessQrCode({ value }: { value: string }) {
  const svg = useMemo(() => {
    const qr = qrcode(0, "M");
    qr.addData(value);
    qr.make();
    return qr.createSvgTag({ cellSize: 4, margin: 2, scalable: true });
  }, [value]);
  return (
    <div
      aria-label="手机访问二维码"
      className="size-[164px] shrink-0 rounded-[10px] bg-white p-2.5 [&_svg]:block [&_svg]:size-full"
      dangerouslySetInnerHTML={{ __html: svg }}
      role="img"
    />
  );
}

/** Displays the key in the groups the phone form shows, for easier transcribing. */
function groupedKey(key: string): string {
  return key.toUpperCase().replace(/(.{4})(?=.)/g, "$1-");
}

function TrashSection() {
  const [days, setDays] = useState("");
  const [count, setCount] = useState(0);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [purging, setPurging] = useState(false);
  const [saved, setSaved] = useState(false);
  const [purged, setPurged] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [retention, trash] = await Promise.all([getTrashRetentionDays(), client.listTrash()]);
      setDays(String(retention));
      setCount(trash.videos.length);
      setError(null);
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const save = async () => {
    const value = Number.parseInt(days.trim(), 10);
    if (!Number.isInteger(value) || value < 1 || value > 365) {
      setError("保留天数必须在 1-365 之间");
      return;
    }
    setError(null);
    setSaved(false);
    setPurged(null);
    setSaving(true);
    try {
      await setTrashRetentionDays(value);
      setDays(String(await getTrashRetentionDays()));
      setSaved(true);
      // A shorter retention may have made entries immediately due; the backend
      // purges in the background, so re-read the bin after a moment.
      window.setTimeout(() => void load(), 400);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const purge = async () => {
    setError(null);
    setPurged(null);
    setPurging(true);
    try {
      const n = await purgeExpiredTrash();
      setPurged(n);
      await load();
    } catch (e) {
      setError(String(e));
    } finally {
      setPurging(false);
    }
  };

  return (
    <section className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">回收站</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        从收藏中移除的影片会先进入回收站，而不是立刻销毁记录。回收站保留收藏的标题、点赞和刮削资料；
        超过保留期后，应用会在启动时或后台定时检查中自动彻底清理。清理只删除 Muse 的记录与生成的缩略图/封面，
        <strong className="text-[var(--text)]">原始视频文件永远不会被删除</strong>。
      </p>

      {loading ? (
        <div className="flex min-h-[200px] items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <div className="flex max-w-[560px] flex-col gap-4 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <div className="text-[12px] leading-5 text-[var(--muted)]">当前回收站：{count} 项</div>
        <div>
          <label className="mb-2 block text-[12px] text-[var(--muted)]" htmlFor="trash-retention">
            保留天数
          </label>
          <div className="flex items-center gap-2.5">
            <Input
              id="trash-retention"
              className="w-[150px]"
              type="number"
              min={1}
              max={365}
              inputMode="numeric"
              value={days}
              onChange={(e) => {
                setDays(e.target.value);
                setSaved(false);
                setPurged(null);
              }}
              placeholder={`例：${DEFAULT_TRASH_RETENTION_DAYS}`}
            />
            <Button
              className="shrink-0 whitespace-nowrap"
              variant="primary"
              onClick={() => void save()}
              disabled={saving}
            >
              {saving ? "保存中…" : "保存"}
            </Button>
            <Button
              className="shrink-0 whitespace-nowrap"
              onClick={() => {
                setDays(String(DEFAULT_TRASH_RETENTION_DAYS));
                setSaved(false);
                setPurged(null);
              }}
            >
              恢复默认
            </Button>
          </div>
          <p className="mb-0 mt-2.5 text-[12px] leading-5 text-[var(--muted)]">
            默认保留 {DEFAULT_TRASH_RETENTION_DAYS} 天，可设置 1-365 天。缩短保留期会立即清理已经超期的条目。
          </p>
          {saved && <p className="mb-0 mt-2.5 text-[12px] text-[#7ad9a2]">已保存 ✓</p>}
        </div>

          <div className="flex flex-wrap items-center gap-3 border-t border-[var(--border)] pt-5">
            <Button className="whitespace-nowrap" onClick={() => void purge()} disabled={purging}>
              {purging ? "清理中…" : "立即清理超期条目"}
            </Button>
            {purged != null && (
              <span className="text-[12px] text-[var(--muted)]">
                {purged > 0 ? `已清理 ${purged} 项` : "没有超期条目"}
              </span>
            )}
          </div>
          {error && <p className="mb-0 mt-2.5 text-[12px] text-[var(--danger)]">{error}</p>}
        </div>
      )}
    </section>
  );
}

const SCRAPE_SITE_PREVIEW = [
  { id: "javbus", name: "JavBus", host: "javbus.com" },
  { id: "avmoo", name: "Avmoo", host: "avmoo.shop" },
  { id: "fc2cmadb", name: "FC2CMADB", host: "fc2cmadb.com" },
];

function proxyRouteLabel(route?: ScrapeProxyRoute | null): string {
  if (!route) return "跟随系统代理（尚未测试）";
  if (route.kind === "system") {
    return route.address ? `系统代理 · ${route.address}` : "系统代理";
  }
  if (route.kind === "environment") {
    return route.address ? `环境变量代理 · ${route.address}` : "环境变量代理";
  }
  return "未检测到系统代理（当前直连）";
}

/**
 * 刮削与连通：Muse has no proxy setting of its own; scraping follows the
 * system proxy. This page tests the metadata sites through that same route and
 * keeps the batch-scrape actions that used to live under JavBus.
 */
function ScrapeSection() {
  const [report, setReport] = useState<ScrapeConnectivity | null>(null);
  const [testing, setTesting] = useState(false);
  const [testError, setTestError] = useState<string | null>(null);
  const [batchMode, setBatchMode] = useState<"pending" | "force" | null>(null);
  const [batchNotice, setBatchNotice] = useState<{
    tone: "success" | "muted" | "danger";
    text: string;
  } | null>(null);

  const testScrape = async () => {
    setTesting(true);
    setTestError(null);
    setReport(null);
    try {
      setReport(await checkScrapeConnectivity());
    } catch (e) {
      setTestError(String(e));
    } finally {
      setTesting(false);
    }
  };

  const scrapeLibrary = async (force: boolean) => {
    setBatchNotice(null);
    setBatchMode(force ? "force" : "pending");
    try {
      const queued = await scrapeVideosJav(force);
      setBatchNotice(
        queued > 0
          ? {
              tone: "success",
              text: `已将 ${queued} 个视频加入刮削队列，任务将在后台处理。`,
            }
          : { tone: "muted", text: "没有需要加入队列的视频。" },
      );
    } catch (e) {
      setBatchNotice({ tone: "danger", text: String(e) });
    } finally {
      setBatchMode(null);
    }
  };

  const siteCount = report?.sites.length ?? 0;
  const anyReachable = report?.sites.some((site) => site.reachable) ?? false;
  const allReachable = siteCount > 0 && (report?.sites.every((site) => site.reachable) ?? false);
  const routeText = proxyRouteLabel(report?.proxy);

  const banner = testError ? (
    <Banner description={testError} status="error" title="连通性测试失败" />
  ) : testing ? (
    <Banner
      description="正在通过系统代理依次连接 JavBus、Avmoo 与 FC2CMADB，请稍候…"
      status="info"
      title="正在测试站点连通性"
    />
  ) : report && siteCount === 0 ? (
    <Banner description="后端没有返回可测试的刮削站点。" status="error" title="没有可测试的站点" />
  ) : allReachable ? (
    <Banner
      description="Muse 会自动跟随系统代理，无需在应用内另行填写代理地址。"
      status="success"
      title={`${siteCount} 个刮削站点均可连接`}
    />
  ) : report ? (
    <Banner
      description="Muse 会自动跟随系统代理。请先确认你的代理软件已启动、系统代理已开启，并且没有把 Muse 加入绕过列表；再检查网络、防火墙或稍后重试。"
      status="warning"
      title={anyReachable ? "部分站点无法连接" : "刮削站点均无法连接"}
    />
  ) : (
    <Banner
      description="Muse 会自动跟随 Windows / macOS 的系统代理；如果站点打不开，通常是代理未开启或被防火墙拦截。"
      status="info"
      title="先测一下能否连上刮削站点"
    />
  );

  const siteRowClass =
    "flex items-center gap-3 border-t border-[var(--border)] py-2.5 first:border-t-0 first:pt-1";

  return (
    <section data-tour="settings-panel-scrape" className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">刮削与连通</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        刮削会自动跟随系统代理与系统网络设置，无需在 Muse 里单独配置代理或 Cookie。这里可以检查各刮削站点是否可连接，并执行批量刮削。
      </p>

      <div className="flex max-w-[760px] flex-col gap-3.5">
        {banner}

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <div className="flex flex-wrap items-start gap-3">
            <div className="min-w-0 flex-1">
              <h3 className="m-0 text-[13px] font-semibold">站点连通性</h3>
              <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
                当前路由：
                <strong className="font-medium text-[var(--text)]">{routeText}</strong>
              </p>
            </div>
            <Button
              className="shrink-0 whitespace-nowrap"
              disabled={testing}
              onClick={() => void testScrape()}
              size="sm"
              variant="primary"
            >
              {testing ? "测试中…" : "测试全部站点"}
            </Button>
          </div>

          <div className="mt-3">
            {report ? (
              report.sites.map((site) => (
                <div className={siteRowClass} key={site.id}>
                  <span
                    aria-hidden="true"
                    className={cn(
                      "size-2 shrink-0 rounded-full",
                      site.reachable ? "bg-[var(--success)]" : "bg-[var(--danger)]",
                    )}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="text-[12px] font-medium">{site.name}</div>
                    <div className="break-words text-[11px] leading-[1.55] text-[var(--muted)]">
                      {site.host} ·{" "}
                      {site.reachable
                        ? `站点已响应${site.statusCode ? `（HTTP ${site.statusCode}）` : ""}`
                        : `无法连接：${site.error || "未知错误"}`}
                    </div>
                  </div>
                  <div
                    className={cn(
                      "shrink-0 whitespace-nowrap text-right text-[11px]",
                      site.reachable ? "text-[var(--success)]" : "text-[var(--danger)]",
                    )}
                  >
                    {site.reachable ? `可连接 · ${site.latencyMs} ms` : "失败"}
                  </div>
                </div>
              ))
            ) : SCRAPE_SITE_PREVIEW.map((site) => (
              <div className={siteRowClass} key={site.id}>
                {testing ? (
                  <Spinner label={`正在测试 ${site.name}`} size="sm" />
                ) : (
                  <span aria-hidden="true" className="size-2 shrink-0 rounded-full bg-[var(--faint)]" />
                )}
                <div className="min-w-0 flex-1">
                  <div className="text-[12px] font-medium">{site.name}</div>
                  <div className="break-words text-[11px] leading-[1.55] text-[var(--muted)]">
                    {site.host} · {testing ? `正在连接 ${site.host}…` : "尚未测试"}
                  </div>
                </div>
                <div className="shrink-0 whitespace-nowrap text-right text-[11px] text-[var(--faint)]">
                  {testing ? "测试中" : "—"}
                </div>
              </div>
            ))}
          </div>

          <p className="mb-0 mt-2.5 text-[11px] leading-[1.6] text-[var(--faint)]">
            如果全部失败且当前未检测到系统代理，请在系统的「代理 / 网络」设置里确认已启用代理（如 Clash / v2ray / 系统手动代理）。使用 PAC 自动代理脚本时，请改为系统手动代理或设置 HTTP_PROXY / HTTPS_PROXY 环境变量。
          </p>
        </section>

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">批量刮削</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            任务会异步加入后台队列。未刮削模式跳过已成功和已设置为跳过的视频，其他失败状态会重新尝试；强制模式会重新处理整个影片库。
          </p>
          <div className="mt-3 flex flex-wrap gap-2.5">
            <Button
              className="whitespace-nowrap"
              onClick={() => void scrapeLibrary(false)}
              disabled={batchMode !== null}
            >
              {batchMode === "pending" ? "入队中…" : "刮削未处理视频"}
            </Button>
            <Button
              className="whitespace-nowrap"
              onClick={() => void scrapeLibrary(true)}
              disabled={batchMode !== null}
              variant="primary"
            >
              {batchMode === "force" ? "入队中…" : "全库强制重刮削"}
            </Button>
          </div>
          {batchNotice && (
            <p
              className={cn(
                "mb-0 mt-2.5 text-[12px] leading-5",
                batchNotice.tone === "success"
                  ? "text-[var(--success)]"
                  : batchNotice.tone === "danger"
                    ? "text-[var(--danger)]"
                    : "text-[var(--muted)]",
              )}
            >
              {batchNotice.text}
            </p>
          )}
        </section>
      </div>
    </section>
  );
}

/**
 * JavDB 与评论：连接浏览器扩展、配对令牌、同步覆盖与筛选开关。评分与评论都由
 * 扩展读取 JavDB 后写入本机；Muse 只保存结果，不接触浏览器 Cookie。
 */
function ExtensionSection() {
  const fetchInfo = useCallback((): Promise<JavDBExtensionInfo> => getJavDBExtensionInfo(), []);
  const fetchSettings = useCallback((): Promise<JavDBSettings> => getJavDBSettings(), []);
  const infoQuery = useLiveQuery(fetchInfo, "javdb-extension-info");
  const settingsQuery = useLiveQuery(fetchSettings, "javdb-settings");
  const [settings, setSettings] = useState<JavDBSettings | null>(null);
  const [savingSettings, setSavingSettings] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [copied, setCopied] = useState<"endpoint" | "token" | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [confirmRotate, setConfirmRotate] = useState(false);

  useEffect(() => {
    if (settingsQuery.data) setSettings(settingsQuery.data);
  }, [settingsQuery.data]);

  const info = infoQuery.data;
  const paired = Boolean(info?.paired);
  const connected = Boolean(info?.connected);
  const loggedIn = connected && Boolean(info?.loggedIn);
  const readError = !info && infoQuery.error;
  const extensionState = readError
    ? "error"
    : loggedIn
      ? "connected"
      : connected
        ? "nologin"
        : paired
          ? "offline"
          : "unpaired";
  const online = extensionState === "connected" || extensionState === "nologin";
  const statusTone =
    extensionState === "connected"
      ? "good"
      : extensionState === "nologin" || extensionState === "offline"
        ? "warn"
        : extensionState === "error"
          ? "error"
          : "muted";
  const statusTitle =
    extensionState === "connected"
      ? "已配对 · 扩展在线"
      : extensionState === "nologin"
        ? "已配对 · 扩展在线（未登录 JavDB）"
        : extensionState === "offline"
          ? "已配对，但当前未连接"
          : extensionState === "error"
            ? "读取扩展状态失败"
            : "尚未配对浏览器扩展";
  const statusText =
    extensionState === "connected"
      ? "浏览器扩展已连接，且已登录 JavDB。打开 JavDB 详情页时会自动采集评分与热评；扩展不会在后台搜索或请求 JavDB。"
      : extensionState === "nologin"
        ? "扩展已连接到 Muse，但浏览器尚未登录 JavDB。登录 JavDB 后重新打开详情页即可采集评论。"
        : extensionState === "offline"
          ? `上次收到扩展心跳：${info?.lastSeenAt ? formatDateTime(info.lastSeenAt) : "未知时间"}。请确认 Muse 正在运行、浏览器已打开，且端口与配对令牌没有变化。`
          : extensionState === "error"
            ? `无法读取扩展配对状态：${infoQuery.error}。请稍后刷新重试；如果问题持续，请重启 Muse。`
            : "还没有收到扩展的配对请求。按下方「安装与配对」步骤加载扩展，并在扩展选项里填写主机、端口与配对令牌。";
  const badgeLabel =
    extensionState === "connected" || extensionState === "nologin"
      ? "在线"
      : extensionState === "offline"
        ? "离线"
        : "未配对";
  const badgeVariant =
    extensionState === "connected"
      ? "success"
      : extensionState === "nologin" || extensionState === "offline"
        ? "warning"
        : "neutral";
  const presenceLine = online
    ? `已同步 ${info?.ratedCount ?? 0} / ${info?.totalCount ?? 0} 部 · ${info?.waitingCount ?? 0} 部等待打开 JavDB 页面${info?.version ? ` · 扩展 v${info.version}` : ""}`
    : extensionState === "offline"
      ? `上次在线 ${info?.lastSeenAt ? formatDateTime(info.lastSeenAt) : "未知时间"}${info?.version ? ` · 扩展 v${info.version}` : ""}`
      : "尚未收到过扩展心跳 · 扩展 v—";

  const copyValue = async (field: "endpoint" | "token", value: string) => {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      setCopied(field);
      window.setTimeout(() => setCopied((current) => (current === field ? null : current)), 1600);
    } catch {
      setError("无法访问剪贴板，请手动选择文本复制。");
    }
  };

  const updateSettings = async (patch: Partial<JavDBSettings>) => {
    if (!settings || savingSettings) return;
    const previous = settings;
    const next = { ...settings, ...patch };
    setSettings(next);
    setSavingSettings(true);
    setNotice(null);
    setError(null);
    try {
      await setJavDBSettings(next);
      invalidate();
    } catch (e) {
      setSettings(previous);
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSavingSettings(false);
    }
  };

  const syncNow = async () => {
    setSyncing(true);
    setNotice(null);
    setError(null);
    try {
      const count = await syncJavDB();
      setNotice(count > 0 ? `已加入 ${count} 部待同步任务；在浏览器打开对应的 JavDB 详情页时会自动采集。` : "所有影片都已在待同步队列或已同步。");
      invalidate();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSyncing(false);
    }
  };

  const rotateToken = async () => {
    setConfirmRotate(false);
    setNotice(null);
    setError(null);
    try {
      await rotateJavDBPairingToken();
      invalidate();
      setNotice("配对令牌已更换；请在扩展选项中填入新令牌。");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const scrollToInstall = () => {
    document.getElementById("javdb-extension-install")?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  if (infoQuery.loading && !info) {
    return (
      <section className="max-w-[760px]">
        <h2 className="m-0 text-[17px] font-semibold leading-6">JavDB 与评论</h2>
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取扩展配对状态中…" size="sm" />
          正在读取扩展配对状态…
        </div>
      </section>
    );
  }

  return (
    <section className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">JavDB 与评论</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        安装浏览器扩展后，在 JavDB 页面直接看到收藏角标，并把评分、热门评论同步到 Muse。扩展只读，Cookie 只留在浏览器中。
      </p>

      <div className="flex max-w-[760px] flex-col gap-3.5">
        {readError ? (
          <Banner description={statusText} status="error" title={statusTitle} />
        ) : (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <div className="flex flex-wrap items-start gap-3">
              <span
                aria-hidden="true"
                className={cn(
                  "mt-1.5 size-2 shrink-0 rounded-full",
                  statusTone === "good"
                    ? "bg-[#7ad9a2]"
                    : statusTone === "warn"
                      ? "bg-[#e0b64f]"
                      : statusTone === "error"
                        ? "bg-[var(--danger)]"
                        : "bg-[var(--faint)]",
                )}
              />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="m-0 text-[13px] font-semibold">{statusTitle}</h3>
                  <Badge label={badgeLabel} variant={badgeVariant} />
                </div>
                <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">{statusText}</p>
                <p className="mb-0 mt-1 text-[11px] leading-4 text-[var(--faint)]">{presenceLine}</p>
              </div>
              <div className="flex flex-none flex-wrap gap-2">
                <Button disabled={syncing} onClick={() => void syncNow()} size="sm" variant="primary">
                  {syncing ? "入队中…" : "全部加入待办"}
                </Button>
                <Button onClick={() => { invalidate(); infoQuery.reload(); }} size="sm">
                  刷新状态
                </Button>
              </div>
            </div>
            {extensionState === "unpaired" ? (
              <div className="mt-3">
                <Banner
                  description="安装步骤在下方「安装与配对」；填入地址和令牌后，这里会自动变为「已配对 · 扩展在线」。"
                  status="warning"
                  title="从第 1 步开始配对"
                />
              </div>
            ) : null}
          </section>
        )}

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">扩展能做什么</h3>
          <div className="mt-3 grid gap-2.5 sm:grid-cols-2">
            <div className="rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5">
              <strong className="block text-[12px] font-semibold">收藏角标</strong>
              <span className="mt-0.5 block text-[11px] leading-[1.6] text-[var(--muted)]">
                在 JavDB 列表卡片右上角显示 ✓ 已收藏 / ✗ 未收藏 / 🗑 仅在回收站；点角标可展开命中的收藏。
              </span>
            </div>
            <div className="rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5">
              <strong className="block text-[12px] font-semibold">评分与热门评论</strong>
              <span className="mt-0.5 block text-[11px] leading-[1.6] text-[var(--muted)]">
                打开 JavDB 详情页时读取页面已渲染的评分、评价人数与最多 5 条影片内容短评，覆盖更新到 Muse。
              </span>
            </div>
            <div className="rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5">
              <strong className="block text-[12px] font-semibold">随浏览自动采集</strong>
              <span className="mt-0.5 block text-[11px] leading-[1.6] text-[var(--muted)]">
                只在你真实打开 JavDB 详情页时提交当前作品；不会在后台搜索或轮询 JavDB。
              </span>
            </div>
            <div className="rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5">
              <strong className="block text-[12px] font-semibold">只读与隐私</strong>
              <span className="mt-0.5 block text-[11px] leading-[1.6] text-[var(--muted)]">
                不评分、不评论、不改收藏；JavDB Cookie 不离开浏览器，只向本机 127.0.0.1 发送配对数据。
              </span>
            </div>
          </div>
        </section>

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">配对信息</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            把 ① 地址里的主机（通常为 127.0.0.1）和端口填到扩展「选项」页，再粘贴 ② 配对令牌，点「保存并连接」；保存后状态会变成已配对。
          </p>
          <div className="mt-3 grid gap-2">
            <div className="grid items-center gap-1.5 sm:grid-cols-[86px_minmax(0,1fr)_auto]">
              <span className="text-[11px] text-[var(--faint)]">① Muse 地址</span>
              <code className="min-w-0 truncate rounded bg-[var(--panel-2)] px-2 py-1.5 text-[11px] text-[var(--text)]">
                {info?.endpoint || "—"}
              </code>
              <Button
                disabled={!info?.endpoint}
                onClick={() => void copyValue("endpoint", info?.endpoint ?? "")}
                size="sm"
              >
                {copied === "endpoint" ? "已复制" : "复制"}
              </Button>
            </div>
            <div className="grid items-center gap-1.5 sm:grid-cols-[86px_minmax(0,1fr)_auto]">
              <span className="text-[11px] text-[var(--faint)]">② 配对令牌</span>
              <code className="min-w-0 break-all rounded bg-[var(--panel-2)] px-2 py-1.5 text-[11px] text-[var(--text)]">
                {info?.pairingToken || "—"}
              </code>
              <Button
                disabled={!info?.pairingToken}
                onClick={() => void copyValue("token", info?.pairingToken ?? "")}
                size="sm"
              >
                {copied === "token" ? "已复制" : "复制"}
              </Button>
            </div>
          </div>
          <p className="mb-0 mt-2 text-[11px] leading-4 text-[var(--faint)]">
            更换令牌会让旧配对立即失效，需要在扩展选项里重新填入。
          </p>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button onClick={scrollToInstall} size="sm">查看安装说明</Button>
            <Button disabled={!paired} onClick={() => setConfirmRotate(true)} size="sm">更换配对令牌</Button>
          </div>
        </section>

        <section
          className="scroll-mt-6 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4"
          id="javdb-extension-install"
        >
          <h3 className="m-0 text-[13px] font-semibold">安装与配对</h3>
          <ol className="mb-0 mt-2 list-decimal space-y-1.5 pl-5 text-[12px] leading-[1.8] text-[var(--muted)] marker:text-[var(--faint)]">
            <li>
              找到 Muse 安装目录下的 <code className="rounded bg-[var(--panel-2)] px-1 py-0.5">browser-extension</code>{" "}
              文件夹（与 <code className="rounded bg-[var(--panel-2)] px-1 py-0.5">Muse.exe</code> 同级）。
            </li>
            <li>
              打开 <code>chrome://extensions</code>（Edge 为 <code>edge://extensions</code>），开启「开发者模式」，点「加载已解压的扩展程序」，选中该文件夹。
            </li>
            <li>
              打开扩展「选项」，确认主机为 <code>127.0.0.1</code>、端口与上面的 Muse 地址一致（默认 <code>8899</code>），粘贴「配对令牌」，点「保存并连接」。
            </li>
            <li>在同一个浏览器中登录 JavDB，再打开任意 JavDB 详情页；扩展会自动采集当前作品。</li>
          </ol>
          <p className="mb-0 mt-2 text-[11px] leading-4 text-[var(--faint)]">
            支持桌面 Chrome / Edge（Manifest V3），手机浏览器无法安装扩展。若改过局域网端口，请同步修改扩展选项里的端口。
          </p>
        </section>

        {settings ? (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">抓取内容与评论筛选</h3>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              JavDB 评分、最热评论、随浏览自动采集；评论先经过规则过滤，可选用现有 LLM 配置辅助判断。
            </p>
            <div className="mt-3 flex flex-col gap-3">
              <Switch
                className="w-full"
                description="为单影片同步评分与评价人数；合集不显示评分。"
                isDisabled={savingSettings}
                label="JavDB 评分"
                labelPosition="start"
                labelSpacing="spread"
                onChange={(checked) => void updateSettings({ ratingsEnabled: checked })}
                value={settings.ratingsEnabled}
              />
              <Switch
                className="w-full"
                description="按有用数取最多 30 条候选，过滤后保留最多 5 条影片内容评价。"
                isDisabled={savingSettings}
                label="最热评论"
                labelPosition="start"
                labelSpacing="spread"
                onChange={(checked) => void updateSettings({ commentsEnabled: checked })}
                value={settings.commentsEnabled}
              />
              <Switch
                className="w-full"
                description="打开 JavDB 详情页时自动采集当前作品；关闭后扩展只显示收藏角标，不再提交评分与评论。"
                isDisabled={savingSettings}
                label="随浏览自动采集"
                labelPosition="start"
                labelSpacing="spread"
                onChange={(checked) => void updateSettings({ backgroundSync: checked })}
                value={settings.backgroundSync}
              />
              <Switch
                className="w-full"
                description="先过滤灌水、求资源、无意义符号等明显无关评论。"
                isDisabled={savingSettings}
                label="规则过滤"
                labelPosition="start"
                labelSpacing="spread"
                onChange={(checked) => void updateSettings({ ruleFilterEnabled: checked })}
                value={settings.ruleFilterEnabled}
              />
              <Switch
                className="w-full"
                description="使用现有 LLM 配置复核是否为影片内容评价；关闭或失败时自动退回规则过滤。评论保持原文，不翻译。"
                isDisabled={savingSettings}
                label="LLM 辅助判断"
                labelPosition="start"
                labelSpacing="spread"
                onChange={(checked) => void updateSettings({ llmReviewEnabled: checked })}
                value={settings.llmReviewEnabled}
              />
            </div>
            <p className="mb-0 mt-3 text-[11px] leading-4 text-[var(--faint)]">
              LLM 复用「LLM 配置」中的服务；未配置或请求失败时，规则过滤仍会继续工作。
            </p>
          </section>
        ) : (
          <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4 text-[12px] text-[var(--muted)]">
            {settingsQuery.error ?? "正在读取 JavDB 同步设置…"}
          </div>
        )}
      </div>

      {notice ? <p className="mt-3 text-[12px] text-[#7ad9a2]">{notice}</p> : null}
      {error ? <p className="mt-3 text-[12px] text-[var(--danger)]">{error}</p> : null}
      {infoQuery.error && info ? <p className="mt-3 text-[12px] text-[var(--danger)]">读取扩展状态失败：{infoQuery.error}</p> : null}

      {confirmRotate ? (
        <ConfirmDialog
          cancelLabel="取消"
          confirmLabel="更换令牌"
          danger
          message="旧令牌会立即失效；需要在浏览器扩展选项中填入新令牌后，评分与评论同步才会恢复。"
          onCancel={() => setConfirmRotate(false)}
          onConfirm={() => void rotateToken()}
          title="更换配对令牌"
        />
      ) : null}
    </section>
  );
}

const LLM_DEEPSEEK_BASE_URL = "https://api.deepseek.com";
const LLM_DEEPSEEK_MODEL = "deepseek-flash";

/**
 * LLM 配置: one provider configuration shared by title translation and subtitle
 * polish. DeepSeek is the default preset (only an API key is required); custom
 * OpenAI-compatible endpoints expose the same endpoint/model/key fields as the
 * old 片名翻译 form. The key uses the platform secret store and is never echoed.
 */
function LLMConfigSection() {
  const [provider, setProvider] = useState("deepseek");
  const [baseURL, setBaseURL] = useState(LLM_DEEPSEEK_BASE_URL);
  const [model, setModel] = useState(LLM_DEEPSEEK_MODEL);
  const [apiKey, setApiKey] = useState("");
  const [hasKey, setHasKey] = useState(false);
  const [titleTranslation, setTitleTranslation] = useState(true);
  const [subtitlePolish, setSubtitlePolish] = useState(true);
  const [resumeMissing, setResumeMissing] = useState(false);
  const [showKey, setShowKey] = useState(false);
  const [helpOpen, setHelpOpen] = useState<boolean | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [testing, setTesting] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [errorTitle, setErrorTitle] = useState("操作失败");

  const clearFeedback = () => {
    setNotice(null);
    setError(null);
  };

  const load = useCallback(async () => {
    try {
      const settings = await getLLMSettings();
      setProvider(settings.provider || "deepseek");
      setBaseURL(settings.baseUrl || LLM_DEEPSEEK_BASE_URL);
      setModel(settings.model || LLM_DEEPSEEK_MODEL);
      setHasKey(settings.hasApiKey);
      setTitleTranslation(settings.titleTranslation);
      setSubtitlePolish(settings.subtitlePolish);
      setResumeMissing(settings.resumeMissing);
      setError(null);
    } catch (e) {
      setError(String(e));
      setErrorTitle("读取 LLM 配置失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const custom = provider === "custom";
  const showDeepSeekHelp = !custom && (helpOpen ?? !hasKey);
  const effectiveBaseURL = custom ? baseURL.trim() : LLM_DEEPSEEK_BASE_URL;
  const effectiveModel = custom ? model.trim() : LLM_DEEPSEEK_MODEL;

  const formInput = (): LLMSettingsInput => ({
    provider,
    baseUrl: effectiveBaseURL,
    model: effectiveModel,
    apiKey: apiKey.trim(),
    resumeMissing,
    titleTranslation,
    subtitlePolish,
  });

  const save = async () => {
    clearFeedback();
    setSaving(true);
    try {
      await setLLMSettings(formInput());
      setApiKey("");
      setShowKey(false);
      await load();
      invalidate();
      setNotice("设置已保存 ✓");
    } catch (e) {
      setError(String(e));
      setErrorTitle("设置保存失败");
    } finally {
      setSaving(false);
    }
  };

  const test = async () => {
    clearFeedback();
    setTesting(true);
    try {
      const sample = await testLLMSettings(formInput());
      setNotice(`连接成功，示例译名：${sample}`);
    } catch (e) {
      setError(String(e));
      setErrorTitle("连接测试失败");
    } finally {
      setTesting(false);
    }
  };

  const clearKey = async () => {
    clearFeedback();
    setClearing(true);
    try {
      await clearLLMAPIKey();
      setApiKey("");
      setShowKey(false);
      await load();
      invalidate();
      setNotice("API Key 已清除");
    } catch (e) {
      setError(String(e));
      setErrorTitle("清除 API Key 失败");
    } finally {
      setClearing(false);
    }
  };

  const busy = saving || clearing || testing;
  const canTest = Boolean(apiKey.trim() || hasKey) && (!custom || Boolean(baseURL.trim() && model.trim()));
  const purposes = [
    titleTranslation ? "片名翻译" : null,
    subtitlePolish ? "字幕润色" : null,
  ].filter((purpose): purpose is string => purpose !== null);

  const banner = error ? (
    <Banner description={error} status="error" title={errorTitle} />
  ) : !hasKey ? (
    <Banner
      description={
        custom
          ? "填写接口地址、模型与 API Key 后保存，即可用于片名翻译与字幕润色。"
          : "填写 DeepSeek API Key 后保存，即可用于片名翻译与字幕润色。"
      }
      status="warning"
      title="尚未配置 LLM"
    />
  ) : purposes.length === 0 ? (
    <Banner
      description="在下方「用途」中勾选需要使用的功能。"
      status="warning"
      title="LLM 已配置，但尚未启用任何用途"
    />
  ) : (
    <Banner
      description={`${custom ? "自定义接口" : "DeepSeek"} · ${effectiveModel} · 已用于${purposes.join("、")}。`}
      status="success"
      title="LLM 已就绪"
    />
  );

  return (
    <section className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">LLM 配置</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        统一配置 AI 服务，供片名翻译与字幕润色使用。默认使用 DeepSeek，只需填写 API Key
        即可开始；也支持自定义 OpenAI 兼容接口。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取 LLM 配置中…" size="sm" />
          正在读取 LLM 配置…
        </div>
      ) : (
        <div className="flex flex-col gap-3.5">
          {banner}

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">服务提供方</h3>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              所有用途共用这一份 LLM 配置。
            </p>

            <div className="mt-3.5">
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="llm-provider">
                提供方
              </label>
              <Selector
                isDisabled={busy}
                isLabelHidden
                label="提供方"
                onChange={(value) => {
                  setProvider(String(value));
                  clearFeedback();
                }}
                options={[
                  { label: "DeepSeek（默认推荐）", value: "deepseek" },
                  { label: "自定义（OpenAI 兼容接口）", value: "custom" },
                ]}
                value={provider}
                width={380}
              />
            </div>

            {custom ? (
              <>
                <div className="mt-3.5">
                  <label className="mb-1.5 block text-[12px] font-medium" htmlFor="llm-base-url">
                    接口地址
                  </label>
                  <Input
                    id="llm-base-url"
                    className="w-full"
                    value={baseURL}
                    onChange={(e) => {
                      setBaseURL(e.target.value);
                      clearFeedback();
                    }}
                    placeholder="https://api.openai.com/v1"
                    autoComplete="off"
                    spellCheck={false}
                    aria-describedby="llm-base-url-help"
                  />
                  <p id="llm-base-url-help" className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                    OpenAI 兼容接口的根地址。OpenAI 用{" "}
                    <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">https://api.openai.com/v1</code>
                    ；本机 Ollama 用{" "}
                    <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">http://127.0.0.1:11434/v1</code>。
                  </p>
                </div>
                <div className="mt-3.5">
                  <label className="mb-1.5 block text-[12px] font-medium" htmlFor="llm-model">
                    模型
                  </label>
                  <Input
                    id="llm-model"
                    className="w-full"
                    value={model}
                    onChange={(e) => {
                      setModel(e.target.value);
                      clearFeedback();
                    }}
                    placeholder="gpt-4o-mini"
                    autoComplete="off"
                    spellCheck={false}
                  />
                  <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                    填写该接口支持的模型名称，例如{" "}
                    <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">deepseek-flash</code>、
                    <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">gpt-4o-mini</code> 或本地模型名。
                  </p>
                </div>
              </>
            ) : (
              <div className="mt-3.5 rounded-[10px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5 text-[11px] leading-[1.7] text-[var(--muted)]">
                <span className="font-medium text-[var(--text)]">已自动配置</span> · 接口地址{" "}
                <code className="rounded bg-[var(--panel)] px-1 py-0.5 font-mono text-[10.5px]">{LLM_DEEPSEEK_BASE_URL}</code>
                {" "}· 模型{" "}
                <code className="rounded bg-[var(--panel)] px-1 py-0.5 font-mono text-[10.5px]">{LLM_DEEPSEEK_MODEL}</code>
                <br />
                默认使用 DeepSeek 官方服务，只需要填写 API Key 即可使用；如需其他兼容接口，请在上方把提供方切换为「自定义」。
              </div>
            )}

            <div className="mt-3.5">
              <div className="mb-1.5 flex items-center gap-1.5">
                <label className="text-[12px] font-medium" htmlFor="llm-api-key">
                  {custom ? "API Key" : "DeepSeek API Key"}
                </label>
                {!custom && (
                  <Button
                    aria-expanded={showDeepSeekHelp}
                    aria-label="如何获取 DeepSeek API Key"
                    className="size-5 min-h-0 shrink-0 rounded-full border border-[var(--border)] bg-[var(--panel-2)] px-0 text-[11px] text-[var(--muted)] hover:border-[var(--accent)] hover:text-[var(--text)]"
                    onClick={() => setHelpOpen(!showDeepSeekHelp)}
                    size="sm"
                    tooltip="如何获取 DeepSeek API Key"
                    variant="ghost"
                  >
                    ?
                  </Button>
                )}
              </div>
              <div className="flex items-center gap-2.5">
                <Input
                  id="llm-api-key"
                  className="min-w-0 flex-1"
                  type={showKey ? "text" : "password"}
                  value={apiKey}
                  onChange={(e) => {
                    setApiKey(e.target.value);
                    clearFeedback();
                  }}
                  placeholder={
                    hasKey
                      ? "已保存，留空则不修改"
                      : custom
                        ? "粘贴 API Key"
                        : "粘贴 DeepSeek API Key"
                  }
                  autoComplete="off"
                  spellCheck={false}
                  aria-describedby="llm-api-key-help"
                />
                <Button
                  className="shrink-0 whitespace-nowrap"
                  onClick={() => setShowKey((visible) => !visible)}
                  disabled={!apiKey}
                  aria-label={showKey ? "隐藏 API Key" : "显示 API Key"}
                  tooltip={showKey ? "隐藏 API Key" : "显示 API Key"}
                >
                  {showKey ? "隐藏" : "显示"}
                </Button>
              </div>
              {showDeepSeekHelp && (
                <div className="mt-1.5 rounded-[10px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5 text-[11px] leading-[1.7] text-[var(--muted)]">
                  <strong className="font-semibold text-[var(--text)]">还没有 API Key？</strong>
                  <ol className="mb-2 mt-1 list-decimal space-y-0.5 pl-[18px] marker:text-[var(--faint)]">
                    <li>打开 DeepSeek 开放平台，注册并登录账号。</li>
                    <li>进入「API Keys」页面，点击「创建 API Key」。</li>
                    <li>复制生成的 Key（只显示一次），回到这里粘贴并保存。</li>
                  </ol>
                  <Button
                    onClick={() => BrowserOpenURL("https://platform.deepseek.com/api_keys")}
                    size="sm"
                    variant="primary"
                  >
                    前往 DeepSeek 平台获取 API Key ↗
                  </Button>
                </div>
              )}
              <p id="llm-api-key-help" className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                {hasKey && "已保存 API Key（出于安全考虑不会回显）；留空保存会保留它，可点「测试连接」验证。"}
                Key 只用于 LLM 请求，保存后以系统安全存储（Windows DPAPI / macOS 钥匙串）加密存放，也不会写入日志。
              </p>
            </div>

            <div className="mt-4 flex flex-wrap gap-2.5">
              <Button disabled={busy} onClick={() => void save()} variant="primary">
                {saving ? "保存中…" : "保存设置"}
              </Button>
              <Button disabled={busy || !canTest} onClick={() => void test()}>
                {testing ? "测试中…" : "测试连接"}
              </Button>
              <Button disabled={busy || !hasKey} onClick={() => void clearKey()}>
                {clearing ? "清除中…" : "清除 API Key"}
              </Button>
            </div>
            <p className="mb-0 mt-2 text-[11px] leading-[1.6] text-[var(--muted)]">
              测试会发送一条示例片名并返回真实译名，用来验证接口地址、模型与 Key；测试不会保存设置，Key
              留空时使用已保存的 Key。
            </p>
            {notice ? <p className="mb-0 mt-2.5 text-[12px] text-[var(--success)]">{notice}</p> : null}
          </section>

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">用途</h3>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              选择哪些功能可以调用 LLM；未勾选的用途不会消耗 API 额度。
            </p>
            <div className="mt-3">
              <CheckboxInput
                description="刮削成功后自动翻译片名，也用于详情页「翻译片名」与批量翻译。"
                label="片名翻译"
                onChange={(checked) => {
                  setTitleTranslation(checked);
                  clearFeedback();
                }}
                value={titleTranslation}
              />
              <div className="mt-2.5">
                <CheckboxInput
                  description="生成字幕时由 LLM 校对日语并翻译为简体中文，输出中文主字幕 + 日文次字幕的双语字幕；关闭后不会生成字幕。"
                  label="字幕润色"
                  onChange={(checked) => {
                    setSubtitlePolish(checked);
                    clearFeedback();
                  }}
                  value={subtitlePolish}
                />
              </div>
            </div>
          </section>
        </div>
      )}
    </section>
  );
}

/**
 * 片名翻译: batch actions and the startup backfill switch. The provider itself
 * lives under 设置 → LLM 配置; this page only reads the current status so the
 * batch actions can point users there when the provider or purpose is off.
 */
function TitleTranslationSection({ onOpenLLMConfig }: { onOpenLLMConfig: () => void }) {
  const [settings, setSettings] = useState<LLMSettings | null>(null);
  const [loading, setLoading] = useState(true);
  const [resumeSaving, setResumeSaving] = useState(false);
  const [batching, setBatching] = useState(false);
  const [retranslating, setRetranslating] = useState(false);
  const [confirmRetranslate, setConfirmRetranslate] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const clearFeedback = () => {
    setNotice(null);
    setError(null);
  };

  const load = useCallback(async () => {
    try {
      const next = await getLLMSettings();
      setSettings(next);
      setError(null);
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const toggleResume = async (checked: boolean) => {
    if (!settings) return;
    clearFeedback();
    setResumeSaving(true);
    try {
      await setLLMSettings({
        provider: settings.provider,
        baseUrl: settings.baseUrl,
        model: settings.model,
        apiKey: "",
        resumeMissing: checked,
        titleTranslation: settings.titleTranslation,
        subtitlePolish: settings.subtitlePolish,
      });
      await load();
      invalidate();
    } catch (e) {
      setError(String(e));
    } finally {
      setResumeSaving(false);
    }
  };

  const translateAll = async () => {
    clearFeedback();
    setBatching(true);
    try {
      const queued = await translateMissingTitles();
      setNotice(
        queued > 0
          ? `已将 ${queued} 部影片加入翻译队列，完成后详情页会显示中文译名。`
          : "没有需要翻译的片名。",
      );
    } catch (e) {
      setError(String(e));
    } finally {
      setBatching(false);
    }
  };

  const retranslateEveryTitle = async () => {
    setConfirmRetranslate(false);
    clearFeedback();
    setRetranslating(true);
    try {
      const queued = await retranslateAllTitles();
      setNotice(
        queued > 0
          ? `已将 ${queued} 部影片加入翻译队列，完成后会更新对应译名。`
          : "所有译名都是当前版本且没有失败记录，无需重译。",
      );
    } catch (e) {
      setError(String(e));
    } finally {
      setRetranslating(false);
    }
  };

  const busy = resumeSaving || batching || retranslating;
  const providerLabel = settings?.provider === "custom" ? "自定义接口" : "DeepSeek";
  const configured = Boolean(settings?.hasApiKey);
  const purposeOn = settings?.titleTranslation ?? true;
  const unavailable = !configured || !purposeOn;

  return (
    <section className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">片名翻译</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        使用「LLM 配置」中设置的模型把原标题翻译成简体中文，详情页会多显示一栏「中文译名」。
        翻译在后台排队执行，失败只影响译名，不会改变刮削结果。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取翻译状态中…" size="sm" />
          正在读取翻译状态…
        </div>
      ) : (
        <div className="flex flex-col gap-3.5">
          {error && !settings ? (
            <Banner description={error} status="error" title="读取翻译状态失败" />
          ) : unavailable ? (
            <Banner
              description={
                purposeOn
                  ? `当前还没有可用的 LLM。请先在「LLM 配置」中填写 ${providerLabel === "DeepSeek" ? "DeepSeek API Key" : "接口地址、模型与 API Key"}；批量翻译按钮暂时不可用。`
                  : "请先在「LLM 配置」中勾选「片名翻译」用途；批量翻译按钮暂时不可用。"
              }
              endContent={
                <Button onClick={onOpenLLMConfig} size="sm">
                  前往 LLM 配置
                </Button>
              }
              status="warning"
              title={purposeOn ? "尚未配置 LLM" : "片名翻译用途未启用"}
            />
          ) : (
            <Banner
              description="刮削成功后会自动翻译片名；也可以在下方批量翻译或为单部影片重新翻译。"
              endContent={
                <Button onClick={onOpenLLMConfig} size="sm">
                  前往 LLM 配置
                </Button>
              }
              status="success"
              title={`当前 LLM：${providerLabel} · 已配置`}
            />
          )}

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <CheckboxInput
              description="打开 App 时把仍未翻译的片名重新排队，之前失败的也会重试；关闭后需要手动点下方按钮。"
              label="启动时自动补齐缺失的译名"
              onChange={(checked) => {
                void toggleResume(checked);
              }}
              value={settings?.resumeMissing ?? false}
            />
          </section>

          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <h3 className="m-0 text-[13px] font-semibold">批量翻译</h3>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              为所有已成功刮削、但还没有中文译名的影片排队翻译；之前翻译失败的也会重试。
              任务在后台分批打包执行，最多 5 个请求并发，不会影响正在进行的刮削。
            </p>
            <p className="mb-0 mt-1.5 text-[12px] leading-5 text-[var(--muted)]">
              调整提供方、模型或接口后，用「重新翻译全部译名」刷新：只会重译译名缺失、上次失败、
              或模型版本已变化的影片，相同版本会跳过。
            </p>
            <div className="mt-3 flex flex-wrap gap-2.5">
              <Button onClick={() => void translateAll()} disabled={busy || unavailable}>
                {batching ? "入队中…" : "翻译缺少译名的片名"}
              </Button>
              <Button onClick={() => setConfirmRetranslate(true)} disabled={busy || unavailable}>
                {retranslating ? "入队中…" : "重新翻译全部译名"}
              </Button>
            </div>
          </section>

          {notice ? <p className="m-0 text-[12px] text-[var(--success)]">{notice}</p> : null}
          {error && settings ? <p className="m-0 break-words text-[12px] text-[var(--danger)]">{error}</p> : null}
        </div>
      )}

      {confirmRetranslate && (
        <ConfirmDialog
          title="重新翻译全部译名"
          message="将重译译名缺失、上次失败、或提示词/模型已变化的影片；相同版本且没有失败记录的译名会跳过。每部影片会消耗一次 LLM 请求。确定继续？"
          confirmLabel="重新翻译"
          cancelLabel="取消"
          onConfirm={() => void retranslateEveryTitle()}
          onCancel={() => setConfirmRetranslate(false)}
        />
      )}
    </section>
  );
}


const SUBTITLE_CONCURRENCY_OPTIONS = [
  { label: "1（最省显存）", value: "1" },
  { label: "2", value: "2" },
  { label: "3（默认，推荐）", value: "3" },
  { label: "4", value: "4" },
  { label: "5", value: "5" },
  { label: "6", value: "6" },
  { label: "7", value: "7" },
  { label: "8（需充足显存）", value: "8" },
];

/** Mini preview of one bilingual subtitle look inside the settings picker. */
function SubtitleStyleThumb({ option }: { option: SubtitleStyleOption }) {
  const preview = option.preview;
  return (
    <div
      aria-hidden="true"
      className="relative flex h-[78px] items-end justify-center overflow-hidden rounded-[7px] pb-2.5"
      style={{
        background:
          "radial-gradient(circle at 72% 30%, rgba(255, 230, 190, 0.55) 0%, transparent 25%), linear-gradient(160deg, #1a2338 0%, #39405a 55%, #141824 100%)",
      }}
    >
      <div
        className="flex flex-col items-center gap-0.5 text-center"
        style={preview.plateBackground ? { background: preview.plateBackground, padding: "3px 7px" } : undefined}
      >
        <span
          style={{
            fontFamily: SUBTITLE_STYLE_FONT,
            fontSize: 13,
            lineHeight: 1.2,
            fontWeight: preview.zhWeight,
            color: preview.zhColor,
            letterSpacing: "0.02em",
            WebkitTextStroke: `${preview.zhStroke} ${preview.strokeColor}`,
            paintOrder: "stroke fill",
            textShadow: preview.zhShadow,
          }}
        >
          {SUBTITLE_STYLE_SAMPLE.zh}
        </span>
        <span
          style={{
            fontFamily: SUBTITLE_STYLE_FONT,
            fontSize: 8.5,
            lineHeight: 1.2,
            fontWeight: preview.jaWeight,
            color: preview.jaColor,
            letterSpacing: preview.jaTracking,
            WebkitTextStroke: `${preview.jaStroke} ${preview.strokeColor}`,
            paintOrder: "stroke fill",
            textShadow: preview.jaShadow,
          }}
        >
          {SUBTITLE_STYLE_SAMPLE.ja}
        </span>
      </div>
    </div>
  );
}

/**
 * 字幕：lazy-download faster-whisper models into the Muse data directory and
 * configure the Python runtime / inference / output switches. The draft lives
 * in local state until 保存设置 so model progress events never clobber edits.
 */
function SubtitleSettingsSection({ onOpenLLMConfig }: { onOpenLLMConfig: () => void }) {
  const query = useLiveQuery(() => getSubtitleSetup(), "subtitle-setup");
  const setup = query.data;
  const llmQuery = useLiveQuery(() => getLLMSettings(), "llm-settings");
  const llm = llmQuery.data;
  const [draft, setDraft] = useState<SubtitleConfig | null>(null);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);
  const [probing, setProbing] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [probeEnv, setProbeEnv] = useState<SubtitleEnvironmentStatus | null>(null);
  const [advancedOpen, setAdvancedOpen] = useState<boolean | null>(null);
  const [backfillQueued, setBackfillQueued] = useState<number | null>(null);

  useEffect(() => {
    if (!draft && setup) setDraft(setup.config);
  }, [draft, setup]);

  const backfillPending = setup?.backfillPending ?? 0;
  useEffect(() => {
    if (backfillPending === 0) setBackfillQueued(null);
  }, [backfillPending]);

  useEffect(() => {
    // A fresh server read supersedes the last manual probe result.
    setProbeEnv(null);
  }, [
    setup?.environment.pythonPath,
    setup?.environment.source,
    setup?.environment.available,
    setup?.environment.version,
  ]);

  const updateDraft = (patch: Partial<SubtitleConfig>) => {
    setDraft((current) => (current ? { ...current, ...patch } : current));
    setDirty(true);
    setNotice(null);
    setError(null);
    if ("pythonPath" in patch) setProbeEnv(null);
  };

  const save = async () => {
    if (!draft) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      await setSubtitleConfig(draft);
      const fresh = await getSubtitleSetup();
      setDraft(fresh.config);
      setDirty(false);
      invalidate();
      setNotice("设置已保存 ✓");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setSaving(false);
    }
  };

  const probe = async () => {
    if (!draft) return;
    setProbing(true);
    setError(null);
    setNotice(null);
    try {
      if (dirty) {
        // The backend probes the persisted interpreter, so save the form's
        // current values first instead of testing a stale path.
        await setSubtitleConfig(draft);
        setDirty(false);
        invalidate();
      }
      const result = await probeSubtitleEnvironment(true);
      setProbeEnv(result);
      query.reload();
      if (dirty) setNotice("设置已保存并完成环境检测");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setProbing(false);
    }
  };

  const runModel = async (key: string, action: () => Promise<unknown>) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await action();
      invalidate();
      query.reload();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  };

  const runBackfill = async () => {
    setBusy("backfill");
    setError(null);
    setNotice(null);
    try {
      const queued = await client.backfillMissingSubtitles();
      setBackfillQueued(queued);
      setNotice(
        queued > 0
          ? `已加入 ${queued} 个回填任务，可在任务中心查看进度。`
          : "没有需要回填的历史字幕。",
      );
      invalidate();
      query.reload();
    } catch (e) {
      setBackfillQueued(null);
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(null);
    }
  };

  if (query.loading && !setup) {
    return (
      <section className="max-w-[820px]">
        <h2 className="m-0 text-[17px] font-semibold leading-6">字幕</h2>
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取字幕配置中…" size="sm" />
          正在读取字幕配置与模型状态…
        </div>
      </section>
    );
  }

  if (!setup || !draft) {
    return (
      <section className="max-w-[820px]">
        <h2 className="m-0 text-[17px] font-semibold leading-6">字幕</h2>
        <p className="mb-5 mt-1 max-w-[600px] text-[12px] leading-5 text-[var(--muted)]">
          本地 faster-whisper 语音识别 + LLM 校对与简体中文翻译。模型按需下载到 Muse 数据目录，不随安装包分发。
        </p>
        <Banner
          endContent={
            <Button onClick={() => query.reload()} size="sm">
              重试
            </Button>
          }
          status="error"
          title={query.error ?? "尚未读取到字幕配置"}
        />
      </section>
    );
  }

  const env = probeEnv ?? setup.environment;
  const envOk = env.available;
  const envSource = env.source ?? "";
  const bundledEnv = envOk && envSource === "bundled";
  const configuredEnv = envOk && envSource === "configured";
  const runtimeMissing = !envOk && envSource !== "configured" && envSource !== "path";
  const showAdvanced = advancedOpen ?? (envSource === "configured" || runtimeMissing);
  const activeModel = setup.models.find(
    (model) => model.download.status === "downloading" || model.download.status === "verifying",
  );
  const usingCustomModelDir = subtitleUsesCustomModelDir(setup);
  const customModelOverride = (model: SubtitleModelStatus) =>
    usingCustomModelDir && model.id === setup.config.modelId;
  const errorModel = setup.models.find((model) => model.download.status === "error");
  const downloadSource = draft.downloadSource || setup.config.downloadSource || "auto";
  const anyDownloading = Boolean(activeModel);
  const activeModelLabel =
    setup.models.find((model) => model.id === setup.config.modelId)?.label ?? setup.config.modelId;

  const modelBadge = (
    model: SubtitleModelStatus,
  ): { label: string; variant: "neutral" | "purple" | "success" | "warning" | "error" } => {
    const download = model.download;
    if (download.status === "downloading") {
      return { label: `下载中 ${Math.round(download.progress * 100)}%`, variant: "purple" };
    }
    if (download.status === "verifying") return { label: "校验中", variant: "purple" };
    if (download.status === "error") return { label: "失败", variant: "error" };
    if (customModelOverride(model)) {
      return setup.modelReady
        ? { label: "使用自定义目录", variant: "success" }
        : { label: "自定义目录不可用", variant: "error" };
    }
    if (model.installed) return { label: "已下载", variant: "success" };
    return { label: "未下载", variant: "neutral" };
  };

  const banner = activeModel ? (
    activeModel.download.status === "verifying" ? (
      <Banner
        description="校验通过后模型即可使用，请不要在此时删除模型目录。"
        status="info"
        title={`正在校验 ${activeModel.label}`}
      />
    ) : (
      <Banner
        description="下载完成后会自动校验 SHA-256；可随时取消，再次下载会从断点继续。"
        status="info"
        title={`正在下载 ${activeModel.label}`}
      />
    )
  ) : errorModel ? (
    <Banner
      description={errorModel.download.error || "下载失败，请检查网络或切换下载源后重试。"}
      status="error"
      title="字幕模型下载失败"
    />
  ) : runtimeMissing ? (
    <Banner
      description="请重新解压完整的 Muse 安装包；如果仍然无法启动识别，可在下方「高级设置」手动指定已安装 faster-whisper 的 Python 解释器。"
      status="error"
      title="未找到字幕内置运行环境"
    />
  ) : !envOk ? (
    <Banner
      description={env.error || "当前指定的 Python 环境不可用；可在下方「高级设置」检查路径并点击「检测环境」。"}
      status="warning"
      title="字幕运行环境不可用"
    />
  ) : setup.modelReady ? (
    <Banner
      description={
        usingCustomModelDir
          ? "Python 环境与自定义模型目录均已就绪，可以直接在影片详情页生成字幕。"
          : `${bundledEnv ? "内置运行环境" : "Python 环境"}与 ${activeModelLabel} 模型均已就绪，可以直接在影片详情页生成字幕。`
      }
      status="success"
      title="字幕环境已就绪"
    />
  ) : usingCustomModelDir ? (
    <Banner
      description={setup.modelProblem || "当前设置的「自定义模型目录」不可用，请在下方高级设置中检查路径。"}
      status="warning"
      title="自定义模型目录不可用"
    />
  ) : (
    <Banner
      description={`点击下方 ${activeModelLabel} 右侧的「下载」，约 ${formatSubtitleBytes(setup.models.find((model) => model.id === setup.config.modelId)?.sizeBytes ?? 0)}；下载并校验完成后即可生成字幕。`}
      status="warning"
      title="字幕模型尚未下载"
    />
  );

  return (
    <section className="max-w-[820px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">字幕</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        本地 faster-whisper 语音识别 + LLM 校对与中文翻译，输出带样式的中日双语字幕。安装包已内置运行环境；模型按需从
        ModelScope 下载，不随安装包分发。
      </p>

      <div className="flex max-w-[760px] flex-col gap-3.5">
        {banner}

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">模型</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            下载到 Muse 数据目录（<code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">subtitles/models/</code>），校验
            SHA-256 后启用；可随时删除释放空间。
          </p>

          <div className="mt-3 flex flex-wrap items-center gap-2.5">
            <span className="text-[12px] font-medium">下载源</span>
            <Selector
              isDisabled={saving || busy !== null}
              isLabelHidden
              label="下载源"
              onChange={(value) => updateDraft({ downloadSource: String(value) })}
              options={[
                { label: "自动（优先 ModelScope，大陆直连推荐）", value: "auto" },
                { label: "ModelScope", value: "modelscope" },
                { label: "HF-Mirror", value: "hf-mirror" },
                { label: "Hugging Face", value: "huggingface" },
              ]}
              size="sm"
              value={downloadSource}
              width={380}
            />
          </div>

          <div className="mt-3.5 flex flex-col gap-2">
            {setup.models.map((model) => {
              const selected = draft.modelId === model.id;
              const badge = modelBadge(model);
              const download = model.download;
              const active = download.status === "downloading" || download.status === "verifying";
              const rowBusy = busy === `download:${model.id}` || busy === `delete:${model.id}`;
              return (
                <div
                  className={cn(
                    "rounded-[10px] border p-3",
                    selected
                      ? "border-[var(--accent)] bg-[var(--accent-bg)]"
                      : "border-[var(--border)] bg-[var(--panel-2)]",
                  )}
                  key={model.id}
                >
                  <div className="flex gap-2.5">
                    <Button
                      aria-label={`选择 ${model.label}`}
                      aria-pressed={selected}
                      className="h-auto min-w-0 flex-1 items-start justify-start gap-2.5 whitespace-normal rounded-md p-0 text-left hover:bg-transparent"
                      onClick={() => updateDraft({ modelId: model.id })}
                      variant="ghost"
                    >
                      <span
                        aria-hidden="true"
                        className={cn(
                          "mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border-[1.5px]",
                          selected ? "border-[var(--accent)]" : "border-[#595964]",
                        )}
                      >
                        {selected ? <span className="size-2 rounded-full bg-[var(--accent)]" /> : null}
                      </span>
                      <span className="flex min-w-0 flex-1 flex-col items-start">
                        <span className="flex flex-wrap items-center gap-2">
                          <span className="text-[13px] font-semibold text-[var(--text)]">{model.label}</span>
                          {model.recommended ? <Badge label="推荐" variant="purple" /> : null}
                          <span className="text-[11px] text-[var(--muted)]">
                            {formatSubtitleBytes(model.sizeBytes)}
                          </span>
                          <Badge label={badge.label} variant={badge.variant} />
                        </span>
                        <span className="mt-0.5 block text-[11px] leading-[1.6] text-[var(--muted)]">
                          {model.description}
                        </span>
                      </span>
                    </Button>

                    <div className="flex shrink-0 flex-col items-end gap-1.5">
                      {active ? (
                        <Button
                          disabled={busy !== null}
                          onClick={() =>
                            void runModel(`download:${model.id}`, () =>
                              cancelSubtitleModelDownload(model.id),
                            )
                          }
                          size="sm"
                        >
                          {busy === `download:${model.id}` ? "取消中…" : "取消"}
                        </Button>
                      ) : customModelOverride(model) ? (
                        <span
                          className={cn(
                            "px-1 py-1.5 text-[11px]",
                            setup.modelReady ? "text-[var(--muted)]" : "text-[var(--danger)]",
                          )}
                          title="在高级设置中清除「自定义模型目录」后可下载数据目录模型"
                        >
                          {setup.modelReady ? "生效中" : "不可用"}
                        </span>
                      ) : model.installed ? (
                        <Button
                          disabled={busy !== null}
                          onClick={() =>
                            void runModel(`delete:${model.id}`, () =>
                              deleteSubtitleModel(model.id),
                            )
                          }
                          size="sm"
                          variant="danger"
                        >
                          {busy === `delete:${model.id}` ? "删除中…" : "删除"}
                        </Button>
                      ) : (
                        <Button
                          disabled={busy !== null || rowBusy || anyDownloading}
                          onClick={() =>
                            void runModel(`download:${model.id}`, () =>
                              startSubtitleModelDownload(model.id, downloadSource),
                            )
                          }
                          size="sm"
                          title={anyDownloading ? "请等待当前模型下载完成或取消后再下载其他模型" : undefined}
                          variant="primary"
                        >
                          {busy === `download:${model.id}`
                            ? "开始中…"
                            : download.status === "error"
                              ? "重试"
                              : "下载"}
                        </Button>
                      )}
                    </div>
                  </div>

                  {download.status === "downloading" ? (
                    <div className="mt-2 pl-6">
                      <ProgressBar
                        isLabelHidden
                        label="模型下载进度"
                        value={subtitleDownloadPercent(download)}
                        variant="accent"
                      />
                      <div className="mt-1.5 break-words text-[11px] leading-[1.6] text-[var(--muted)]">
                        正在下载 {download.currentFile || "模型文件"} ·{" "}
                        {Math.round(download.progress * 100)}% ·{" "}
                        {formatSubtitleBytes(download.downloadedBytes)} /{" "}
                        {formatSubtitleBytes(download.totalBytes)}
                      </div>
                    </div>
                  ) : null}
                  {download.status === "verifying" ? (
                    <div className="mt-2 pl-6">
                      <ProgressBar isLabelHidden label="模型校验进度" value={100} variant="accent" />
                      <div className="mt-1.5 break-words text-[11px] leading-[1.6] text-[var(--muted)]">
                        正在校验 SHA-256：{download.currentFile || "模型文件"}…请保持应用运行。
                      </div>
                    </div>
                  ) : null}
                  {download.status === "error" ? (
                    <p className="mb-0 mt-1.5 break-words pl-6 text-[11px] leading-[1.6] text-[var(--danger)]">
                      {download.error || "下载失败，请检查网络或切换下载源后重试。"}
                    </p>
                  ) : null}
                </div>
              );
            })}
          </div>

          <p className="mb-0 mt-2.5 text-[11px] leading-[1.6] text-[var(--muted)]">
            模型文件很大，下载过程中请保持应用运行。切换模型或删除当前模型不会删除已生成的字幕与识别缓存。
            {usingCustomModelDir
              ? ` 当前使用自定义模型目录：${setup.resolvedModelDir}；它会覆盖上方模型选择与下载状态，清除后才会使用数据目录中的模型。`
              : ""}
          </p>
        </section>

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="m-0 text-[13px] font-semibold">字幕样式</h3>
            <span className="text-[11px] text-[var(--muted)]">中文主字幕，日文小字在下方</span>
          </div>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            选择生成的双语字幕在播放器中的外观。播放器会按 ASS 内嵌样式渲染，中文为较大的主字幕、日文为较小的次字幕，另保留一份简体中文
            .srt 兜底。
          </p>
          <div
            aria-label="字幕样式"
            className="mt-3 grid gap-2.5 [grid-template-columns:repeat(auto-fill,minmax(210px,1fr))]"
            role="radiogroup"
          >
            {SUBTITLE_STYLES.map((option) => {
              const selected = (draft.style || setup.config.style) === option.id;
              return (
                <Button
                  aria-checked={selected}
                  aria-pressed={selected}
                  className={cn(
                    "h-auto min-w-0 flex-col items-stretch gap-2 whitespace-normal rounded-[10px] border p-2 text-left hover:bg-transparent",
                    selected
                      ? "border-[var(--accent)] bg-[var(--accent-bg)]"
                      : "border-[var(--border)] bg-[var(--panel-2)]",
                  )}
                  disabled={saving || busy !== null}
                  key={option.id}
                  onClick={() => updateDraft({ style: option.id })}
                  role="radio"
                  variant="ghost"
                >
                  <SubtitleStyleThumb option={option} />
                  <span className="flex items-center justify-between gap-2 px-0.5 text-[12.5px] font-medium text-[var(--text)]">
                    <span>{option.name}</span>
                    <span
                      aria-hidden="true"
                      className={cn(
                        "grid size-3.5 shrink-0 place-items-center rounded-full border",
                        selected ? "border-[var(--accent)] bg-[var(--accent)]" : "border-[var(--border)]",
                      )}
                    >
                      {selected ? <span className="size-1.5 rounded-full bg-white" /> : null}
                    </span>
                  </span>
                  <span className="block px-0.5 pb-0.5 text-[11px] leading-[1.45] text-[var(--muted)]">
                    {option.description}
                  </span>
                </Button>
              );
            })}
          </div>
          <div className="my-3 h-px bg-[var(--border)]" />
          <div className="flex flex-wrap items-center justify-between gap-2.5 rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5">
            <div className="min-w-[220px] flex-1">
              <div className="text-xs font-medium text-[var(--text)]">历史字幕补齐双语</div>
              <div className="mt-0.5 text-[11px] leading-[1.55] text-[var(--muted)]">
                {setup.backfillPending > 0
                  ? `有 ${setup.backfillPending} 部历史字幕只有中文 .srt。可翻译一份日文回填成双语字幕，不会重新语音识别；需要可用的 LLM，每部影片会消耗若干次 LLM 请求。`
                  : "历史字幕均已生成双语 .ass，无需再回填。"}
              </div>
            </div>
            {setup.backfillPending > 0 && setup.backfillReady ? (
              <Button
                disabled={saving || busy !== null || backfillQueued !== null}
                onClick={() => void runBackfill()}
                size="sm"
                variant="primary"
              >
                {busy === "backfill"
                  ? "加入队列中…"
                  : backfillQueued !== null
                    ? "已加入队列"
                    : `为 ${setup.backfillPending} 部回填双语`}
              </Button>
            ) : null}
            {setup.backfillPending > 0 && !setup.backfillReady ? (
              <Button onClick={onOpenLLMConfig} size="sm">
                前往 LLM 配置
              </Button>
            ) : null}
          </div>
          {setup.backfillPending > 0 && !setup.backfillReady ? (
            <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
              {setup.backfillProblem || "回填需要可用的 LLM 并开启「字幕润色」用途。"}
            </p>
          ) : null}
          <p className="mb-0 mt-2.5 text-[11px] leading-[1.6] text-[var(--muted)]">
            保存后只影响之后生成或回填的字幕；已生成的字幕可在影片详情页「重新生成」。
          </p>
        </section>

        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">运行环境与输出</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            识别在本机进行；语言模型校对与翻译由「LLM 配置」统一管理。
          </p>

          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Badge
              label={
                bundledEnv
                  ? "内置运行环境可用"
                  : configuredEnv
                    ? "手动环境可用"
                    : envOk
                      ? "环境可用"
                      : runtimeMissing
                        ? "未找到内置运行环境"
                        : "环境不可用"
              }
              variant={envOk ? "success" : "warning"}
            />
            <span className="break-all text-[11px] leading-[1.6] text-[var(--muted)]">
              {bundledEnv
                ? `faster-whisper ${env.version || "unknown"} · 随 Muse 安装包提供，无需单独安装 Python。`
                : envOk
                  ? `faster-whisper ${env.version || "unknown"} · ${env.pythonPath || "PATH"}`
                  : runtimeMissing
                    ? "可展开下方高级设置手动指定 Python。"
                    : env.error || "请到下方「高级设置」检查 Python 解释器路径。"}
            </span>
          </div>

          <div className="mt-3.5 rounded-[10px] border border-[var(--border)] bg-[var(--panel-2)] p-3">
            <div className="flex flex-wrap items-center gap-2.5">
              <span className="min-w-0 flex-1 text-[11px] leading-[1.6] text-[var(--muted)]">
                {llm
                  ? !llm.subtitlePolish
                    ? "LLM 校对与翻译已关闭（「LLM 配置 → 用途 → 字幕润色」未勾选），当前不会生成字幕。"
                    : !llm.hasApiKey
                      ? "尚未配置 LLM；配置后才会生成中日双语字幕。"
                      : `LLM 校对与翻译复用「LLM 配置」中的${llm.provider === "custom" ? "自定义接口" : " DeepSeek"} · ${llm.model}。`
                  : "LLM 校对与翻译复用「LLM 配置」中的 OpenAI 兼容模型。"}
              </span>
              <Button onClick={onOpenLLMConfig} size="sm">
                前往 LLM 配置
              </Button>
            </div>
          </div>

          <div className="mt-3.5">
            <label className="mb-1.5 block text-[12px] font-medium" htmlFor="subtitle-device">
              推理设备
            </label>
            <Selector
              isDisabled={saving || busy !== null}
              isLabelHidden
              label="推理设备"
              onChange={(value) => updateDraft({ device: String(value) })}
              options={[
                { label: "自动（有 NVIDIA GPU 时尝试 GPU，否则 CPU）", value: "auto" },
                { label: "NVIDIA GPU（需要额外加速组件）", value: "cuda" },
                { label: "CPU", value: "cpu" },
              ]}
              value={draft.device || "auto"}
              width={380}
            />
            <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
              内置运行环境默认使用 CPU 识别；检测到 NVIDIA 显卡时会优先尝试 GPU，失败自动回退 CPU。Large
              模型在 CPU 上较慢，可改选 Medium 或 Small。
            </p>
          </div>

          <div className="mt-3.5">
            <label className="mb-1.5 block text-[12px] font-medium" htmlFor="subtitle-concurrency">
              字幕任务并发数
            </label>
            <Selector
              isDisabled={saving || busy !== null}
              isLabelHidden
              label="字幕任务并发数"
              onChange={(value) => updateDraft({ concurrency: Number(value) })}
              options={SUBTITLE_CONCURRENCY_OPTIONS}
              value={String(draft.concurrency || 3)}
              width={260}
            />
            <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
              同时进行的字幕任务数，也是最多加载的语音识别进程数。默认 3；显存紧张或出现显存不足时调低，显存充足时可适当调高。保存后立即生效，不会中断正在运行的任务。
            </p>
          </div>

          <div className="mt-4 border-t border-[var(--border)] pt-3.5">
            <CheckboxInput
              description="识别后由 LLM 翻译为简体中文，输出中文主字幕 + 日文小字次字幕的双语字幕；关闭后不会调用 LLM，也不会生成字幕文件。"
              label="生成简体中文翻译"
              onChange={(checked) => updateDraft({ translateZh: checked })}
              value={draft.translateZh}
            />
            <div className="mt-2.5">
              <CheckboxInput
                description="在源视频旁生成同名 .ass（中日双语、带所选样式）和 .srt（简体中文兜底），供 Infuse、PotPlayer、MPC-HC 等播放器自动加载；删除字幕时会一并清理。"
                label="把字幕写入影片同目录"
                onChange={(checked) => updateDraft({ writeSidecar: checked })}
                value={draft.writeSidecar}
              />
            </div>
          </div>

          <Disclosure
            className="mt-4 rounded-[10px] bg-[var(--panel-2)]"
            label="高级设置"
            onOpenChange={setAdvancedOpen}
            open={showAdvanced}
            summary={runtimeMissing ? "需要手动配置" : "通常无需修改"}
          >
            <div>
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="subtitle-python">
                Python 解释器（可选覆盖）
              </label>
              <Input
                id="subtitle-python"
                className="w-full"
                value={draft.pythonPath}
                onChange={(e) => updateDraft({ pythonPath: e.target.value })}
                placeholder="留空则自动使用内置运行环境"
                spellCheck={false}
              />
              <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                默认使用安装包内置的 Python
                运行环境，无需填写。仅在需要自定义环境或内置运行环境损坏时填写，并点击「检测环境」。
              </p>
            </div>

            <div className="mt-3.5">
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="subtitle-model-dir">
                自定义模型目录（可选）
              </label>
              <Input
                id="subtitle-model-dir"
                className="w-full"
                value={draft.modelDir}
                onChange={(e) => updateDraft({ modelDir: e.target.value })}
                placeholder="留空则使用上方下载的模型目录"
                spellCheck={false}
              />
              <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                填写已存在的 faster-whisper CTranslate2
                模型目录时会覆盖上面的模型选择，适合离线拷贝模型。
              </p>
            </div>

            <div className="mt-3 flex flex-wrap gap-2.5">
              <Button
                disabled={probing || saving || busy !== null}
                onClick={() => void probe()}
                size="sm"
              >
                {probing ? "检测中…" : "检测环境"}
              </Button>
              <Button
                disabled={saving || busy !== null || !draft.pythonPath.trim()}
                onClick={() => updateDraft({ pythonPath: "" })}
                size="sm"
              >
                恢复使用内置运行环境
              </Button>
            </div>
          </Disclosure>

          <div className="mt-4 flex flex-wrap gap-2.5">
            <Button disabled={saving || probing || busy !== null} onClick={() => void save()} variant="primary">
              {saving ? "保存中…" : "保存设置"}
            </Button>
          </div>
          {notice ? <p className="mb-0 mt-2.5 text-[12px] text-[var(--success)]">{notice}</p> : null}
          {error ? <p className="mb-0 mt-2.5 break-words text-[12px] text-[var(--danger)]">{error}</p> : null}
        </section>
      </div>
    </section>
  );
}

function WatchSection() {
  const [dirs, setDirs] = useState<WatchedDir[]>([]);
  const [loading, setLoading] = useState(true);
  const [adding, setAdding] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [removeTarget, setRemoveTarget] = useState<WatchedDir | null>(null);

  const load = useCallback(async () => {
    try {
      setDirs(await listWatchDirs());
      setError(null);
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const add = async () => {
    setError(null);
    setAdding(true);
    try {
      const dir = await pickWatchDir();
      // The user cancelled the picker — nothing to do.
      if (dir) await addWatchDir(dir);
      await load();
    } catch (e) {
      setError(String(e));
    } finally {
      setAdding(false);
    }
  };

  const rescan = async () => {
    setError(null);
    setScanning(true);
    try {
      // The scan itself is asynchronous in the backend; newly imported videos
      // surface in the library via the watch:scanned event.
      await rescanWatchDirs();
    } catch (e) {
      setError(String(e));
    } finally {
      setScanning(false);
    }
  };

  const remove = async () => {
    if (!removeTarget) return;
    try {
      await removeWatchDir(removeTarget.id);
      setRemoveTarget(null);
      await load();
    } catch (e) {
      setError(String(e));
      setRemoveTarget(null);
    }
  };

  return (
    <section data-tour="settings-panel-watch" className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">目录监控</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        添加自动监控的目录后，应用会递归扫描其中的视频文件并加入收藏列表；之后该目录下新增的视频文件也会被自动收录。
        移除目录不会删除已收藏的视频。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] h-full items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <>
          <div className="flex gap-2.5">
            <Button className="whitespace-nowrap" variant="primary" onClick={() => void add()} disabled={adding}>
              {adding ? "添加中…" : "+ 添加目录"}
            </Button>
            <Button
              className="whitespace-nowrap"
              onClick={() => void rescan()}
              disabled={scanning || dirs.length === 0}
              title="手动重新扫描所有监控目录"
            >
              {scanning ? "扫描中…" : "立即扫描"}
            </Button>
          </div>
          {dirs.length === 0 ? (
            <p className="mb-0 mt-2.5 text-[12px] text-[var(--muted)]">还没有监控目录。</p>
          ) : (
            <ul className="mb-0 mt-3.5 flex list-none flex-col gap-2 p-0">
              {dirs.map((d) => (
                <li
                  key={d.id}
                  className="flex items-center gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3 py-2.5"
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="overflow-hidden text-ellipsis whitespace-nowrap text-[13px]" title={d.path}>
                      {d.path}
                    </span>
                    <span className="text-[11px] leading-4 text-[var(--muted)]">
                      {d.lastScanAt > 0
                        ? `上次扫描：${new Date(d.lastScanAt).toLocaleString()}`
                        : "尚未扫描"}
                    </span>
                  </div>
                  <Button
                    size="sm"
                    className="shrink-0 whitespace-nowrap"
                    onClick={() => setRemoveTarget(d)}
                    aria-label={`移除监控目录 ${d.path}`}
                  >
                    移除
                  </Button>
                </li>
              ))}
            </ul>
          )}
          {error && <p className="mb-0 mt-2.5 text-[12px] text-[var(--danger)]">{error}</p>}
        </>
      )}

      {removeTarget && (
        <ConfirmDialog
          title="移除监控目录"
          message={`不再监控"${removeTarget.path}"？已收藏的视频会保留。`}
          confirmLabel="移除"
          cancelLabel="取消"
          danger
          onConfirm={() => void remove()}
          onCancel={() => setRemoveTarget(null)}
        />
      )}
    </section>
  );
}

// ---- WebDAV 网盘 ---------------------------------------------------------

type ConnectionDraft = {
  id: number;
  name: string;
  endpoint: string;
  webUrl: string;
  username: string;
  password: string;
  clearPassword: boolean;
  rootPath: string;
  verifyTls: boolean;
};

function blankDraft(): ConnectionDraft {
  return {
    id: 0,
    name: "",
    endpoint: "",
    webUrl: "",
    username: "",
    password: "",
    clearPassword: false,
    rootPath: "/",
    verifyTls: true,
  };
}

function draftFrom(c: CloudConnection): ConnectionDraft {
  return {
    id: c.id,
    name: c.name,
    endpoint: c.endpoint,
    webUrl: c.webUrl,
    username: c.username,
    password: "",
    clearPassword: false,
    rootPath: c.rootPath || "/",
    verifyTls: c.verifyTls,
  };
}

/**
 * 网盘（可选）: 只读 WebDAV 连接管理。Local-only users never need this page;
 * BitQiu users connect through OpenList's WebDAV endpoint here. Passwords are
 * write-only from the UI's point of view: the backend returns HasPassword, never
 * the secret.
 */
function CloudSection() {
  const [connections, setConnections] = useState<CloudConnection[]>([]);
  const [storageAvailable, setStorageAvailable] = useState(true);
  const [loading, setLoading] = useState(true);
  const [draft, setDraft] = useState<ConnectionDraft | null>(null);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [draftResult, setDraftResult] = useState<CloudTestResult | null>(null);
  const [rowTesting, setRowTesting] = useState<number | null>(null);
  const [rowResults, setRowResults] = useState<Record<number, CloudTestResult>>({});
  const [deleteTarget, setDeleteTarget] = useState<CloudConnection | null>(null);
  const [archiveTarget, setArchiveTarget] = useState<CloudConnection | null>(null);
  const [archiving, setArchiving] = useState(false);
  const [actionMessage, setActionMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [list, storage] = await Promise.all([listCloudConnections(), cloudStorageAvailable()]);
      setConnections(list);
      setStorageAvailable(storage);
      setError(null);
    } catch (e) {
      setError(String(e));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const updateDraft = (patch: Partial<ConnectionDraft>) => {
    setDraft((current) => (current ? { ...current, ...patch } : current));
    setDraftResult(null);
  };

  const toInput = (value: ConnectionDraft): CloudConnectionInput => ({
    id: value.id,
    name: value.name,
    kind: "webdav",
    endpoint: value.endpoint,
    webUrl: value.webUrl,
    username: value.username,
    password: value.password,
    clearPassword: value.clearPassword,
    rootPath: value.rootPath,
    verifyTls: value.verifyTls,
  });

  const testDraft = async () => {
    if (!draft || testing || saving) return;
    setTesting(true);
    setDraftResult(null);
    try {
      setDraftResult(await testCloudConnection(toInput(draft)));
    } catch (e) {
      setDraftResult({ ok: false, latencyMs: 0, error: String(e) });
    } finally {
      setTesting(false);
    }
  };

  const saveDraft = async () => {
    if (!draft || saving || testing) return;
    setSaving(true);
    setError(null);
    try {
      await saveCloudConnection(toInput(draft));
      setDraft(null);
      setDraftResult(null);
      await load();
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const testExisting = async (connection: CloudConnection) => {
    if (rowTesting != null) return;
    setRowTesting(connection.id);
    try {
      const result = await testCloudConnection({
        id: connection.id,
        name: connection.name,
        kind: "webdav",
        endpoint: connection.endpoint,
        webUrl: connection.webUrl,
        username: connection.username,
        password: "",
        clearPassword: false,
        rootPath: connection.rootPath,
        verifyTls: connection.verifyTls,
      });
      setRowResults((prev) => ({ ...prev, [connection.id]: result }));
      await load();
    } catch (e) {
      setRowResults((prev) => ({
        ...prev,
        [connection.id]: { ok: false, latencyMs: 0, error: String(e) },
      }));
    } finally {
      setRowTesting(null);
    }
  };

  const archive = async () => {
    if (!archiveTarget) return;
    const target = archiveTarget;
    setArchiveTarget(null);
    setArchiving(true);
    try {
      const count = await archiveCloudConnection(target.id);
      invalidate();
      await load();
      setError(null);
      setActionMessage(
        count > 0 ? `已停用「${target.name}」，归档 ${count} 个收藏` : `已停用「${target.name}」`,
      );
    } catch (e) {
      setError(String(e));
    } finally {
      setArchiving(false);
    }
  };

  const enable = async (connection: CloudConnection) => {
    try {
      await enableCloudConnection(connection.id);
      invalidate();
      await load();
      setActionMessage("已启用；归档不会自动恢复到片库");
    } catch (e) {
      setError(String(e));
    }
  };

  const remove = async () => {
    if (!deleteTarget) return;
    try {
      await deleteCloudConnection(deleteTarget.id);
      setDeleteTarget(null);
      await load();
    } catch (e) {
      setError(String(e));
      setDeleteTarget(null);
    }
  };

  return (
    <section className="max-w-[720px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">网盘（可选）</h2>
      <p className="mb-4 mt-1 max-w-[620px] text-[12px] leading-5 text-[var(--muted)]">
        Muse 只读浏览标准 WebDAV，不改名、不移动、不删除网盘文件。比特球没有公开
        WebDAV，需要先由 OpenList 挂载，再填写 OpenList 的 WebDAV 地址（通常以
        <code className="mx-1">/dav</code> 结尾）。不用网盘的用户可以完全忽略这一页。
      </p>

      {loading ? (
        <div className="flex min-h-[260px] items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : draft ? (
        <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <div className="mb-3 flex items-center justify-between gap-3">
            <h3 className="m-0 text-sm font-semibold">{draft.id > 0 ? "编辑网盘连接" : "添加网盘连接"}</h3>
            <Button size="sm" variant="ghost" onClick={() => setDraft(null)} disabled={saving || testing}>
              取消
            </Button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <Input
              id="cloud-name"
              label="名称"
              value={draft.name}
              onChange={(e) => updateDraft({ name: e.target.value })}
              placeholder="例如：比特球"
              autoFocus
            />
            <Input
              id="cloud-root"
              label="根目录"
              value={draft.rootPath}
              onChange={(e) => updateDraft({ rootPath: e.target.value })}
              placeholder="/"
              spellCheck={false}
            />
          </div>

          <div className="mt-3">
            <Input
              id="cloud-endpoint"
              label="WebDAV 地址"
              value={draft.endpoint}
              onChange={(e) => updateDraft({ endpoint: e.target.value })}
              placeholder="http://127.0.0.1:5244/dav"
              spellCheck={false}
              autoComplete="url"
            />
          </div>

          <div className="mt-3">
            <Input
              id="cloud-web"
              label="OpenList 网页地址（可选）"
              value={draft.webUrl}
              onChange={(e) => updateDraft({ webUrl: e.target.value })}
              placeholder="http://127.0.0.1:5244"
              spellCheck={false}
              autoComplete="url"
            />
            <p className="mt-1 text-[11px] leading-relaxed text-[var(--muted)]">
              留空时从 WebDAV 地址推导；用于「在 OpenList 中打开」。
            </p>
          </div>

          <div className="mt-3 grid gap-3 sm:grid-cols-2">
            <Input
              id="cloud-user"
              label="用户名（可选）"
              value={draft.username}
              onChange={(e) => updateDraft({ username: e.target.value })}
              autoComplete="username"
              spellCheck={false}
            />
            <Input
              id="cloud-password"
              label="密码（可选）"
              type="password"
              value={draft.password}
              onChange={(e) => updateDraft({ password: e.target.value })}
              placeholder={
                !storageAvailable
                  ? "当前平台不支持安全保存密码"
                  : draft.id > 0
                    ? "留空保持原密码"
                    : "留空表示匿名访问"
              }
              disabled={!storageAvailable}
              autoComplete="new-password"
            />
          </div>

          <div className="mt-3">
            <CheckboxInput
              description="默认开启；仅自签名 OpenList 才需要关闭"
              label="校验 HTTPS 证书"
              onChange={(checked) => updateDraft({ verifyTls: checked })}
              value={draft.verifyTls}
            />
          </div>

          {draft.id > 0 && connections.find((c) => c.id === draft.id)?.hasPassword && (
            <div className="mt-2">
              <CheckboxInput
                label="清除已保存的密码（改为匿名访问）"
                onChange={(checked) => updateDraft({ clearPassword: checked, password: "" })}
                value={draft.clearPassword}
              />
            </div>
          )}

          {!storageAvailable && (
            <p className="mt-2 rounded-[var(--radius)] border border-[#e0b64f]/40 bg-[#e0b64f]/10 px-3 py-2 text-xs leading-relaxed text-[#e0b64f]">
              当前平台不能安全保存密码，只能使用匿名 WebDAV。Windows（DPAPI）与 macOS（钥匙串）支持加密保存。
            </p>
          )}

          <div className="mt-4 flex flex-wrap items-center gap-2.5">
            <Button variant="primary" onClick={() => void saveDraft()} disabled={saving || testing}>
              {saving ? "保存中…" : "保存连接"}
            </Button>
            <Button onClick={() => void testDraft()} disabled={saving || testing || !draft.endpoint.trim()}>
              {testing ? "测试中…" : "测试连接"}
            </Button>
            {draftResult && <TestBadge result={draftResult} />}
          </div>
        </div>
      ) : (
        <>
          <div className="flex flex-wrap gap-2.5">
            <Button variant="primary" onClick={() => { setDraft(blankDraft()); setDraftResult(null); }}>
              + 添加网盘连接
            </Button>
            <Button onClick={() => void load()}>刷新状态</Button>
          </div>

          {connections.length === 0 ? (
            <div className="mt-4 rounded-[var(--radius)] border border-dashed border-[var(--border)] px-4 py-8 text-center">
              <Cloud className="mx-auto mb-2 h-6 w-6 text-[var(--muted)]" aria-hidden />
              <p className="m-0 text-sm">还没有网盘连接</p>
              <p className="m-0 mt-1 text-xs text-[var(--muted)]">
                只用本地硬盘的话不需要配置；需要比特球时先启动 OpenList。
              </p>
            </div>
          ) : (
            <ul className="mt-4 flex list-none flex-col gap-2 p-0">
              {connections.map((connection) => {
                const result = rowResults[connection.id];
                const webURL = managementURL(connection);
                return (
                  <li
                    key={connection.id}
                    className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3"
                  >
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={cn(
                          "h-2 w-2 shrink-0 rounded-full",
                          !connection.enabled
                            ? "bg-[var(--muted)]"
                            : connection.online
                              ? "bg-[#7ad9a2]"
                              : "bg-[#e0b64f]",
                        )}
                        aria-hidden
                      />
                      <span className="text-sm font-medium">{connection.name}</span>
                      <span
                        className={cn(
                          "text-[11px]",
                          !connection.enabled
                            ? "text-[var(--muted)]"
                            : connection.online
                              ? "text-[#7ad9a2]"
                              : "text-[#e0b64f]",
                        )}
                      >
                        {!connection.enabled ? "已停用 · 已归档" : connection.online ? "在线" : "离线"}
                      </span>
                      <span className="text-[11px] text-[var(--muted)]">
                        {connection.enabled ? `${connection.videoCount} 个收藏` : "归档保留中"}
                      </span>
                      <div className="ml-auto flex flex-wrap items-center gap-1.5">
                        {webURL && (
                          <Button size="sm" variant="ghost" onClick={() => BrowserOpenURL(webURL)}>
                            打开管理页
                          </Button>
                        )}
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => void testExisting(connection)}
                          disabled={rowTesting != null || !connection.enabled}
                        >
                          {rowTesting === connection.id ? "测试中…" : "测试"}
                        </Button>
                        <Button
                          size="sm"
                          variant="ghost"
                          onClick={() => {
                            if (connection.enabled) setArchiveTarget(connection);
                            else void enable(connection);
                          }}
                          disabled={archiving}
                        >
                          {connection.enabled ? "停用并归档" : "启用"}
                        </Button>
                        <Button
                          size="sm"
                          onClick={() => {
                            setDraft(draftFrom(connection));
                            setDraftResult(null);
                          }}
                        >
                          编辑
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => setDeleteTarget(connection)}>
                          删除
                        </Button>
                      </div>
                    </div>
                    <div className="mt-1 break-all text-xs text-[var(--muted)]" title={connection.endpoint}>
                      {connection.endpoint}
                      {connection.rootPath && connection.rootPath !== "/" && (
                        <span className="ml-2 text-[var(--muted)]">根目录 {connection.rootPath}</span>
                      )}
                    </div>
                    {(result || connection.lastError) && (
                      <div className="mt-1.5 text-[11px] leading-relaxed">
                        {result ? (
                          <TestBadge result={result} />
                        ) : (
                          <span className="text-[#e0b64f]">{connection.lastError}</span>
                        )}
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          )}

          <p className="mt-4 max-w-[620px] text-xs leading-relaxed text-[var(--muted)]">
            OpenList 是可选组件，不随 Muse 安装包分发。Muse 只连接它提供的 WebDAV 地址；挂载、改名、移动等管理操作请在 OpenList 网页完成。
          </p>

        </>
      )}

      {actionMessage && <p className="mt-3 text-[13px] text-[#7ad9a2]">{actionMessage}</p>}
      {error && <p className="mt-3 text-[13px] text-[var(--danger)]">{error}</p>}

      {archiveTarget && (
        <ConfirmDialog
          title="停用网盘并归档"
          message={`停用「${archiveTarget.name}」后，其 ${archiveTarget.videoCount} 个活动收藏会移入回收站的「归档」区：不再联网、不能播放，长期保留记录和封面。\n\n归档不会自动恢复到片库；需要时可在回收站手动恢复。继续？`}
          confirmLabel="停用并归档"
          cancelLabel="取消"
          danger
          onConfirm={() => void archive()}
          onCancel={() => setArchiveTarget(null)}
        />
      )}

      {deleteTarget && (
        <ConfirmDialog
          title="删除网盘连接"
          message={
            deleteTarget.videoCount > 0
              ? `「${deleteTarget.name}」下还有 ${deleteTarget.videoCount} 个活动收藏，请先停用归档或移除这些收藏。`
              : deleteTarget.enabled
                ? `删除「${deleteTarget.name}」？只会删除连接配置，不会删除网盘上的任何文件。`
                : `删除「${deleteTarget.name}」？连接会被移除，但已归档的收藏会继续保留在「归档与回收站」；网盘文件不会被删除。`
          }
          confirmLabel="删除"
          cancelLabel="取消"
          danger
          onConfirm={() => void remove()}
          onCancel={() => setDeleteTarget(null)}
        />
      )}
    </section>
  );
}

function TestBadge({ result }: { result: CloudTestResult }) {
  if (result.ok) {
    return (
      <span className="text-[#7ad9a2]">
        连接成功 ✓ {result.latencyMs > 0 ? `${result.latencyMs} ms` : ""}
      </span>
    );
  }
  return <span className="text-[var(--danger)]">{result.error || "连接失败"}</span>;
}

/** Derive the OpenList management page from the WebDAV endpoint when web_url
 *  is empty, mirroring the backend rule (strip a trailing /dav). */
function managementURL(connection: CloudConnection): string {
  const explicit = connection.webUrl.trim();
  if (explicit) return explicit;
  try {
    const url = new URL(connection.endpoint);
    url.pathname = url.pathname.replace(/\/dav\/?$/i, "") || "/";
    url.search = "";
    url.hash = "";
    return url.toString().replace(/\/$/, "");
  } catch {
    return "";
  }
}
