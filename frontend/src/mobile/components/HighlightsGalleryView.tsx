import { useEffect, useMemo, useRef, useState } from "react";

import { cn } from "../../lib/utils";
import type { HighlightItem, Video } from "../../types";
import { MOBILE_BATCH_SIZE, useInfiniteList } from "../../hooks/useInfiniteList";
import { highlightURL } from "../../utils/format";
import { highlightLabel, isHighlightRange, isHighlightVideo } from "../../utils/highlightTime";
import { filterCount, NO_FILTERS, type LibraryFilters } from "../../utils/libraryFilter";
import {
  Badge,
  ClickableCard,
  EmptyState,
  SegmentedControl,
  SegmentedControlItem,
  Spinner,
  Toolbar,
  compactBadgeClass,
} from "../../ui/astryx";
import { Button } from "../../ui/button";
import { LoopingClip } from "../../ui/clip";
import { Dialog, DialogCloseButton, DialogContent } from "../../ui/dialog";
import { Icon } from "../../ui/icon";
import { InfiniteListFooter } from "../../ui/infinite-list-footer";
import { scrollToTop } from "../../utils/scroll";
import {
  useHighlightGallery,
  videoUnavailableReason,
  type HighlightKindFilter,
} from "../../views/highlights/useHighlightGallery";
import { FilterChips } from "../../views/library/FilterChips";
import { videoName } from "../videoDisplay";
import { FilterSheet } from "./FilterSheet";

const EMPTY_DISKS = [] as const;

/**
 * 移动端「精彩时刻」聚合视图：把全库已生成的截图与 1–20 秒自动循环 MP4 片段
 * 汇总为适合单手躺刷的信息流（竖屏单列大图，横屏/平板双列），支持按演员与标签
 * 筛选，看到心仪片段可一键拉起外部播放器播放正片或跳进影片详情。
 */
export function HighlightsGalleryView({
  keyword,
  filters,
  onFiltersChange,
  filterOpen,
  onFilterOpenChange,
  kind,
  onKindChange,
  onOpenVideo,
  onPlay,
}: {
  keyword: string;
  filters: LibraryFilters;
  onFiltersChange: (next: LibraryFilters) => void;
  filterOpen: boolean;
  onFilterOpenChange: (open: boolean) => void;
  kind: HighlightKindFilter;
  onKindChange: (next: HighlightKindFilter) => void;
  onOpenVideo: (video: Video) => void;
  onPlay: (video: Video) => void;
}) {
  const [preview, setPreview] = useState<HighlightItem | null>(null);

  const { items, filtered, actorOptions, tagOptions, loading, error, reload } =
    useHighlightGallery({ filters, kind, keyword });

  const appliedCount = filterCount(filters);
  const filtering = appliedCount > 0 || kind !== "all" || keyword.trim() !== "";

  const listKey = useMemo(
    () =>
      [
        "mobile:highlights",
        kind,
        keyword.trim(),
        [...filters.actors].sort().join(","),
        [...filters.tags].sort().join(","),
      ].join("|"),
    [kind, keyword, filters.actors, filters.tags],
  );

  const scrollRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: filtered.length,
    listKey,
    batchSize: MOBILE_BATCH_SIZE,
    sentinelRef,
  });
  const firstListKey = useRef(true);
  useEffect(() => {
    if (firstListKey.current) {
      firstListKey.current = false;
      return;
    }
    scrollRef.current?.scrollTo({ top: 0 });
  }, [listKey]);

  const visibleItems = filtered.slice(0, list.loadedCount);

  const clearAll = () => {
    onFiltersChange(NO_FILTERS);
    onKindChange("all");
  };

  const opened = preview ? items.find((x) => x.highlight.id === preview.highlight.id) ?? null : null;
  const openedUnavailable = opened ? videoUnavailableReason(opened.video) : undefined;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="shrink-0 px-3 pb-2 pt-1.5">
        <Toolbar
          className="px-0 py-0"
          endContent={
            <span className="shrink-0 text-[11px] leading-none text-[var(--muted)] tabular-nums">
              {filtered.length}
              {filtered.length !== items.length ? ` / ${items.length}` : ""} 条
            </span>
          }
          label="精彩时刻工具栏"
          size="sm"
          startContent={
            <div className="flex items-center gap-1.5">
              <Button
                aria-label={appliedCount === 0 ? "筛选" : `筛选，已选 ${appliedCount} 个条件`}
                className={cn(
                  "h-9 shrink-0 gap-1.5 rounded-full px-3 text-xs",
                  appliedCount > 0
                    ? "border-[var(--accent)] bg-[rgba(124,92,255,0.16)] text-[var(--text)]"
                    : "border-[var(--border)] bg-[var(--panel-2)] text-[var(--muted)]",
                )}
                icon={<Icon className="size-3.5" name="filter" />}
                onClick={() => onFilterOpenChange(true)}
                variant="ghost"
              >
                筛选
                {appliedCount > 0 ? (
                  <span className="inline-flex h-4 min-w-4 items-center justify-center rounded-full bg-[var(--accent)] px-1 text-[10px] font-semibold leading-none text-white tabular-nums">
                    {appliedCount}
                  </span>
                ) : null}
              </Button>

              <SegmentedControl
                label="片段类型"
                layout="hug"
                onChange={(value) => onKindChange(value as HighlightKindFilter)}
                value={kind}
              >
                <SegmentedControlItem label="全部" value="all" />
                <SegmentedControlItem label="片段" value="range" />
                <SegmentedControlItem label="截图" value="moment" />
              </SegmentedControl>
            </div>
          }
          variant="transparent"
        />

        <FilterChips
          className="mt-2"
          disks={[...EMPTY_DISKS]}
          filters={filters}
          onChange={onFiltersChange}
          onClear={() => onFiltersChange(NO_FILTERS)}
        />
      </div>

      <div className="scroll-area min-h-0 flex-1 px-3 pb-4 pt-2" data-scroll-key="main" ref={scrollRef}>
        {loading && items.length === 0 ? (
          <div className="flex items-center justify-center py-20">
            <Spinner size="lg" />
          </div>
        ) : error ? (
          <EmptyState
            actions={
              <Button onClick={() => void reload()} variant="primary">
                重试
              </Button>
            }
            description={error}
            title="加载失败"
          />
        ) : items.length === 0 ? (
          <EmptyState
            description="在桌面端视频详情页新增精彩时刻，生成好的截图与循环片段会同步出现在这里。"
            title="还没有精彩时刻"
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            actions={
              filtering ? (
                <Button onClick={clearAll} size="sm">
                  清除筛选
                </Button>
              ) : undefined
            }
            description="试试调整类型、演员、标签或搜索关键字"
            title="没有匹配的精彩时刻"
          />
        ) : (
          <>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
              {visibleItems.map((item) => {
                const { highlight: h, video: v } = item;
                const title = videoName(v);
                const unavailable = videoUnavailableReason(v);
                const actorsText = v.actors?.slice(0, 2).join("、") ?? "";
                const metaText = [highlightLabel(h), actorsText].filter(Boolean).join(" · ");
                const rangeSeconds = Math.round((h.endMs - h.startMs) / 1000);

                return (
                  <article
                    className="overflow-hidden rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)]"
                    key={h.id}
                  >
                    <div className="relative aspect-video w-full bg-[#111114]">
                      <ClickableCard
                        className="block size-full"
                        label={`全屏查看：${title} · ${highlightLabel(h)}`}
                        onClick={() => setPreview(item)}
                        padding={0}
                      >
                        {isHighlightVideo(h) ? (
                          <LoopingClip
                            aspect={null}
                            className="size-full"
                            fit="cover"
                            label={`${title} ${highlightLabel(h)}`}
                            src={highlightURL(h)}
                          />
                        ) : (
                          <img
                            alt={`${title} ${highlightLabel(h)}`}
                            className="block size-full object-cover"
                            loading="lazy"
                            src={highlightURL(h)}
                          />
                        )}
                      </ClickableCard>

                      {unavailable ? (
                        <span className="pointer-events-none absolute left-2 top-2">
                          <Badge label={unavailable} variant={v.sourceOffline ? "warning" : "error"} />
                        </span>
                      ) : null}

                      <Badge
                        className={cn(
                          compactBadgeClass,
                          "pointer-events-none absolute bottom-2 right-2 border-transparent bg-black/75 text-white",
                        )}
                        label={isHighlightRange(h) ? `循环 ${rangeSeconds} 秒` : "截图"}
                      />
                    </div>

                    <div className="flex items-center gap-2.5 px-3 py-2.5">
                      <div className="min-w-0 flex-1">
                        <Button
                          className="h-auto w-full justify-start px-0 py-0 text-left text-[13px] font-semibold leading-5 text-[var(--text)]"
                          onClick={() => onOpenVideo(v)}
                          variant="ghost"
                        >
                          <span className="truncate">{title}</span>
                        </Button>
                        <p className="mt-0.5 truncate text-[11px] leading-4 text-[var(--muted)]" title={metaText}>
                          {metaText}
                        </p>
                      </div>

                      <Button
                        className="h-9 shrink-0 gap-1 rounded-full px-3 text-xs"
                        disabled={unavailable !== undefined}
                        icon={<Icon className="size-3.5" name="play" />}
                        onClick={() => onPlay(v)}
                        size="sm"
                        title={unavailable ? `${unavailable}，无法播放正片` : `打开正片：${title}`}
                        variant="primary"
                      >
                        打开正片
                      </Button>
                    </div>
                  </article>
                );
              })}
            </div>

            <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
            <InfiniteListFooter
              hasMore={list.hasMore}
              loaded={list.loadedCount}
              loading={list.isLoading}
              onBackToTop={() => scrollToTop(scrollRef.current)}
              total={filtered.length}
              unit="条"
              variant="mobile"
            />
          </>
        )}
      </div>

      <FilterSheet
        actors={actorOptions}
        disks={[...EMPTY_DISKS]}
        emptyHint="未选择条件，显示全部精彩时刻。同一栏内可多选。"
        filters={filters}
        onChange={onFiltersChange}
        onClose={() => onFilterOpenChange(false)}
        onReset={() => onFiltersChange(NO_FILTERS)}
        open={filterOpen}
        segments={["actors", "tags"]}
        tags={tagOptions}
      />

      <Dialog
        label={opened ? `${videoName(opened.video)} · ${highlightLabel(opened.highlight)}` : "精彩时刻"}
        onOpenChange={(next) => !next && setPreview(null)}
        open={opened !== null}
        padding={0}
        width="100vw"
      >
        <DialogContent>
          <div className="relative flex h-[100dvh] w-full flex-col bg-black">
            <DialogCloseButton />
            <div className="flex min-h-0 flex-1 items-center justify-center">
              {opened &&
                (isHighlightVideo(opened.highlight) ? (
                  <LoopingClip
                    aspect={null}
                    className="h-full w-full"
                    label={highlightLabel(opened.highlight)}
                    src={highlightURL(opened.highlight)}
                  />
                ) : (
                  <img
                    alt={highlightLabel(opened.highlight)}
                    className="max-h-full max-w-full object-contain"
                    src={highlightURL(opened.highlight)}
                  />
                ))}
            </div>

            {opened ? (
              <div className="flex shrink-0 items-center gap-2.5 border-t border-white/10 bg-black/85 px-4 pb-[max(0.75rem,var(--safe-bottom))] pt-3">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-semibold text-white">
                    {videoName(opened.video)}
                  </p>
                  <p className="truncate text-xs text-white/65">
                    {[highlightLabel(opened.highlight), ...(opened.video.actors ?? [])].join(" · ")}
                  </p>
                </div>
                <Button
                  className="shrink-0"
                  onClick={() => {
                    const target = opened.video;
                    setPreview(null);
                    onOpenVideo(target);
                  }}
                  size="sm"
                >
                  详情
                </Button>
                <Button
                  className="shrink-0 gap-1"
                  disabled={openedUnavailable !== undefined}
                  icon={<Icon className="size-3.5" name="play" />}
                  onClick={() => {
                    const target = opened.video;
                    setPreview(null);
                    onPlay(target);
                  }}
                  size="sm"
                  variant="primary"
                >
                  {openedUnavailable ?? "打开正片"}
                </Button>
              </div>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
