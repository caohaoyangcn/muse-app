import type { Video } from "../types";

const DAY_MS = 24 * 60 * 60 * 1000;

// Elapsed-time windows, not calendar days: the sidebar labels are "1 天内 /
// 3 天内 / 7 天内 / 14 天内", which read naturally as rolling durations.
const BUCKETS = [
  { key: "1d", label: "1 天内访问过", maxAgeMs: DAY_MS },
  { key: "3d", label: "3 天内", maxAgeMs: 3 * DAY_MS },
  { key: "7d", label: "7 天内", maxAgeMs: 7 * DAY_MS },
  { key: "14d", label: "14 天内", maxAgeMs: 14 * DAY_MS },
  { key: "older", label: "更早之前", maxAgeMs: Number.POSITIVE_INFINITY },
] as const;

export type RecentPlayedGroupKey = (typeof BUCKETS)[number]["key"];

export type RecentPlayedGroup = {
  key: RecentPlayedGroupKey;
  label: string;
  videos: Video[];
};

export type RecentPlayedItemGroup<T> = {
  key: RecentPlayedGroupKey;
  label: string;
  videoCount: number;
  items: T[];
};

/**
 * Cuts one loaded window across the date groups, newest group first.
 *
 * The history is one scrolling list visually split by age headings, not a
 * stack of independently paginated lists; a window boundary may therefore
 * land inside a group.
 */
export function takeRecentWindow<T>(
  groups: RecentPlayedItemGroup<T>[],
  loadedCount: number,
): RecentPlayedItemGroup<T>[] {
  let remaining = Math.max(0, loadedCount);
  const visible: RecentPlayedItemGroup<T>[] = [];
  for (const group of groups) {
    if (remaining <= 0) break;
    const take = Math.min(remaining, group.items.length);
    if (take > 0) visible.push({ ...group, items: group.items.slice(0, take) });
    remaining -= group.items.length;
  }
  return visible;
}

/**
 * Splits a playlist into the 最近播放 age buckets. The input is expected
 * newest-played first (the view sorts that way); each bucket keeps that order.
 * Never-played rows are ignored — they have no place in a playback history and
 * would otherwise land in 更早之前.
 *
 * A future timestamp (clock skew) is treated as age 0, so it stays in the
 * newest bucket instead of disappearing.
 */
export function groupRecentlyPlayed(videos: Video[], now = Date.now()): RecentPlayedGroup[] {
  const groups: RecentPlayedGroup[] = BUCKETS.map((bucket) => ({
    key: bucket.key,
    label: bucket.label,
    videos: [],
  }));

  for (const video of videos) {
    if (video.lastOpenedAt <= 0) continue;
    const age = Math.max(0, now - video.lastOpenedAt);
    const index = BUCKETS.findIndex((bucket) => age < bucket.maxAgeMs);
    groups[index < 0 ? groups.length - 1 : index].videos.push(video);
  }

  return groups.filter((group) => group.videos.length > 0);
}
