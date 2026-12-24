import type { Video } from "../types";

/**
 * The 稍后再看 queue: only bookmarked favorites, newest addition first.
 *
 * The backend stores an explicit timestamp rather than playback progress, so
 * both clients can share this one ordering rule. Ties fall back to the newer id
 * only to keep the result deterministic when tests or legacy rows share a
 * millisecond. The input slice is never mutated.
 */
export function watchLaterVideos(videos: readonly Video[]): Video[] {
  return videos
    .filter((video) => video.watchLaterAt > 0)
    .sort((left, right) => right.watchLaterAt - left.watchLaterAt || right.id - left.id);
}
