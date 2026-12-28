import { useEffect, useRef, useState } from "react";

import type { Video } from "../../types";
import type { LibraryItem } from "../../utils/collections";
import { collectionTotals } from "../../utils/collections";
import {
  AspectRatio,
  Badge,
  ClickableCard,
  Grid,
  MoreMenu,
  Spinner,
  Text,
  compactBadgeClass,
} from "../../ui/astryx";
import { LoopingClip } from "../../ui/clip";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { InfiniteListFooter } from "../../ui/infinite-list-footer";
import { SubtitleBadge } from "../../ui/subtitle-badge";
import { coverURL } from "../../services/web";
import { cn } from "../../lib/utils";
import { MOBILE_BATCH_SIZE, useInfiniteList } from "../../hooks/useInfiniteList";
import { useLongPressPreview } from "../../hooks/useLongPressPreview";
import { usePrefersReducedMotion } from "../../hooks/usePrefersReducedMotion";
import { formatDuration, formatFileSize } from "../../utils/format";
import { videoPreviewEligible } from "../../utils/preview";
import { scrollToTop } from "../../utils/scroll";
import { videoMeta, videoName } from "../videoDisplay";
import { videoMenuItems, type VideoMenuActions } from "../videoMenu";

/** 封面比例：画布 `03 · 收藏库 · 移动 390×844` 是 2 列、173 宽、封面 16:11。 */
const POSTER_RATIO = 16 / 11;

/** The narrowest poster the wall will draw. `Grid`'s responsive columns derive
 *  the count from it, so the wall reflows with the screen without anybody
 *  measuring it: two tracks on a phone, up to four when there is room. */
const MIN_POSTER_PX = 168;
const MAX_COLUMNS = 4;

function Thumb({ v }: { v: Video }) {
  if (v.status === "missing" && !v.volumeOffline) {
    return (
      <div className="flex size-full items-center justify-center bg-[#101013] text-[var(--danger)]">
        <Icon className="size-7 opacity-80" name="alert" />
      </div>
    );
  }
  return (
    <CoverImage
      className="pointer-events-none size-full"
      loading="lazy"
      src={coverURL(v)}
      variant="landscape"
    />
  );
}

/** Status pills that must be readable over artwork without a backing card. */
function StatusBadges({ v }: { v: Video }) {
  // A detached drive is not a missing file: the card keeps its artwork and adds
  // the warning (matching the desktop card).
  const offline = v.volumeOffline === true;
  const sourceOffline = v.sourceId > 0 && v.sourceOffline === true;
  const missing = !offline && v.status === "missing";
  if (!offline && !sourceOffline && !missing) return null;
  return (
    <div className={`absolute left-2 z-[8] flex max-w-[calc(100%-2.75rem)] flex-wrap gap-1 ${v.javdbRating > 0 ? "top-9" : "top-2"}`}>
      {missing ? <Badge label="文件缺失" variant="error" /> : null}
      {offline ? <Badge label="磁盘未接入" variant="error" /> : null}
      {sourceOffline ? <Badge label="网盘离线" variant="warning" /> : null}
    </div>
  );
}

function RatingBadge({ v }: { v: Video }) {
  if (v.javdbRating <= 0) return null;
  return (
    <span
      className="absolute left-2 top-2 z-10 inline-flex items-center gap-1 rounded-full bg-black/75 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-[#f2c94c]"
      title={`JavDB 评分 ${v.javdbRating.toFixed(2)} / 5${v.javdbRatingCount > 0 ? `（${v.javdbRatingCount} 人评价）` : ""}`}
    >
      <span aria-hidden="true">★</span>
      <span className="tabular-nums">{v.javdbRating.toFixed(2)}</span>
    </span>
  );
}

function OverlayMeta({ v, faded = false }: { v: Video; faded?: boolean }) {
  // 手机卡片只有 173 宽，三段时间轴放不下（会截成「2:28:00 · 1920×1080 · …」）：
  // 时长 + 大小就够判断"要不要点开"，分辨率留给详情页。
  const meta =
    v.status === "missing" && !v.volumeOffline
      ? "找不到文件"
      : [formatDuration(v.durationMs), formatFileSize(v.fileSize)].filter(Boolean).join(" · ");
  return (
    <div
      className={cn(
        "pointer-events-none absolute inset-x-0 bottom-0 z-[6] bg-gradient-to-t from-black via-black/70 to-transparent px-2.5 pb-2.5 pt-10 transition-opacity duration-[160ms]",
        faded ? "opacity-0" : "opacity-100",
      )}
    >
      {v.watchLaterAt > 0 || v.mosaicRestored || v.backedUp || v.hasZh ? (
        <div className="mb-1 flex flex-wrap gap-1">
          {v.watchLaterAt > 0 ? (
            <Badge
              className={compactBadgeClass}
              icon={<Icon className="size-2.5" name="clock" />}
              label="稍后"
              variant="purple"
            />
          ) : null}
          {v.mosaicRestored ? <Badge className={compactBadgeClass} label="马赛克破解" variant="purple" /> : null}
          {v.backedUp ? <Badge className={compactBadgeClass} label="已备份" variant="success" /> : null}
          <SubtitleBadge hasZh={v.hasZh} />
        </div>
      ) : null}
      {/* Text owns the clamp so a long 译名 ellipsizes and reveals itself on
          hover instead of being silently cut. */}
      <div className="text-[13px] font-semibold leading-[1.25] text-white [text-shadow:0_1px_8px_rgba(0,0,0,0.55)]">
        <Text color="inherit" maxLines={2} type="inherit">{videoName(v)}</Text>
      </div>
      <div className="mt-1 flex min-w-0 items-center gap-1.5 text-[10.5px] leading-none text-white/65">
        <span className="truncate">{meta}</span>
        {v.likeCount > 0 ? (
          <span className="ml-auto inline-flex shrink-0 items-center gap-0.5 tabular-nums">
            <Icon className="size-2.5" name="heart" />
            {v.likeCount}
          </span>
        ) : null}
      </div>
    </div>
  );
}

/**
 * A single video poster on the phone wall.
 *
 * Long-pressing the cover previews the video (see useLongPressPreview); a
 * normal tap still opens the detail view. Preview layers sit below the rating,
 * status badges and menu trigger, while the title/meta overlay fades during the
 * press/loading/playback so the preview frame stays readable.
 */
function VideoPoster({
  video,
  menuOpen,
  onOpen,
  actions,
  onMenuOpenChange,
}: {
  video: Video;
  menuOpen: boolean;
  onOpen: (v: Video) => void;
  actions: VideoMenuActions;
  onMenuOpenChange: (video: Video, open: boolean) => void;
}) {
  const reducedMotion = usePrefersReducedMotion();
  const preview = useLongPressPreview(
    video.id,
    videoPreviewEligible(video),
    !reducedMotion,
  );
  const [previewBlocked, setPreviewBlocked] = useState(false);
  useEffect(() => {
    if (preview.phase !== "ready") setPreviewBlocked(false);
  }, [preview.phase]);
  const previewLoading = preview.phase === "loading";
  const previewPlaying = preview.phase === "ready" && !previewBlocked;
  const metaFaded = preview.ringVisible || previewLoading || previewPlaying;

  return (
    <ClickableCard
      // `isolate` keeps the card's own stacking context: the z-20 menu
      // trigger must stay above the artwork, yet must not paint over the
      // sticky pager of the next row's cards (the pager is z-6 in the
      // same scroll pane).
      className="relative isolate touch-pan-y select-none overflow-hidden border border-white/[0.07] bg-[#101013] [-webkit-touch-callout:none]"
      label={videoName(video)}
      onClick={(event) => {
        if (preview.consumeClickSuppression()) {
          event.preventDefault();
          event.stopPropagation();
          return;
        }
        onOpen(video);
      }}
      onContextMenu={(event) => event.preventDefault()}
      onPointerDown={preview.onPointerDown}
      padding={0}
      variant="transparent"
    >
      <AspectRatio ratio={POSTER_RATIO}>
        <div className="relative size-full">
          <Thumb v={video} />

          {/* 预览片整帧铺满封面，object-cover；只在 ready 且可播放时淡入。 */}
          {preview.mediaURL ? (
            <div
              aria-hidden="true"
              className={cn(
                "pointer-events-none absolute inset-0 z-[1] overflow-hidden bg-[#111114] transition-opacity duration-[180ms] ease-out",
                previewPlaying ? "opacity-100" : "opacity-0",
              )}
            >
              <LoopingClip
                active={previewPlaying}
                aspect={null}
                className="size-full"
                fit="cover"
                label={`${videoName(video)} 预览`}
                onBlockedChange={setPreviewBlocked}
                showPlayButton={false}
                src={preview.mediaURL}
              />
            </div>
          ) : null}

          {previewLoading ? (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-[7] flex flex-col items-center justify-center gap-1.5 bg-black/35"
            >
              <span className="grid size-[34px] place-items-center rounded-full bg-black/60">
                <Spinner shade="onMedia" size="lg" />
              </span>
              <span className="text-[9.5px] font-medium leading-none text-white/90">
                正在生成预览…
              </span>
            </div>
          ) : null}

          {preview.ringVisible ? (
            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-[7] grid place-items-center bg-black/[0.16]"
            >
              <span className="grid size-10 place-items-center rounded-full bg-black/[0.58]">
                <svg className="size-[25px] -rotate-90" viewBox="0 0 36 36">
                  <circle
                    cx="18"
                    cy="18"
                    fill="none"
                    r="15"
                    stroke="rgba(255,255,255,0.26)"
                    strokeWidth="2.5"
                  />
                  <circle
                    className="press-progress-bar"
                    cx="18"
                    cy="18"
                    fill="none"
                    r="15"
                    stroke="#fff"
                    strokeDasharray="94.25"
                    strokeDashoffset="94.25"
                    strokeLinecap="round"
                    strokeWidth="2.5"
                  />
                </svg>
              </span>
            </div>
          ) : null}

          <RatingBadge v={video} />
          <StatusBadges v={video} />
          <OverlayMeta v={video} faded={metaFaded} />
        </div>
      </AspectRatio>
      <div
        className="absolute right-2 top-2 z-20 rounded-full bg-black/55"
        data-preview-ignore
        onClick={(event) => event.stopPropagation()}
        onPointerDown={(event) => event.stopPropagation()}
      >
        <MoreMenu
          icon={<Icon className="size-4 text-white" name="more-horizontal" />}
          isMenuOpen={menuOpen}
          items={videoMenuItems(video, actions)}
          label="更多操作"
          onOpenChange={(open) => onMenuOpenChange(video, open)}
          presentation="bottom-sheet"
          size="sm"
        />
      </div>
    </ClickableCard>
  );
}

/**
 * The home poster wall. A portrait phone gets two full-width columns; wider
 * viewports add tracks rather than stretching a single card. Astryx's
 * ClickableCard supplies the interactive surface and nested-button handling,
 * while AspectRatio guarantees one poster shape for every row.
 *
 * The wall appends batches as it scrolls (see useInfiniteList); `memoryKey`
 * identifies the current list so a return from a detail screen keeps its depth.
 */
export function VideoGrid({
  items,
  memoryKey,
  onOpen,
  onOpenCollection,
  actions,
  openMenuId,
  onMenuOpenChange,
}: {
  items: LibraryItem[];
  memoryKey: string;
  onOpen: (v: Video) => void;
  onOpenCollection: (item: Extract<LibraryItem, { kind: "collection" }>) => void;
  actions: VideoMenuActions;
  openMenuId: number | null;
  onMenuOpenChange: (video: Video, open: boolean) => void;
}) {
  const listRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: items.length,
    listKey: memoryKey,
    batchSize: MOBILE_BATCH_SIZE,
    sentinelRef,
  });

  return (
    <div ref={listRef}>
      <Grid columns={{ minWidth: MIN_POSTER_PX, max: MAX_COLUMNS }} gap={2}>
        {items.slice(0, list.loadedCount).map((item) =>
          item.kind === "collection" ? (
            <CollectionPoster item={item} key={item.key} onOpen={onOpenCollection} />
          ) : (
            <VideoPoster
              actions={actions}
              key={item.key}
              menuOpen={openMenuId === item.video.id}
              onMenuOpenChange={onMenuOpenChange}
              onOpen={onOpen}
              video={item.video}
            />
          ),
        )}
      </Grid>
      <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
      <InfiniteListFooter
        hasMore={list.hasMore}
        loaded={list.loadedCount}
        loading={list.isLoading}
        onBackToTop={() => scrollToTop(listRef.current)}
        total={items.length}
        unit="部"
        variant="mobile"
      />
    </div>
  );
}

/**
 * A multi-part work on the phone wall (canvas `合集 · 05 · 移动 · 默认（叠层卡）`).
 *
 * Same pile as the desktop card, scaled to a 173px poster: two edges behind a
 * cover inset by 20px, the count badge over the artwork, and work-level totals
 * in the caption. Tapping opens the bottom sheet instead of a favorite.
 */
function CollectionPoster({
  item,
  onOpen,
}: {
  item: Extract<LibraryItem, { kind: "collection" }>;
  onOpen: (item: Extract<LibraryItem, { kind: "collection" }>) => void;
}) {
  const first = item.members[0];
  const totals = collectionTotals(item.members);
  const meta = [`${item.members.length} 集`, formatDuration(totals.durationMs)]
    .filter(Boolean)
    .join(" · ");
  const watchLaterCount = item.members.filter((video) => video.watchLaterAt > 0).length;
  return (
    <ClickableCard
      className="relative isolate overflow-hidden border border-white/[0.07] bg-[#101013]"
      label={`合集 ${item.code}，${item.members.length} 集`}
      onClick={() => onOpen(item)}
      padding={0}
      variant="transparent"
    >
      <div className="relative w-full" style={{ aspectRatio: String(POSTER_RATIO) }}>
        <span aria-hidden="true" className="absolute right-0 top-0 h-[calc(100%-10px)] w-[calc(100%-20px)] rounded-[8px] bg-[#55555F]" />
        <span aria-hidden="true" className="absolute right-[10px] top-[10px] h-[calc(100%-10px)] w-[calc(100%-20px)] rounded-[8px] bg-[#3F3F49]" />
        <span className="absolute bottom-0 left-0 top-[20px] w-[calc(100%-20px)] overflow-hidden rounded-[6px]">
          <CoverImage className="size-full" src={coverURL(first)} variant="landscape" />
          <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black via-black/70 to-transparent px-2.5 pb-2.5 pt-10">
            <div className="text-[13px] font-semibold leading-[1.25] text-white [text-shadow:0_1px_8px_rgba(0,0,0,0.55)]">
              <Text color="inherit" maxLines={2} type="inherit">
                {videoName(first)}
              </Text>
            </div>
            <div className="mt-1 flex min-w-0 items-center gap-1.5 text-[10.5px] leading-none text-white/65">
              <span className="truncate">{meta}</span>
            </div>
          </div>
        </span>
        <span className="absolute left-2 top-2 z-10">
          <Badge
            className="border-transparent bg-[var(--accent)] text-white"
            label={`合集 · ${item.members.length} 集`}
          />
        </span>
        {watchLaterCount > 0 ? (
          <span className="absolute right-2 top-2 z-10">
            <Badge
              className="border-transparent bg-[rgba(42,38,66,0.92)] text-[var(--accent-text)]"
              icon={<Icon className="size-3" name="clock" />}
              label={`${watchLaterCount} 集`}
            />
          </span>
        ) : null}
      </div>
    </ClickableCard>
  );
}

/** The compact list, paged the same way as the wall. One line of title per row
 *  keeps the rows scannable when a page is mostly long translated names. */
export function VideoList({
  items,
  memoryKey,
  onOpen,
  onOpenCollection,
  actions,
  openMenuId,
  onMenuOpenChange,
}: {
  items: LibraryItem[];
  memoryKey: string;
  onOpen: (v: Video) => void;
  onOpenCollection: (item: Extract<LibraryItem, { kind: "collection" }>) => void;
  actions: VideoMenuActions;
  openMenuId: number | null;
  onMenuOpenChange: (video: Video, open: boolean) => void;
}) {
  const listRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: items.length,
    listKey: memoryKey,
    batchSize: MOBILE_BATCH_SIZE,
    sentinelRef,
  });

  return (
    <div ref={listRef}>
      <div className="flex flex-col gap-2">
        {items.slice(0, list.loadedCount).map((item) => {
          const collection = item.kind === "collection" ? item : null;
          const v = item.kind === "collection" ? item.members[0] : item.video;
          const totals = collection ? collectionTotals(collection.members) : null;
          const watchLaterCount = collection
            ? collection.members.filter((member) => member.watchLaterAt > 0).length
            : v.watchLaterAt > 0
              ? 1
              : 0;
          const meta = totals
            ? [
                `${item.kind === "collection" ? item.members.length : 0} 集`,
                formatDuration(totals.durationMs),
                formatFileSize(totals.fileSize),
              ]
                .filter(Boolean)
                .join(" · ")
            : v.status === "missing" && !v.volumeOffline
              ? "找不到文件"
              : videoMeta(v);
          return (
            <ClickableCard
              className="rounded-[var(--radius)] border border-white/[0.07] bg-[var(--card)]/55"
              key={item.key}
              label={videoName(v)}
              onClick={() => (collection ? onOpenCollection(collection) : onOpen(v))}
              padding={0}
              variant="transparent"
            >
              <div className="flex min-w-0 items-center gap-2 p-2">
                <span className="relative aspect-video w-32 shrink-0 overflow-hidden rounded-[7px] bg-[#101013]">
                  <Thumb v={v} />
                  {collection ? null : <RatingBadge v={v} />}
                  <StatusBadges v={v} />
                </span>
                <div className="flex min-w-0 flex-1 flex-col">
                  <span className="flex min-w-0 items-center gap-1.5">
                    <span className="min-w-0 text-sm font-medium">
                      <Text color="inherit" maxLines={1} type="inherit">{videoName(v)}</Text>
                    </span>
                    {collection ? (
                      <Badge
                        className={cn(compactBadgeClass, "border-transparent bg-[var(--accent)] text-white")}
                        label={`合集 · ${collection.members.length} 集`}
                      />
                    ) : null}
                  </span>
                  <span className="mt-1 flex h-4 min-w-0 items-center gap-1 text-[11px] text-[var(--muted)]">
                    <span className="truncate">{meta}</span>
                    {watchLaterCount > 0 ? (
                      <Badge
                        className={compactBadgeClass}
                        icon={<Icon className="size-2.5" name="clock" />}
                        label={collection ? `${watchLaterCount} 集已加入` : "稍后再看"}
                        variant="purple"
                      />
                    ) : null}
                    {v.mosaicRestored ? <Badge className={compactBadgeClass} label="马赛克破解" variant="purple" /> : null}
                    {v.backedUp ? <Badge className={compactBadgeClass} label="已备份" variant="success" /> : null}
                    <SubtitleBadge hasZh={v.hasZh} />
                  </span>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {v.likeCount > 0 ? (
                    <span className="inline-flex items-center gap-0.5 text-[11px] text-[var(--muted)] tabular-nums">
                      <Icon className="size-2.5" name="heart" />
                      {v.likeCount}
                    </span>
                  ) : null}
                  {collection ? null : (
                    <div
                      className="inline-flex shrink-0"
                      onClick={(event) => event.stopPropagation()}
                    >
                      <MoreMenu
                        icon={<Icon className="size-4 text-[var(--muted)]" name="more-horizontal" />}
                        isMenuOpen={openMenuId === v.id}
                        items={videoMenuItems(v, actions)}
                        label="更多操作"
                        onOpenChange={(open) => onMenuOpenChange(v, open)}
                        presentation="bottom-sheet"
                        size="sm"
                      />
                    </div>
                  )}
                </div>
              </div>
            </ClickableCard>
          );
        })}
      </div>
      <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
      <InfiniteListFooter
        hasMore={list.hasMore}
        loaded={list.loadedCount}
        loading={list.isLoading}
        onBackToTop={() => scrollToTop(listRef.current)}
        total={items.length}
        unit="部"
        variant="mobile"
      />
    </div>
  );
}
