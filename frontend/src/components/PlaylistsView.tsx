import { useCallback, useEffect, useMemo, useState } from "react";
import { client } from "../services/desktop";
import { invalidate } from "../services/live";
import type { Playlist, Video, ViewMode } from "../types";
import type { Notice } from "../ui/report";
import { groupVideos, type LibraryItem } from "../utils/collections";
import {
  formatDuration,
  formatFileSize,
  videoCoverURL,
  videoResolution,
} from "../utils/format";
import {
  filterPlaylistVideos,
  playlistRuleText,
  playlistSections,
  WATCH_LATER_PLAYLIST_ID,
} from "../utils/playlists";
import { videoDisplayName } from "../utils/videoName";
import { usePlaylistVideos } from "../views/playlists/usePlaylists";
import { Badge, ClickableCard, EmptyState } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";
import { Input } from "../ui/input";
import {
  DropdownMenuDivider,
  DropdownMenuItem,
} from "../ui/astryx";
import { MenuSurface } from "../ui/menu";
import CollectionCard, { type CollectionItem } from "./CollectionCard";
import CollectionPanel from "./CollectionPanel";
import {
  AddVideosDialog,
  DeletePlaylistDialog,
  PlaylistNameDialog,
} from "./PlaylistDialogs";

function isUnavailable(video: Video): boolean {
  return (
    video.volumeOffline === true ||
    video.status === "missing" ||
    (video.sourceId > 0 && video.sourceOffline === true)
  );
}

function unavailableLabel(video: Video): string {
  if (video.volumeOffline) return "磁盘未接入";
  if (video.status === "missing") return "文件缺失";
  if (video.sourceId > 0 && video.sourceOffline) return "网盘离线";
  return "";
}

export default function PlaylistsView({
  playlists,
  loading,
  error,
  reload,
  activeId,
  onActiveChange,
  onOpenDetail,
  onPlay,
  onContextMenu,
  onPickVideo,
  onToggleWatchLater,
  onNotify,
  onGoLibrary,
}: {
  playlists: Playlist[];
  loading: boolean;
  error: string | null;
  reload: () => void;
  activeId: number;
  onActiveChange: (id: number) => void;
  onOpenDetail: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onPickVideo: (video: Video) => void;
  onToggleWatchLater: (video: Video) => void;
  onNotify: (notice: Notice) => void;
  onGoLibrary: () => void;
}) {
  const [search, setSearch] = useState("");
  const [view, setView] = useState<ViewMode>("grid");
  const [rowMenu, setRowMenu] = useState<{ x: number; y: number; playlist: Playlist } | null>(null);
  const [nameDialog, setNameDialog] = useState<
    { mode: "create" } | { mode: "rename"; playlist: Playlist } | null
  >(null);
  const [deleteTarget, setDeleteTarget] = useState<Playlist | null>(null);
  const [addTarget, setAddTarget] = useState<Playlist | null>(null);
  const [expanded, setExpanded] = useState<{
    key: string;
    anchor: { left: number; top: number; bottom: number };
    scrim: { left: number; top: number; width: number; height: number };
  } | null>(null);

  const { pinned, custom } = useMemo(() => playlistSections(playlists), [playlists]);
  const fallback = pinned ?? playlists[0] ?? null;
  const active =
    playlists.find((playlist) => playlist.id === activeId) ??
    playlists.find((playlist) => playlist.id === WATCH_LATER_PLAYLIST_ID) ??
    fallback;

  // A deleted playlist (or a stale remembered id) falls back to the pinned one.
  useEffect(() => {
    if (!loading && !error && fallback && (!active || active.id !== activeId)) {
      onActiveChange(fallback.id);
    }
  }, [loading, error, fallback, active, activeId, onActiveChange]);

  useEffect(() => {
    setSearch("");
    setExpanded(null);
    setRowMenu(null);
  }, [active?.id]);

  const playlistVideos = usePlaylistVideos(active?.id ?? null);
  const videos = playlistVideos.videos;
  const filtered = useMemo(
    () => filterPlaylistVideos(videos, search),
    [videos, search],
  );
  const items = useMemo(() => groupVideos(filtered), [filtered]);
  const existingIds = useMemo(() => new Set(videos.map((video) => video.id)), [videos]);
  const offlineCount = useMemo(() => videos.filter(isUnavailable).length, [videos]);

  const expandedItem = useMemo<CollectionItem | null>(() => {
    if (!expanded) return null;
    return (
      items.find(
        (item): item is CollectionItem =>
          item.kind === "collection" && item.key === expanded.key,
      ) ?? null
    );
  }, [expanded, items]);

  useEffect(() => {
    if (expanded && !expandedItem) setExpanded(null);
  }, [expanded, expandedItem]);

  useEffect(() => {
    if (!expanded) return;
    const onResize = () => setExpanded(null);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, [expanded]);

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

  const removeFromPlaylist = useCallback(
    async (playlist: Playlist, video: Video) => {
      try {
        await client.setPlaylistMembership(playlist.id, [video.id], false);
        invalidate();
        onNotify({
          kind: "info",
          message: playlist.builtIn
            ? "已移出稍后再看，影片仍保留在收藏库"
            : "已移出片单，影片仍保留在收藏库",
        });
      } catch (e) {
        onNotify({ kind: "error", message: "移出片单失败", details: [String(e)] });
      }
    },
    [onNotify],
  );

  const openPlaylistMenu = (playlist: Playlist, event: React.MouseEvent) => {
    event.stopPropagation();
    const rect = event.currentTarget.getBoundingClientRect();
    setRowMenu({ x: rect.right - 8, y: rect.bottom + 4, playlist });
  };

  if (loading && playlists.length === 0) {
    return (
      <div className="flex h-full min-h-[420px] gap-4 pt-4">
        <div className="w-[228px] shrink-0 rounded-[10px] border border-[var(--border)] bg-[var(--panel)] p-3">
          <div className="flex items-center justify-between">
            <h2 className="m-0 text-[15px] font-semibold">片单</h2>
            <span className="h-7 w-20 animate-pulse rounded-[7px] bg-[var(--panel-2)]" />
          </div>
          <div className="mt-4 flex flex-col gap-2">
            {[0, 1, 2, 3].map((row) => (
              <span
                key={row}
                className="h-8 w-full animate-pulse rounded-[6px] bg-[var(--panel-2)]"
              />
            ))}
          </div>
        </div>
        <div className="min-w-0 flex-1 rounded-[10px] border border-[var(--border)] bg-[var(--panel)] p-4">
          <span className="block h-5 w-36 animate-pulse rounded bg-[var(--panel-2)]" />
          <span className="mt-2 block h-3 w-28 animate-pulse rounded bg-[var(--panel-2)]" />
          <div className="mt-5 grid grid-cols-3 gap-4">
            {[0, 1, 2, 3, 4, 5].map((card) => (
              <span
                key={card}
                className="block aspect-video animate-pulse rounded-[8px] bg-[var(--panel-2)]"
              />
            ))}
          </div>
        </div>
      </div>
    );
  }

  if (error && playlists.length === 0) {
    return (
      <div className="flex h-full min-h-[420px] gap-4 pt-4">
        <div className="w-[228px] shrink-0 rounded-[10px] border border-[var(--border)] bg-[var(--panel)] p-3">
          <h2 className="m-0 text-[15px] font-semibold">片单</h2>
          <p className="mt-3 text-[12px] leading-5 text-[var(--muted)]">
            片单列表没能读取出来。点右侧「重新加载」再试一次。
          </p>
        </div>
        <div className="grid min-w-0 flex-1 place-items-center rounded-[10px] border border-[var(--border)] bg-[var(--panel)] p-4">
          <EmptyState
            actions={
              <Button onClick={reload} size="sm" variant="primary">
                重新加载
              </Button>
            }
            description="读取片单时出错。收藏库里的影片、源文件与已有片单记录不受影响，请重试。"
            title="片单加载失败"
          />
        </div>
      </div>
    );
  }

  if (!active) {
    return (
      <div className="grid h-full min-h-[320px] place-items-center">
        <EmptyState
          actions={
            <Button onClick={() => setNameDialog({ mode: "create" })} size="sm" variant="primary">
              新建片单
            </Button>
          }
          description="片单只整理收藏，不会复制或移动源文件。"
          title="还没有片单"
        />
      </div>
    );
  }

  const meta = `${videos.length} 部影片 · ${playlistRuleText(active)}`;
  const showLoading = playlistVideos.loading && videos.length === 0;
  const showError = Boolean(playlistVideos.error) && videos.length === 0;

  const playlistRow = (playlist: Playlist) => {
    const selected = active.id === playlist.id;
    return (
      <div
        key={playlist.id}
        className={
          selected
            ? "group flex items-center gap-1 rounded-[6px] bg-[var(--accent-bg)]"
            : "group flex items-center gap-1 rounded-[6px] hover:bg-[var(--panel-2)]"
        }
      >
        <Button
          aria-current={selected ? "page" : undefined}
          className={
            selected
              ? "h-8 min-w-0 flex-1 justify-start gap-2 px-2 text-[12px] text-[var(--text)]"
              : "h-8 min-w-0 flex-1 justify-start gap-2 px-2 text-[12px] text-[var(--muted)] hover:text-[var(--text)]"
          }
          icon={
            <Icon
              className={selected ? "size-3.5 text-[var(--accent-text)]" : "size-3.5 text-[var(--muted)]"}
              name={playlist.builtIn ? "clock" : "list"}
            />
          }
          onClick={() => onActiveChange(playlist.id)}
          title={playlist.name}
          variant="ghost"
        >
          <span className="flex min-w-0 flex-1 items-center gap-1.5">
            <span className={selected ? "min-w-0 flex-1 truncate text-left font-semibold" : "min-w-0 flex-1 truncate text-left"}>
              {playlist.name}
            </span>
            {playlist.builtIn ? (
              <span className="shrink-0 rounded-[4px] bg-[rgba(124,92,255,0.16)] px-1 text-[10px] leading-4 text-[var(--accent-text)]">
                置顶
              </span>
            ) : null}
            <span className="shrink-0 text-[11px] tabular-nums text-[var(--muted)]">
              {playlist.count}
            </span>
          </span>
        </Button>
        {playlist.builtIn ? null : (
          <Button
            aria-label={`「${playlist.name}」片单操作`}
            className="mr-0.5 size-7 shrink-0 rounded-[5px] p-0 text-[var(--muted)] hover:text-[var(--text)]"
            icon={<Icon className="size-3.5" name="more-horizontal" />}
            onClick={(event) => openPlaylistMenu(playlist, event)}
            size="sm"
            tooltip="片单操作"
            variant="ghost"
          />
        )}
      </div>
    );
  };

  return (
    <div className="flex h-full min-h-[420px] gap-4 pt-4" data-playlists-view="true">
      <aside
        aria-label="片单列表"
        className="flex w-[228px] shrink-0 flex-col rounded-[10px] border border-[var(--border)] bg-[var(--panel)]"
      >
        <div className="flex items-center gap-2 px-3 pb-2 pt-3">
          <div className="flex min-w-0 flex-1 items-baseline gap-1.5">
            <h2 className="m-0 text-[15px] font-semibold text-[var(--text)]">片单</h2>
            <span className="text-[11px] tabular-nums text-[var(--muted)]">{playlists.length}</span>
          </div>
          <Button
            className="h-7 shrink-0 gap-1 px-2 text-[11px]"
            icon={<Icon className="size-3" name="plus" />}
            onClick={() => setNameDialog({ mode: "create" })}
            size="sm"
          >
            新建片单
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-2">
          <div className="px-2 pb-1 pt-2 text-[10px] font-semibold tracking-wide text-[var(--faint)]">
            置顶
          </div>
          {pinned ? playlistRow(pinned) : null}
          <div className="px-2 pb-1 pt-3 text-[10px] font-semibold tracking-wide text-[var(--faint)]">
            我的片单
          </div>
          {custom.map(playlistRow)}
          {custom.length === 0 ? (
            <p className="px-2 py-2 text-[11px] leading-4 text-[var(--muted)]">
              还没有自定义片单，点上方「新建片单」开始整理。
            </p>
          ) : null}
        </div>
        <p className="m-0 border-t border-[var(--border)] px-3 py-2.5 text-[10px] leading-4 text-[var(--faint)]">
          片单只整理收藏，不会复制或移动源文件。
        </p>
      </aside>

      <section
        aria-label={active.name}
        className="flex min-w-0 flex-1 flex-col rounded-[10px] border border-[var(--border)] bg-[var(--panel)]"
      >
        <div className="flex flex-wrap items-center gap-2 border-b border-[var(--border)] px-4 py-3">
          <div className="min-w-0">
            <div className="flex min-w-0 items-center gap-2">
              <h2
                className="m-0 max-w-[360px] truncate text-[16px] font-semibold leading-6 text-[var(--text)]"
                title={active.name}
              >
                {active.name}
              </h2>
              {active.builtIn ? <Badge label="置顶" variant="purple" /> : null}
            </div>
            <div className="mt-0.5 text-[11px] leading-4 text-[var(--muted)]">{meta}</div>
          </div>
          <div className="ml-auto flex min-w-[160px] max-w-[220px] flex-1 items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
            <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="search" />
            <Input
              aria-label="搜索此片单"
              className="min-w-0 flex-1 border-0 bg-transparent text-[12px]"
              hasClear
              onChange={(event) => setSearch(event.target.value)}
              placeholder="搜索此片单"
              type="search"
              value={search}
            />
          </div>
          <Button
            className="h-8 shrink-0 gap-1.5 px-2.5 text-[12px]"
            icon={<Icon className="size-3.5" name="plus" />}
            onClick={() => setAddTarget(active)}
            variant="primary"
          >
            添加影片
          </Button>
          <div className="flex shrink-0 items-center rounded-md border border-[var(--border)] p-0.5">
            <Button
              aria-label="网格视图"
              className={
                view === "grid"
                  ? "size-7 rounded-[5px] bg-[var(--accent-bg)] p-0 text-[var(--accent-text)]"
                  : "size-7 rounded-[5px] p-0 text-[var(--muted)]"
              }
              icon={<Icon className="size-3.5" name="grid" />}
              onClick={() => setView("grid")}
              size="sm"
              tooltip="网格视图"
              variant="ghost"
            />
            <Button
              aria-label="列表视图"
              className={
                view === "list"
                  ? "size-7 rounded-[5px] bg-[var(--accent-bg)] p-0 text-[var(--accent-text)]"
                  : "size-7 rounded-[5px] p-0 text-[var(--muted)]"
              }
              icon={<Icon className="size-3.5" name="list" />}
              onClick={() => setView("list")}
              size="sm"
              tooltip="列表视图"
              variant="ghost"
            />
          </div>
          {active.builtIn ? null : (
            <Button
              aria-label="片单操作"
              className="size-8 shrink-0 rounded-md p-0 text-[var(--muted)]"
              icon={<Icon className="size-4" name="more-horizontal" />}
              onClick={(event) => openPlaylistMenu(active, event)}
              size="sm"
              tooltip="片单操作"
              variant="ghost"
            />
          )}
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto p-4">
          {showLoading ? (
            <div
              className="grid"
              style={{
                gridTemplateColumns: "repeat(auto-fill, min(var(--grid-card-width, 340px), 100%))",
                gap: "var(--grid-gap, 16px)",
                justifyContent: "center",
              }}
            >
              {[0, 1, 2, 3, 4, 5].map((card) => (
                <div key={card} className="overflow-hidden rounded-[10px] border border-[var(--border)]">
                  <div className="aspect-video w-full animate-pulse bg-[var(--panel-2)]" />
                  <div className="space-y-2 p-3">
                    <div className="h-3.5 w-4/5 animate-pulse rounded bg-[var(--panel-2)]" />
                    <div className="h-3 w-2/5 animate-pulse rounded bg-[var(--panel-2)]" />
                  </div>
                </div>
              ))}
            </div>
          ) : showError ? (
            <EmptyState
              actions={
                <Button onClick={() => playlistVideos.reload()} size="sm" variant="primary">
                  重新加载
                </Button>
              }
              className="min-h-[320px]"
              description="读取片单时出错。收藏库里的影片、源文件与已有片单记录不受影响，请重试。"
              title="片单加载失败"
            />
          ) : videos.length === 0 ? (
            <EmptyState
              actions={
                <div className="flex items-center gap-2">
                  <Button
                    icon={<Icon className="size-3.5" name="plus" />}
                    onClick={() => setAddTarget(active)}
                    size="sm"
                    variant="primary"
                  >
                    添加影片
                  </Button>
                  <Button onClick={onGoLibrary} size="sm">
                    去全部收藏
                  </Button>
                </div>
              }
              className="min-h-[320px]"
              description={
                active.builtIn
                  ? "在收藏库的卡片、详情页、合集面板或右键菜单中，把想留到之后看的影片加入这里。"
                  : "从收藏库挑几部影片加入这个片单，稍后再从这里接着看。"
              }
              icon={<Icon className="size-8 text-[var(--accent-text)]" name={active.builtIn ? "clock" : "list"} />}
              title={active.builtIn ? "还没有稍后再看的影片" : "这个片单还是空的"}
            />
          ) : items.length === 0 ? (
            <EmptyState
              actions={
                <Button onClick={() => setSearch("")} size="sm">
                  清空搜索
                </Button>
              }
              className="min-h-[320px]"
              description={`没有找到包含“${search.trim()}”的影片，换个关键词试试。`}
              icon={<Icon className="size-8 text-[var(--accent-text)]" name="search" />}
              title="没有匹配的影片"
            />
          ) : (
            <>
              {offlineCount > 0 ? (
                <div className="mb-3 flex items-center gap-2 rounded-[8px] border border-[rgba(240,180,41,0.3)] bg-[rgba(240,180,41,0.08)] px-3 py-2 text-[12px] text-[var(--text)]">
                  <Icon className="size-3.5 shrink-0 text-[var(--warning,var(--accent-text))]" name="alert" />
                  <span>
                    有 {offlineCount} 部影片暂时无法播放，仍保留在片单中；插回磁盘或恢复文件后即可继续。
                  </span>
                </div>
              ) : null}
              {view === "grid" ? (
                <div
                  className="grid"
                  data-video-grid="true"
                  style={{
                    gridTemplateColumns: "repeat(auto-fill, min(var(--grid-card-width, 340px), 100%))",
                    gap: "var(--grid-gap, 16px)",
                    justifyContent: "center",
                  }}
                >
                  {items.map((item) =>
                    item.kind === "collection" ? (
                      <CollectionCard
                        key={item.key}
                        expanded={expanded?.key === item.key}
                        focused={false}
                        item={item}
                        onContextMenu={onContextMenu}
                        onToggle={toggleCollection}
                      />
                    ) : (
                      <PlaylistVideoCard
                        key={item.key}
                        onOpen={onOpenDetail}
                        onPlay={onPlay}
                        onRemove={() => void removeFromPlaylist(active, item.video)}
                        onContextMenu={onContextMenu}
                        playlist={active}
                        video={item.video}
                      />
                    ),
                  )}
                </div>
              ) : (
                <div className="flex flex-col gap-1.5">
                  {items.map((item) => (
                    <PlaylistRow
                      key={item.key}
                      item={item}
                      onOpen={onOpenDetail}
                      onPlay={onPlay}
                      onRemove={(video) => void removeFromPlaylist(active, video)}
                      onContextMenu={onContextMenu}
                      onToggleCollection={toggleCollection}
                      playlist={active}
                    />
                  ))}
                </div>
              )}
            </>
          )}
        </div>
      </section>

      {expandedItem && expanded ? (
        <CollectionPanel
          anchor={expanded.anchor}
          item={expandedItem}
          mode="playlist"
          onAddToPlaylist={onPickVideo}
          onClose={closeCollection}
          onContextMenu={onContextMenu}
          onOpen={onOpenDetail}
          onPlay={onPlay}
          onRemoveFromPlaylist={(video) => void removeFromPlaylist(active, video)}
          onToggleWatchLater={(id) => {
            const video = videos.find((candidate) => candidate.id === id);
            if (video) onToggleWatchLater(video);
          }}
          playlistBuiltIn={active.builtIn}
          scrim={expanded.scrim}
        />
      ) : null}

      {rowMenu ? (
        <MenuSurface
          label={`「${rowMenu.playlist.name}」片单操作`}
          onClose={() => setRowMenu(null)}
          x={rowMenu.x}
          y={rowMenu.y}
        >
          <DropdownMenuItem
            icon={<Icon className="size-3.5" name="pencil" />}
            label="重命名片单"
            onClick={() => {
              setNameDialog({ mode: "rename", playlist: rowMenu.playlist });
              setRowMenu(null);
            }}
          />
          <DropdownMenuDivider />
          <DropdownMenuItem
            icon={<Icon className="size-3.5" name="archive" />}
            label="删除片单"
            onClick={() => {
              setDeleteTarget(rowMenu.playlist);
              setRowMenu(null);
            }}
            variant="destructive"
          />
        </MenuSurface>
      ) : null}

      {nameDialog ? (
        <PlaylistNameDialog
          mode={nameDialog.mode}
          onClose={() => setNameDialog(null)}
          onDone={(message, created) => {
            if (created) onActiveChange(created.id);
            setNameDialog(null);
            onNotify({ kind: "success", message });
          }}
          playlist={nameDialog.mode === "rename" ? nameDialog.playlist : null}
          playlists={playlists}
        />
      ) : null}

      {deleteTarget ? (
        <DeletePlaylistDialog
          onClose={() => setDeleteTarget(null)}
          onDone={(message) => {
            if (deleteTarget.id === activeId) onActiveChange(WATCH_LATER_PLAYLIST_ID);
            setDeleteTarget(null);
            onNotify({ kind: "success", message });
          }}
          playlist={deleteTarget}
        />
      ) : null}

      {addTarget ? (
        <AddVideosDialog
          existingIds={existingIds}
          onClose={() => setAddTarget(null)}
          onDone={(message) => {
            setAddTarget(null);
            onNotify({ kind: "success", message });
          }}
          playlist={addTarget}
        />
      ) : null}
    </div>
  );
}

function PlaylistVideoCard({
  video,
  playlist,
  onOpen,
  onPlay,
  onRemove,
  onContextMenu,
}: {
  video: Video;
  playlist: Playlist;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onRemove: () => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
}) {
  const unavailable = unavailableLabel(video);
  const hasThumb =
    !video.volumeOffline && video.status !== "missing" && video.thumbnailPath !== "";
  const duration = formatDuration(video.durationMs);
  const meta = unavailable
    ? unavailable
    : [videoResolution(video), formatFileSize(video.fileSize)].filter(Boolean).join(" · ");
  const showWatchBadge = !playlist.builtIn && video.watchLaterAt > 0;

  return (
    <ClickableCard
      className="group relative overflow-hidden scroll-mt-28"
      data-video-id={video.id}
      data-playlist-id={playlist.id}
      label={videoDisplayName(video)}
      onClick={() => onOpen(video)}
      onContextMenu={(event) => onContextMenu(event, video)}
      onDoubleClick={() => onPlay(video)}
      padding={0}
    >
      <div className="relative aspect-video w-full bg-[var(--media)]">
        {hasThumb ? (
          <CoverImage className="block size-full" src={videoCoverURL(video)} variant="landscape" />
        ) : (
          <div className="flex size-full items-center justify-center opacity-60">
            <Icon className={unavailable ? "size-7 text-[var(--danger)]" : "size-7"} name={unavailable ? "alert" : "play"} />
          </div>
        )}
        <span
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 grid place-items-center bg-black/20 opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100"
        >
          <span className="grid size-10 place-items-center rounded-full bg-black/60 pl-0.5">
            <span className="size-0 border-y-[7px] border-l-[11px] border-y-transparent border-l-white" />
          </span>
        </span>
        <div className="absolute left-2 top-2 z-10 flex items-center gap-1">
          {video.javdbRating > 0 ? (
            <span className="inline-flex items-center gap-1 rounded-full bg-black/75 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-[#f2c94c]">
              <span aria-hidden="true">★</span>
              <span className="tabular-nums">{video.javdbRating.toFixed(2)}</span>
            </span>
          ) : null}
          {unavailable ? <Badge label={unavailable} variant="error" /> : null}
        </div>
        {showWatchBadge ? (
          <span className="absolute right-2 top-2 z-10">
            <Badge
              className="border-transparent bg-[rgba(42,38,66,0.92)] text-[var(--accent-text)]"
              icon={<Icon className="size-3" name="clock" />}
              label="稍后"
            />
          </span>
        ) : null}
        {duration ? (
          <span className="absolute bottom-1.5 right-1.5 z-10">
            <Badge className="border-transparent bg-black/75 text-white" label={duration} />
          </span>
        ) : null}
      </div>
      <div className="px-3 pb-3 pt-2.5">
        <div
          className="line-clamp-2 min-w-0 text-[14px] leading-[20px] text-[var(--text)]"
          title={videoDisplayName(video)}
        >
          {videoDisplayName(video)}
        </div>
        <div className="mt-1.5 flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
          <span className="min-w-0 flex-1 truncate">{meta}</span>
          <Button
            aria-label={
              playlist.builtIn
                ? "移出稍后再看"
                : "移出片单"
            }
            className={
              playlist.builtIn
                ? "inline-flex h-6 shrink-0 items-center gap-1 rounded bg-[rgba(124,92,255,0.14)] px-1.5 text-[11px] leading-none text-[var(--accent-text)]"
                : "inline-flex h-6 shrink-0 items-center gap-1 rounded px-1.5 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--danger)]"
            }
            icon={<Icon className="size-3" name={playlist.builtIn ? "clock" : "x"} />}
            onClick={(event) => {
              event.stopPropagation();
              onRemove();
            }}
            size="sm"
            tooltip={playlist.builtIn ? "移出稍后再看" : "移出片单"}
            variant="ghost"
          >
            <span>{playlist.builtIn ? "已加入" : "移出"}</span>
          </Button>
        </div>
      </div>
    </ClickableCard>
  );
}

function PlaylistRow({
  item,
  playlist,
  onOpen,
  onPlay,
  onRemove,
  onContextMenu,
  onToggleCollection,
}: {
  item: LibraryItem;
  playlist: Playlist;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onRemove: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onToggleCollection: (item: CollectionItem, anchor: DOMRect) => void;
}) {
  if (item.kind === "collection") {
    const first = item.members[0];
    const unavailable = unavailableLabel(first);
    const hasThumb =
      !first.volumeOffline && first.status !== "missing" && first.thumbnailPath !== "";
    return (
      <ClickableCard
        className="group relative rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] transition-colors"
        data-collection-key={item.key}
        label={`合集 ${item.code}，${item.members.length} 集`}
        onClick={(event) => onToggleCollection(item, event.currentTarget.getBoundingClientRect())}
        onContextMenu={(event) => onContextMenu(event, first)}
        padding={0}
        variant="transparent"
      >
        <div className="flex min-w-0 items-center gap-3 px-3 py-2.5">
          <span className="relative block h-[54px] w-[96px] shrink-0 overflow-hidden rounded-md bg-[var(--media)]">
            {hasThumb ? (
              <CoverImage className="size-full" src={videoCoverURL(first)} variant="landscape" />
            ) : null}
            {unavailable ? <Badge className="absolute left-1 top-1" label={unavailable} variant="error" /> : null}
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13px] font-medium text-[var(--text)]">
              {videoDisplayName(first)}
            </span>
            <span className="mt-0.5 block truncate text-[11px] text-[var(--muted)]">
              合集 · {item.members.length} 集 · {formatDuration(item.members.reduce((sum, member) => sum + member.durationMs, 0))}
            </span>
          </span>
          <Icon className="size-4 shrink-0 text-[var(--muted)]" name="chevron-right" />
        </div>
      </ClickableCard>
    );
  }

  const video = item.video;
  const unavailable = unavailableLabel(video);
  const hasThumb =
    !video.volumeOffline && video.status !== "missing" && video.thumbnailPath !== "";
  const meta = unavailable
    ? unavailable
    : [video.javCode, videoResolution(video), formatFileSize(video.fileSize), formatDuration(video.durationMs)]
        .filter(Boolean)
        .join(" · ");
  return (
    <ClickableCard
      className="group relative rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] transition-colors"
      data-video-id={video.id}
      label={videoDisplayName(video)}
      onClick={() => onOpen(video)}
      onContextMenu={(event) => onContextMenu(event, video)}
      onDoubleClick={() => onPlay(video)}
      padding={0}
      variant="transparent"
    >
      <div className="flex min-w-0 items-center gap-3 px-3 py-2.5">
        <span className="relative block h-[54px] w-[96px] shrink-0 overflow-hidden rounded-md bg-[var(--media)]">
          {hasThumb ? (
            <CoverImage className="size-full" src={videoCoverURL(video)} variant="landscape" />
          ) : null}
          {video.watchLaterAt > 0 && !playlist.builtIn ? (
            <span className="absolute right-1 top-1">
              <Badge className="border-transparent bg-[rgba(42,38,66,0.92)] text-[var(--accent-text)]" icon={<Icon className="size-2.5" name="clock" />} label="稍后" />
            </span>
          ) : null}
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-medium text-[var(--text)]">
            {videoDisplayName(video)}
          </span>
          <span className="mt-0.5 block truncate text-[11px] text-[var(--muted)]">{meta}</span>
        </span>
        <Button
          aria-label={playlist.builtIn ? "移出稍后再看" : "移出片单"}
          className={
            playlist.builtIn
              ? "inline-flex h-6 shrink-0 items-center gap-1 rounded bg-[rgba(124,92,255,0.14)] px-1.5 text-[11px] leading-none text-[var(--accent-text)]"
              : "inline-flex h-6 shrink-0 items-center gap-1 rounded px-1.5 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--danger)]"
          }
          icon={<Icon className="size-3" name={playlist.builtIn ? "clock" : "x"} />}
          onClick={(event) => {
            event.stopPropagation();
            onRemove(video);
          }}
          size="sm"
          variant="ghost"
        >
          <span>{playlist.builtIn ? "已加入" : "移出"}</span>
        </Button>
      </div>
    </ClickableCard>
  );
}
