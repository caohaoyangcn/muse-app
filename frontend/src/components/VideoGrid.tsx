import { useRef } from "react";
import type { Video } from "../types";
import { usePagedList } from "../hooks/usePagedList";
import { useRevealInPage } from "../hooks/useRevealInPage";
import { Pagination } from "../ui/pagination";
import VideoCard from "./VideoCard";

/** 画布 `01 · 收藏库` 的口径：页深 50，120 部 = 3 页。 */
const PAGE_SIZE = 50;

/**
 * 卡片网格：列数由宽度决定（画布要求 1440 四列、1100 三列）。
 *
 * 用 `repeat(auto-fill, minmax(262px, 1fr))` 而不是固定的列数 + 密度滑杆：
 * 262 是画布上的卡片宽，1440 窗口的内容区（1200）正好排 4 列、1100 窗口（860）排 3 列，
 * 中间的宽度自动摊平，不需要 JS 量宽度，也不会再出现"默认窗口只有 1 列"。
 */
export default function VideoGrid({
  videos,
  memoryKey,
  focusedId,
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
}: {
  videos: Video[];
  memoryKey: string;
  /** 键盘当前落在的那一张；没有批量选择，所以最多一个。 */
  focusedId: number | null;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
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
        {videos.slice(paging.startIndex, paging.endIndex).map((v) => (
          <VideoCard
            key={v.id}
            focused={v.id === focusedId}
            onContextMenu={onContextMenu}
            onLike={onLike}
            onOpen={onOpen}
            onPlay={onPlay}
            video={v}
          />
        ))}
      </div>
      <Pagination
        page={paging.page}
        pageCount={paging.pageCount}
        onPageChange={turnPage}
        total={videos.length}
        unit="部"
      />
    </div>
  );
}
