import { useCallback } from "react";
import { useLiveQuery } from "../../hooks/useLiveQuery";
import { client } from "../../services/client";
import type { Playlist, Video } from "../../types";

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
