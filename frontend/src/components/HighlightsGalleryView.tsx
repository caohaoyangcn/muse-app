import { useEffect, useMemo, useRef, useState } from "react";
import { Search, SlidersHorizontal } from "lucide-react";

import { cn } from "../lib/utils";
import type { HighlightItem, Video } from "../types";
import { DESKTOP_BATCH_SIZE, useInfiniteList } from "../hooks/useInfiniteList";
import { highlightURL } from "../utils/format";
import { highlightLabel, isHighlightRange, isHighlightVideo } from "../utils/highlightTime";
import { filterCount, NO_FILTERS, type LibraryFilters } from "../utils/libraryFilter";
import { videoDisplayName } from "../utils/videoName";
import {
  Badge,
  ClickableCard,
  EmptyState,
  MoreMenu,
  SegmentedControl,
  SegmentedControlItem,
  Spinner,
  compactBadgeClass,
} from "../ui/astryx";
import { Button } from "../ui/button";
import { LoopingClip } from "../ui/clip";
import { Dialog, DialogCloseButton, DialogContent } from "../ui/dialog";
import { Icon } from "../ui/icon";
import { Input } from "../ui/input";
import { InfiniteListFooter } from "../ui/infinite-list-footer";
import { scrollToTop } from "../utils/scroll";
import {
  useHighlightGallery,
  videoUnavailableReason,
  type HighlightKindFilter,
} from "../views/highlights/useHighlightGallery";
import { FilterChips } from "../views/library/FilterChips";
import FilterDialog from "./FilterDialog";

const EMPTY_DISKS = [] as const;

/**
 * 桌面端「精彩时刻」聚合视图：把全库已生成的截图与 1–20 秒循环片段汇总展示，
 * 支持按类型、演员、标签与关键字筛选，点卡片大图预览，或一键打开正片/进入详情。
 */
export default function HighlightsGalleryView({
  filters,
  onFiltersChange,
  kind,
  onKindChange,
  keyword,
  onKeywordChange,
  onOpenDetail,
  onPlay,
}: {
  filters: LibraryFilters;
  onFiltersChange: (next: LibraryFilters) => void;
  kind: HighlightKindFilter;
  onKindChange: (next: HighlightKindFilter) => void;
  keyword: string;
  onKeywordChange: (next: string) => void;
  onOpenDetail: (video: Video) => void;
  onPlay: (video: Video) => void;
}) {
  const [filterOpen, setFilterOpen] = useState(false);
  const [preview, setPreview] = useState<HighlightItem | null>(null);

  const { items, filtered, counts, actorOptions, tagOptions, loading, error, reload } =
    useHighlightGallery({ filters, kind, keyword });

  const appliedCount = filterCount(filters);
  const filtering = appliedCount > 0 || kind !== "all" || keyword.trim() !== "";

  const listKey = useMemo(
    () =>
      [
        "desktop:highlights",
        kind,
        keyword.trim(),
        [...filters.actors].sort().join(","),
        [...filters.tags].sort().join(","),
      ].join("|"),
    [kind, keyword, filters.actors, filters.tags],
  );

  const listTopRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: filtered.length,
    listKey,
    batchSize: DESKTOP_BATCH_SIZE,
    sentinelRef,
  });
  const firstListKey = useRef(true);
  useEffect(() => {
    if (firstListKey.current) {
      firstListKey.current = false;
      return;
    }
    listTopRef.current?.scrollIntoView({ block: "start" });
  }, [listKey]);

  const visibleItems = filtered.slice(0, list.loadedCount);

  const clearAll = () => {
    onFiltersChange(NO_FILTERS);
    onKindChange("all");
    onKeywordChange("");
  };

  // 数据刷新后（例如在另一个标签页删掉了某条精彩时刻）如果当前预览的条目不在了，自动关掉弹窗。
  const opened = preview ? items.find((x) => x.highlight.id === preview.highlight.id) ?? null : null;
  const openedUnavailable = opened ? videoUnavailableReason(opened.video) : undefined;

  const countText = filtering
    ? `匹配 ${filtered.length} / 共 ${items.length} 条`
    : `${items.length} 条`;

  return (
    <div>
      <div className="scroll-mt-16" ref={listTopRef} />

      <div className="sticky top-0 z-[5] -mx-5 mb-2 flex h-12 items-center gap-2 border-b border-[var(--border)] bg-[var(--bg)] px-5">
        <h2 className="m-0 shrink-0 text-[15px] font-semibold leading-6 text-[var(--text)]">精彩时刻</h2>
        <span className="shrink-0 text-[11px] leading-4 text-[var(--muted)] tabular-nums">{countText}</span>

        <div className="ml-2 flex h-8 min-w-[120px] max-w-[240px] flex-1 items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
          <Search className="size-4 shrink-0 text-[var(--faint)]" />
          <Input
            aria-label="搜索精彩时刻"
            className="min-w-0 flex-1 border-0 bg-transparent text-[12px] text-[var(--text)]"
            hasClear
            onChange={(event) => onKeywordChange(event.target.value)}
            placeholder="搜索片名、番号或演员"
            type="search"
            value={keyword}
          />
        </div>

        <SegmentedControl
          label="片段类型"
          layout="hug"
          onChange={(value) => onKindChange(value as HighlightKindFilter)}
          value={kind}
        >
          <SegmentedControlItem label={`全部 ${counts.total}`} value="all" />
          <SegmentedControlItem label={`片段 ${counts.ranges}`} value="range" />
          <SegmentedControlItem label={`截图 ${counts.moments}`} value="moment" />
        </SegmentedControl>

        <Button
          aria-label={appliedCount === 0 ? "筛选演员或标签" : `筛选，已选 ${appliedCount} 个条件`}
          className="h-8 shrink-0 gap-1.5 whitespace-nowrap px-2.5 text-[12px]"
          icon={<SlidersHorizontal className="size-3.5" />}
          onClick={() => setFilterOpen(true)}
          variant={appliedCount > 0 ? "primary" : "default"}
        >
          <span className="whitespace-nowrap">
            筛选
            {appliedCount > 0 ? <span className="ml-1 tabular-nums">{appliedCount}</span> : null}
          </span>
        </Button>

        <div className="ml-auto flex items-center gap-1.5">
          <MoreMenu
            items={[
              { id: "reload", label: "重新读取", onClick: () => void reload() },
              {
                id: "clear",
                label: "清空筛选与搜索",
                onClick: clearAll,
                isDisabled: !filtering,
              },
            ]}
            label="更多"
            size="sm"
            variant="ghost"
          />
        </div>
      </div>

      {appliedCount > 0 ? (
        <FilterChips
          className="mb-3"
          disks={EMPTY_DISKS}
          filters={filters}
          onChange={onFiltersChange}
          onClear={() => onFiltersChange(NO_FILTERS)}
        />
      ) : null}

      {loading && items.length === 0 ? (
        <div className="flex min-h-[320px] items-center justify-center">
          <Spinner label="正在读取精彩时刻…" size="lg" />
        </div>
      ) : error ? (
        <EmptyState
          actions={
            <Button onClick={() => void reload()} size="sm">
              重试
            </Button>
          }
          className="min-h-[320px]"
          description={error}
          title="读取精彩时刻失败"
        />
      ) : items.length === 0 ? (
        <EmptyState
          className="min-h-[320px]"
          description="在任意影片详情页点击「新增精彩时刻」，生成好的截图与 1–20 秒循环 MP4 片段会汇总展示在这里。"
          title="还没有精彩时刻"
        />
      ) : filtered.length === 0 ? (
        <EmptyState
          actions={
            <Button onClick={clearAll} size="sm">
              清除筛选与搜索
            </Button>
          }
          className="min-h-[320px]"
          description="没有符合当前演员、标签或关键字条件的精彩时刻"
          title="没有匹配的精彩时刻"
        />
      ) : (
        <div>
          <div
            className="grid gap-4"
            style={{ gridTemplateColumns: "repeat(auto-fill, minmax(280px, 1fr))" }}
          >
            {visibleItems.map((item) => {
              const { highlight: h, video: v } = item;
              const title = videoDisplayName(v);
              const unavailable = videoUnavailableReason(v);
              const actorsText = v.actors?.slice(0, 2).join("、") ?? "";
              const metaText = [highlightLabel(h), actorsText].filter(Boolean).join(" · ");
              const rangeSeconds = Math.round((h.endMs - h.startMs) / 1000);

              return (
                <div
                  className="flex flex-col overflow-hidden rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)]"
                  key={h.id}
                >
                  <div className="relative aspect-video w-full bg-[#111114]">
                    <ClickableCard
                      className="block size-full"
                      label={`查看大图：${title} · ${highlightLabel(h)}`}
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
                        "pointer-events-none absolute bottom-1.5 right-1.5 border-transparent bg-black/75 text-white",
                      )}
                      label={isHighlightRange(h) ? `循环 ${rangeSeconds} 秒` : "截图"}
                    />
                  </div>

                  <div className="flex flex-col gap-1.5 px-3 pb-3 pt-2.5">
                    <Button
                      className="h-auto w-full justify-start px-0 py-0 text-left text-[13px] font-semibold leading-5 text-[var(--text)] hover:text-[var(--accent-text)]"
                      onClick={() => onOpenDetail(v)}
                      title={`打开影片详情：${title}`}
                      variant="ghost"
                    >
                      <span className="truncate">{title}</span>
                    </Button>

                    <div className="flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
                      <span className="min-w-0 flex-1 truncate" title={metaText}>
                        {metaText}
                      </span>
                      <Button
                        className="h-7 shrink-0 gap-1 px-2.5 text-[11px]"
                        disabled={unavailable !== undefined}
                        icon={<Icon className="size-3" name="play" />}
                        onClick={() => onPlay(v)}
                        size="sm"
                        title={unavailable ? `${unavailable}，无法播放正片` : `打开正片：${title}`}
                        variant="primary"
                      >
                        打开正片
                      </Button>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>

          <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
          <InfiniteListFooter
            hasMore={list.hasMore}
            loaded={list.loadedCount}
            loading={list.isLoading}
            onBackToTop={() => scrollToTop(listTopRef.current)}
            total={filtered.length}
            unit="条"
          />
        </div>
      )}

      <FilterDialog
        actors={actorOptions}
        disks={[...EMPTY_DISKS]}
        filters={filters}
        onChange={onFiltersChange}
        onClose={() => setFilterOpen(false)}
        onReset={() => onFiltersChange(NO_FILTERS)}
        open={filterOpen}
        segments={["actors", "tags"]}
        tags={tagOptions}
      />

      <Dialog
        label={opened ? `${videoDisplayName(opened.video)} · ${highlightLabel(opened.highlight)}` : "精彩时刻"}
        onOpenChange={(next) => !next && setPreview(null)}
        open={opened !== null}
        width="min(1040px, calc(100vw - 48px))"
      >
        <DialogContent className="p-4">
          <DialogCloseButton />
          <div className="flex max-h-[calc(100vh-180px)] min-h-[260px] items-center justify-center overflow-auto rounded-[var(--radius)] bg-black/35 p-2">
            {opened &&
              (isHighlightVideo(opened.highlight) ? (
                <LoopingClip
                  aspect={null}
                  className="h-[min(68vh,calc(100vh-210px))] rounded-[var(--radius)]"
                  fit="contain"
                  label={highlightLabel(opened.highlight)}
                  src={highlightURL(opened.highlight)}
                />
              ) : (
                <img
                  alt={highlightLabel(opened.highlight)}
                  className="max-h-[calc(100vh-210px)] max-w-full object-contain"
                  src={highlightURL(opened.highlight)}
                />
              ))}
          </div>

          {opened ? (
            <div className="mt-3 flex flex-wrap items-center gap-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-semibold text-[var(--text)]">
                  {videoDisplayName(opened.video)}
                </p>
                <p className="truncate text-xs text-[var(--muted)]">
                  {[highlightLabel(opened.highlight), ...(opened.video.actors ?? [])].join(" · ")}
                </p>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <Button
                  onClick={() => {
                    const target = opened.video;
                    setPreview(null);
                    onOpenDetail(target);
                  }}
                  size="sm"
                >
                  查看详情
                </Button>
                <Button
                  disabled={openedUnavailable !== undefined}
                  icon={<Icon className="size-3.5" name="play" />}
                  onClick={() => {
                    const target = opened.video;
                    setPreview(null);
                    onPlay(target);
                  }}
                  size="sm"
                  title={openedUnavailable ? `${openedUnavailable}，无法播放正片` : "立即打开正片"}
                  variant="primary"
                >
                  {openedUnavailable ?? "打开正片"}
                </Button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
