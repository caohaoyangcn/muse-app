import type { Video } from "../types";

/**
 * One row of the library grid. A multi-part work (the same 番号 split across
 * several files) is a single `collection` item whose members are its files; a
 * standalone favorite is a `video` item.
 *
 * Grouping is a pure projection over the visible list: callers filter and sort
 * first, then fold, so the rule "a filter that leaves one member shows that
 * episode on its own" falls out of the fold instead of being a special case.
 */
export type LibraryItem =
  | { kind: "video"; key: string; video: Video }
  | { kind: "collection"; key: string; code: string; members: Video[] };

/** A video's grid key: stable across re-reads and independent of the item kind. */
export const videoKey = (id: number): string => `video:${id}`;

/** A collection's grid key. The work code is already normalized by the backend. */
export const collectionKey = (code: string): string => `collection:${code}`;

/** Every file an item stands for, in list order. */
export function itemVideos(item: LibraryItem): Video[] {
  return item.kind === "video" ? [item.video] : item.members;
}

/** The 番号 an item presents; empty when the file name carries no code. */
export function itemCode(item: LibraryItem): string {
  if (item.kind === "collection") return item.code;
  return (item.video.collectionCode || "").trim();
}

/** 分集标记 → chip text. A bare copy is the whole work, not episode zero. */
export function partLabel(part: string): string {
  const trimmed = (part ?? "").trim();
  return trimmed === "" ? "全集" : `第 ${trimmed} 集`;
}

/** The count shown on the stack badge and the panel header. */
export function collectionCountLabel(count: number): string {
  return `${count} 集`;
}

function numericPart(part: string): number | null {
  return /^\d+$/.test(part) ? Number(part) : null;
}

/**
 * Member order inside a collection: the bare copy first, then numeric parts
 * ascending, then letter parts alphabetically. Copies of the same part keep
 * their incoming order — the review decided they are listed side by side, not
 * merged into one slot.
 */
export function compareParts(a: string, b: string): number {
  if (a === b) return 0;
  if (a === "") return -1;
  if (b === "") return 1;
  const na = numericPart(a);
  const nb = numericPart(b);
  if (na != null && nb != null) return na - nb;
  if (na != null) return -1;
  if (nb != null) return 1;
  return a.localeCompare(b);
}

/**
 * Fold the visible video list into grid items.
 *
 * A work code with two or more visible files becomes one collection placed at
 * the first member's slot (so the current sort decides where the card sits);
 * one file keeps the video's own card. Videos without a work code never group.
 */
export function groupVideos(videos: Video[]): LibraryItem[] {
  const buckets = new Map<string, { at: number; members: Video[] }>();
  const items: { at: number; item: LibraryItem }[] = [];

  for (const [index, video] of videos.entries()) {
    const code = (video.collectionCode || "").trim();
    if (code === "") {
      items.push({ at: index, item: { kind: "video", key: videoKey(video.id), video } });
      continue;
    }
    const bucket = buckets.get(code);
    if (bucket) {
      bucket.members.push(video);
      continue;
    }
    buckets.set(code, { at: index, members: [video] });
  }

  for (const [code, bucket] of buckets) {
    if (bucket.members.length < 2) {
      const video = bucket.members[0];
      items.push({ at: bucket.at, item: { kind: "video", key: videoKey(video.id), video } });
      continue;
    }
    const members = [...bucket.members].sort((a, b) =>
      compareParts((a.collectionPart || "").trim(), (b.collectionPart || "").trim()),
    );
    items.push({ at: bucket.at, item: { kind: "collection", key: collectionKey(code), code, members } });
  }

  items.sort((a, b) => a.at - b.at);
  return items.map((entry) => entry.item);
}

/** The index of the item holding a video id, or -1. */
export function findItemIndex(items: LibraryItem[], videoId: number): number {
  return items.findIndex((item) => itemVideos(item).some((video) => video.id === videoId));
}

/** Totals the panel header and the stack card print. */
export type CollectionTotals = { count: number; durationMs: number; fileSize: number };

export function collectionTotals(members: Video[]): CollectionTotals {
  return members.reduce<CollectionTotals>(
    (sum, video) => ({
      count: sum.count + 1,
      durationMs: sum.durationMs + (video.durationMs || 0),
      fileSize: sum.fileSize + (video.fileSize || 0),
    }),
    { count: 0, durationMs: 0, fileSize: 0 },
  );
}
