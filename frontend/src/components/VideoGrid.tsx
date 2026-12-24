import { useRef } from "react";
import type { Video } from "../types";
import type { LibraryItem } from "../utils/collections";
import type { CollectionItem } from "./CollectionCard";
import { DESKTOP_BATCH_SIZE, useInfiniteList } from "../hooks/useInfiniteList";
import { useRevealInPage } from "../hooks/useRevealInPage";
import { InfiniteListFooter } from "../ui/infinite-list-footer";
import { scrollToTop } from "../utils/scroll";
import CollectionCard from "./CollectionCard";
import VideoCard from "./VideoCard";

/**
 * 卡片网格：卡宽来自桌面壳发布的 `--grid-card-width`（默认 340px），列数随
 * 主区宽度自动排布。
 *
 * 用固定卡宽轨道而不是 `1fr`：Alt+滚轮每换一个档位，卡片宽度都会立即变化，
 * 不会等到列数跨阈值才跳变。`min(卡宽, 100%)` 让窄主区和垂直标签栏拖到最宽时
 * 自动降为一列且不横向溢出；`auto-fill` 让拖拽标签栏宽度时由 CSS 实时重排，
 * 不需要 JS 量宽度。缩放值挂在根节点，因此最近播放和演员作品网格也继承同一比例。
 *
 * 渲染单位是「卡位」而不是视频：一部多段作品在这里是一个卡位（画布 `合集 · 01`）。
 */
export default function VideoGrid({
  items,
  memoryKey,
  focusedKey,
  expandedKey,
  windowOwner = "self",
  onToggleCollection,
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
  onToggleWatchLater,
}: {
  items: LibraryItem[];
  memoryKey: string;
  /** 键盘当前落在的卡位；没有批量选择，所以最多一个。 */
  focusedKey: string | null;
  /** 当前展开的合集卡位，null 表示都收起。 */
  expandedKey: string | null;
  /** `parent` 表示外层已经切好窗口并负责底栏（最近播放按日期分组时用）。 */
  windowOwner?: "self" | "parent";
  onToggleCollection: (item: CollectionItem, anchor: DOMRect) => void;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
  onToggleWatchLater: (id: number) => void;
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
    // The reveal hook scrolls by id; a collection is anchored on its first file.
    items: items.map((item) => ({
      id: item.kind === "video" ? item.video.id : item.members[0].id,
    })),
    startIndex: 0,
    endIndex: visibleItems.length,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });

  return (
    <div className="scroll-mt-28" ref={listRef}>
      <div
        className="grid"
        data-video-grid="true"
        style={{
          gridTemplateColumns: "repeat(auto-fill, min(var(--grid-card-width, 340px), 100%))",
          justifyContent: "center",
          columnGap: "var(--grid-gap, 16px)",
          rowGap: "var(--grid-gap, 16px)",
        }}
      >
        {visibleItems.map((item) =>
          item.kind === "collection" ? (
            <CollectionCard
              key={item.key}
              expanded={item.key === expandedKey}
              focused={item.key === focusedKey}
              item={item}
              onContextMenu={onContextMenu}
              onToggle={onToggleCollection}
            />
          ) : (
            <VideoCard
              key={item.key}
              focused={item.key === focusedKey}
              onContextMenu={onContextMenu}
              onLike={onLike}
              onToggleWatchLater={onToggleWatchLater}
              onOpen={onOpen}
              onPlay={onPlay}
              video={item.video}
            />
          ),
        )}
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
