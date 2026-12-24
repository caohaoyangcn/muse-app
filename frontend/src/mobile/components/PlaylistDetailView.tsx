import { useCallback, useMemo, useState } from "react";

import type { Playlist, Video } from "../../types";
import { client } from "../../services/web";
import { invalidate } from "../../services/live";
import { groupVideos, type LibraryItem } from "../../utils/collections";
import {
  formatDuration,
  formatFileSize,
  videoCoverURL,
} from "../../utils/format";
import {
  filterPlaylistVideos,
  playlistRuleText,
} from "../../utils/playlists";
import { videoName } from "../videoDisplay";
import { usePlaylistVideos } from "../../views/playlists/usePlaylists";
import {
  Badge,
  ClickableCard,
  EmptyState,
  IconButton,
  Text,
  compactBadgeClass,
} from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { Input } from "../../ui/input";
import { CollectionSheet } from "./CollectionSheet";
import {
  AddVideosSheet,
  DeletePlaylistSheet,
  PlaylistActionSheet,
  PlaylistNameSheet,
} from "./PlaylistSheets";

type CollectionItem = Extract<LibraryItem, { kind: "collection" }>;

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

/** A single playlist screen: summary, search, cards and per-video management. */
export function PlaylistDetailView({
  playlistId,
  playlists,
  indexLoading,
  indexError,
  onBack,
  onOpenVideo,
  onAddToPlaylist,
  onNotify,
  onGoLibrary,
}: {
  playlistId: number;
  playlists: Playlist[];
  indexLoading: boolean;
  indexError: string | null;
  onBack: () => void;
  onOpenVideo: (video: Video) => void;
  onAddToPlaylist: (video: Video) => void;
  onNotify: (message: string, tone?: "success" | "info" | "error") => void;
  onGoLibrary: () => void;
}) {
  const playlist = useMemo(
    () => playlists.find((candidate) => candidate.id === playlistId) ?? null,
    [playlists, playlistId],
  );
  const query = usePlaylistVideos(playlist ? playlistId : null);
  const [search, setSearch] = useState("");
  const [menuOpen, setMenuOpen] = useState(false);
  const [renameOpen, setRenameOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [expanded, setExpanded] = useState<CollectionItem | null>(null);
  const [cardMenuVideo, setCardMenuVideo] = useState<Video | null>(null);
  const [busyRemove, setBusyRemove] = useState(false);

  const videos = query.videos;
  const filtered = useMemo(() => filterPlaylistVideos(videos, search), [videos, search]);
  const items = useMemo(() => groupVideos(filtered), [filtered]);
  const existingIds = useMemo(() => new Set(videos.map((video) => video.id)), [videos]);
  const offlineCount = useMemo(() => videos.filter(isUnavailable).length, [videos]);

  const liveCollection = useMemo<CollectionItem | null>(() => {
    if (!expanded) return null;
    return (
      items.find(
        (item): item is CollectionItem =>
          item.kind === "collection" && item.key === expanded.key,
      ) ?? null
    );
  }, [expanded, items]);

  const removeFromPlaylist = useCallback(
    async (target: Playlist, video: Video) => {
      setBusyRemove(true);
      try {
        await client.setPlaylistMembership(target.id, [video.id], false);
        invalidate();
        onNotify(
          target.builtIn
            ? "已移出稍后再看，影片仍保留在收藏库"
            : "已移出片单，影片仍保留在收藏库",
          "info",
        );
        setCardMenuVideo(null);
      } catch {
        onNotify("移出片单失败", "error");
      } finally {
        setBusyRemove(false);
      }
    },
    [onNotify],
  );

  const header = (
    <header className="flex shrink-0 items-center gap-2 border-b border-[var(--border)] px-2 py-2">
      <IconButton
        className="size-8 shrink-0 rounded-full text-[var(--muted)]"
        icon={<Icon className="size-4" name="arrow-left" />}
        label="返回片单列表"
        onClick={onBack}
        size="sm"
        tooltip="返回片单列表"
        variant="ghost"
      />
      <span className="min-w-0 flex-1 text-sm font-medium">
        <Text color="inherit" maxLines={1} type="inherit">
          {playlist?.name ?? "片单"}
        </Text>
      </span>
      {playlist && !playlist.builtIn ? (
        <IconButton
          className="size-8 shrink-0 rounded-full text-[var(--muted)]"
          icon={<Icon className="size-4" name="more-horizontal" />}
          label="片单操作"
          onClick={() => setMenuOpen(true)}
          size="sm"
          tooltip="片单操作"
          variant="ghost"
        />
      ) : null}
    </header>
  );

  if (!playlist) {
    return (
      <div className="flex min-h-0 flex-1 flex-col">
        {header}
        <div className="grid flex-1 place-items-center px-4">
          {indexLoading || indexError ? (
            indexError ? (
              <EmptyState description={indexError} title="片单加载失败" />
            ) : (
              <span className="text-xs text-[var(--muted)]">正在读取片单…</span>
            )
          ) : (
            <EmptyState
              actions={
                <Button onClick={onBack} variant="primary">
                  返回片单列表
                </Button>
              }
              description="这份片单可能已被删除。收藏库里的影片与源文件不受影响。"
              title="找不到片单"
            />
          )}
        </div>
      </div>
    );
  }

  const total = videos.length;
  const shownCount = filtered.length;
  const queryText = search.trim();
  const meta =
    queryText && shownCount !== total
      ? `${shownCount} / ${total} 部影片 · 搜索“${queryText}”`
      : `${total} 部影片 · ${playlistRuleText(playlist)}`;
  const loading = query.loading && videos.length === 0;
  const error = Boolean(query.error) && videos.length === 0;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {header}

      <div className="flex shrink-0 items-center gap-3 border-b border-[var(--border)] px-4 py-3">
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-1.5">
            {playlist.builtIn ? <Badge label="置顶" variant="purple" /> : null}
            <span className="truncate text-xs font-medium text-[var(--text)]">{meta}</span>
          </div>
          <div className="mt-0.5 text-[11px] leading-4 text-[var(--muted)]">
            {playlist.builtIn ? "固定排序 · 不可重命名或删除" : "可重命名、删除片单；影片仍保留在收藏库"}
          </div>
        </div>
        <Button
          className="shrink-0 gap-1"
          icon={<Icon className="size-3.5" name="plus" />}
          onClick={() => setAddOpen(true)}
          size="sm"
          variant="primary"
        >
          添加影片
        </Button>
      </div>

      <div className="shrink-0 px-4 py-2">
        <div className="flex items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
          <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="search" />
          <Input
            aria-label="搜索此片单"
            className="min-w-0 flex-1 border-0 bg-transparent text-xs"
            hasClear
            onChange={(event) => setSearch(event.target.value)}
            placeholder="搜索此片单"
            type="search"
            value={search}
          />
        </div>
      </div>

      <div className="scroll-area min-h-0 flex-1 px-3 pb-6 pt-1" data-scroll-key="main">
        {offlineCount > 0 && total > 0 ? (
          <div className="mb-2 flex items-start gap-2 rounded-[10px] border border-[rgba(242,201,76,0.28)] bg-[rgba(242,201,76,0.08)] px-3 py-2 text-[11px] leading-4 text-[var(--muted)]">
            <Icon className="mt-0.5 size-3.5 shrink-0 text-[var(--warning)]" name="alert" />
            <span>
              有 {offlineCount} 部影片暂时无法播放，仍保留在片单中；插回磁盘或恢复文件后即可继续。
            </span>
          </div>
        ) : null}

        {loading ? (
          <div className="grid grid-cols-2 gap-2">
            {[0, 1, 2, 3].map((card) => (
              <span
                className="block aspect-[16/11] animate-pulse rounded-[10px] bg-[var(--panel-2)]"
                key={card}
              />
            ))}
          </div>
        ) : error ? (
          <EmptyState
            actions={
              <Button onClick={query.reload} variant="primary">
                重试
              </Button>
            }
            description={query.error ?? undefined}
            title="片单内的影片加载失败"
          />
        ) : total === 0 ? (
          <div className="pt-8">
            <EmptyState
              actions={
                <div className="flex flex-wrap items-center justify-center gap-2">
                  <Button
                    icon={<Icon className="size-3.5" name="plus" />}
                    onClick={() => setAddOpen(true)}
                    variant="primary"
                  >
                    添加影片
                  </Button>
                  <Button onClick={onGoLibrary}>去全部收藏</Button>
                </div>
              }
              description={
                playlist.builtIn
                  ? "在收藏库的卡片、详情页、合集面板或右键菜单中，把想留到之后看的影片加入这里。"
                  : "从收藏库挑几部影片加入这个片单，稍后再从这里接着看。"
              }
              icon={
                <Icon
                  className="size-8 text-[var(--accent-text)]"
                  name={playlist.builtIn ? "clock" : "list"}
                />
              }
              title={playlist.builtIn ? "还没有稍后再看的影片" : "这个片单还是空的"}
            />
          </div>
        ) : shownCount === 0 ? (
          <div className="pt-8">
            <EmptyState
              actions={
                <Button onClick={() => setSearch("")} variant="default">
                  清空搜索
                </Button>
              }
              description={`没有找到包含“${queryText}”的影片，换个关键词试试。`}
              icon={<Icon className="size-8 text-[var(--muted)]" name="search" />}
              title="没有匹配的影片"
            />
          </div>
        ) : (
          <div className="grid grid-cols-2 gap-2">
            {items.map((item) =>
              item.kind === "collection" ? (
                <PlaylistCollectionCard
                  item={item}
                  key={item.key}
                  onOpen={() => setExpanded(item)}
                />
              ) : (
                <PlaylistVideoCard
                  builtIn={playlist.builtIn}
                  key={item.key}
                  onMenu={() => setCardMenuVideo(item.video)}
                  onOpen={() => onOpenVideo(item.video)}
                  video={item.video}
                />
              ),
            )}
          </div>
        )}
      </div>

      <CollectionSheet
        item={liveCollection}
        mode="playlist"
        onAddToPlaylist={onAddToPlaylist}
        onClose={() => setExpanded(null)}
        onOpen={onOpenVideo}
        onRemoveFromPlaylist={(video) => void removeFromPlaylist(playlist, video)}
        onToggleWatchLater={() => undefined}
        playlistBuiltIn={playlist.builtIn}
      />

      {addOpen ? (
        <AddVideosSheet
          existingIds={existingIds}
          onClose={() => setAddOpen(false)}
          onDone={(message) => {
            setAddOpen(false);
            onNotify(message, "success");
          }}
          playlist={playlist}
        />
      ) : null}

      {renameOpen ? (
        <PlaylistNameSheet
          mode="rename"
          onClose={() => setRenameOpen(false)}
          onDone={(message) => {
            setRenameOpen(false);
            onNotify(message, "success");
          }}
          playlist={playlist}
          playlists={playlists}
        />
      ) : null}

      {deleteOpen ? (
        <DeletePlaylistSheet
          onClose={() => setDeleteOpen(false)}
          onDone={(message) => {
            setDeleteOpen(false);
            onNotify(message, "success");
            onBack();
          }}
          playlist={playlist}
        />
      ) : null}

      <PlaylistActionSheet
        onClose={() => setMenuOpen(false)}
        open={menuOpen}
        subtitle={`${playlist.count} 部影片 · 片单操作`}
        title={playlist.name}
      >
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm"
          icon={<Icon className="size-4" name="pencil" />}
          onClick={() => {
            setMenuOpen(false);
            setRenameOpen(true);
          }}
          variant="ghost"
        >
          重命名片单
        </Button>
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm text-[var(--danger)]"
          icon={<Icon className="size-4" name="archive" />}
          onClick={() => {
            setMenuOpen(false);
            setDeleteOpen(true);
          }}
          variant="ghost"
        >
          删除片单
        </Button>
      </PlaylistActionSheet>

      <PlaylistActionSheet
        onClose={() => setCardMenuVideo(null)}
        open={cardMenuVideo != null}
        subtitle={
          playlist.builtIn
            ? "移出后不再出现在稍后再看，仍保留在收藏库"
            : `移出后仍保留在收藏库（${playlist.name}）`
        }
        title={cardMenuVideo ? videoName(cardMenuVideo) : "影片操作"}
      >
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm"
          icon={<Icon className="size-4" name="play" />}
          onClick={() => {
            const target = cardMenuVideo;
            setCardMenuVideo(null);
            if (target) onOpenVideo(target);
          }}
          variant="ghost"
        >
          查看详情
        </Button>
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm text-[var(--accent-text)]"
          icon={<Icon className="size-4" name="list" />}
          onClick={() => {
            const target = cardMenuVideo;
            setCardMenuVideo(null);
            if (target) onAddToPlaylist(target);
          }}
          variant="ghost"
        >
          加入片单…
        </Button>
        <div className="my-1 h-px bg-[var(--border)]" />
        <Button
          className={
            playlist.builtIn
              ? "h-11 w-full justify-start gap-2.5 px-3 text-sm"
              : "h-11 w-full justify-start gap-2.5 px-3 text-sm text-[var(--danger)]"
          }
          disabled={busyRemove}
          icon={<Icon className="size-4" name="x" />}
          onClick={() => {
            const target = cardMenuVideo;
            if (target) void removeFromPlaylist(playlist, target);
          }}
          variant="ghost"
        >
          {playlist.builtIn ? "移出稍后再看" : "移出片单"}
        </Button>
      </PlaylistActionSheet>
    </div>
  );
}

function PlaylistVideoCard({
  video,
  builtIn,
  onOpen,
  onMenu,
}: {
  video: Video;
  builtIn: boolean;
  onOpen: () => void;
  onMenu: () => void;
}) {
  const offline = video.volumeOffline === true;
  const missing = !offline && video.status === "missing";
  const sourceOffline = video.sourceId > 0 && video.sourceOffline === true;
  const meta =
    missing || offline || sourceOffline
      ? unavailableLabel(video)
      : [formatDuration(video.durationMs), formatFileSize(video.fileSize)]
          .filter(Boolean)
          .join(" · ");
  return (
    <ClickableCard
      className="relative isolate overflow-hidden border border-white/[0.07] bg-[#101013]"
      label={videoName(video)}
      onClick={onOpen}
      padding={0}
      variant="transparent"
    >
      <div className="relative aspect-[16/11] w-full">
        {missing ? (
          <div className="flex size-full items-center justify-center bg-[#101013] text-[var(--danger)]">
            <Icon className="size-7 opacity-80" name="alert" />
          </div>
        ) : (
          <CoverImage
            className="size-full"
            loading="lazy"
            src={videoCoverURL(video)}
            variant="landscape"
          />
        )}
        {video.javdbRating > 0 ? (
          <span className="absolute left-2 top-2 z-10 inline-flex items-center gap-1 rounded-full bg-black/75 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-[#f2c94c]">
            <span aria-hidden="true">★</span>
            <span className="tabular-nums">{video.javdbRating.toFixed(2)}</span>
          </span>
        ) : null}
        {missing || offline || sourceOffline ? (
          <div
            className={`absolute left-2 flex max-w-[calc(100%-2.75rem)] flex-wrap gap-1 ${video.javdbRating > 0 ? "top-9" : "top-2"}`}
          >
            {missing ? <Badge label="文件缺失" variant="error" /> : null}
            {offline ? <Badge label="磁盘未接入" variant="error" /> : null}
            {sourceOffline ? <Badge label="网盘离线" variant="warning" /> : null}
          </div>
        ) : null}
        <div
          className="absolute right-2 top-2 z-20 rounded-full bg-black/55"
          onClick={(event) => event.stopPropagation()}
        >
          <Button
            aria-label="更多操作"
            className="size-7 rounded-full p-0 text-white"
            icon={<Icon className="size-4 text-white" name="more-horizontal" />}
            onClick={onMenu}
            size="sm"
            variant="ghost"
          />
        </div>
        <div className="absolute inset-x-0 bottom-0 bg-gradient-to-t from-black via-black/70 to-transparent px-2.5 pb-2.5 pt-10">
          {!builtIn && video.watchLaterAt > 0 ? (
            <div className="mb-1 flex flex-wrap gap-1">
              <Badge
                className={compactBadgeClass}
                icon={<Icon className="size-2.5" name="clock" />}
                label="稍后"
                variant="purple"
              />
            </div>
          ) : null}
          <div className="text-[13px] font-semibold leading-[1.25] text-white [text-shadow:0_1px_8px_rgba(0,0,0,0.55)]">
            <Text color="inherit" maxLines={2} type="inherit">
              {videoName(video)}
            </Text>
          </div>
          <div className="mt-1 flex min-w-0 items-center gap-1.5 text-[10.5px] leading-none text-white/65">
            <span className="truncate">{meta}</span>
          </div>
        </div>
      </div>
    </ClickableCard>
  );
}

function PlaylistCollectionCard({
  item,
  onOpen,
}: {
  item: CollectionItem;
  onOpen: () => void;
}) {
  const first = item.members[0];
  const durationMs = item.members.reduce((sum, member) => sum + member.durationMs, 0);
  const fileSize = item.members.reduce((sum, member) => sum + member.fileSize, 0);
  const meta = [
    `${item.members.length} 集`,
    formatDuration(durationMs),
    formatFileSize(fileSize),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <ClickableCard
      className="relative isolate overflow-hidden border border-white/[0.07] bg-[#101013]"
      label={`合集 ${item.code}，${item.members.length} 集`}
      onClick={onOpen}
      padding={0}
      variant="transparent"
    >
      <div className="relative aspect-[16/11] w-full">
        <span
          aria-hidden="true"
          className="absolute right-0 top-0 h-[calc(100%-10px)] w-[calc(100%-20px)] rounded-[8px] bg-[#55555F]"
        />
        <span
          aria-hidden="true"
          className="absolute right-[10px] top-[10px] h-[calc(100%-10px)] w-[calc(100%-20px)] rounded-[8px] bg-[#3F3F49]"
        />
        <span className="absolute bottom-0 left-0 top-[20px] w-[calc(100%-20px)] overflow-hidden rounded-[6px]">
          <CoverImage
            className="size-full"
            loading="lazy"
            src={videoCoverURL(first)}
            variant="landscape"
          />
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
      </div>
    </ClickableCard>
  );
}
