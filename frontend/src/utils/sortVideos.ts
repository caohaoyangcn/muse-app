import type { SortDir, Video } from "../types";

/**
 * Ordering for the 最近播放 sort. Opened favorites compare by playback time,
 * respecting the selected direction; never-opened favorites always sort after
 * every opened one, so flipping to ascending does not drag a wall of
 * never-played rows to the top. Their block keeps the library's default
 * newest-added order.
 */
export function compareLastOpened(a: Video, b: Video, dir: SortDir): number {
  if (!a.lastOpenedAt && !b.lastOpenedAt) return b.createdAt - a.createdAt || b.id - a.id;
  if (!a.lastOpenedAt) return 1;
  if (!b.lastOpenedAt) return -1;
  const byTime = (a.lastOpenedAt - b.lastOpenedAt) * (dir === "asc" ? 1 : -1);
  return byTime || a.id - b.id;
}

/**
 * JavDB rating ordering. Unrated works stay after every rated work in both
 * directions, mirroring the 最近播放 rule so flipping to low→high never fills
 * the first screen with works that have no score at all.
 */
export function compareJavDBRating(a: Video, b: Video, dir: SortDir): number {
  const hasA = a.javdbRating > 0;
  const hasB = b.javdbRating > 0;
  if (!hasA && !hasB) return b.createdAt - a.createdAt || b.id - a.id;
  if (!hasA) return 1;
  if (!hasB) return -1;
  const byRating = (a.javdbRating - b.javdbRating) * (dir === "asc" ? 1 : -1);
  return byRating || b.createdAt - a.createdAt || b.id - a.id;
}
