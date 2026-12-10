import { useMemo, useRef, type ComponentProps } from "react";
import type { ViewMode } from "../types";
import { groupVideos } from "../utils/collections";
import { takeRecentWindow, type RecentPlayedGroup } from "../utils/recent";
import { DESKTOP_BATCH_SIZE, useInfiniteList } from "../hooks/useInfiniteList";
import { InfiniteListFooter } from "../ui/infinite-list-footer";
import { scrollToTop } from "../utils/scroll";
import VideoGrid from "./VideoGrid";
import VideoList from "./VideoList";

type VideoItemProps = Omit<ComponentProps<typeof VideoGrid>, "items">;

/**
 * The 最近播放 history, split into age groups. Each group renders the same
 * grid/list the library uses, so opening, playing, selecting, dragging and the
 * context menu behave identically; only the data set differs. Empty groups are
 * dropped by groupRecentlyPlayed, so a heading is never shown with zero rows.
 *
 * Groups are folded into cards the same way the library folds them: an episode
 * set watched together stays one collection inside its age group.
 */
export default function RecentlyPlayedView({
  groups,
  view,
  memoryKey,
  focusedKey,
  ...itemProps
}: { groups: RecentPlayedGroup[]; view: ViewMode; memoryKey: string } & VideoItemProps) {
  const listRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const sections = useMemo(
    () =>
      groups.map((group) => ({
        key: group.key,
        label: group.label,
        videoCount: group.videos.length,
        items: groupVideos(group.videos),
      })),
    [groups],
  );
  // 日期分组只是视觉分段；加载窗口按整屏一条时间线计算，底栏也只保留一条。
  const flatItems = useMemo(() => sections.flatMap((section) => section.items), [sections]);
  const revealIndex =
    focusedKey == null ? null : flatItems.findIndex((item) => item.key === focusedKey);
  const list = useInfiniteList({
    total: flatItems.length,
    listKey: `desktop:recent:${memoryKey}`,
    batchSize: DESKTOP_BATCH_SIZE,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
    sentinelRef,
  });
  const visibleSections = takeRecentWindow(sections, list.loadedCount);

  return (
    <div className="flex flex-col gap-6 pb-2" ref={listRef}>
      {visibleSections.map((section) => {
        return (
          <section key={section.key} aria-labelledby={`recent-group-${section.key}`}>
            <div className="mb-2 flex items-baseline gap-2 border-b border-[var(--border)] pb-1.5">
              <h3
                id={`recent-group-${section.key}`}
                className="m-0 text-sm font-semibold tracking-[0.1px] text-[var(--text)]"
              >
                {section.label}
              </h3>
              <span className="text-xs text-[var(--muted)]">{section.videoCount} 个视频</span>
            </div>
            {view === "grid" ? (
              <VideoGrid
                {...itemProps}
                focusedKey={focusedKey}
                items={section.items}
                memoryKey={`${memoryKey}:${section.key}`}
                windowOwner="parent"
              />
            ) : (
              <VideoList
                {...itemProps}
                focusedKey={focusedKey}
                items={section.items}
                memoryKey={`${memoryKey}:${section.key}`}
                showLastPlayed
                windowOwner="parent"
              />
            )}
          </section>
        );
      })}
      <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
      <InfiniteListFooter
        hasMore={list.hasMore}
        loaded={list.loadedCount}
        loading={list.isLoading}
        onBackToTop={() => scrollToTop(listRef.current)}
        total={flatItems.length}
        unit="部"
      />
    </div>
  );
}
