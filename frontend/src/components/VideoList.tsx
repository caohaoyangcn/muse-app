import { useRef } from "react";
import type { Video } from "../types";
import { collectionTotals, type LibraryItem } from "../utils/collections";
import { DESKTOP_BATCH_SIZE, useInfiniteList } from "../hooks/useInfiniteList";
import { useRevealInPage } from "../hooks/useRevealInPage";
import { formatDateTime } from "../utils/datetime";
import { formatDuration, formatFileSize, videoCoverURL, videoResolution } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { cn } from "../lib/utils";
import { Badge, ClickableCard, Spinner, Text, compactBadgeClass } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";
import { InfiniteListFooter } from "../ui/infinite-list-footer";
import { SubtitleBadge } from "../ui/subtitle-badge";
import { scrollToTop } from "../utils/scroll";

/**
 * 列表视图（画布 `收藏库 · 列表视图`）。
 *
 * 一行 = 96×54 封面 + 两行文字（片名 14 / 分辨率·大小 11）+ 点赞。
 * 和网格比，它牺牲封面面积换"一行看清更多条"，所以正文从一行拆成两行，
 * 时长仍然压在封面上——时长是"要不要点开"的一部分，不该挤占标题宽度。
 *
 * 密度滑杆撤掉之后这里不再按 cardSize 缩放：行的度量只有一套，就是画布上量的这套。
 *
 * 合集在列表里是 v1 的降级形态（评审：列表视图 v1 不做行内展开）：一行显示
 * 第一段，标题旁挂 `合集 · N 集`；要分段请切回网格。
 */
export default function VideoList({
  items,
  memoryKey,
  focusedKey,
  windowOwner = "self",
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
  onToggleWatchLater,
  showLastPlayed = false,
}: {
  items: LibraryItem[];
  memoryKey: string;
  /** 键盘当前落在的那一行；没有批量选择。 */
  focusedKey: string | null;
  /** `parent` 表示外层已经切好窗口并负责底栏（最近播放按日期分组时用）。 */
  windowOwner?: "self" | "parent";
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
  onToggleWatchLater: (id: number) => void;
  /** 最近播放：副行改成「最近播放于 …」。 */
  showLastPlayed?: boolean;
}) {
  const parentWindow = windowOwner === "parent";
  const revealIndex = focusedKey == null ? null : items.findIndex((item) => item.key === focusedKey);
  const listRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);

  const list = useInfiniteList({
    total: items.length,
    listKey: memoryKey,
    batchSize: DESKTOP_BATCH_SIZE,
    revealIndex: parentWindow || revealIndex == null || revealIndex < 0 ? null : revealIndex,
    sentinelRef: parentWindow ? undefined : sentinelRef,
  });
  const visibleItems = parentWindow ? items : items.slice(0, list.loadedCount);
  useRevealInPage({
    listRef,
    items: items.map((item) => ({
      id: item.kind === "video" ? item.video.id : item.members[0].id,
    })),
    startIndex: 0,
    endIndex: visibleItems.length,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });

  return (
    <div className="scroll-mt-28" ref={listRef}>
      <div className="flex flex-col gap-1.5">
        {visibleItems.map((item) => {
          const v = item.kind === "video" ? item.video : item.members[0];
          const isCollection = item.kind === "collection";
          const totals = isCollection ? collectionTotals(item.members) : null;
          const watchLaterCount = isCollection
            ? item.members.filter((member) => member.watchLaterAt > 0).length
            : v.watchLaterAt > 0
              ? 1
              : 0;
          // A detached volume is not a missing file: the row stays normal and
          // carries only the warning (see VideoCard).
          const offline = v.volumeOffline === true;
          const remote = v.sourceId > 0;
          const sourceOffline = remote && v.sourceOffline === true;
          const missing = !offline && v.status === "missing";
          const isFocused = focusedKey === item.key;
          const hasThumb = !missing && v.thumbnailPath !== "";
          const duration = formatDuration(totals ? totals.durationMs : v.durationMs);
          // 最近播放的行先报"什么时候看的"——那才是这一页的排序依据。
          const meta = [
            showLastPlayed && v.lastOpenedAt > 0 ? formatDateTime(v.lastOpenedAt) : "",
            totals
              ? [videoResolution(v), formatFileSize(totals.fileSize)].filter(Boolean).join(" · ")
              : videoResolution(v),
            totals ? "" : formatFileSize(v.fileSize),
          ]
            .filter(Boolean)
            .join(" · ");

          return (
            <ClickableCard
              className={cn(
                "group relative rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] transition-colors",
                "scroll-mt-28",
                missing && "opacity-75",
                isFocused && "shadow-[inset_0_0_0_2px_var(--accent)]",
              )}
              data-video-id={v.id}
              key={item.key}
              label={videoDisplayName(v)}
              onClick={() => onOpen(v)}
              onContextMenu={(event) => onContextMenu(event, v)}
              onDoubleClick={() => onPlay(v)}
              padding={0}
              variant="transparent"
            >
              <div className="flex min-w-0 items-center gap-3 px-3 py-2.5">
                <span className="relative block w-[96px] shrink-0 overflow-hidden rounded-md bg-[var(--media)]">
                  <span className="relative block aspect-video w-full">
                    {hasThumb ? (
                      <CoverImage className="block size-full" src={videoCoverURL(v)} variant="landscape" />
                    ) : (
                      <span className="flex size-full items-center justify-center opacity-60">
                        {missing ? (
                          <Icon className="size-5 text-[var(--danger)]" name="alert" />
                        ) : (
                          <Spinner shade="subtle" size="md" />
                        )}
                      </span>
                    )}
                    {duration ? (
                      <span className="absolute bottom-1 right-1">
                        <Badge
                          className={cn(compactBadgeClass, "border-transparent bg-black/75 text-white")}
                          label={duration}
                        />
                      </span>
                    ) : null}
                    {!isCollection && v.javdbRating > 0 ? (
                      <span
                        className="absolute left-1 top-1 inline-flex items-center gap-0.5 rounded-full bg-black/75 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-[#f2c94c]"
                        title={`JavDB 评分 ${v.javdbRating.toFixed(2)} / 5${v.javdbRatingCount > 0 ? `（${v.javdbRatingCount} 人评价）` : ""}`}
                      >
                        <span aria-hidden="true">★</span>
                        <span className="tabular-nums">{v.javdbRating.toFixed(2)}</span>
                      </span>
                    ) : null}
                  </span>
                </span>

                <span className="flex min-w-0 flex-1 flex-col gap-0.5" title={remote ? v.remotePath : v.path}>
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="min-w-0 text-[14px] leading-[22px]">
                      <Text color="inherit" maxLines={1} type="inherit">
                        {videoDisplayName(v)}
                      </Text>
                    </span>
                    {isCollection ? (
                      <Badge
                        className={cn(compactBadgeClass, "border-transparent bg-[var(--accent)] text-white")}
                        label={`合集 · ${item.members.length} 集`}
                      />
                    ) : null}
                    {v.mosaicRestored ? (
                      <Badge className={compactBadgeClass} label="马赛克破解" variant="purple" />
                    ) : null}
                    {v.backedUp ? (
                      <Badge className={compactBadgeClass} label="已备份" variant="success" />
                    ) : null}
                    <SubtitleBadge hasZh={v.hasZh} />
                    {watchLaterCount > 0 ? (
                      <Badge
                        className={compactBadgeClass}
                        label={isCollection ? `${watchLaterCount} 集已加入` : "稍后再看"}
                        variant="purple"
                      />
                    ) : null}
                    {offline ? <Badge label="磁盘未接入" variant="error" /> : null}
                    {remote ? (
                      <Badge
                        className={compactBadgeClass}
                        label={sourceOffline ? "网盘离线" : v.sourceName || "网盘"}
                        variant={sourceOffline ? "warning" : "neutral"}
                      />
                    ) : null}
                  </span>
                  <span className="flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
                    <span className="truncate">{missing ? "找不到文件" : meta}</span>
                  </span>
                </span>

                <div className="flex shrink-0 items-center gap-0.5">
                  <Button
                    aria-label={v.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
                    className={
                      v.watchLaterAt > 0
                        ? "h-6 shrink-0 gap-0.5 rounded bg-[rgba(124,92,255,0.14)] px-1.5 text-[11px] leading-none text-[var(--accent-text)]"
                        : "h-6 shrink-0 gap-0.5 px-1.5 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--accent-text)]"
                    }
                    icon={<Icon className="size-3" name="clock" />}
                    onClick={(event) => {
                      event.stopPropagation();
                      onToggleWatchLater(v.id);
                    }}
                    size="sm"
                    tooltip={v.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
                    variant="ghost"
                  >
                    <span>{v.watchLaterAt > 0 ? "已加入" : "稍后"}</span>
                  </Button>
                  <Button
                    aria-label="点赞"
                    className="h-6 shrink-0 gap-0.5 px-1.5 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--accent-text)]"
                    icon={<Icon className="size-3" name="heart" />}
                    onClick={(event) => {
                      event.stopPropagation();
                      onLike(v.id);
                    }}
                    size="sm"
                    tooltip="点赞（可多次点赞）"
                    variant="ghost"
                  >
                    <span className="tabular-nums">{v.likeCount || 0}</span>
                  </Button>
                </div>
              </div>
            </ClickableCard>
          );
        })}
      </div>
      {parentWindow ? null : (
        <>
          <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
          <InfiniteListFooter
            hasMore={list.hasMore}
            loaded={list.loadedCount}
            loading={list.isLoading}
            onBackToTop={() => scrollToTop(listRef.current)}
            total={items.length}
            unit="部"
          />
        </>
      )}
    </div>
  );
}

