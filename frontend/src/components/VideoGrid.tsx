import { useRef } from "react";
import type { Video } from "../types";
import type { LibraryItem } from "../utils/collections";
import type { CollectionItem } from "./CollectionCard";
import { usePagedList } from "../hooks/usePagedList";
import { useRevealInPage } from "../hooks/useRevealInPage";
import { Pagination } from "../ui/pagination";
import CollectionCard from "./CollectionCard";
import VideoCard from "./VideoCard";

/** 画布 `01 · 收藏库` 的口径：页深 50，120 部 = 3 页。 */
const PAGE_SIZE = 50;

/**
 * 卡片网格：列数由宽度决定（画布要求 1440 四列、1100 三列）。
 *
 * 用 `repeat(auto-fill, minmax(262px, 1fr))` 而不是固定的列数 + 密度滑杆：
 * 262 是画布上的卡片宽，1440 窗口的内容区（1200）正好排 4 列、1100 窗口（860）排 3 列，
 * 中间的宽度自动摊平，不需要 JS 量宽度，也不会再出现"默认窗口只有 1 列"。
 *
 * 渲染单位是「卡位」而不是视频：一部多段作品在这里是一个卡位（画布 `合集 · 01`）。
 */
export default function VideoGrid({
  items,
  memoryKey,
  focusedKey,
  expandedKey,
  onToggleCollection,
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
}: {
  items: LibraryItem[];
  memoryKey: string;
  /** 键盘当前落在的卡位；没有批量选择，所以最多一个。 */
  focusedKey: string | null;
  /** 当前展开的合集卡位，null 表示都收起。 */
  expandedKey: string | null;
  onToggleCollection: (item: CollectionItem, anchor: DOMRect) => void;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
}) {
  const revealIndex = focusedKey == null ? null : items.findIndex((item) => item.key === focusedKey);
  const listRef = useRef<HTMLDivElement | null>(null);

  const paging = usePagedList({
    total: items.length,
    listKey: memoryKey,
    pageSize: PAGE_SIZE,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });
  useRevealInPage({
    listRef,
    // The reveal hook scrolls by id; a collection is anchored on its first file.
    items: items.map((item) => ({
      id: item.kind === "video" ? item.video.id : item.members[0].id,
    })),
    startIndex: paging.startIndex,
    endIndex: paging.endIndex,
    revealIndex: revealIndex != null && revealIndex >= 0 ? revealIndex : null,
  });

  const turnPage = (next: number) => {
    paging.goToPage(next);
    // The sticky toolbar sits over the top of the pane; the wrapper's
    // scroll-margin keeps the first row visible below it.
    listRef.current?.scrollIntoView({ block: "start", inline: "nearest" });
  };

  return (
    <div className="scroll-mt-28" ref={listRef}>
      <div
        className="grid gap-4"
        style={{ gridTemplateColumns: "repeat(auto-fill, minmax(262px, 1fr))" }}
      >
        {items.slice(paging.startIndex, paging.endIndex).map((item) =>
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
              onOpen={onOpen}
              onPlay={onPlay}
              video={item.video}
            />
          ),
        )}
      </div>
      <Pagination
        page={paging.page}
        pageCount={paging.pageCount}
        onPageChange={turnPage}
        total={items.length}
        unit="部"
      />
    </div>
  );
}
