import { useMemo, useRef, useState } from "react";
import { client } from "../../services/web";
import { invalidate } from "../../services/live";
import { useLiveQuery } from "../../hooks/useLiveQuery";
import type { Playlist, Video } from "../../types";
import {
  formatDuration,
  formatFileSize,
  videoCoverURL,
} from "../../utils/format";
import {
  playlistErrorMessage,
  playlistNameError,
  playlistVideoMatchesKeyword,
} from "../../utils/playlists";
import { videoName } from "../videoDisplay";
import { usePlaylistPicker } from "../../views/playlists/usePlaylists";
import { Badge, ClickableCard, EmptyState, Spinner } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { Input } from "../../ui/input";
import { BottomSheet } from "../../ui/sheet";

function CheckMark({ checked }: { checked: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={
        checked
          ? "grid size-5 shrink-0 place-items-center rounded-[5px] bg-[var(--accent)] text-white"
          : "size-5 shrink-0 rounded-[5px] border border-[var(--border)] bg-[var(--panel-2)]"
      }
    >
      {checked ? <Icon className="size-3.5" name="check" /> : null}
    </span>
  );
}

function statusText(video: Video): string {
  if (video.volumeOffline) return "磁盘未接入";
  if (video.status === "missing") return "文件缺失";
  if (video.sourceId > 0 && video.sourceOffline) return "网盘离线";
  return "";
}

function metaText(video: Video): string {
  return [
    (video.javCode ?? "").trim(),
    formatDuration(video.durationMs),
    formatFileSize(video.fileSize),
    statusText(video),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** Mobile create / rename playlist sheet (same rules as the desktop dialog). */
export function PlaylistNameSheet({
  mode,
  playlist,
  playlists,
  onClose,
  onDone,
}: {
  mode: "create" | "rename";
  playlist?: Playlist | null;
  playlists: Playlist[];
  onClose: () => void;
  onDone: (message: string, created?: Playlist) => void;
}) {
  const [value, setValue] = useState(mode === "rename" ? playlist?.name ?? "" : "");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    const message = playlistNameError(value, playlists, mode === "rename" ? playlist?.id ?? null : null);
    if (message) {
      setError(message);
      return;
    }
    setBusy(true);
    setError(null);
    try {
      if (mode === "create") {
        const created = await client.createPlaylist(value.trim());
        invalidate();
        onDone(`已新建片单「${created.name}」`, created);
      } else if (playlist) {
        const previous = playlist.name;
        const renamed = await client.renamePlaylist(playlist.id, value.trim());
        invalidate();
        onDone(`已将「${previous}」重命名为「${renamed.name}」`);
      }
    } catch (e) {
      setError(playlistErrorMessage(e));
      setBusy(false);
    }
  };

  return (
    <BottomSheet
      headerEnd={
        <Button className="shrink-0" disabled={busy} onClick={onClose} size="sm" variant="ghost">
          取消
        </Button>
      }
      height="tall"
      onClose={() => !busy && onClose()}
      open
      subtitle={mode === "create" ? "给片单起一个容易认出来的名字。" : "修改后只影响片单名称，影片关联不变。"}
      title={mode === "create" ? "新建片单" : "重命名片单"}
    >
      <form
        className="px-2 pb-3"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <label className="text-xs font-medium text-[var(--text)]" htmlFor="mobilePlaylistName">
          片单名称
        </label>
        <Input
          autoFocus
          className="mt-1.5"
          disabled={busy}
          hasClear
          id="mobilePlaylistName"
          maxLength={30}
          onChange={(event) => {
            setValue(event.target.value);
            if (error) setError(null);
          }}
          placeholder="例如：周末观影"
          value={value}
        />
        <div className="mt-1.5 text-[11px] leading-4 text-[var(--muted)]">
          最多 30 个字；稍后再看是置顶片单，不能重命名。
        </div>
        {error ? (
          <div className="mt-2 text-xs text-[var(--danger)]" role="alert">
            {error}
          </div>
        ) : null}
        <Button
          className="mt-4 w-full"
          disabled={busy}
          onClick={() => void submit()}
          variant="primary"
        >
          {busy ? "保存中…" : mode === "create" ? "创建片单" : "保存修改"}
        </Button>
      </form>
    </BottomSheet>
  );
}

/** Mobile delete confirmation; deleting only drops the playlist's associations. */
export function DeletePlaylistSheet({
  playlist,
  onClose,
  onDone,
}: {
  playlist: Playlist;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const confirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await client.deletePlaylist(playlist.id);
      invalidate();
      onDone(`已删除片单「${playlist.name}」，收藏库影片与源文件不受影响`);
    } catch (e) {
      setError(playlistErrorMessage(e));
      setBusy(false);
    }
  };

  return (
    <BottomSheet
      headerEnd={
        <Button className="shrink-0" disabled={busy} onClick={onClose} size="sm" variant="ghost">
          取消
        </Button>
      }
      height="hug"
      onClose={() => !busy && onClose()}
      open
      subtitle="删除后不能恢复这份片单本身。"
      title={`删除片单「${playlist.name}」？`}
    >
      <div className="px-2 pb-3">
        <p className="m-0 text-sm leading-6 text-[var(--muted)]">
          删除片单只移除这份片单及其中的影片关联；收藏库里的影片仍保留在收藏库，源文件不会被删除。
        </p>
        {error ? (
          <div className="mt-2 text-xs text-[var(--danger)]" role="alert">
            {error}
          </div>
        ) : null}
        <Button
          className="mt-4 w-full"
          disabled={busy}
          onClick={() => void confirm()}
          variant="danger"
        >
          {busy ? "删除中…" : "删除片单"}
        </Button>
      </div>
    </BottomSheet>
  );
}

/** Multi-select 加入片单… sheet: prechecks memberships, unchecking removes; can create a playlist inline. */
export function PlaylistPickerSheet({
  video,
  playlists,
  onClose,
  onDone,
}: {
  video: Video;
  playlists: Playlist[];
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const picker = usePlaylistPicker(video.id, playlists);
  const newNameRef = useRef<HTMLInputElement>(null);
  const { selected, ordered, busy } = picker;

  const submitNew = async () => {
    if (!(await picker.create())) newNameRef.current?.focus();
  };

  const confirm = async () => {
    const message = await picker.confirm();
    if (message !== null) onDone(message);
  };

  return (
    <BottomSheet
      headerEnd={
        <Button
          className="shrink-0"
          disabled={busy || picker.createBusy}
          onClick={onClose}
          size="sm"
          variant="ghost"
        >
          取消
        </Button>
      }
      height="hug"
      onClose={() => !busy && !picker.createBusy && onClose()}
      open
      subtitle={`将「${videoName(video)}」加入一个或多个片单；移出片单不会影响收藏库。`}
      title="加入片单"
    >
      <div className="flex max-h-[48dvh] flex-col gap-1 overflow-y-auto px-1 pb-2">
        {picker.loading && selected == null ? (
          <div className="flex min-h-[140px] items-center justify-center">
            <Spinner label="正在读取所属片单…" />
          </div>
        ) : picker.loadError && selected == null ? (
          <EmptyState
            actions={
              <Button onClick={() => picker.reload()} size="sm">
                重试
              </Button>
            }
            description={picker.loadError}
            title="读取所属片单失败"
          />
        ) : (
          <>
            {picker.creating ? (
              <form
                className="flex flex-col gap-1.5 rounded-[10px] border border-[var(--accent)] bg-[var(--panel-2)] p-2.5"
                onSubmit={(event) => {
                  event.preventDefault();
                  void submitNew();
                }}
              >
                <div className="flex items-center gap-2">
                  <span className="grid size-9 shrink-0 place-items-center rounded-[8px] bg-[var(--accent-bg)] text-[var(--accent-text)]">
                    <Icon className="size-4" name="plus" />
                  </span>
                  <Input
                    aria-label="新片单名称"
                    autoFocus
                    className="min-w-0 flex-1 text-sm"
                    disabled={picker.createBusy}
                    maxLength={30}
                    onChange={(event) => picker.updateNewName(event.target.value)}
                    placeholder="片单名称，例如：周末观影"
                    ref={newNameRef}
                    value={picker.newName}
                  />
                </div>
                <div className="text-[11px] leading-4 text-[var(--muted)]">
                  最多 30 个字；创建后会自动勾选，点「完成」后把当前影片加入新片单。
                </div>
                {picker.createError ? (
                  <div className="text-xs text-[var(--danger)]" role="alert">
                    {picker.createError}
                  </div>
                ) : null}
                <div className="flex justify-end gap-2">
                  <Button
                    disabled={picker.createBusy}
                    onClick={picker.cancelCreate}
                    size="sm"
                  >
                    取消
                  </Button>
                  <Button disabled={picker.createBusy} size="sm" type="submit" variant="primary">
                    {picker.createBusy ? "创建中…" : "创建并勾选"}
                  </Button>
                </div>
              </form>
            ) : (
              <ClickableCard
                className="rounded-[10px] border border-dashed border-[var(--accent)] bg-[var(--accent-bg)]"
                label="新建片单…"
                onClick={picker.startCreate}
                padding={0}
                variant="transparent"
              >
                <div className="flex items-center gap-3 px-2.5 py-2.5">
                  <span className="grid size-9 shrink-0 place-items-center rounded-[8px] bg-[var(--accent-bg)] text-[var(--accent-text)]">
                    <Icon className="size-4" name="plus" />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm leading-5 text-[var(--accent-text)]">
                      新建片单…
                    </span>
                    <span className="block truncate text-[11px] leading-4 text-[var(--muted)]">
                      输入名称后自动勾选；当前弹窗不会关闭
                    </span>
                  </span>
                </div>
              </ClickableCard>
            )}
            {ordered.map((playlist) => {
              const checked = selected?.has(playlist.id) ?? false;
              return (
                <ClickableCard
                  key={playlist.id}
                  aria-pressed={checked}
                  className={
                    checked
                      ? "rounded-[10px] border border-[var(--accent)] bg-[var(--accent-bg)]"
                      : "rounded-[10px] border border-transparent"
                  }
                  label={playlist.name}
                  onClick={() => picker.toggle(playlist.id)}
                  padding={0}
                  variant="transparent"
                >
                  <div className="flex items-center gap-3 px-2.5 py-2.5">
                    <CheckMark checked={checked} />
                    <span className="grid size-9 shrink-0 place-items-center rounded-[8px] bg-[var(--panel-2)] text-[var(--muted)]">
                      <Icon className="size-4" name={playlist.builtIn ? "clock" : "list"} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="flex items-center gap-1.5 text-sm leading-5">
                        <span className="truncate">{playlist.name}</span>
                        {playlist.builtIn ? <Badge label="置顶" variant="purple" /> : null}
                      </span>
                      <span className="block truncate text-[11px] leading-4 text-[var(--muted)]">
                        {playlist.count} 部影片{playlist.builtIn ? " · 最新加入在前" : ""}
                      </span>
                    </span>
                  </div>
                </ClickableCard>
              );
            })}
          </>
        )}
      </div>
      {picker.error ? (
        <div className="px-2 pb-2 text-xs text-[var(--danger)]" role="alert">
          {picker.error}
        </div>
      ) : null}
      <div className="sticky bottom-0 flex items-center gap-2 border-t border-[var(--border)] bg-[var(--panel)] px-2 py-3">
        <span className="mr-auto text-xs text-[var(--muted)]">
          已选 {selected?.size ?? 0} 个片单
        </span>
        <Button
          className="flex-1"
          disabled={busy || picker.createBusy || selected == null}
          onClick={() => void confirm()}
          variant="primary"
        >
          {busy ? "处理中…" : "完成"}
        </Button>
      </div>
    </BottomSheet>
  );
}

/** Pick favorites from the library to add to one playlist. */
export function AddVideosSheet({
  playlist,
  existingIds,
  onClose,
  onDone,
}: {
  playlist: Playlist;
  existingIds: Set<number>;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const library = useLiveQuery(client.listVideos, "mobile-playlist-add-library");
  const [keyword, setKeyword] = useState("");
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const videos = useMemo(() => {
    const list = library.data ?? [];
    return list.filter((video) => playlistVideoMatchesKeyword(video, keyword));
  }, [library.data, keyword]);

  const toggle = (video: Video) => {
    if (existingIds.has(video.id) || busy) return;
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(video.id)) next.delete(video.id);
      else next.add(video.id);
      return next;
    });
  };

  const confirm = async () => {
    const ids = [...selected].filter((id) => !existingIds.has(id));
    if (ids.length === 0) return;
    setBusy(true);
    setError(null);
    try {
      await client.setPlaylistMembership(playlist.id, ids, true);
      invalidate();
      onDone(`已添加 ${ids.length} 部影片到「${playlist.name}」`);
    } catch (e) {
      setError(playlistErrorMessage(e));
      setBusy(false);
    }
  };

  return (
    <BottomSheet
      headerEnd={
        <Button className="shrink-0" disabled={busy} onClick={onClose} size="sm" variant="ghost">
          取消
        </Button>
      }
      height="hug"
      onClose={() => !busy && onClose()}
      open
      subtitle={
        playlist.builtIn
          ? "稍后再看是置顶片单，加入后按时间排在前面；只能从收藏库选择影片，不能重复添加。"
          : "从收藏库选择影片；已在片单中的影片不可重复添加。"
      }
      title={`添加到「${playlist.name}」`}
    >
      <div className="px-2 pb-2">
        <Input
          aria-label="搜索收藏库影片"
          hasClear
          onChange={(event) => setKeyword(event.target.value)}
          placeholder="搜索标题、番号或演员"
          type="search"
          value={keyword}
        />
      </div>
      <div className="flex max-h-[46dvh] flex-col gap-1 overflow-y-auto px-1 pb-2">
        {library.loading ? (
          <div className="flex min-h-[160px] items-center justify-center">
            <Spinner label="正在读取收藏库…" size="lg" />
          </div>
        ) : library.error ? (
          <EmptyState
            actions={
              <Button onClick={() => library.reload()} size="sm">
                重试
              </Button>
            }
            description={library.error}
            title="读取收藏库失败"
          />
        ) : videos.length === 0 ? (
          <div className="grid min-h-[160px] place-items-center text-xs text-[var(--muted)]">
            没有匹配的影片，换个关键词试试。
          </div>
        ) : (
          videos.map((video) => {
            const existing = existingIds.has(video.id);
            const checked = existing || selected.has(video.id);
            const unavailable = statusText(video);
            const hasThumb =
              !video.volumeOffline && video.status !== "missing" && video.thumbnailPath !== "";
            return (
              <ClickableCard
                key={video.id}
                className={
                  existing
                    ? "cursor-default rounded-[10px] border border-[var(--border)] bg-[var(--panel-2)] opacity-70"
                    : checked
                      ? "rounded-[10px] border border-[var(--accent)] bg-[var(--accent-bg)]"
                      : "rounded-[10px] border border-transparent"
                }
                label={videoName(video)}
                onClick={() => toggle(video)}
                padding={0}
                variant="transparent"
              >
                <div className="flex items-center gap-2.5 px-2 py-2">
                  <CheckMark checked={checked} />
                  <span className="relative block h-10 w-[72px] shrink-0 overflow-hidden rounded bg-[var(--media)]">
                    {hasThumb ? (
                      <CoverImage className="size-full" src={videoCoverURL(video)} variant="landscape" />
                    ) : null}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] leading-5 text-[var(--text)]">
                      {videoName(video)}
                    </span>
                    <span className="block truncate text-[11px] leading-4 text-[var(--muted)]">
                      {metaText(video)}
                    </span>
                  </span>
                  {existing ? (
                    <span className="shrink-0 text-[11px] text-[var(--muted)]">已在片单中</span>
                  ) : unavailable ? (
                    <Badge label={unavailable} variant="error" />
                  ) : null}
                </div>
              </ClickableCard>
            );
          })
        )}
      </div>
      {error ? (
        <div className="px-2 pb-2 text-xs text-[var(--danger)]" role="alert">
          {error}
        </div>
      ) : null}
      <div className="sticky bottom-0 flex items-center gap-2 border-t border-[var(--border)] bg-[var(--panel)] px-2 py-3">
        <span className="mr-auto text-xs text-[var(--muted)]">
          {selected.size > 0 ? `已选 ${selected.size} 部` : "勾选要加入的影片"}
        </span>
        <Button
          className="flex-1"
          disabled={busy || selected.size === 0}
          onClick={() => void confirm()}
          variant="primary"
        >
          {busy ? "添加中…" : selected.size > 0 ? `添加 ${selected.size} 部` : "添加影片"}
        </Button>
      </div>
    </BottomSheet>
  );
}

/** Small bottom-sheet menu used by playlist rows/cards. */
export function PlaylistActionSheet({
  title,
  subtitle,
  open,
  onClose,
  children,
}: {
  title: string;
  subtitle?: string;
  open: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  return (
    <BottomSheet
      headerEnd={
        <Button className="shrink-0" onClick={onClose} size="sm" variant="ghost">
          取消
        </Button>
      }
      height="hug"
      onClose={onClose}
      open={open}
      subtitle={subtitle}
      title={title}
    >
      <div className="flex flex-col gap-0.5 px-1 pb-3">{children}</div>
    </BottomSheet>
  );
}
