import { useMemo, useRef, useState } from "react";
import { client } from "../services/desktop";
import { invalidate } from "../services/live";
import { useLiveQuery } from "../hooks/useLiveQuery";
import type { Playlist, Video } from "../types";
import {
  formatDuration,
  formatFileSize,
  videoCoverURL,
} from "../utils/format";
import {
  playlistErrorMessage,
  playlistNameError,
  playlistVideoMatchesKeyword,
} from "../utils/playlists";
import { videoDisplayName } from "../utils/videoName";
import { usePlaylistPicker } from "../views/playlists/usePlaylists";
import { Badge, ClickableCard, EmptyState, Spinner } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Dialog, DialogContent, DialogFooter, DialogHeader } from "../ui/dialog";
import { Icon } from "../ui/icon";
import { Input } from "../ui/input";

function CheckMark({ checked }: { checked: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={
        checked
          ? "grid size-4 shrink-0 place-items-center rounded-[4px] bg-[var(--accent)] text-white"
          : "size-4 shrink-0 rounded-[4px] border border-[var(--border)] bg-[var(--panel-2)]"
      }
    >
      {checked ? <Icon className="size-3" name="check" /> : null}
    </span>
  );
}

function statusText(video: Video): string {
  if (video.volumeOffline) return "磁盘未接入";
  if (video.status === "missing") return "文件缺失";
  if (video.sourceId > 0 && video.sourceOffline) return "网盘离线";
  return "";
}

function videoMeta(video: Video): string {
  return [
    (video.javCode ?? "").trim(),
    formatDuration(video.durationMs),
    formatFileSize(video.fileSize),
    statusText(video),
  ]
    .filter(Boolean)
    .join(" · ");
}

/** 新建 / 重命名片单：前后端用同一条命名规则，先在前端即时校验。 */
export function PlaylistNameDialog({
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
    <Dialog
      onOpenChange={(next) => !next && !busy && onClose()}
      open
      purpose="form"
      width={420}
    >
      <DialogContent>
        <DialogHeader
          subtitle={
            mode === "create"
              ? "给片单起一个容易认出来的名字。"
              : "修改后只影响片单名称，影片关联不变。"
          }
          title={mode === "create" ? "新建片单" : "重命名片单"}
        />
        <form
          className="mt-4"
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          <label className="text-xs font-medium text-[var(--text)]" htmlFor="playlistNameInput">
            片单名称
          </label>
          <Input
            autoFocus
            className="mt-1.5"
            disabled={busy}
            hasClear
            id="playlistNameInput"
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
            <div className="mt-1.5 text-[12px] text-[var(--danger)]" role="alert">
              {error}
            </div>
          ) : null}
          <DialogFooter className="mt-4">
            <Button disabled={busy} onClick={onClose}>
              取消
            </Button>
            <Button disabled={busy} type="submit" variant="primary">
              {busy ? "保存中…" : mode === "create" ? "创建片单" : "保存修改"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** 删除片单确认：只删除片单与关联，收藏库记录和源文件不受影响。 */
export function DeletePlaylistDialog({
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
    <Dialog
      onOpenChange={(next) => !next && !busy && onClose()}
      open
      purpose="form"
      width={420}
    >
      <DialogContent>
        <DialogHeader
          subtitle="删除后不能恢复这份片单本身。"
          title={`删除片单「${playlist.name}」？`}
        />
        <p className="mt-3 text-sm leading-6 text-[var(--muted)]">
          删除片单只移除这份片单及其中的影片关联；收藏库里的影片仍保留在收藏库，源文件不会被删除。
        </p>
        {error ? (
          <div className="mt-2 text-[12px] text-[var(--danger)]" role="alert">
            {error}
          </div>
        ) : null}
        <DialogFooter className="mt-5">
          <Button disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button disabled={busy} onClick={() => void confirm()} variant="danger">
            {busy ? "删除中…" : "删除片单"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** 从收藏库勾选影片加入当前片单；已在片单中的影片置灰且不可重复勾选。 */
export function AddVideosDialog({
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
  const library = useLiveQuery(client.listVideos, "playlist-add-library");
  const [keyword, setKeyword] = useState("");
  const [selected, setSelected] = useState<Set<number>>(new Set());
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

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
      setNotice("添加失败");
      setError(playlistErrorMessage(e));
      setBusy(false);
    }
  };

  return (
    <Dialog
      maxHeight="88dvh"
      onOpenChange={(next) => !next && !busy && onClose()}
      open
      purpose="form"
      width={620}
    >
      <DialogContent>
        <DialogHeader
          subtitle={
            playlist.builtIn
              ? "稍后再看是置顶片单，加入后按时间排在前面；只能从收藏库选择影片，不能重复添加。"
              : "从收藏库选择影片；已在片单中的影片不可重复添加。"
          }
          title={`添加到「${playlist.name}」`}
        />
        <div className="mt-3 flex items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
          <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="search" />
          <Input
            aria-label="搜索收藏库影片"
            autoFocus
            className="min-w-0 flex-1 border-0 bg-transparent text-[12px]"
            hasClear
            onChange={(event) => setKeyword(event.target.value)}
            placeholder="搜索标题、番号或演员"
            type="search"
            value={keyword}
          />
        </div>

        <div className="mt-2 max-h-[46dvh] min-h-[180px] overflow-y-auto pr-1">
          {library.loading ? (
            <div className="flex min-h-[180px] items-center justify-center">
              <Spinner label="正在读取收藏库…" size="lg" />
            </div>
          ) : library.error ? (
            <EmptyState
              actions={
                <Button onClick={() => library.reload()} size="sm">
                  重试
                </Button>
              }
              className="min-h-[180px]"
              description={library.error}
              title="读取收藏库失败"
            />
          ) : videos.length === 0 ? (
            <div className="grid min-h-[180px] place-items-center text-xs text-[var(--muted)]">
              没有匹配的影片，换个关键词试试。
            </div>
          ) : (
            <div className="flex flex-col gap-1">
              {videos.map((video) => {
                const existing = existingIds.has(video.id);
                const checked = existing || selected.has(video.id);
                const unavailable = statusText(video);
                const hasThumb = !video.volumeOffline && video.status !== "missing" && video.thumbnailPath !== "";
                return (
                  <ClickableCard
                    key={video.id}
                    className={
                      existing
                        ? "cursor-default rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] opacity-70"
                        : checked
                          ? "rounded-[8px] border border-[var(--accent)] bg-[var(--accent-bg)]"
                          : "rounded-[8px] border border-transparent hover:border-[var(--border)]"
                    }
                    label={videoDisplayName(video)}
                    onClick={() => toggle(video)}
                    padding={0}
                    variant="transparent"
                  >
                    <div className="flex items-center gap-2.5 px-2.5 py-2">
                      <CheckMark checked={checked} />
                      <span className="relative block h-9 w-16 shrink-0 overflow-hidden rounded bg-[var(--media)]">
                        {hasThumb ? (
                          <CoverImage className="size-full" src={videoCoverURL(video)} variant="landscape" />
                        ) : null}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13px] leading-5 text-[var(--text)]">
                          {videoDisplayName(video)}
                        </span>
                        <span className="block truncate text-[11px] leading-4 text-[var(--muted)]">
                          {videoMeta(video)}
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
              })}
            </div>
          )}
        </div>

        {error ? (
          <div className="mt-2 text-[12px] text-[var(--danger)]" role="alert">
            {notice ? `${notice}：` : ""}
            {error}
          </div>
        ) : null}
        <DialogFooter className="mt-3 items-center border-t border-[var(--border)] pt-3">
          <span className="mr-auto text-[12px] text-[var(--muted)]">
            {selected.size > 0 ? `已选 ${selected.size} 部` : "勾选要加入的影片"}
          </span>
          <Button disabled={busy} onClick={onClose}>
            取消
          </Button>
          <Button disabled={busy || selected.size === 0} onClick={() => void confirm()} variant="primary">
            {busy ? "添加中…" : selected.size > 0 ? `添加 ${selected.size} 部` : "添加影片"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** 多选「加入片单…」：预勾选影片当前所属的片单，取消勾选即移出；可在弹窗内新建片单并自动勾选。 */
export function AddToPlaylistDialog({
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
    <Dialog
      maxHeight="88dvh"
      onOpenChange={(next) => !next && !busy && !picker.createBusy && onClose()}
      open
      purpose="form"
      width={500}
    >
      <DialogContent>
        <DialogHeader
          subtitle={`将「${videoDisplayName(video)}」加入一个或多个片单；移出片单不会影响收藏库。`}
          title="加入片单"
        />
        <div className="mt-2 max-h-[48dvh] min-h-[140px] overflow-y-auto pr-1">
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
            <div className="flex flex-col gap-1">
              {picker.creating ? (
                <form
                  className="flex flex-col gap-1.5 rounded-[8px] border border-[var(--accent)] bg-[var(--panel-2)] p-2"
                  onSubmit={(event) => {
                    event.preventDefault();
                    void submitNew();
                  }}
                >
                  <div className="flex items-center gap-2">
                    <span className="grid size-8 shrink-0 place-items-center rounded-[7px] bg-[var(--accent-bg)] text-[var(--accent-text)]">
                      <Icon className="size-4" name="plus" />
                    </span>
                    <Input
                      aria-label="新片单名称"
                      autoFocus
                      className="min-w-0 flex-1 text-[13px]"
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
                    <div className="text-[12px] text-[var(--danger)]" role="alert">
                      {picker.createError}
                    </div>
                  ) : null}
                  <div className="flex justify-end gap-1.5">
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
                  className="rounded-[8px] border border-dashed border-[var(--accent)] bg-[var(--accent-bg)]"
                  label="新建片单…"
                  onClick={picker.startCreate}
                  padding={0}
                  variant="transparent"
                >
                  <div className="flex items-center gap-2.5 px-2.5 py-2">
                    <span className="grid size-8 shrink-0 place-items-center rounded-[7px] bg-[var(--accent-bg)] text-[var(--accent-text)]">
                      <Icon className="size-4" name="plus" />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block text-[13px] leading-5 text-[var(--accent-text)]">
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
                        ? "rounded-[8px] border border-[var(--accent)] bg-[var(--accent-bg)]"
                        : "rounded-[8px] border border-transparent hover:border-[var(--border)]"
                    }
                    label={playlist.name}
                    onClick={() => picker.toggle(playlist.id)}
                    padding={0}
                    variant="transparent"
                  >
                    <div className="flex items-center gap-2.5 px-2.5 py-2">
                      <CheckMark checked={checked} />
                      <span className="grid size-8 shrink-0 place-items-center rounded-[7px] bg-[var(--panel-2)] text-[var(--muted)]">
                        <Icon className="size-4" name={playlist.builtIn ? "clock" : "list"} />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="flex items-center gap-1.5 text-[13px] leading-5 text-[var(--text)]">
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
            </div>
          )}
        </div>
        {picker.error ? (
          <div className="mt-2 text-[12px] text-[var(--danger)]" role="alert">
            {picker.error}
          </div>
        ) : null}
        <DialogFooter className="mt-3 items-center border-t border-[var(--border)] pt-3">
          <span className="mr-auto text-[12px] text-[var(--muted)]">
            已选 {selected?.size ?? 0} 个片单
          </span>
          <Button disabled={busy || picker.createBusy} onClick={onClose}>
            取消
          </Button>
          <Button
            disabled={busy || picker.createBusy || selected == null}
            onClick={() => void confirm()}
            variant="primary"
          >
            {busy ? "处理中…" : "完成"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
