import { useEffect, useRef, useState } from "react";

import type { Video } from "../../types";
import { coverURL } from "../../services/web";
import { MOBILE_BATCH_SIZE, useInfiniteList } from "../../hooks/useInfiniteList";
import { videoName } from "../videoDisplay";
import { formatDateTime } from "../../utils/datetime";
import { formatFileSize } from "../../utils/format";
import { ConfirmSheet } from "../../ui/sheet";
import { remainingDays, useTrash } from "../../views/trash/useTrash";
import {
  EmptyState,
  List,
  ListItem,
  SegmentedControl,
  SegmentedControlItem,
  Spinner,
} from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { InfiniteListFooter } from "../../ui/infinite-list-footer";
import { scrollToTop } from "../../utils/scroll";

/**
 * The phone's recycle bin. Removing a favorite anywhere (desktop or phone) only
 * moves it here; restoring it brings back the exact record with its groups,
 * likes and scraped metadata. 彻底删除 never touches the source video.
 */
export function TrashView({
  onToast,
}: {
  onToast: (message: string, tone?: "info" | "error") => void;
}) {
  const {
    mode,
    setMode,
    trashVideos,
    archivedVideos,
    videos,
    retentionDays,
    totalSize,
    loading,
    error,
    reload,
    busyId,
    emptying,
    clearingArchive,
    restore,
    purge,
    empty,
    clearArchive,
  } = useTrash((notice) =>
    onToast(
      // The phone has no detail rows, so the first detail rides along with the
      // message when there is one.
      notice.details?.length ? `${notice.text}：${notice.details[0]}` : notice.text,
      notice.kind === "error" ? "error" : "info",
    ),
  );

  // Which sheet is open is presentation, not data.
  const [target, setTarget] = useState<Video | null>(null);
  const [emptyOpen, setEmptyOpen] = useState(false);
  const [archiveOpen, setArchiveOpen] = useState(false);
  // The phone disables every row while one write runs.
  const busy = busyId !== null || emptying || clearingArchive;

  const listKey = `mobile:trash:${mode}`;
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: videos.length,
    listKey,
    batchSize: MOBILE_BATCH_SIZE,
    sentinelRef,
  });
  const visibleVideos = videos.slice(0, list.loadedCount);
  const firstListKey = useRef(true);
  useEffect(() => {
    if (firstListKey.current) {
      firstListKey.current = false;
      return;
    }
    scrollRef.current?.scrollTo({ top: 0 });
  }, [listKey]);
  if (loading) return <div className="flex items-center justify-center py-20"><Spinner label={mode === "archive" ? "加载归档…" : "加载回收站…"} size="lg" /></div>;
  if (error && videos.length === 0) {
    return <EmptyState actions={<Button onClick={reload} variant="primary">重试</Button>} description={error} title="加载失败" />;
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto" ref={scrollRef}>
      <div className="border-b border-[var(--border)] px-4 py-2.5">
        <SegmentedControl className="w-full" label="归档与回收站" onChange={(value) => setMode(value as "trash" | "archive")} value={mode}>
          <SegmentedControlItem label={`归档 ${archivedVideos.length}`} value="archive" />
          <SegmentedControlItem label={`回收站 ${trashVideos.length}`} value="trash" />
        </SegmentedControl>
        <div className="mt-2 flex items-center gap-2 text-[11px] text-[var(--muted)]">
          <span>
            {videos.length} 项{totalSize > 0 ? ` · ${formatFileSize(totalSize)}` : ""}
            {mode === "trash" ? ` · 保留 ${retentionDays} 天` : " · 长期保留"}
          </span>
          <Button
            className="ml-auto text-[var(--danger)]"
            disabled={videos.length === 0 || busy}
            onClick={() => (mode === "trash" ? setEmptyOpen(true) : setArchiveOpen(true))}
            size="sm"
            variant="ghost"
          >
            {mode === "trash" ? "清空回收站" : "清空归档"}
          </Button>
        </div>
      </div>

      {videos.length === 0 ? (
        <EmptyState
          description={
            mode === "archive"
              ? "停用网盘来源后，它的收藏会长期保留在这里，不参与普通回收站的自动清理。"
              : `从收藏中移除的影片会先来到这里，保留 ${retentionDays} 天后自动彻底清理；期间可以随时恢复。`
          }
          title={mode === "archive" ? "归档是空的" : "回收站是空的"}
        />
      ) : (
        <List className="flex flex-col">
          {visibleVideos.map((video) => (
            <TrashRow
              archived={mode === "archive"}
              busy={busy}
              key={video.id}
              retentionDays={retentionDays}
              video={video}
              onPurge={() => setTarget(video)}
              onRestore={() => void restore(video)}
            />
          ))}
        </List>
      )}

      <p className="px-4 py-4 text-[11px] leading-relaxed text-[var(--muted)]">
        这里不复制原视频；彻底删除或超期清理只删除 Muse 的收藏记录与生成的缩略图/封面，不会删除源视频或网盘文件。
        归档长期保留，直到你清空归档或单条彻底删除。
      </p>

      <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
      <InfiniteListFooter
        hasMore={list.hasMore}
        loaded={list.loadedCount}
        loading={list.isLoading}
        onBackToTop={() => scrollToTop(scrollRef.current)}
        total={videos.length}
        unit="项"
        variant="mobile"
      />

      <ConfirmSheet
        busy={busy}
        confirmLabel="彻底删除"
        danger
        message="只删除 Muse 的收藏记录与生成的缩略图/封面；原始视频文件不会被删除。此操作无法撤销。"
        onClose={() => setTarget(null)}
        onConfirm={() => {
          const video = target;
          setTarget(null);
          if (video) void purge(video);
        }}
        open={target !== null}
        title={`彻底删除「${target ? videoName(target) : ""}」？`}
      />

      <ConfirmSheet
        busy={busy}
        confirmLabel="清空回收站"
        danger
        message={`将彻底删除回收站里的 ${trashVideos.length} 项收藏。只删除 Muse 的记录与生成的图片，原始视频文件不会被删除。`}
        onClose={() => setEmptyOpen(false)}
        onConfirm={() => {
          setEmptyOpen(false);
          void empty();
        }}
        open={emptyOpen}
        title="清空回收站？"
      />

      <ConfirmSheet
        busy={busy}
        confirmLabel="清空归档"
        danger
        message={`将彻底删除归档里的 ${archivedVideos.length} 项收藏。只删除 Muse 的记录与生成的图片，网盘源文件不会被删除。`}
        onClose={() => setArchiveOpen(false)}
        onConfirm={() => {
          setArchiveOpen(false);
          void clearArchive();
        }}
        open={archiveOpen}
        title="清空归档？"
      />
    </div>
  );
}

function TrashRow({
  video,
  retentionDays,
  busy,
  archived = false,
  onRestore,
  onPurge,
}: {
  video: Video;
  retentionDays: number;
  busy: boolean;
  archived?: boolean;
  onRestore: () => void;
  onPurge: () => void;
}) {
  const reason =
    video.deleteReason === "missing"
      ? "文件缺失自动移入"
      : video.deleteReason === "archived"
        ? "网盘归档"
        : "手动移入";
  const remaining = remainingDays(video.deletedAt, retentionDays);
  const restoreBlocked = video.sourceId > 0 && !video.sourceEnabled;
  return (
    <ListItem
      className="border-b border-[var(--border)]"
      description={
        <>
          <span>
            {archived
              ? `${reason} · 长期保留${video.sourceName ? ` · ${video.sourceName}` : ""}`
              : /* 「手动移入」是默认情况，写出来只会把这一行挤成三行；只有
                   文件缺失 / 网盘归档 这种"为什么进来的"才值得占字。 */
                `${
                  video.deleteReason === "missing" ? "文件缺失自动移入 · " : ""
                }移入于 ${video.deletedAt > 0 ? formatDateTime(video.deletedAt) : "未知时间"} · ${
                  remaining > 0 ? `${remaining} 天后清理` : "即将清理"
                }`}
          </span>
        </>
      }
      endContent={
        <span className="flex shrink-0 items-center gap-1">
          <Button
            className="whitespace-nowrap"
            disabled={busy || restoreBlocked}
            onClick={onRestore}
            size="sm"
            variant="ghost"
          >
            恢复
          </Button>
          <Button
            className="whitespace-nowrap text-[var(--danger)]"
            disabled={busy}
            onClick={onPurge}
            size="sm"
            variant="ghost"
          >
            彻底删除
          </Button>
        </span>
      }
      label={videoName(video)}
      startContent={
        <span className="block h-[50px] w-[88px] shrink-0 overflow-hidden rounded-[6px] bg-[var(--media)]">
          {video.thumbnailPath ? (
            <CoverImage className="h-full w-full" loading="lazy" src={coverURL(video)} variant="landscape" />
          ) : (
            <span className="flex h-full w-full items-center justify-center text-[var(--muted)]">
              <Icon name="archive" className="size-4" />
            </span>
          )}
        </span>
      }
    />
  );
}
