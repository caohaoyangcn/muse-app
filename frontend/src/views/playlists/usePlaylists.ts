import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useLiveQuery } from "../../hooks/useLiveQuery";
import { client } from "../../services/client";
import { invalidate } from "../../services/live";
import type { Playlist, Video } from "../../types";
import {
  membershipChanges,
  membershipToast,
  playlistErrorMessage,
  playlistNameError,
} from "../../utils/playlists";

const NO_PLAYLISTS: Playlist[] = [];
const NO_VIDEOS: Video[] = [];
const NO_MEMBERSHIPS: number[] = [];

/** All playlists: pinned 稍后再看 first, then custom ones in creation order. */
export function usePlaylistIndex() {
  const { data, loading, error, reload, mutate } = useLiveQuery(
    client.listPlaylists,
    "playlists",
  );
  return {
    playlists: data ?? NO_PLAYLISTS,
    loading,
    error,
    reload,
    mutate,
  };
}

/** The active playlist's videos (newest addition first), filtered to active favorites. */
export function usePlaylistVideos(playlistId: number | null) {
  const fetcher = useCallback(
    () => (playlistId == null ? Promise.resolve(NO_VIDEOS) : client.playlistVideos(playlistId)),
    [playlistId],
  );
  const { data, loading, error, reload } = useLiveQuery<Video[]>(
    fetcher,
    `playlist-videos:${playlistId ?? "none"}`,
    { enabled: playlistId != null, keepPreviousData: true },
  );
  return {
    videos: data ?? NO_VIDEOS,
    loading,
    error,
    reload,
  };
}

/** Which playlists a video currently belongs to (0 means 稍后再看). */
export function useVideoPlaylists(videoId: number | null) {
  const fetcher = useCallback(
    () =>
      videoId == null
        ? Promise.resolve(NO_MEMBERSHIPS)
        : client.playlistsForVideo(videoId),
    [videoId],
  );
  const { data, loading, error, reload } = useLiveQuery<number[]>(
    fetcher,
    `video-playlists:${videoId ?? "none"}`,
    { enabled: videoId != null },
  );
  return {
    membership: data ?? NO_MEMBERSHIPS,
    loading,
    error,
    reload,
  };
}

/**
 * State for the 「加入片单」 picker shared by the desktop dialog and the mobile
 * sheet: the video's current memberships, multi-select toggling, inline
 * playlist creation, and the confirm write. A playlist created inside the
 * picker is kept locally until the live playlist list catches up, so confirming
 * right away can still add the video to it.
 */
export function usePlaylistPicker(videoId: number, playlists: readonly Playlist[]) {
  const query = useVideoPlaylists(videoId);
  const [selected, setSelected] = useState<Set<number> | null>(null);
  const [created, setCreated] = useState<Playlist[]>([]);
  const [creating, setCreating] = useState(false);
  const [newName, setNewName] = useState("");
  const [createError, setCreateError] = useState<string | null>(null);
  const [createBusy, setCreateBusy] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const initialized = useRef(false);

  useEffect(() => {
    if (initialized.current || query.loading || query.error) return;
    initialized.current = true;
    setSelected(new Set(query.membership));
  }, [query.loading, query.error, query.membership]);

  const allPlaylists = useMemo(() => {
    const known = new Set(playlists.map((playlist) => playlist.id));
    return [...playlists, ...created.filter((playlist) => !known.has(playlist.id))];
  }, [playlists, created]);

  const ordered = useMemo(
    () => [...allPlaylists].sort((a, b) => Number(b.builtIn) - Number(a.builtIn)),
    [allPlaylists],
  );

  const toggle = (id: number) => {
    if (busy || createBusy) return;
    setSelected((prev) => {
      const next = new Set(prev ?? []);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const startCreate = () => {
    if (busy || createBusy) return;
    setCreating(true);
    setNewName("");
    setCreateError(null);
  };

  const cancelCreate = () => {
    if (createBusy) return;
    setCreating(false);
    setNewName("");
    setCreateError(null);
  };

  const updateNewName = (value: string) => {
    setNewName(value);
    if (createError) setCreateError(null);
  };

  /** Creates the playlist and checks it; false means the form stays open. */
  const create = async (): Promise<boolean> => {
    if (createBusy || busy) return false;
    const message = playlistNameError(newName, allPlaylists);
    if (message) {
      setCreateError(message);
      return false;
    }
    setCreateBusy(true);
    setCreateError(null);
    try {
      const playlist = await client.createPlaylist(newName.trim());
      invalidate();
      setCreated((prev) => [...prev, playlist]);
      setSelected((prev) => new Set([...(prev ?? []), playlist.id]));
      setCreating(false);
      setNewName("");
      return true;
    } catch (e) {
      setCreateError(playlistErrorMessage(e));
      return false;
    } finally {
      setCreateBusy(false);
    }
  };

  /** Applies the selection diff; null means the write failed and the picker stays open. */
  const confirm = async (): Promise<string | null> => {
    if (selected == null || busy || createBusy) return null;
    const changes = membershipChanges(ordered, query.membership, [...selected]);
    if (changes.length === 0) {
      if (created.length === 0) return "片单未变化";
      return created.length === 1
        ? `已新建片单「${created[0].name}」`
        : `已新建 ${created.length} 个片单`;
    }
    setBusy(true);
    setError(null);
    try {
      await Promise.all(
        changes.map((change) =>
          client.setPlaylistMembership(change.playlistId, [videoId], change.add),
        ),
      );
      invalidate();
      return membershipToast(changes);
    } catch (e) {
      invalidate();
      setError(playlistErrorMessage(e));
      setBusy(false);
      return null;
    }
  };

  return {
    selected,
    ordered,
    loading: query.loading,
    loadError: query.error,
    reload: query.reload,
    busy,
    error,
    creating,
    newName,
    createError,
    createBusy,
    toggle,
    startCreate,
    cancelCreate,
    updateNewName,
    create,
    confirm,
  };
}
