import { useRef } from "react";
import type { Video } from "../types";
import { usePagedList } from "../hooks/usePagedList";
import { useRevealInPage } from "../hooks/useRevealInPage";
import { formatDateTime } from "../utils/datetime";
import { formatDuration, formatFileSize, videoCoverURL, videoResolution } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { cn } from "../lib/utils";
import { Badge, ClickableCard, Spinner, Text, compactBadgeClass } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";
import { Pagination } from "../ui/pagination";

/** 与网格同页深（画布口径 50）。 */
const PAGE_SIZE = 50;

/**
 * 列表视图（画布 `收藏库 · 列表视图`）。
 *
 * 一行 = 96×54 封面 + 两行文字（片名 14 / 分辨率·大小 11）+ 点赞。
 * 和网格比，它牺牲封面面积换"一行看清更多条"，所以正文从一行拆成两行，
 * 时长仍然压在封面上——时长是"要不要点开"的一部分，不该挤占标题宽度。
 *
 * 密度滑杆撤掉之后这里不再按 cardSize 缩放：行的度量只有一套，就是画布上量的这套。
 */
export default function VideoList({
  videos,
  memoryKey,
  focusedId,
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
  showLastPlayed = false,
}: {
  videos: Video[];
  memoryKey: string;
  /** 键盘当前落在的那一行；没有批量选择。 */
  focusedId: number | null;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
  /** 最近播放：副行改成「最近播放于 …」。 */
  showLastPlayed?: boolean;
}) {
  const revealIndex = focusedId == null ? null : videos.findIndex((v) => v.id === focusedId);
  const listRef = useRef<HTMLDivElement | null>(null);

  const paging = usePagedList({
    total: videos.length,
    listKey: memoryKey,
    pageSize: PAGE_SIZE,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });
  useRevealInPage({
    listRef,
    items: videos,
    startIndex: paging.startIndex,
    endIndex: paging.endIndex,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });

  const turnPage = (next: number) => {
    paging.goToPage(next);
    listRef.current?.scrollIntoView({ block: "start", inline: "nearest" });
  };

  return (
    <div className="scroll-mt-28" ref={listRef}>
      <div className="flex flex-col gap-1.5">
        {videos.slice(paging.startIndex, paging.endIndex).map((v) => {
          // A detached volume is not a missing file: the row stays normal and
          // carries only the warning (see VideoCard).
          const offline = v.volumeOffline === true;
          const remote = v.sourceId > 0;
          const sourceOffline = remote && v.sourceOffline === true;
          const missing = !offline && v.status === "missing";
          const isFocused = focusedId === v.id;
          const hasThumb = !missing && v.thumbnailPath !== "";
          const duration = formatDuration(v.durationMs);
          // 最近播放的行先报"什么时候看的"——那才是这一页的排序依据。
          const meta = [
            showLastPlayed && v.lastOpenedAt > 0 ? formatDateTime(v.lastOpenedAt) : "",
            videoResolution(v),
            formatFileSize(v.fileSize),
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
              key={v.id}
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
                  </span>
                </span>

                <span className="flex min-w-0 flex-1 flex-col gap-0.5" title={remote ? v.remotePath : v.path}>
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="min-w-0 text-[14px] leading-[22px]">
                      <Text color="inherit" maxLines={1} type="inherit">
                        {videoDisplayName(v)}
                      </Text>
                    </span>
                    {v.mosaicRestored ? (
                      <Badge className={compactBadgeClass} label="马赛克破解" variant="purple" />
                    ) : null}
                    {v.backedUp ? (
                      <Badge className={compactBadgeClass} label="已备份" variant="success" />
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
            </ClickableCard>
          );
        })}
      </div>
      <Pagination
        onPageChange={turnPage}
        page={paging.page}
        pageCount={paging.pageCount}
        total={videos.length}
        unit="部"
      />
    </div>
  );
}
