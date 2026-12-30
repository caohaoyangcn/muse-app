import { EventsOn } from "../../wailsjs/runtime";
import { invalidate } from "./live";

/**
 * Desktop only: the single place that knows which backend events exist.
 *
 * Each one becomes a plain invalidation, so views never subscribe to event
 * names and a new event is wired here rather than in every panel that might
 * care. Progress events that carry their own payload (a content scan's running
 * status, a fingerprint confirmation's counters) stay with the view that draws
 * them; only their "the data changed" half belongs here.
 */
const EVENTS = [
  "thumbnail:generated", // a cover was written
  "jav:scrape:updated", // metadata or the scraped cover changed
  "tasks:updated", // a background task advanced (translation row finished, …)
  "video:highlight:updated", // one 精彩时刻 row changed state (queued → running → ready / failed)
  "video:subtitle:updated", // one 字幕 record changed state or progress
  "subtitle:model:updated", // a lazy-downloaded 字幕 model changed state or progress
  "jav:actors:updated", // a performer's profile was saved, or the backfill advanced
  "video:status:changed", // a file was found missing / present again
  "video:relinked", // a known file was found at a new path
  "video:volume", // a disk was attached or removed
  "video:missing:swept", // missing favorites were reconciled against an attached volume
  "video:filescan:done", // a 文件检测 pass finished: records may have been revived or cleaned up
  "video:liked",
  "playlist:updated", // a playlist or its membership changed (includes 稍后再看)
  "video:watch-later", // a favorite joined or left 稍后再看
  "video:opened", // a favorite was played: the 最近播放 sort/view is now stale
  "video:removed", // a favorite was permanently deleted
  "video:trashed", // a favorite moved to the recycle bin
  "video:restored", // a favorite came back from the recycle bin
  "watch:scanned", // a folder-watch pass imported or relinked files
  "cloud:status", // a WebDAV source became reachable or went offline
  "cloud:source:archived", // a source was retired and its favorites moved to the archive
  "backup:updated", // a backup run, target or schedule changed
  "backup:restore:updated", // the restore wizard's live state advanced
];

/** Subscribes every backend event to the live-data revision. */
export function attachBackendEvents(): () => void {
  const detach = EVENTS.map((name) => EventsOn(name, () => invalidate()));
  return () => detach.forEach((off) => off());
}
