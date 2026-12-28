import { useCallback, useState, type ReactNode } from "react";
import {
  Badge,
  ClickableCard,
  EmptyState,
  IconButton,
  MetadataList,
  MetadataListItem,
  Section,
  Spinner,
  Text,
  Toolbar,
} from "../../ui/astryx";

import type { JavDetail, Video } from "../../types";
import {
  formatBitrate,
  formatDuration,
  formatFileSize,
  formatFrameRate,
  videoResolution,
} from "../../utils/format";
import { formatDateTime, formatReleaseDate } from "../../utils/datetime";
import { providerDisplayName } from "../../utils/providerName";
import {
  scrapeErrorHint,
  scrapeErrorLabel,
  scrapeStatusLabel,
  scrapeStatusTone,
} from "../../utils/scrapeStatus";
import { client, coverURL, getVideo } from "../../services/web";
import { invalidate } from "../../services/live";
import { useLiveQuery } from "../../hooks/useLiveQuery";
import { videoName } from "../videoDisplay";
import { Button } from "../../ui/button";
import { Dialog, DialogContent } from "../../ui/dialog";
import { Disclosure } from "../../ui/disclosure";
import { MediaWell } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { StatusLine, statusLineMetaClass } from "../../ui/status-line";
import { SubtitleBadge } from "../../ui/subtitle-badge";
import { SimilarVideos } from "./SimilarVideos";
import { HighlightMoments } from "./HighlightMoments";
import { JavDBCommentsCard, JavDBRatingCard } from "../../views/javdb/JavDBSections";

/** 刮削元数据（「更多信息」展开后看到的那几行）。 */
function javRows(d: JavDetail): [string, string][] {
  return [
    ["番号", d.code || "未提供"],
    ["标题", d.title || "未提供"],
    [
      "中文译名",
      d.titleZh?.trim() ||
        (d.titleZhStatus === "pending" ? "翻译中…" : d.titleZhStatus === "failed" ? "翻译失败" : "尚未翻译"),
    ],
    ["制作商", d.studio || "未提供"],
    ["系列", d.series || "未提供"],
    ["发行日期", formatReleaseDate(d.releaseUnix)],
    ["时长", d.durationMin ? `${d.durationMin} 分钟` : "未提供"],
    ["数据来源", providerDisplayName(d.provider) || "未提供"],
    ["抓取时间", d.fetchedAt ? formatDateTime(d.fetchedAt) : "未提供"],
    ["是否无码", d.isUncensored == null ? "未提供" : d.isUncensored ? "是" : "否"],
  ];
}

/**
 * A favorite's detail screen. Reads exactly what the desktop
 * VideoDetailPanel reads (video + JAV metadata + scrape task), but lays it out
 * as one scrollable phone column and replaces the desktop's scrape/cover
 * controls with a read-only status line — scraping and cover picking stay on
 * the desktop.
 *
 * 版面与桌面 1100 档是同一份结构（状态行 → 封面 → 演员/标签 → 更多信息 → 精彩时刻 →
 * 文件信息），只是交互形态不同：桌面用弹窗与右键菜单，这里用整屏与抽屉。所以手机上的
 * 状态也是中文标签 + 语义色点（`scrapeStatus` 那份），不再把后端枚举原样打出来。
 *
 * The screen addresses a favorite by id rather than receiving an object: a
 * detail URL can be opened (or refreshed) without a list behind it, so the
 * screen fetches the record itself through a live query — an edit saved in a
 * sheet the shell owns, or a like, reaches it without a refresh prop.
 */
export function VideoDetailView({
  videoId,
  onBack,
  onPlay,
  onChoosePlayer,
  onToggleWatchLater,
  onSelectActor,
  onOpenVideo,
  onEdit,
  onAddToPlaylist,
}: {
  videoId: number;
  onBack: () => void;
  onPlay: (v: Video) => void;
  onChoosePlayer: (v: Video) => void;
  onToggleWatchLater: (v: Video) => void;
  onSelectActor: (name: string) => void;
  /** Open a 类似影片 recommendation: the shell pushes that detail screen. */
  onOpenVideo: (v: Video) => void;
  onEdit: (v: Video) => void;
  onAddToPlaylist: (v: Video) => void;
}) {
  const [lightbox, setLightbox] = useState(false);
  const [busy, setBusy] = useState(false);
  const [moreInfoOpen, setMoreInfoOpen] = useState(false);

  // One query for the whole screen: the record, its scraped metadata and its
  // scrape task. Keyed by id, so a different favorite never shows the previous
  // one's data; invalidated by every write the shell performs.
  const fetchDetail = useCallback(async () => {
    const video = await getVideo(videoId);
    // A metadata failure must not hide the file info: the status section simply
    // reports "not scraped".
    const [detail, task, javdb] = await Promise.all([
      client.videoJav(videoId).catch(() => null),
      client.videoJavTask(videoId).catch(() => null),
      client.javdbSnapshot(videoId).catch(() => null),
    ]);
    return { video, detail, task, javdb };
  }, [videoId]);

  const { data, error, reload } = useLiveQuery(fetchDetail, `video:${videoId}`);
  const v = data?.video ?? null;
  const detail = data?.detail ?? null;
  const task = data?.task ?? null;
  const javdb = data?.javdb ?? null;

  const like = useCallback(async () => {
    if (!v) return;
    setBusy(true);
    try {
      await client.likeVideo(v.id);
      invalidate();
    } finally {
      setBusy(false);
    }
  }, [v]);

  // A detail URL can outlive its favorite (a deep link to a removed record, a
  // refresh after removal). Keep the back arrow usable instead of rendering a
  // blank screen.
  if (!v) {
    return (
      <div className="flex h-full flex-col">
        <DetailHeader onBack={onBack} title="视频详情" />
        {error ? (
          <EmptyState actions={<Button onClick={reload} variant="primary">重试</Button>} description={error} title="加载失败" />
        ) : (
          <div className="flex items-center justify-center py-20"><Spinner label="正在加载…" size="lg" /></div>
        )}
      </div>
    );
  }

  const effectiveStatus = task?.status || detail?.scrapeStatus;
  const statusTone = scrapeStatusTone(effectiveStatus);
  const errorLabel = scrapeErrorLabel(detail?.errorCode);
  const statusReason =
    detail?.lastError ?? scrapeErrorHint(detail?.errorCode) ?? (errorLabel ? errorLabel : null);
  const providerLabel = providerDisplayName(detail?.provider);
  const fetchedAt = detail?.fetchedAt ? formatDateTime(detail.fetchedAt) : "";
  // 状态行说人话：`已刮削 · JavBus · 2025-10-09 15:53`，不是 `状态：done`。
  const statusSummary = effectiveStatus
    ? [scrapeStatusLabel(effectiveStatus), providerLabel, fetchedAt].filter(Boolean).join(" · ")
    : "尚未刮削 · 可在桌面端发起刮削";
  const coverSourceLabel =
    v.coverSource === "scraped"
      ? providerLabel
        ? `${providerLabel} 刮削`
        : "刮削"
      : v.coverSource === "custom_frame"
        ? "用户自定义"
        : "自动帧";
  // Legacy scrape rows can arrive with null actor/tag lists; the panel must
  // render regardless, so treat a missing list as empty.
  const actors = detail?.actors ?? [];
  const tags = detail?.tags ?? [];

  const fileRows: [string, string][] = [
    ["文件名", v.fileName],
    ["大小", formatFileSize(v.fileSize) || "未提供"],
    ["时长", formatDuration(v.durationMs) || "未提供"],
    ["分辨率", videoResolution(v) || "未提供"],
    ["帧率", formatFrameRate(v.frameRate) || "未提供"],
    ["比特率", formatBitrate(v.bitrate) || "未提供"],
    ["视频编码", v.videoCodec ? v.videoCodec.toUpperCase() : "未提供"],
    ["音频编码", v.audioCodec ? v.audioCodec.toUpperCase() : "无音轨"],
    ["最近播放", v.lastOpenedAt ? formatDateTime(v.lastOpenedAt) : "从未播放"],
    [v.sourceId > 0 ? "网盘路径" : "路径", v.sourceId > 0 ? v.remotePath : v.path],
  ];
  if (v.sourceId > 0) fileRows.push(["网盘", v.sourceName || "已配置连接"]);

  return (
    // 详情页是阅读面：正文可以长按选中、走系统的「拷贝」菜单。壳层其余部分
    // 仍然禁选，避免点卡片或滚动时误选 UI 文本（见 mobile.css）。
    <div className="flex h-full select-text flex-col">
      <DetailHeader
        badge={
          <>
            {v.mosaicRestored ? <Badge label="马赛克破解" variant="purple" /> : null}
            <SubtitleBadge compact={false} hasZh={v.hasZh} />
          </>
        }
        onBack={onBack}
        onEdit={() => onEdit(v)}
        title={videoName(v)}
      />

      <div className="scroll-area flex-1 px-4 pb-8 pt-3" data-scroll-key="main">
        <div className="flex flex-col gap-4 md:flex-row md:items-start">
          <div className="min-w-0 md:flex-[2_1_0%]">
            <ClickableCard
              className="block w-full"
              label="查看封面"
              onClick={() => setLightbox(true)}
              padding={0}
              variant="default"
            >
              <MediaWell className="max-h-[420px] min-h-[180px] w-full" src={coverURL(v)} />
            </ClickableCard>
            <p className="mt-1.5 text-[11px] text-[var(--faint)]">
              当前封面：{coverSourceLabel}
              <span className="text-[var(--muted)]"> · 点击看大图</span>
            </p>
          </div>

          <div className="min-w-0 break-words md:flex-[1_1_0%]">
            <div className="flex gap-2">
              <Button
                className="flex-1 py-3"
                disabled={v.status === "missing" || v.volumeOffline || v.sourceOffline}
                onClick={() => onPlay(v)}
                variant="primary"
              >
                ▶ 播放
              </Button>
              <Button
                disabled={busy}
                icon={<Icon className="size-4" name="heart" />}
                onClick={() => void like()}
                variant="default"
              >
                {v.likeCount > 0 ? v.likeCount : "点赞"}
              </Button>
              <Button
                className={
                  v.watchLaterAt > 0
                    ? "border-[rgba(179,162,255,0.36)] bg-[var(--accent-bg)] text-[var(--accent-text)]"
                    : undefined
                }
                icon={<Icon className="size-4" name="clock" />}
                onClick={() => onToggleWatchLater(v)}
                tooltip={v.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
              >
                {v.watchLaterAt > 0 ? "已加入" : "稍后"}
              </Button>
            </div>
            {v.volumeOffline ? (
              <p className="mt-2 text-xs text-[var(--muted)]">
                磁盘 {v.volumeRoot || ""} 未接入，插回移动硬盘后即可播放。
              </p>
            ) : v.sourceOffline ? (
              <p className="mt-2 text-xs text-[var(--muted)]">
                网盘「{v.sourceName || "连接"}」当前离线，恢复后即可播放。
              </p>
            ) : null}
            <Button
              className="mt-2 w-full"
              disabled={v.status === "missing" || v.volumeOffline || v.sourceOffline || v.sourceId > 0}
              onClick={() => onChoosePlayer(v)}
              size="sm"
              variant="ghost"
            >
              播放器选项
            </Button>
            <Button
              className="mt-2 w-full border-[rgba(124,92,255,0.45)] bg-[rgba(124,92,255,0.12)] text-[var(--accent-text)]"
              icon={<Icon className="size-4" name="list" />}
              onClick={() => onAddToPlaylist(v)}
            >
              加入片单…
            </Button>

            {/* 备注是纯文本：它是用户写下的一句话，不是可编辑的表单，不该有输入框的方框。 */}
            {v.notes ? (
              <p className="mt-4 whitespace-pre-wrap text-sm leading-relaxed text-[var(--muted)]">
                {v.notes}
              </p>
            ) : null}

            <div className="mt-4">
              <StatusLine
                endContent={
                  <span className={statusLineMetaClass}>
                    尝试 {task ? `${task.attempts}/${task.maxAttempts}` : "0/3"}
                  </span>
                }
                tone={statusTone}
              >
                <p className="truncate text-xs text-[var(--text)]">{statusSummary}</p>
                {statusReason ? (
                  <p className="mt-0.5 line-clamp-2 text-[11px] text-[var(--danger)]">{statusReason}</p>
                ) : null}
              </StatusLine>
            </div>

            <div className="mt-3">
              <JavDBRatingCard platform="mobile" snapshot={javdb} />
            </div>
            <div className="mt-2.5">
              <JavDBCommentsCard platform="mobile" snapshot={javdb} />
            </div>

            {detail && (
              <div className="mt-2.5">
                <Disclosure
                  label="更多信息"
                  onOpenChange={setMoreInfoOpen}
                  open={moreInfoOpen}
                  summary="系列 · 来源 · 抓取时间 · 是否无码"
                >
                  <MetadataList label={{ position: "start", width: 64 }}>
                    {javRows(detail).map(([label, value]) => (
                      <MetadataListItem key={label} label={label}>{value}</MetadataListItem>
                    ))}
                  </MetadataList>
                </Disclosure>
              </div>
            )}

            {actors.length > 0 ? (
              <MetaSection title="演员">
                <div className="flex flex-wrap gap-2">
                  {actors.map((name) => (
                    <Button
                      className="rounded-full"
                      key={name}
                      onClick={() => onSelectActor(name)}
                      size="sm"
                      variant="default"
                    >
                      {name}
                    </Button>
                  ))}
                </div>
              </MetaSection>
            ) : null}

            {tags.length > 0 ? (
              <MetaSection title="标签">
                <div className="flex flex-wrap gap-2">
                  {tags.map((tag) => <Badge key={tag} label={tag} variant="neutral" />)}
                </div>
              </MetaSection>
            ) : null}

            {/* 精彩时刻放在刮削元数据（含演员/标签）之后、文件信息之前：手机上一屏
                先读到片名与资料，再看到图，最后才是编码、路径这类技术细节。 */}
            <HighlightMoments videoId={videoId} />

            <MetaSection title="文件信息">
              <MetadataList label={{ position: "start", width: 64 }}>
                {fileRows.map(([label, value]) => (
                  <MetadataListItem key={label} label={label}>{value}</MetadataListItem>
                ))}
              </MetadataList>
            </MetaSection>
          </div>
        </div>

        <SimilarVideos onOpen={onOpenVideo} videoId={videoId} />
      </div>

      <Dialog label="封面预览" onOpenChange={setLightbox} open={lightbox} width="min(92vw, 900px)">
        <DialogContent className="p-2">
          <MediaWell className="max-h-[80vh] min-h-[240px] w-full" src={coverURL(v)} />
        </DialogContent>
      </Dialog>
    </div>
  );
}

function DetailHeader({
  title,
  badge,
  onBack,
  onEdit,
}: {
  title: string;
  badge?: ReactNode;
  onBack: () => void;
  onEdit?: () => void;
}) {
  return (
    <Toolbar
      centerContent={
        <div className="flex min-w-0 items-center gap-1.5">
          <span className="min-w-0 text-sm font-medium">
            <Text color="inherit" maxLines={1} type="inherit">{title}</Text>
          </span>
          {badge}
        </div>
      }
      className="border-b border-[var(--border)] px-2 py-1"
      endContent={
        onEdit ? <Button onClick={onEdit} variant="ghost">编辑</Button> : null
      }
      label="视频详情"
      size="sm"
      startContent={
        <IconButton
          icon={<Icon className="size-4" name="arrow-left" />}
          label="返回"
          onClick={onBack}
          size="sm"
          tooltip="返回"
          variant="ghost"
        />
      }
    />
  );
}

function MetaSection({ title, children }: { title?: string; children: ReactNode }) {
  return (
    <Section className="mt-5" padding={0} variant="transparent">
      {title ? (
        <div className="mb-2 text-xs font-medium uppercase tracking-wide text-[var(--muted)]">
          {title}
        </div>
      ) : null}
      {children}
    </Section>
  );
}
