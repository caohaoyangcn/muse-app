import { useMemo, useState } from "react";

import type { Playlist } from "../../types";
import { videoCoverURL } from "../../utils/format";
import { playlistSections } from "../../utils/playlists";
import { usePlaylistVideos } from "../../views/playlists/usePlaylists";
import { Badge, ClickableCard, EmptyState, Spinner } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import {
  DeletePlaylistSheet,
  PlaylistActionSheet,
  PlaylistNameSheet,
} from "./PlaylistSheets";

/** The phone's playlist index: pinned 稍后再看 first, then custom playlists. */
export function PlaylistsView({
  playlists,
  loading,
  error,
  reload,
  onOpenPlaylist,
  onNotify,
}: {
  playlists: Playlist[];
  loading: boolean;
  error: string | null;
  reload: () => void;
  onOpenPlaylist: (id: number) => void;
  onNotify: (message: string, tone?: "success" | "info") => void;
}) {
  const { pinned, custom } = useMemo(() => playlistSections(playlists), [playlists]);
  const [createOpen, setCreateOpen] = useState(false);
  const [menuTarget, setMenuTarget] = useState<Playlist | null>(null);
  const [renameTarget, setRenameTarget] = useState<Playlist | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Playlist | null>(null);

  if (loading && playlists.length === 0) {
    return (
      <div className="scroll-area min-h-0 flex-1 px-4 pb-6" data-scroll-key="main">
        <div className="flex items-end justify-between gap-3 pt-4">
          <div>
            <span className="block h-6 w-[76px] animate-pulse rounded bg-[var(--panel-2)]" />
            <span className="mt-2 block h-3 w-[122px] animate-pulse rounded bg-[var(--panel-2)]" />
          </div>
          <span className="h-[34px] w-[92px] animate-pulse rounded-[8px] bg-[var(--panel-2)]" />
        </div>
        <div className="mt-5 text-[11px] font-semibold tracking-wide text-[var(--muted)]">置顶片单</div>
        <span className="mt-2 block h-[68px] w-full animate-pulse rounded-[12px] bg-[var(--panel-2)]" />
        <div className="mt-5 text-[11px] font-semibold tracking-wide text-[var(--muted)]">我的片单</div>
        <div className="mt-2 flex flex-col gap-2">
          {[0, 1, 2].map((row) => (
            <div className="flex items-center gap-2.5 py-2" key={row}>
              <span className="size-12 shrink-0 animate-pulse rounded-[9px] bg-[var(--panel-2)]" />
              <span className="flex-1">
                <span className="block h-3.5 w-[56%] animate-pulse rounded bg-[var(--panel-2)]" />
                <span className="mt-2 block h-3 w-[36%] animate-pulse rounded bg-[var(--panel-2)]" />
              </span>
            </div>
          ))}
        </div>
      </div>
    );
  }

  if (error && playlists.length === 0) {
    return (
      <div className="scroll-area min-h-0 flex-1 px-4 pb-6" data-scroll-key="main">
        <div className="flex items-end justify-between gap-3 pt-4">
          <div>
            <h1 className="m-0 text-[17px] font-semibold leading-6 text-[var(--text)]">片单</h1>
            <p className="mb-0 mt-0.5 text-[11px] leading-4 text-[var(--muted)]">读取失败</p>
          </div>
        </div>
        <div className="mt-10">
          <EmptyState
            actions={
              <Button onClick={reload} variant="primary">
                重新加载
              </Button>
            }
            description="读取片单时出错。收藏库里的影片、源文件与已有片单记录不受影响，请重试。"
            icon={<Icon className="size-8 text-[var(--danger)]" name="alert" />}
            title="片单加载失败"
          />
        </div>
      </div>
    );
  }

  return (
    <div className="scroll-area min-h-0 flex-1 px-4 pb-6" data-scroll-key="main">
      <div className="flex items-end justify-between gap-3 pt-4">
        <div>
          <h1 className="m-0 text-[17px] font-semibold leading-6 text-[var(--text)]">片单</h1>
          <p className="mb-0 mt-0.5 text-[11px] leading-4 text-[var(--muted)]">
            {playlists.length} 个片单 · {custom.length} 个我的片单
          </p>
        </div>
        <Button
          className="shrink-0 gap-1"
          icon={<Icon className="size-3.5" name="plus" />}
          onClick={() => setCreateOpen(true)}
          size="sm"
          variant="default"
        >
          新建片单
        </Button>
      </div>

      <div className="mt-5 text-[11px] font-semibold tracking-wide text-[var(--muted)]">置顶片单</div>
      {pinned ? (
        <ClickableCard
          className="mt-2 w-full rounded-[12px] border border-[var(--border)] bg-[var(--panel)]"
          label={`打开置顶片单 ${pinned.name}`}
          onClick={() => onOpenPlaylist(pinned.id)}
          padding={0}
          variant="transparent"
        >
          <div className="flex items-center gap-3 p-3">
            <span className="grid size-10 shrink-0 place-items-center rounded-[10px] bg-[var(--accent-bg)] text-[var(--accent-text)]">
              <Icon className="size-5" name="clock" />
            </span>
            <span className="min-w-0 flex-1">
              <span className="flex items-center gap-1.5 text-sm font-semibold leading-5 text-[var(--text)]">
                <span className="truncate">{pinned.name}</span>
                <Badge label="置顶" variant="purple" />
              </span>
              <span className="mt-0.5 block truncate text-[11px] leading-4 text-[var(--muted)]">
                {pinned.count} 部影片 · 最新加入在前
              </span>
            </span>
            <Icon className="size-4 shrink-0 text-[var(--faint)]" name="chevron-right" />
          </div>
        </ClickableCard>
      ) : null}

      <div className="mt-5 text-[11px] font-semibold tracking-wide text-[var(--muted)]">我的片单</div>
      {custom.length === 0 ? (
        <p className="my-2 rounded-[10px] border border-dashed border-[var(--border)] px-3 py-4 text-xs leading-5 text-[var(--muted)]">
          还没有自定义片单。点右上角「新建片单」，把想一起看的影片整理到一起。
        </p>
      ) : (
        <div className="mt-1 flex flex-col gap-1">
          {custom.map((playlist) => (
            <div className="flex items-center gap-1" key={playlist.id}>
              <ClickableCard
                className="min-w-0 flex-1 rounded-[10px]"
                label={`打开片单 ${playlist.name}`}
                onClick={() => onOpenPlaylist(playlist.id)}
                padding={0}
                variant="transparent"
              >
                <div className="flex min-w-0 items-center gap-2.5 px-1 py-2">
                  <PlaylistMosaic playlistId={playlist.id} />
                  <span className="min-w-0 flex-1">
                    <span
                      className="block truncate text-sm font-medium leading-5 text-[var(--text)]"
                      title={playlist.name}
                    >
                      {playlist.name}
                    </span>
                    <span className="mt-0.5 block truncate text-[11px] leading-4 text-[var(--muted)]">
                      {playlist.count} 部影片{playlist.count === 0 ? " · 空片单" : ""}
                    </span>
                  </span>
                </div>
              </ClickableCard>
              <Button
                aria-label={`「${playlist.name}」片单操作`}
                className="size-9 shrink-0 rounded-full text-[var(--muted)]"
                icon={<Icon className="size-4" name="more-horizontal" />}
                onClick={() => setMenuTarget(playlist)}
                size="sm"
                tooltip="片单操作"
                variant="ghost"
              />
            </div>
          ))}
        </div>
      )}

      <p className="mt-5 text-[11px] leading-4 text-[var(--faint)]">
        片单只整理收藏，不会复制或移动源文件；稍后再看是固定在最上面的置顶片单。
      </p>

      {createOpen ? (
        <PlaylistNameSheet
          mode="create"
          onClose={() => setCreateOpen(false)}
          onDone={(message, created) => {
            setCreateOpen(false);
            onNotify(message, "success");
            if (created) onOpenPlaylist(created.id);
          }}
          playlists={playlists}
        />
      ) : null}

      {renameTarget ? (
        <PlaylistNameSheet
          mode="rename"
          onClose={() => setRenameTarget(null)}
          onDone={(message) => {
            setRenameTarget(null);
            onNotify(message, "success");
          }}
          playlist={renameTarget}
          playlists={playlists}
        />
      ) : null}

      {deleteTarget ? (
        <DeletePlaylistSheet
          onClose={() => setDeleteTarget(null)}
          onDone={(message) => {
            setDeleteTarget(null);
            onNotify(message, "success");
          }}
          playlist={deleteTarget}
        />
      ) : null}

      <PlaylistActionSheet
        onClose={() => setMenuTarget(null)}
        open={menuTarget != null}
        subtitle={menuTarget ? `${menuTarget.count} 部影片 · 片单操作` : undefined}
        title={menuTarget?.name ?? "片单操作"}
      >
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm"
          icon={<Icon className="size-4" name="pencil" />}
          onClick={() => {
            const target = menuTarget;
            setMenuTarget(null);
            setRenameTarget(target);
          }}
          variant="ghost"
        >
          重命名片单
        </Button>
        <Button
          className="h-11 w-full justify-start gap-2.5 px-3 text-sm text-[var(--danger)]"
          icon={<Icon className="size-4" name="archive" />}
          onClick={() => {
            const target = menuTarget;
            setMenuTarget(null);
            setDeleteTarget(target);
          }}
          variant="ghost"
        >
          删除片单
        </Button>
      </PlaylistActionSheet>
    </div>
  );
}

/** A 2×2 cover mosaic for one custom playlist row. */
function PlaylistMosaic({ playlistId }: { playlistId: number }) {
  const { videos, loading } = usePlaylistVideos(playlistId);
  const covers = videos.slice(0, 4);

  if (loading && covers.length === 0) {
    return <span className="size-12 shrink-0 animate-pulse rounded-[9px] bg-[var(--panel-2)]" />;
  }
  if (covers.length === 0) {
    return (
      <span className="grid size-12 shrink-0 place-items-center rounded-[9px] border border-dashed border-[var(--border)] bg-[var(--panel-2)] text-[var(--faint)]">
        <Icon className="size-4" name="list" />
      </span>
    );
  }
  return (
    <span className="grid size-12 shrink-0 grid-cols-2 grid-rows-2 gap-[2px] overflow-hidden rounded-[9px] bg-[#101013]">
      {[0, 1, 2, 3].map((index) => {
        const video = covers[index];
        return (
          <span className="block overflow-hidden bg-[#18181d]" key={index}>
            {video ? (
              <CoverImage
                className="size-full"
                loading="lazy"
                src={videoCoverURL(video)}
                variant="landscape"
              />
            ) : (
              <span className="grid size-full place-items-center text-[var(--faint)]">
                {index === 0 ? <Icon className="size-3.5" name="list" /> : null}
              </span>
            )}
          </span>
        );
      })}
    </span>
  );
}

/** Spinner re-exported for the shell's Suspense-free loading fallback. */
export function PlaylistsLoading() {
  return (
    <div className="grid min-h-[320px] flex-1 place-items-center">
      <Spinner label="正在读取片单…" size="lg" />
    </div>
  );
}
