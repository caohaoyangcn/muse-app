import type { Playlist, Video } from "../types";

/** The built-in 稍后再看 playlist always has id 0 and sorts first. */
export const WATCH_LATER_PLAYLIST_ID = 0;
export const WATCH_LATER_PLAYLIST_NAME = "稍后再看";
export const MAX_PLAYLIST_NAME_LENGTH = 30;

/**
 * Mirrors the backend's playlist name rule so the form can answer before a
 * round trip. The backend remains the authority: a concurrent rename can still
 * reject a name the form thought was free.
 */
export function playlistNameError(
  name: string,
  playlists: readonly Pick<Playlist, "id" | "name">[],
  editingId: number | null = null,
): string | null {
  const value = name.trim();
  if (!value) return "请输入片单名称";
  if (Array.from(value).length > MAX_PLAYLIST_NAME_LENGTH) return "片单名称最多 30 个字";
  const lower = value.toLowerCase();
  if (
    playlists.some(
      (playlist) => playlist.id !== editingId && playlist.name.trim().toLowerCase() === lower,
    )
  ) {
    return "已经有同名片单了，换一个名字";
  }
  return null;
}

/** The short ordering rule shown beside a playlist title. */
export function playlistRuleText(playlist: Pick<Playlist, "builtIn">): string {
  return playlist.builtIn ? "最新加入在前" : "按加入时间倒序";
}

/** Splits the list returned by the backend into pinned + custom sections. */
export function playlistSections(playlists: readonly Playlist[]): {
  pinned: Playlist | null;
  custom: Playlist[];
} {
  let pinned: Playlist | null = null;
  const custom: Playlist[] = [];
  for (const playlist of playlists) {
    if (playlist.builtIn) pinned = playlist;
    else custom.push(playlist);
  }
  return { pinned, custom };
}

/**
 * Keyword filter inside one playlist. The draft defines it over the fields the
 * user recognizes: 番号, visible title(s), and performers.
 */
export function playlistVideoMatchesKeyword(video: Video, keyword: string): boolean {
  const needle = keyword.trim().toLowerCase();
  if (!needle) return true;
  const fields: (string | undefined)[] = [
    video.javCode,
    video.title,
    video.javTitle,
    video.javTitleZh,
    ...(video.actors ?? []),
  ];
  return fields.some((field) => field && field.toLowerCase().includes(needle));
}

export function filterPlaylistVideos(videos: Video[], keyword: string): Video[] {
  if (!keyword.trim()) return videos;
  return videos.filter((video) => playlistVideoMatchesKeyword(video, keyword));
}

export type MembershipChange = {
  playlistId: number;
  name: string;
  add: boolean;
};

/**
 * Diffs the picker's selected ids against the memberships read before opening
 * it. Entries come out in the playlist order shown in the picker (pinned first).
 */
export function membershipChanges(
  playlists: readonly Playlist[],
  currentIds: readonly number[],
  selectedIds: readonly number[],
): MembershipChange[] {
  const before = new Set(currentIds);
  const after = new Set(selectedIds);
  const changes: MembershipChange[] = [];
  for (const playlist of playlists) {
    const had = before.has(playlist.id);
    const wants = after.has(playlist.id);
    if (wants && !had) changes.push({ playlistId: playlist.id, name: playlist.name, add: true });
    else if (!wants && had)
      changes.push({ playlistId: playlist.id, name: playlist.name, add: false });
  }
  return changes;
}

/** Maps backend playlist errors (English sentinels on Wails, Chinese over HTTP) to copy. */
export function playlistErrorMessage(error: unknown): string {
  const message = error instanceof Error ? error.message : String(error);
  const lower = message.toLowerCase();
  if (lower.includes("name already exists")) return "已经有同名片单了，换一个名字";
  if (lower.includes("name is empty")) return "请输入片单名称";
  if (lower.includes("name is too long")) return "片单名称最多 30 个字";
  if (lower.includes("built-in playlist")) {
    return "稍后再看是置顶片单，不能重命名、删除或手动加入";
  }
  if (lower.includes("playlist not found")) return "找不到片单";
  return message;
}

/** Whether a picker result should read as an informational rather than success toast. */
export function membershipToastKind(message: string): "success" | "info" {
  return message === "片单未变化" || message.includes("移出") ? "info" : "success";
}

/** The toast text after applying a picker change. */
export function membershipToast(changes: readonly MembershipChange[]): string {
  const added = changes.filter((change) => change.add);
  const removed = changes.filter((change) => !change.add);
  if (added.length && removed.length) {
    return `已加入 ${added.length} 个片单、移出 ${removed.length} 个片单`;
  }
  if (added.length) {
    return added.length === 1 ? `已加入「${added[0].name}」` : `已加入 ${added.length} 个片单`;
  }
  if (removed.length) {
    return removed.length === 1
      ? `已从「${removed[0].name}」移出，影片仍保留在收藏库`
      : `已从 ${removed.length} 个片单移出，影片仍保留在收藏库`;
  }
  return "片单未变化";
}
