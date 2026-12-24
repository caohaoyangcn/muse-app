import { useCallback, useEffect, useMemo, useState } from "react";
import type { JavDetail, JavTask, Video } from "../types";
import { client, scrapeVideoJav, setVideoJavOverride, syncVideoJavDB, translateVideoTitle } from "../services/desktop";
import { invalidate } from "../services/live";
import { useLiveQuery } from "../hooks/useLiveQuery";
import {
  formatBitrate,
  formatDuration,
  formatFileSize,
  formatFrameRate,
  videoCoverURL,
  videoResolution,
} from "../utils/format";
import { formatDateTime, formatReleaseDate } from "../utils/datetime";
import { videoDisplayName } from "../utils/videoName";
import { providerDisplayName } from "../utils/providerName";
import { scrapeErrorHint, scrapeErrorLabel, scrapeStatusLabel, scrapeStatusTone } from "../utils/scrapeStatus";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import {
  Badge,
  Banner,
  ClickableCard,
  MoreMenu,
  RadioList,
  RadioListItem,
  Spinner,
} from "../ui/astryx";
import type { DropdownMenuOption } from "../ui/astryx";
import { MediaWell } from "../ui/cover";
import { Dialog, DialogCloseButton, DialogContent } from "../ui/dialog";
import { Disclosure } from "../ui/disclosure";
import { Icon } from "../ui/icon";
import { StatusLine, statusLineMetaClass } from "../ui/status-line";
import SimilarVideos from "./SimilarVideos";
import HighlightMomentsSection from "./HighlightMomentsSection";
import { JavDBCommentsCard, JavDBRatingCard } from "../views/javdb/JavDBSections";

type OverrideMode = "auto" | "manual" | "skip";

/** 详情页标题行 ⋯ 菜单里的动作；壳负责真正的执行（编辑弹窗 / 回收站 / 剪贴板）。 */
export type DetailAction =
  | "edit"
  | "openFolder"
  | "copyCode"
  | "copyPath"
  | "remove"
  | "openTasks";

function valueOrUnknown(value?: string | number | null): string {
  return value === undefined || value === null || value === "" ? "未提供" : String(value);
}

function isMissingJavDetail(error: unknown): boolean {
  const message = String(error).toLowerCase();
  return message.includes("no rows in result set") || message.includes("sql: no rows");
}

/** A click that ends a text-selection drag must not also run the control's action. */
function hasActiveSelection(): boolean {
  return (window.getSelection()?.toString().length ?? 0) > 0;
}

/** 事实卡：一个小标题 + 内容，右栏与左栏底部的区块都是这个形状。 */
function FactCard({
  title,
  meta,
  children,
}: {
  title: string;
  meta?: string;
  children: React.ReactNode;
}) {
  return (
    <section className="min-w-0 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3">
      <div className="flex items-baseline gap-2">
        <h3 className="text-[11px] font-semibold text-[var(--faint)]">{title}</h3>
        {meta && <span className="text-[11px] text-[var(--faint)]">{meta}</span>}
      </div>
      <div className="mt-2 min-w-0">{children}</div>
    </section>
  );
}

/** 一行的「标签 — 值」，文件信息与刮削元数据共用。 */
function MetaRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex gap-2 text-xs">
      <span className="w-[74px] shrink-0 text-[11px] leading-5 text-[var(--faint)]">{label}</span>
      <span className="min-w-0 flex-1 break-words leading-5 text-[var(--text)]">{children}</span>
    </div>
  );
}

/**
 * 影片详情：一个动作面，而不是一张字段表。
 *
 * 版面按评审通过的本地 HTML 交互稿：
 * - 标题行：番号/标记、24px 片名、一行高价值事实，右侧唯一主按钮 `▶ 播放` + `重新刮削` + `⋯`。
 * - 容器宽（≥1152px，即 1440 窗口）时两栏：左看片（封面/演员标签/精彩时刻/类似影片），
 *   右是状态与可改的设置（刮削状态/更多信息/番号模式/文件信息）。
 * - 容器窄（1100 默认窗口）时改单列，顺序按评审定的方案 B：
 *   状态条 → 封面 → 演员/标签 → 更多信息 → 精彩时刻 → 番号模式 → 文件信息 → 类似影片。
 *   用 `display: contents` + `order` 换序，是为了同一份 DOM 同时满足两种顺序，而不是复制一版。
 *
 * 主操作唯一（播放），其余动作收进 `⋯`：编辑信息 / 在文件管理器中定位 /
 * 复制番号 / 复制路径 / 移入回收站。正文保持可选中（`select-text`），
 * 两个「复制」项只是快捷方式。
 *
 * 全局 `body` 禁选是为了列表、侧栏的拖拽手感；详情页是阅读面，用户最常做的是
 * 抄走番号、标题和路径，所以只在详情根节点恢复选择，并让路径按钮忽略选区结束时的 click。
 */
export default function VideoDetailPanel({
  video,
  onOpenSettings,
  onVideoChanged,
  onSelectActor,
  onOpen,
  onPlay,
  onToggleWatchLater,
  onAddToPlaylist,
  onAction,
}: {
  video: Video;
  onOpenSettings: () => void;
  onVideoChanged: () => void;
  /** Jump to the aggregated film list for one actor (演员词条快捷跳转). */
  onSelectActor?: (name: string) => void;
  /** Open a 类似影片 recommendation as its own detail tab. */
  onOpen: (video: Video) => void;
  /** Play the video with the system default player. */
  onPlay?: () => void;
  /** Add or remove this video from the explicit 稍后再看 queue. */
  onToggleWatchLater: (id: number) => void;
  /** Open the multi-select 加入片单… picker for this video. */
  onAddToPlaylist?: (video: Video) => void;
  /** 标题行 `⋯` 菜单的动作交给壳执行（弹窗/回收站/剪贴板都在那边）。 */
  onAction?: (action: DetailAction) => void;
}) {
  const [mode, setMode] = useState<OverrideMode>("auto");
  const [code, setCode] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [scraping, setScraping] = useState(false);
  const [translating, setTranslating] = useState(false);
  const [syncingJavDB, setSyncingJavDB] = useState(false);
  const [javdbActionError, setJavdbActionError] = useState<string | null>(null);
  const [coverPreviewOpen, setCoverPreviewOpen] = useState(false);
  // 「番号与刮削模式」是低频设置，默认折叠、排在右栏最后；展开状态不记忆。
  const [overrideOpen, setOverrideOpen] = useState(false);
  // True once the user has touched the 番号/模式 form: a background scrape of
  // some other video must not overwrite what they are typing.
  const [formTouched, setFormTouched] = useState(false);

  const fetchJav = useCallback(async (): Promise<{ detail: JavDetail | null; task: JavTask | null; javdb: Awaited<ReturnType<typeof client.javdbSnapshot>> }> => {
    const [detail, task, javdb] = await Promise.all([
      client.videoJav(video.id).catch((e) => {
        if (isMissingJavDetail(e)) return null;
        throw e;
      }),
      client.videoJavTask(video.id).catch(() => null),
      client.javdbSnapshot(video.id).catch(() => null),
    ]);
    return { detail, task, javdb };
  }, [video.id]);

  // The live query re-reads after every scrape event, so a finished scrape
  // updates this panel without it listening to event names.
  const jav = useLiveQuery(fetchJav, `jav:${video.id}`);
  const detail = jav.data?.detail ?? null;
  const task = jav.data?.task ?? null;
  const javdb = jav.data?.javdb ?? null;
  const error = actionError ?? jav.error;

  const syncJavDB = useCallback(async () => {
    setSyncingJavDB(true);
    setJavdbActionError(null);
    try {
      await syncVideoJavDB(video.id);
      invalidate();
    } catch (e) {
      setJavdbActionError(e instanceof Error ? e.message : String(e));
    } finally {
      setSyncingJavDB(false);
    }
  }, [video.id]);

  // Seed the form from the record, but never step on an edit in progress.
  useEffect(() => {
    if (formTouched) return;
    const d = jav.data?.detail ?? null;
    setMode((d?.overrideMode as OverrideMode) || "auto");
    setCode(d?.overrideMode === "manual" ? d.code : "");
  }, [jav.data, formTouched]);

  const effectiveStatus = task?.status || detail?.scrapeStatus;
  const statusLabel = scrapeStatusLabel(effectiveStatus);
  const statusTone = scrapeStatusTone(effectiveStatus);
  const errorLabel = scrapeErrorLabel(detail?.errorCode);
  const errorHint = scrapeErrorHint(detail?.errorCode);
  // The provider's own words beat our paraphrase: show `lastError` first and
  // fall back to the code table only when the backend sent nothing.
  const statusReason = detail?.lastError ?? errorHint;
  // Scraped records written before the backend normalized empty lists can still
  // carry null here. A missing list must never throw: the error boundary would
  // replace the whole window with a stack trace.
  const actors = detail?.actors ?? [];
  const tags = detail?.tags ?? [];
  const titleZh = detail?.titleZh?.trim() ?? "";
  const titleZhStatus = detail?.titleZhStatus ?? "";
  const titleZhPending = titleZhStatus === "pending";
  const titleZhFailed = titleZhStatus === "failed";
  const titleZhLabel = titleZh
    ? titleZh
    : titleZhPending
      ? "翻译中…"
      : titleZhFailed
        ? "翻译失败"
        : "尚未翻译";
  const remote = video.sourceId > 0;
  const sourceOffline = remote && video.sourceOffline === true;
  const providerLabel = providerDisplayName(detail?.provider);
  const coverSourceLabel =
    video.coverSource === "scraped"
      ? providerLabel
        ? `${providerLabel} 刮削`
        : "刮削"
      : video.coverSource === "custom_frame"
        ? "用户自定义"
        : "自动帧";
  const fetchedAt = detail?.fetchedAt ? formatDateTime(detail.fetchedAt) : "";
  const playBlocked = video.status === "missing" || video.volumeOffline || sourceOffline;
  const playBlockedReason = sourceOffline
    ? `网盘「${video.sourceName || ""}」当前离线，恢复后即可播放`
    : video.volumeOffline
      ? `磁盘 ${video.volumeRoot || ""} 未接入，插回后即可播放`
      : video.status === "missing"
        ? "文件缺失，无法播放"
        : undefined;

  /** 标题下那一行：三个高价值事实，缺的项直接不出现（不写「未提供」）。 */
  const metaLine = useMemo(() => {
    const items = [
      detail?.releaseUnix ? formatReleaseDate(detail.releaseUnix) : "",
      video.durationMs ? formatDuration(video.durationMs) ?? "" : "",
      detail?.studio ?? "",
      videoResolution(video) || "",
      formatFileSize(video.fileSize) || "",
    ];
    return items.filter(Boolean).join(" · ");
  }, [detail, video]);

  const fileRows = useMemo<[string, string][]>(() => {
    const rows: [string, string][] = [
      ["文件名", video.fileName],
      ["大小", formatFileSize(video.fileSize) || "未提供"],
      ["时长", formatDuration(video.durationMs) || "未提供"],
      ["分辨率", videoResolution(video) || "未提供"],
      ["帧率", formatFrameRate(video.frameRate) || "未提供"],
      ["比特率", formatBitrate(video.bitrate) || "未提供"],
      [
        "文件状态",
        video.volumeOffline
          ? "磁盘未接入"
          : remote && video.sourceOffline
            ? "网盘离线"
            : video.status === "missing"
              ? "文件缺失"
              : "可用",
      ],
      ["最近播放", video.lastOpenedAt ? formatDateTime(video.lastOpenedAt) : "从未播放"],
      ["稍后再看", video.watchLaterAt > 0 ? "已加入" : "未加入"],
    ];
    if (remote) rows.push(["网盘", video.sourceName || "已配置连接"]);
    return rows;
  }, [remote, video]);

  const saveOverride = async () => {
    if (mode === "manual" && !code.trim()) {
      setActionError("请输入手动番号。");
      return;
    }
    setSaving(true);
    setActionError(null);
    try {
      await setVideoJavOverride(video.id, mode, mode === "manual" ? code.trim() : "");
      // The write is the record: let the form follow it again.
      setFormTouched(false);
      jav.reload();
      onVideoChanged();
    } catch (e) {
      setActionError(String(e));
    } finally {
      setSaving(false);
    }
  };

  const translateTitle = async () => {
    setTranslating(true);
    setActionError(null);
    try {
      // Queue only: the translation runs in the background and the panel
      // follows it through the scrape update event.
      await translateVideoTitle(video.id);
      jav.reload();
    } catch (e) {
      setActionError(String(e));
    } finally {
      setTranslating(false);
    }
  };

  const scrape = async () => {
    if (mode === "skip") return;
    setScraping(true);
    setActionError(null);
    try {
      await scrapeVideoJav(video.id, true);
      // The scrape itself reports back through the backend's event; this read
      // just makes the first screen update land immediately.
      jav.reload();
    } catch (e) {
      setActionError(String(e));
    } finally {
      setScraping(false);
    }
  };

  const codeForCopy = detail?.code ?? video.javCode ?? "";
  const menuItems: DropdownMenuOption[] = [
    {
      label: "编辑信息",
      icon: <Icon name="pencil" />,
      onClick: () => onAction?.("edit"),
      isDisabled: onAction === undefined,
    },
    {
      label: remote ? "在 OpenList 中打开" : "在文件管理器中定位",
      icon: <Icon name="folder" />,
      onClick: () => onAction?.("openFolder"),
      isDisabled: onAction === undefined,
    },
    {
      label: "复制番号",
      icon: <Icon name="hash" />,
      onClick: () => onAction?.("copyCode"),
      isDisabled: onAction === undefined || codeForCopy === "",
    },
    {
      label: remote ? "复制网盘路径" : "复制路径",
      icon: <Icon name="link" />,
      onClick: () => onAction?.("copyPath"),
      isDisabled: onAction === undefined,
    },
    { type: "divider" },
    {
      label: "移入回收站",
      variant: "destructive",
      onClick: () => onAction?.("remove"),
      isDisabled: onAction === undefined,
    },
  ];

  return (
    <section
      aria-label="视频详情"
      className="@container flex min-h-full w-full min-w-0 select-text flex-col pb-8"
    >
      <header className="flex flex-col gap-2.5 border-b border-[var(--border)] pb-4">
        <div className="flex flex-wrap items-center gap-2">
          {codeForCopy && <Badge label={codeForCopy} variant="neutral" />}
          {video.mosaicRestored && <Badge label="马赛克破解" variant="purple" />}
          {video.backedUp && <Badge label="已备份" variant="success" />}
        </div>

        <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
          <h2 className="min-w-0 break-words text-2xl leading-8 font-semibold">
            {videoDisplayName(video)}
          </h2>
          <div className="flex min-w-0 max-w-full shrink-0 flex-wrap items-center gap-2">
            {onPlay && (
              <Button
                disabled={playBlocked}
                onClick={onPlay}
                title={playBlockedReason ?? (remote ? "在 OpenList 中打开播放" : "用系统默认播放器播放")}
                variant="primary"
              >
                ▶ 播放
              </Button>
            )}
            <Button
              className={
                video.watchLaterAt > 0
                  ? "border-[rgba(179,162,255,0.36)] bg-[var(--accent-bg)] text-[var(--accent-text)]"
                  : undefined
              }
              icon={<Icon className="size-4" name="clock" />}
              onClick={() => onToggleWatchLater(video.id)}
              title={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
            >
              {video.watchLaterAt > 0 ? "已加入稍后再看" : "稍后再看"}
            </Button>
            {onAddToPlaylist ? (
              <Button
                icon={<Icon className="size-4" name="list" />}
                onClick={() => onAddToPlaylist(video)}
                title="加入一个或多个片单"
              >
                加入片单…
              </Button>
            ) : null}
            <Button
              disabled={scraping || saving || mode === "skip"}
              onClick={() => void scrape()}
              title={mode === "skip" ? "刮削模式是“跳过刮削”" : "重新刮削这部影片"}
            >
              {scraping ? "重新刮削中…" : "重新刮削"}
            </Button>
            <MoreMenu
              items={menuItems}
              label="更多操作"
              size="sm"
              variant="secondary"
            />
          </div>
        </div>

        {metaLine && <p className="text-xs leading-5 text-[var(--muted)]">{metaLine}</p>}
      </header>

      {error ? (
        <div className="mt-4">
          <Banner
            endContent={
              <Button
                onClick={() => {
                  setActionError(null);
                  jav.reload();
                }}
                size="sm"
              >
                重试
              </Button>
            }
            status="error"
            title={error}
          />
        </div>
      ) : null}

      {jav.loading ? (
        <div className="flex min-h-[320px] items-center justify-center">
          <Spinner label="加载详情中…" size="lg" />
        </div>
      ) : (
        <div className="mt-4 grid min-w-0 grid-cols-[minmax(0,1fr)] gap-4 @min-[1152px]:grid-cols-[minmax(0,1fr)_372px] @min-[1152px]:gap-6">
          {/* 左栏（宽屏）/ 单列里的看片区块（窄屏，order 决定方案 B 的顺序） */}
          <div className="contents min-w-0 @min-[1152px]:flex @min-[1152px]:flex-col @min-[1152px]:gap-3">
            <figure className="order-[1] m-0 min-w-0">
              <ClickableCard
                className="mx-auto block w-fit"
                label="查看封面大图"
                onClick={() => setCoverPreviewOpen(true)}
                padding={0}
              >
                {/* `w-fit` 让媒体底跟着封面走：高度 440（原来的 220 ×2），宽度由图片
                    按原比例决定；`max-h`/`max-w-full` 保证矮窗口与窄栏里都装得下。 */}
                <MediaWell className="h-[440px] max-h-[75vh] w-fit max-w-full p-2" src={videoCoverURL(video)} />
              </ClickableCard>
              <figcaption className="mt-1.5 text-center text-[11px] text-[var(--faint)]">
                当前封面：{coverSourceLabel}
                <span className="text-[var(--muted)]"> · 点击封面查看大图</span>
              </figcaption>
            </figure>

            <div className="order-[3] grid min-w-0 gap-3 sm:grid-cols-2">
              <FactCard meta={actors.length > 0 ? `${actors.length}` : undefined} title="演员">
                {actors.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {actors.map((actor) => (
                      <Button
                        className="rounded-full"
                        disabled={onSelectActor === undefined}
                        key={actor}
                        onClick={onSelectActor ? () => onSelectActor(actor) : undefined}
                        size="sm"
                        title={`查看 ${actor} 出演的全部影片`}
                      >
                        {actor}
                      </Button>
                    ))}
                  </div>
                ) : (
                  <p className="text-xs text-[var(--muted)]">
                    {detail ? "未提供" : "刮削后自动填充"}
                  </p>
                )}
              </FactCard>

              <FactCard meta={tags.length > 0 ? `${tags.length}` : undefined} title="标签">
                {tags.length > 0 ? (
                  <div className="flex flex-wrap gap-1.5">
                    {tags.map((tag) => (
                      <Badge key={tag} label={tag} variant="neutral" />
                    ))}
                  </div>
                ) : (
                  <p className="text-xs text-[var(--muted)]">
                    {detail ? "未提供" : "刮削后自动填充"}
                  </p>
                )}
              </FactCard>
            </div>

            <div className="order-[5] min-w-0">
              <HighlightMomentsSection video={video} />
            </div>

            <div className="order-[9] min-w-0">
              <SimilarVideos onOpen={onOpen} videoId={video.id} />
            </div>
          </div>

          {/* 右栏（宽屏）/ 单列里的状态与设置（窄屏排在最前、精彩时刻之后） */}
          <div className="contents min-w-0 @min-[1152px]:flex @min-[1152px]:flex-col @min-[1152px]:gap-3">
            <section className="order-[0] min-w-0">
              <StatusLine
                endContent={
                  <Badge
                    label={statusLabel}
                    variant={
                      statusTone === "success" ? "success" : statusTone === "danger" ? "error" : "neutral"
                    }
                  />
                }
                tone={statusTone}
              >
                <p className="truncate text-xs leading-5 text-[var(--text)]">
                  {providerLabel ? `${providerLabel} · ` : ""}
                  {fetchedAt ? `${fetchedAt} 抓取` : "尚未抓取"}
                </p>
                <p className="truncate text-[11px] leading-4 text-[var(--muted)]">
                  {statusReason
                    ? `${errorLabel ? `${errorLabel} · ` : ""}${statusReason}`
                    : `尝试 ${task ? `${task.attempts}/${task.maxAttempts}` : "0/3"} · ${detail?.nextRetryAt ? `下次重试 ${formatDateTime(detail.nextRetryAt)}` : "上次刮削记录见任务页"}`}
                </p>
              </StatusLine>
              <div className="mt-1.5 flex flex-wrap items-center gap-2">
                {(effectiveStatus === "retryable" ||
                  effectiveStatus === "not_found" ||
                  effectiveStatus === "blocked") && (
                  <Button onClick={() => void scrape()} size="sm">
                    重试
                  </Button>
                )}
                {detail?.errorCode === "provider_auth" && (
                  <Button onClick={onOpenSettings} size="sm">
                    前往 JavBus 设置
                  </Button>
                )}
                {onAction && (
                  <Button
                    className="h-auto px-0 text-[11px] font-normal text-[var(--accent)]"
                    onClick={() => onAction("openTasks")}
                    variant="ghost"
                  >
                    在任务中查看
                  </Button>
                )}
                {task && (
                  <span className={`${statusLineMetaClass} ml-auto`}>
                    尝试 {task.attempts}/{task.maxAttempts}
                  </span>
                )}
              </div>
            </section>

            <div className="order-[2] flex min-w-0 flex-col gap-2">
              <JavDBRatingCard snapshot={javdb} />
              <JavDBCommentsCard
                onOpenSettings={onOpenSettings}
                onRefresh={() => void syncJavDB()}
                onRetry={() => void syncJavDB()}
                retrying={syncingJavDB}
                snapshot={javdb}
              />
              {javdbActionError ? (
                <p className="m-0 text-[11px] leading-4 text-[var(--danger)]">{javdbActionError}</p>
              ) : null}
            </div>

            <section className="order-[4] min-w-0 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3">
              <h3 className="text-xs font-semibold">更多信息</h3>
              <div className="mt-2 flex flex-col gap-1.5">
                <MetaRow label="中文译名">{titleZhLabel}</MetaRow>
                <MetaRow label="原文标题">{valueOrUnknown(detail?.title)}</MetaRow>
                <MetaRow label="制作商">{valueOrUnknown(detail?.studio)}</MetaRow>
                <MetaRow label="系列">{valueOrUnknown(detail?.series)}</MetaRow>
                <MetaRow label="发行日期">{formatReleaseDate(detail?.releaseUnix)}</MetaRow>
                <MetaRow label="是否无码">
                  {detail?.isUncensored === undefined ? "未提供" : detail.isUncensored ? "是" : "否"}
                </MetaRow>
                <MetaRow label="数据来源">{providerLabel || "未提供"}</MetaRow>
                <MetaRow label="抓取时间">{fetchedAt || "未提供"}</MetaRow>
              </div>
              {detail?.title?.trim() && (
                <div className="mt-2.5 border-t border-[var(--border)] pt-2.5">
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      disabled={translating || titleZhPending}
                      onClick={() => void translateTitle()}
                      size="sm"
                      title="使用「设置 → 片名翻译」中配置的 LLM 翻译片名"
                    >
                      {translating ? "提交中…" : titleZh ? "重新翻译" : "翻译片名"}
                    </Button>
                    <span className="text-[11px] text-[var(--faint)]">
                      由 LLM 生成，需先在「设置 → 片名翻译」配置
                    </span>
                  </div>
                  {titleZhFailed && detail.titleZhError && (
                    <p className="mt-1.5 text-[11px] text-[var(--danger)]">{detail.titleZhError}</p>
                  )}
                </div>
              )}
            </section>

            <section className="order-[6] min-w-0 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3">
              <h3 className="text-xs font-semibold">文件信息</h3>
              <div className="mt-2 flex flex-col gap-1">
                {fileRows.map(([label, value]) => (
                  <MetaRow key={label} label={label}>
                    {value}
                  </MetaRow>
                ))}
                <MetaRow label={remote ? "网盘路径" : "路径"}>
                  <Button
                    className="h-auto justify-start px-0 text-left font-normal"
                    onClick={() => {
                      // The path is also the text users most want to copy. A drag
                      // that selects it still ends with a click on this button;
                      // reveal the file only for a plain click.
                      if (hasActiveSelection()) return;
                      onAction?.("openFolder");
                    }}
                    size="sm"
                    title={remote ? "在 OpenList 网页中打开" : "在文件管理器中定位该文件"}
                    variant="ghost"
                  >
                    {remote ? video.remotePath : video.path}
                  </Button>
                </MetaRow>
              </div>
              <p className="mt-2 text-[11px] text-[var(--faint)]">
                {remote ? "点击路径可在 OpenList 中打开" : "点击路径可在文件管理器中定位该文件"}
              </p>
            </section>

            <section className="order-[6] min-w-0 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3">
              <h3 className="text-xs font-semibold">队列规则</h3>
              <p className="mt-1.5 text-[11px] leading-[1.7] text-[var(--muted)]">
                稍后再看只记录用户主动选择的影片，不保存播放进度，也不会在播放后自动移除。移入回收站后隐藏，恢复收藏时状态仍在。
              </p>
            </section>

            <div className="order-[7] min-w-0">
              <Disclosure
                label="番号与刮削模式"
                onOpenChange={setOverrideOpen}
                open={overrideOpen}
                summary="自动识别 / 手动番号 / 跳过刮削 · 仅改本片"
              >
              <div className="mt-2">
                <RadioList
                  label="刮削模式"
                  onChange={(value) => {
                    setMode(value as OverrideMode);
                    setFormTouched(true);
                  }}
                  orientation="horizontal"
                  value={mode}
                >
                  <RadioListItem label="自动识别" value="auto" />
                  <RadioListItem label="手动番号" value="manual" />
                  <RadioListItem label="跳过刮削" value="skip" />
                </RadioList>
              </div>
              {mode === "manual" && (
                <Input
                  aria-label="番号"
                  className="mt-2"
                  onChange={(e) => {
                    setCode(e.target.value);
                    setFormTouched(true);
                  }}
                  placeholder="例如：SMD-133"
                  autoComplete="off"
                  spellCheck={false}
                  value={code}
                />
              )}
              <div className="mt-2.5 flex flex-wrap items-center gap-2">
                <Button disabled={saving || scraping} onClick={() => void saveOverride()} size="sm" variant="primary">
                  {saving ? "保存并执行中…" : "保存设置"}
                </Button>
                <span className="text-[11px] text-[var(--faint)]">
                  {mode === "skip" ? "跳过后不会再自动刮削。" : "自动识别失败时可手动填番号。"}
                </span>
              </div>
              </Disclosure>
            </div>
          </div>
        </div>
      )}

      <Dialog
        label="封面大图"
        onOpenChange={setCoverPreviewOpen}
        open={coverPreviewOpen}
        width="min(900px, calc(100vw - 48px))"
      >
        <DialogContent className="p-4">
          <DialogCloseButton />
          <MediaWell className="max-h-[calc(100vh-128px)] min-h-[240px] p-2" src={videoCoverURL(video)} />
        </DialogContent>
      </Dialog>
    </section>
  );
}
