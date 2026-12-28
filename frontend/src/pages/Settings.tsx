import { useCallback, useEffect, useState } from "react";
import { client, getSubtitleSetup, setSubtitleConfig, probeSubtitleEnvironment, startSubtitleModelDownload, cancelSubtitleModelDownload, deleteSubtitleModel, getJavDBExtensionInfo, getJavDBSettings, setJavDBSettings, rotateJavDBPairingToken, syncJavDB, getServerPort, serverStatus, setServerPort, listWatchDirs, addWatchDir, removeWatchDir, pickWatchDir, rescanWatchDirs, getJavBusCookieStatus, getLanAccessKey, rotateLanAccessKey, setJavBusCookie, clearJavBusCookie, getFC2CookieStatus, setFC2Cookie, clearFC2Cookie, getLLMSettings, setLLMSettings, clearLLMAPIKey, testLLMSettings, translateMissingTitles, retranslateAllTitles, getScrapeProxy, setScrapeProxy, getTrashRetentionDays, setTrashRetentionDays, purgeExpiredTrash, scrapeVideosJav, listCloudConnections, archiveCloudConnection, enableCloudConnection, saveCloudConnection, deleteCloudConnection, testCloudConnection, cloudStorageAvailable } from "../services/desktop";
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
  WorkspaceTabsOrientation,
  WatchedDir,
} from "../types";
import { BrowserOpenURL } from "../../wailsjs/runtime";
import { invalidate } from "../services/live";
import ConfirmDialog from "../components/ConfirmDialog";
import PreviewBatchPanel from "../components/PreviewBatchPanel";
import { Badge, Banner, CheckboxInput, ProgressBar, Selector, Spinner, Switch } from "../ui/astryx";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { Disclosure } from "../ui/disclosure";
import { useHoverPreviewPref } from "../hooks/useHoverPreviewPref";
import { writeHoverPreviewEnabled } from "../utils/hoverPreviewPref";
import { cn } from "../lib/utils";
import { ArrowRight, Captions, Check, Cloud, Compass, Cookie, FolderSearch, Globe, Keyboard, Languages, LayoutPanelLeft, Puzzle, Server, Sparkles, Trash2 } from "lucide-react";
import type { LucideIcon } from "lucide-react";
import { WORKSPACE_RAIL_WIDTH } from "../utils/workspacePrefs";
import { formatSubtitleBytes, subtitleDownloadPercent } from "../utils/subtitle";

type SectionKey = "guide" | "appearance" | "server" | "watch" | "trash" | "cloud" | "proxy" | "javbus" | "fc2" | "llm" | "translation" | "subtitle" | "extension";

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
  { key: "proxy", label: "网络代理", icon: Globe },
  { key: "javbus", label: "JavBus", icon: Cookie },
  { key: "fc2", label: "FC2CMADB", icon: Cookie },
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
 * 目录监控 / 网络代理 itself, and leave the user on a usable page afterwards.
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
          {active === "proxy" && <ProxySection />}
          {active === "javbus" && <JavBusSection />}
          {active === "fc2" && <FC2Section />}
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
        以及目录监控和代理这两处新手最容易卡住的地方。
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
  const [running, setRunning] = useState(false);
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
      const [current, status, key] = await Promise.all([
        getServerPort(),
        serverStatus(),
        getLanAccessKey(),
      ]);
      setPort(String(current));
      setRunning(status?.running ?? false);
      setStatusError(status?.error && status.error !== "not running" ? status.error : "");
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

  return (
    <section className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">局域网访问</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        应用启动时会自动开启局域网 Web 服务器，顶部会显示手机可访问的地址（含访问口令）。服务器使用固定端口，方便你记住访问地址；修改端口后需重新启动服务器才生效。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] h-full items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <div className="flex max-w-[560px] flex-col gap-4 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <label className="mb-2 block text-[12px] text-[var(--muted)]" htmlFor="server-port">
            固定端口
          </label>
          <div className="flex items-center gap-2.5">
            <Input
              id="server-port"
              className="w-[150px]"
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
            <p className="mt-2.5 text-[13px] text-[#e0b64f]">
              服务器正在运行，请先停止后再修改端口。
            </p>
          ) : (
            <p className="mt-2.5 text-[13px] text-[var(--muted)]">默认端口为 8899。</p>
          )}
          {saved && <p className="mt-2.5 text-[13px] text-[#7ad9a2]">已保存 ✓</p>}
          {error && <p className="mt-2.5 text-[13px] text-[var(--danger)]">{error}</p>}
          {statusError && (
            <p className="mt-2.5 text-[13px] leading-5 text-[var(--danger)]">{statusError}</p>
          )}

          <div className="border-t border-[var(--border)] pt-5">
            <h3 className="m-0 mb-1.5 text-[14px] font-semibold leading-5">访问口令</h3>
            <p className="mb-3 max-w-[520px] text-[12px] leading-5 text-[var(--muted)]">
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
            {keyNotice && <p className="mt-2.5 text-[13px] text-[#7ad9a2]">{keyNotice}</p>}
            {keyError && <p className="mt-2.5 text-[13px] text-[var(--danger)]">{keyError}</p>}
            <p className="mt-2.5 text-[13px] text-[var(--muted)]">
              轮换后所有设备与已复制的播放地址立即失效，适合怀疑口令外泄时使用。
            </p>
          </div>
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

function ProxySection() {
  const [proxy, setProxy] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setProxy(await getScrapeProxy());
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
    const value = proxy.trim();
    setError(null);
    setSaved(false);
    setSaving(true);
    try {
      await setScrapeProxy(value);
      // Show the canonical form the backend stored (e.g. scheme added).
      setProxy(await getScrapeProxy());
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const clear = async () => {
    setError(null);
    setSaved(false);
    setSaving(true);
    try {
      await setScrapeProxy("");
      setProxy("");
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <section data-tour="settings-panel-proxy" className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">网络代理</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        刮削请求（JavBus、FC2CMADB 及封面下载）默认直连。Muse 不会读取系统代理设置，
        需要在这里单独填写代理地址。保存后立即生效，无需重启应用。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] h-full items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <div className="flex max-w-[560px] flex-col gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <label className="mb-2 block text-[12px] text-[var(--muted)]" htmlFor="scrape-proxy">
            代理地址
          </label>
          <Input
            id="scrape-proxy"
            className="w-full"
            value={proxy}
            onChange={(e) => {
              setProxy(e.target.value);
              setSaved(false);
              setError(null);
            }}
            placeholder="例：http://127.0.0.1:7890"
            autoComplete="off"
            spellCheck={false}
            aria-describedby="scrape-proxy-help"
          />
          <p id="scrape-proxy-help" className="m-0 text-[12px] leading-5 text-[var(--muted)]">
            支持 <code>http</code>、<code>https</code>、<code>socks5</code>，端口必填；地址中可包含
            <code>用户名:密码@</code>。留空并保存即恢复直连（此时仍读取
            <code>HTTP_PROXY</code>/<code>HTTPS_PROXY</code> 环境变量）。
          </p>
          {proxy.trim() ? (
            <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
              当前为代理模式：若代理不可用，刮削任务会以 network 错误结束。
            </p>
          ) : (
            <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">当前为直连模式。</p>
          )}

          <div className="mt-1 flex flex-wrap gap-2.5">
            <Button className="whitespace-nowrap" variant="primary" onClick={() => void save()} disabled={saving}>
              {saving ? "保存中…" : "保存"}
            </Button>
            <Button className="whitespace-nowrap" onClick={() => void clear()} disabled={saving || !proxy.trim()}>
              恢复直连
            </Button>
          </div>
          {saved && !error && <p className="m-0 text-[12px] text-[#7ad9a2]">已保存 ✓</p>}
          {error && <p className="m-0 text-[12px] text-[var(--danger)]">{error}</p>}
        </div>
      )}
    </section>
  );
}

function JavBusSection() {
  const [cookie, setCookie] = useState("");
  const [configured, setConfigured] = useState(false);
  const [showCookie, setShowCookie] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [batchMode, setBatchMode] = useState<"pending" | "force" | null>(null);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const status = await getJavBusCookieStatus();
      setConfigured(status.configured);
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
    const value = cookie.trim();
    if (!value) {
      setError("请输入完整的 Cookie 请求头内容");
      return;
    }

    setError(null);
    setSaved(false);
    setSaving(true);
    try {
      await setJavBusCookie(value);
      setConfigured(true);
      setCookie("");
      setShowCookie(false);
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const clear = async () => {
    setError(null);
    setSaved(false);
    setClearing(true);
    try {
      await clearJavBusCookie();
      setConfigured(false);
      setCookie("");
      setShowCookie(false);
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setClearing(false);
    }
  };

  const scrapeLibrary = async (force: boolean) => {
    setError(null);
    setSaved(false);
    setBatchMode(force ? "force" : "pending");
    try {
      const queued = await scrapeVideosJav(force);
      setSaved(true);
      setError(queued > 0 ? `已将 ${queued} 个视频加入刮削队列，任务将在后台处理。` : "没有需要加入队列的视频。 ");
    } catch (e) {
      setError(String(e));
    } finally {
      setBatchMode(null);
    }
  };

  return (
    <section className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">JavBus</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        配置 JavBus 刮削使用的 Cookie。请粘贴浏览器请求中的完整 Cookie 头内容，Cookie 只用于刮削请求，页面不会回填或显示已保存的真实值，也不会写入日志。
      </p>

      {loading ? (
        <div className="flex min-h-[320px] h-full items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <div className="flex max-w-[560px] flex-col gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <div className="flex items-center gap-2 text-[12px]">
            <span className="text-[var(--muted)]">当前状态：</span>
            <span className={configured ? "text-[#7ad9a2]" : "text-[var(--muted)]"}>
              {configured ? "已配置" : "未配置"}
            </span>
          </div>

          <label className="mb-2 block text-[12px] text-[var(--muted)]" htmlFor="javbus-cookie">
            Cookie
          </label>
          <div className="flex items-center gap-2.5">
            <Input
              id="javbus-cookie"
              className="min-w-0 flex-1"
              type={showCookie ? "text" : "password"}
              value={cookie}
              onChange={(e) => {
                setCookie(e.target.value);
                setSaved(false);
                setError(null);
              }}
              placeholder="粘贴完整 Cookie 头内容"
              autoComplete="off"
              spellCheck={false}
              aria-describedby="javbus-cookie-help"
            />
            <Button
              className="shrink-0 whitespace-nowrap"
              onClick={() => setShowCookie((visible) => !visible)}
              disabled={!cookie}
              aria-label={showCookie ? "隐藏 Cookie" : "显示 Cookie"}
              tooltip={showCookie ? "隐藏 Cookie" : "显示 Cookie"}
            >
              {showCookie ? "隐藏" : "显示"}
            </Button>
          </div>
          <p id="javbus-cookie-help" className="m-0 text-[12px] leading-5 text-[var(--muted)]">
            只粘贴请求头中 <code>Cookie:</code> 后面的完整内容，例如 <code>PHPSESSID=…; existmag=…</code>。保存后输入框会清空，仅保留“已配置”状态。
          </p>

          <div className="flex flex-wrap gap-2.5">
            <Button className="whitespace-nowrap" variant="primary" onClick={() => void save()} disabled={saving || clearing || batchMode !== null || !cookie.trim()}>
              {saving ? "保存中…" : "保存 Cookie"}
            </Button>
            <Button className="whitespace-nowrap" onClick={() => void clear()} disabled={saving || clearing || batchMode !== null || !configured}>
              {clearing ? "清除中…" : "清除 Cookie"}
            </Button>
          </div>

          <div className="border-t border-[var(--border)] pt-5">
            <h3 className="m-0 text-[14px] font-semibold leading-5">批量刮削</h3>
            <p className="mb-0 mt-1.5 text-[12px] leading-5 text-[var(--muted)]">
              任务会异步加入后台队列。未刮削模式跳过已成功和已设置为跳过的视频，其他失败状态会重新尝试；强制模式会重新处理整个影片库。
            </p>
            <div className="mt-3 flex flex-wrap gap-2.5">
              <Button className="whitespace-nowrap" onClick={() => void scrapeLibrary(false)} disabled={saving || clearing || batchMode !== null}>
                {batchMode === "pending" ? "入队中…" : "刮削未处理视频"}
              </Button>
              <Button className="whitespace-nowrap" variant="primary" onClick={() => void scrapeLibrary(true)} disabled={saving || clearing || batchMode !== null}>
                {batchMode === "force" ? "入队中…" : "全库强制重刮削"}
              </Button>
            </div>
          </div>

          {saved && !error && <p className="mt-2.5 text-[13px] text-[#7ad9a2]">操作成功 ✓</p>}
          {error && <p className={cn("mt-2.5 text-[13px]", error.includes("没有需要") ? "text-[var(--muted)]" : "text-[var(--danger)]")}>{error}</p>}
        </div>
      )}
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
  const connected = info?.connected ?? false;
  const loggedIn = connected && Boolean(info?.loggedIn);
  const statusTone = !connected ? "muted" : loggedIn ? "good" : "warn";
  const statusTitle = !info
    ? "正在读取扩展状态…"
    : !connected
      ? "未检测到浏览器扩展"
      : !loggedIn
        ? "已连接，但浏览器尚未登录 JavDB"
        : "扩展已连接";
  const statusText = !info
    ? ""
    : !connected
      ? "安装并启用 Muse JavDB 扩展后，打开 JavDB 详情页时会自动采集评分和热评。"
      : !loggedIn
        ? "请在浏览器中登录 JavDB；打开详情页时扩展会采集评论。"
        : "浏览器扩展在线，且已登录 JavDB。打开 JavDB 详情页时会自动采集当前作品；扩展不会在后台搜索或请求 JavDB。";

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

  return (
    <section className="max-w-[720px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">JavDB 与评论</h2>
      <p className="mb-5 mt-1 max-w-[620px] text-[12px] leading-5 text-[var(--muted)]">
        连接浏览器扩展，统一管理 JavDB 评分、热门评论与随浏览采集。扩展使用浏览器现有的 JavDB 登录态；Muse 不保存账号或 Cookie。
      </p>

      <div className="flex flex-col gap-3">
        <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <div className="flex flex-wrap items-start gap-3">
            <span
              aria-hidden="true"
              className={cn(
                "mt-1.5 size-2 shrink-0 rounded-full",
                statusTone === "good"
                  ? "bg-[#7ad9a2]"
                  : statusTone === "warn"
                    ? "bg-[#e0b64f]"
                    : "bg-[var(--faint)]",
              )}
            />
            <div className="min-w-0 flex-1">
              <h3 className="m-0 text-[13px] font-semibold">{statusTitle}</h3>
              {statusText ? <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">{statusText}</p> : null}
              {info ? (
                <p className="mb-0 mt-1.5 text-[11px] leading-4 text-[var(--faint)]">
                  已同步 {info.ratedCount} / {info.totalCount} 部 · {info.waitingCount} 部等待打开 JavDB 页面
                  {info.version ? ` · 扩展 v${info.version}` : ""}
                </p>
              ) : null}
            </div>
            <div className="flex flex-wrap gap-2">
              <Button disabled={syncing} onClick={() => void syncNow()} size="sm" variant="primary">
                {syncing ? "入队中…" : "全部加入待办"}
              </Button>
              <Button onClick={() => { invalidate(); infoQuery.reload(); }} size="sm">刷新状态</Button>
            </div>
          </div>

          <div className="mt-4 grid gap-2 border-t border-[var(--border)] pt-4">
            <div className="grid items-center gap-1.5 sm:grid-cols-[88px_minmax(0,1fr)_auto]">
              <span className="text-[11px] text-[var(--faint)]">Muse 地址</span>
              <code className="min-w-0 truncate rounded bg-[var(--panel-2)] px-2 py-1 text-[12px] text-[var(--text)]">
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
            <div className="grid items-center gap-1.5 sm:grid-cols-[88px_minmax(0,1fr)_auto]">
              <span className="text-[11px] text-[var(--faint)]">配对令牌</span>
              <code className="min-w-0 break-all rounded bg-[var(--panel-2)] px-2 py-1 text-[12px] text-[var(--text)]">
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
            <p className="m-0 text-[11px] leading-4 text-[var(--faint)]">
              在浏览器工具栏打开 Muse JavDB 扩展的「选项」，填入上面的地址和令牌。更换令牌会让旧配对立即失效。
            </p>
          </div>

          <div className="mt-4 flex flex-wrap gap-2">
            <Button onClick={scrollToInstall} size="sm">查看安装说明</Button>
            <Button onClick={() => setConfirmRotate(true)} size="sm">更换配对令牌</Button>
          </div>
        </div>

        {settings ? (
          <>
            <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
              <h3 className="m-0 text-[13px] font-semibold">抓取内容</h3>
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
              </div>
            </div>

            <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
              <h3 className="m-0 text-[13px] font-semibold">评论筛选</h3>
              <div className="mt-3 flex flex-col gap-3">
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
            </div>
          </>
        ) : (
          <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4 text-[12px] text-[var(--muted)]">
            {settingsQuery.error ?? "正在读取 JavDB 同步设置…"}
          </div>
        )}

        <div className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">隐私与权限</h3>
          <div className="mt-3 flex flex-col gap-2 text-[12px] leading-5 text-[var(--muted)]">
            <p className="m-0"><strong className="text-[var(--text)]">Cookie 只保存在浏览器中</strong>，不会上传到 Muse 后端。</p>
            <p className="m-0">扩展只读取 JavDB 页面与评论，不评分、不评论，也不修改 JavDB 收藏；本机结果接口仅接受回环连接和配对令牌。</p>
            <p className="m-0">采集只在浏览器打开 JavDB 详情页时发生：扩展读取页面已渲染的数据，并用页面同源请求获取短评首页和下一页，请求之间随机等待。扩展不会在后台搜索或轮询 JavDB。</p>
          </div>
        </div>

        <div
          className="scroll-mt-6 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4"
          id="javdb-extension-install"
        >
          <h3 className="m-0 text-[13px] font-semibold">安装与配对</h3>
          <ol className="mb-0 mt-2 list-decimal space-y-1.5 pl-5 text-[12px] leading-5 text-[var(--muted)]">
            <li>
              找到 Muse 目录下的 <code className="rounded bg-[var(--panel-2)] px-1 py-0.5">browser-extension</code>{" "}
              文件夹（便携版解压目录里与 <code>Muse.exe</code> 同级）。
            </li>
            <li>
              打开 <code>chrome://extensions</code>（Edge 为 <code>edge://extensions</code>），开启「开发者模式」，再点「加载已解压的扩展程序」选中该文件夹。
            </li>
            <li>在浏览器工具栏打开扩展「选项」，粘贴上面的 Muse 地址与配对令牌并保存。</li>
            <li>在浏览器中登录 JavDB；扩展会复用现有登录态。</li>
            <li>在浏览器中打开 JavDB 详情页时会自动采集并覆盖更新当前作品；在 Muse 详情页点「重新同步」也可标记待刷新。</li>
          </ol>
        </div>
      </div>

      {notice ? <p className="mt-3 text-[12px] text-[#7ad9a2]">{notice}</p> : null}
      {error ? <p className="mt-3 text-[12px] text-[var(--danger)]">{error}</p> : null}
      {infoQuery.error ? <p className="mt-3 text-[12px] text-[var(--danger)]">读取扩展状态失败：{infoQuery.error}</p> : null}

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

function FC2Section() {
  const [cookie, setCookie] = useState("");
  const [configured, setConfigured] = useState(false);
  const [showCookie, setShowCookie] = useState(false);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [clearing, setClearing] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const status = await getFC2CookieStatus();
      setConfigured(status.configured);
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
    const value = cookie.trim();
    if (!value) {
      setError("请输入完整的 Cookie 请求头内容");
      return;
    }
    setError(null);
    setSaved(false);
    setSaving(true);
    try {
      await setFC2Cookie(value);
      setConfigured(true);
      setCookie("");
      setShowCookie(false);
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const clear = async () => {
    setError(null);
    setSaved(false);
    setClearing(true);
    try {
      await clearFC2Cookie();
      setConfigured(false);
      setCookie("");
      setShowCookie(false);
      setSaved(true);
    } catch (e) {
      setError(String(e));
    } finally {
      setClearing(false);
    }
  };

  return (
    <section className="max-w-[640px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">FC2CMADB</h2>
      <p className="mb-5 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
        FC2 文件名中的数字会自动查询 FC2CMADB 文章页。请粘贴已登录且完成年龄确认的浏览器请求中的完整 Cookie；Cookie 只在系统安全存储（Windows DPAPI / macOS 钥匙串）保护后保存，不会回显或写入普通日志。
      </p>
      {loading ? (
        <div className="flex min-h-[320px] h-full items-center justify-center text-[var(--muted)]">加载中…</div>
      ) : (
        <div className="flex max-w-[560px] flex-col gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
          <div className="flex items-center gap-2 text-[12px]">
            <span className="text-[var(--muted)]">当前状态：</span>
            <span className={configured ? "text-[#7ad9a2]" : "text-[var(--muted)]"}>
              {configured ? "已配置" : "未配置"}
            </span>
          </div>
          <label className="mb-2 block text-[12px] text-[var(--muted)]" htmlFor="fc2-cookie">Cookie</label>
          <div className="flex items-center gap-2.5">
            <Input
              id="fc2-cookie"
              className="min-w-0 flex-1"
              type={showCookie ? "text" : "password"}
              value={cookie}
              onChange={(e) => {
                setCookie(e.target.value);
                setSaved(false);
                setError(null);
              }}
              placeholder="粘贴完整 Cookie 头内容"
              autoComplete="off"
              spellCheck={false}
            />
            <Button className="shrink-0 whitespace-nowrap" onClick={() => setShowCookie((visible) => !visible)} disabled={!cookie} aria-label={showCookie ? "隐藏 Cookie" : "显示 Cookie"} tooltip={showCookie ? "隐藏 Cookie" : "显示 Cookie"}>
              {showCookie ? "隐藏" : "显示"}
            </Button>
          </div>
          <p className="mt-2.5 text-[13px] leading-relaxed text-[var(--muted)]">
            至少包含浏览器中 fc2cmadb.com 请求使用的会话 Cookie 和 <code>ageVerified=true</code>。Cloudflare 会话过期后请重新复制 Cookie。
          </p>
          <div className="mt-4 flex flex-wrap gap-2.5">
            <Button variant="primary" onClick={() => void save()} disabled={saving || clearing || !cookie.trim()}>
              {saving ? "保存中…" : "保存 Cookie"}
            </Button>
            <Button onClick={() => void clear()} disabled={saving || clearing || !configured}>
              {clearing ? "清除中…" : "清除 Cookie"}
            </Button>
          </div>
          {saved && !error && <p className="mt-2.5 text-[13px] text-[#7ad9a2]">操作成功 ✓</p>}
          {error && <p className="mt-2.5 text-[13px] text-[var(--danger)]">{error}</p>}
        </div>
      )}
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
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="llm-api-key">
                {custom ? "API Key" : "DeepSeek API Key"}
              </label>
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
                  description="生成字幕时由 LLM 校对日语并翻译为简体中文；关闭后只输出原始日语字幕。"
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

  useEffect(() => {
    if (!draft && setup) setDraft(setup.config);
  }, [draft, setup]);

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
      description={`${bundledEnv ? "内置运行环境" : "Python 环境"}与 ${activeModelLabel} 模型均已就绪，可以直接在影片详情页生成字幕。`}
      status="success"
      title="字幕环境已就绪"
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
        本地 faster-whisper 语音识别 + LLM 校对与简体中文翻译。安装包已内置运行环境；模型按需从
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
            {draft.modelDir.trim() ? ` 当前已设置自定义模型目录，实际使用：${setup.resolvedModelDir}` : ""}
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
                    ? "LLM 校对与翻译已关闭（「LLM 配置 → 用途 → 字幕润色」未勾选），当前只会生成日语字幕。"
                    : !llm.hasApiKey
                      ? "尚未配置 LLM；生成字幕时只会输出日语字幕，配置后可获得简体中文翻译。"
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

          <div className="mt-4 border-t border-[var(--border)] pt-3.5">
            <CheckboxInput
              description="识别后由 LLM 翻译为简体中文；关闭时只生成本地日语字幕，不调用 LLM。"
              label="生成简体中文翻译"
              onChange={(checked) => updateDraft({ translateZh: checked })}
              value={draft.translateZh}
            />
            <div className="mt-2.5">
              <CheckboxInput
                description="在源视频旁生成 .ja.srt / .zh.srt，供外部播放器自动加载；删除字幕时会一并清理。"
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
