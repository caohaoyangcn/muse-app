import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { client } from "../services/desktop";
import { invalidate } from "../services/live";
import type { ActorProfile, SortDir, SortKey, Video, ViewMode } from "../types";
import { actorAvatarURL, actorProfileMeta as profileMeta } from "../utils/format";
import { compareJavDBRating, compareLastOpened } from "../utils/sortVideos";
import { groupVideos } from "../utils/collections";
import { readViewMode, writeViewMode } from "../utils/viewPrefs";
import SearchBar from "./SearchBar";
import { SortAndView } from "./LibraryToolbar";
import { Avatar, EmptyState, Spinner, Toolbar } from "../ui/astryx";
import { Button } from "../ui/button";
import { Icon } from "../ui/icon";
import CollectionPanel from "./CollectionPanel";
import type { CollectionItem } from "./CollectionCard";
import VideoGrid from "./VideoGrid";
import VideoList from "./VideoList";
import { useActorFilms } from "../views/actors/useActorFilms";

/**
 * One actor's film list, rendered as its own workspace tab. It reuses the same
 * card/row views as the library, so opening, playing, liking and drag-select
 * all behave identically; only the data source differs (one actor's merged
 * cast). Sorting is local, mirroring the library grid.
 *
 * The list is a live query: a favorite removed from this tab, or edited in
 * another view, leaves the screen without this component knowing which write or
 * event caused it.
 */
export default function ActorFilmsView({
  name,
  onBack,
  onOpen,
  onPlay,
  onContextMenu,
  onAddToPlaylist,
  onNotify,
}: {
  name: string;
  /** Return to the aggregated actor index (the tab strip keeps this tab open). */
  onBack: () => void;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onAddToPlaylist?: (video: Video) => void;
  onNotify: (message: string, kind: "success" | "error") => void;
}) {
  const { videos, visible: visibleVideos, profile, keyword, setKeyword, filtering, loading, error } =
    useActorFilms(name);
  const [sortBy, setSortBy] = useState<SortKey>("javdbRating");
  const [sortDir, setSortDir] = useState<SortDir>("desc");
  const [view, setView] = useState<ViewMode>(readViewMode);

  const nameCollator = useMemo(
    () => new Intl.Collator(undefined, { numeric: true, sensitivity: "base" }),
    [],
  );
  const sortedVideos = useMemo(() => {
    const list = [...visibleVideos];
    const dir = sortDir === "asc" ? 1 : -1;
    list.sort((a, b) => {
      if (sortBy === "javdbRating") return compareJavDBRating(a, b, sortDir);
      if (sortBy === "lastOpenedAt") return compareLastOpened(a, b, sortDir);
      let c: number;
      if (sortBy === "fileName") c = nameCollator.compare(a.fileName, b.fileName);
      else if (sortBy === "fileSize") c = a.fileSize - b.fileSize;
      else if (sortBy === "likeCount") c = a.likeCount - b.likeCount || a.id - b.id;
      else c = a.createdAt - b.createdAt || a.id - b.id;
      return c * dir;
    });
    return list;
  }, [visibleVideos, sortBy, sortDir, nameCollator]);


  // The like count is part of this list, so the click only writes; the live
  // query re-reads and the card follows.
  const handleLike = useCallback(
    (id: number) => {
      client.likeVideo(id)
        .then(() => invalidate())
        .catch((e) => onNotify(`点赞失败：${String(e)}`, "error"));
    },
    [onNotify],
  );

  const handleToggleWatchLater = useCallback(
    (id: number) => {
      const video = videos.find((candidate) => candidate.id === id);
      if (!video) return;
      const next = !(video.watchLaterAt > 0);
      client.setVideoWatchLater(id, next)
        .then(() => {
          onNotify(next ? "已加入稍后再看" : "已移出稍后再看", "success");
          invalidate();
        })
        .catch((e) => onNotify(`更新稍后再看失败：${String(e)}`, "error"));
    },
    [videos, onNotify],
  );

  const handleViewChange = useCallback((v: ViewMode) => {
    setView(v);
    writeViewMode(v);
  }, []);

  // A different actor, keyword or sort is a different paged list.
  const listKey = `desktop:actor:${name}:${keyword.trim()}:${sortBy}:${sortDir}`;
  const items = useMemo(() => groupVideos(sortedVideos), [sortedVideos]);
  const [expanded, setExpanded] = useState<{
    key: string;
    anchor: { left: number; top: number; bottom: number };
    scrim: { left: number; top: number; width: number; height: number };
  } | null>(null);
  const expandedItem = useMemo<CollectionItem | null>(() => {
    if (!expanded) return null;
    return (
      items.find(
        (item): item is CollectionItem => item.kind === "collection" && item.key === expanded.key,
      ) ?? null
    );
  }, [expanded, items]);
  const closeCollection = useCallback(() => setExpanded(null), []);
  const toggleCollection = useCallback((item: CollectionItem, anchor: DOMRect) => {
    setExpanded((current) => {
      if (current && current.key === item.key) return null;
      const main = document.querySelector("main");
      const rect = main
        ? main.getBoundingClientRect()
        : { left: 0, top: 0, width: window.innerWidth, height: window.innerHeight };
      return {
        key: item.key,
        anchor: { left: anchor.left, top: anchor.top, bottom: anchor.bottom },
        scrim: { left: rect.left, top: rect.top, width: rect.width, height: rect.height },
      };
    });
  }, []);
  useEffect(() => {
    if (expanded && !expandedItem) setExpanded(null);
  }, [expanded, expandedItem]);
  const videoListProps = {
    items,
    memoryKey: listKey,
    /* 这一页没有键盘游标，也不需要批量选择。 */
    focusedKey: null,
    onOpen,
    onPlay,
    onContextMenu,
    onLike: handleLike,
    onToggleWatchLater: handleToggleWatchLater,
  };
  const gridItemProps = {
    ...videoListProps,
    expandedKey: expanded?.key ?? null,
    onToggleCollection: toggleCollection,
  };

  // A new filter or sort starts at the top of the list instead of at the
  // offset the previous one had scrolled to. The mount pass is skipped so the
  // shell's tab restore still owns the first position.
  const listTopRef = useRef<HTMLDivElement | null>(null);
  const firstListKey = useRef(true);
  useEffect(() => {
    if (firstListKey.current) {
      firstListKey.current = false;
      return;
    }
    listTopRef.current?.scrollIntoView({ block: "start" });
  }, [listKey]);

  return (
    <div>
      <div className="scroll-mt-24" ref={listTopRef} />
      <Toolbar
        className="sticky top-0 z-[5] mb-3 bg-[var(--bg)] px-0 py-3.5 text-[13px] text-[var(--muted)]"
        label="演员作品筛选"
        size="sm"
        startContent={
          <div className="flex w-full items-center gap-2">
            <Button
              aria-label="返回演员列表"
              className="mr-1 h-auto px-0 text-[13px] text-[var(--muted)] hover:text-[var(--accent)]"
              icon={<Icon className="size-3.5" name="arrow-left" />}
              onClick={onBack}
              variant="ghost"
            >
              演员
            </Button>
            <span>
              「{name}」 —{" "}
              {loading
                ? "…"
                : filtering
                  ? `匹配 ${sortedVideos.length} / 共 ${videos.length} 个视频`
                  : `${videos.length} 个视频`}
            </span>
            <div className="ml-auto">
              <SearchBar value={keyword} onChange={setKeyword} placeholder="筛选该演员影片" />
            </div>
          </div>
        }
        variant="transparent"
      />
      {profile && <ActorProfileHeader profile={profile} />}
      {loading ? (
        <div className="flex min-h-[320px] items-center justify-center">
          <Spinner label="加载中…" size="lg" />
        </div>
      ) : error ? (
        <EmptyState description={error} title="加载失败" />
      ) : videos.length === 0 ? (
        <EmptyState description={`未找到「${name}」出演的收藏影片`} title="暂无影片" />
      ) : sortedVideos.length === 0 ? (
        <EmptyState description={`没有匹配“${keyword.trim()}”的影片`} title="无结果" />
      ) : (
        <>
          <div className="mb-3">
            <SortAndView
              onSortChange={(key, dir) => {
                setSortBy(key);
                setSortDir(dir);
              }}
              onViewChange={handleViewChange}
              sortBy={sortBy}
              sortDir={sortDir}
              view={view}
            />
          </div>
          {view === "grid" ? <VideoGrid {...gridItemProps} /> : <VideoList {...videoListProps} />}
        </>
      )}

      {expandedItem && expanded ? (
        <CollectionPanel
          anchor={expanded.anchor}
          item={expandedItem}
          onAddToPlaylist={onAddToPlaylist}
          onClose={closeCollection}
          onContextMenu={onContextMenu}
          onOpen={onOpen}
          onPlay={onPlay}
          onToggleWatchLater={handleToggleWatchLater}
          scrim={expanded.scrim}
        />
      ) : null}
    </div>
  );
}

/**
 * 演员档案头：头像 + 生日/身高/三围/出演数。数据来自刮削，可能不完整，所以每一项
 * 都单独判断——缺项直接不显示，而不是留一个空标签。
 */
function ActorProfileHeader({ profile }: { profile: ActorProfile }) {
  const avatar = actorAvatarURL(profile);
  const meta = profileMeta(profile);
  return (
    <div className="mb-4 flex items-start gap-3">
      <Avatar name={profile.name} size={64} src={avatar || undefined} />
      <div className="min-w-0">
        <div className="text-sm font-semibold">{profile.name}</div>
        {meta && <div className="mt-0.5 text-xs text-[var(--muted)]">{meta}</div>}
        {profile.aliases && profile.aliases.length > 0 && (
          <div className="mt-0.5 truncate text-xs text-[var(--muted)]">
            数据源别名：{profile.aliases.join("、")}
          </div>
        )}
      </div>
    </div>
  );
}
