import type { Video } from "../types";
import { currentAccessKey } from "../services/web";

export type ExternalPlayerID = "infuse" | "vlc";

export type ExternalPlaybackLinks = {
  /** Video URL handed to the native player (WebDAV when the favorite is local). */
  videoURL: string;
  /** Preferred generated subtitle track; Infuse loads it automatically via `sub`. */
  subtitleURL?: string;
};

export type ExternalPlayer = {
  id: ExternalPlayerID;
  name: string;
  description: string;
  appStoreURL: string;
  buildURL: (video: Video, links: ExternalPlaybackLinks) => string;
};

const PREFERRED_PLAYER_KEY = "muse.preferredExternalPlayer";

export const externalPlayers: ExternalPlayer[] = [
  {
    id: "infuse",
    name: "Infuse",
    description: "Apple 设备上的全能播放器",
    appStoreURL: "https://apps.apple.com/app/id1136220934",
    buildURL: (video, links) => {
      const params = [
        `url=${encodeURIComponent(links.videoURL)}`,
        `filename=${encodeURIComponent(video.fileName)}`,
      ];
      // A one-off URL has no folder context, so Infuse cannot discover the
      // adjacent .srt on its own. The official x-callback `sub` parameter
      // makes the preferred track load with the video.
      if (links.subtitleURL) params.push(`sub=${encodeURIComponent(links.subtitleURL)}`);
      return `infuse://x-callback-url/play?${params.join("&")}`;
    },
  },
  {
    id: "vlc",
    name: "VLC",
    description: "免费、开源，支持大量视频格式",
    appStoreURL: "https://apps.apple.com/app/id650377962",
    buildURL: (video, links) =>
      `vlc-x-callback://x-callback-url/stream?url=${encodeURIComponent(links.videoURL)}&filename=${encodeURIComponent(video.fileName)}`,
  },
];

/** True for iPhone, iPod, iPad, and iPadOS reporting a desktop Safari UA. */
export function isIOSDevice(): boolean {
  const ua = navigator.userAgent;
  return /iPad|iPhone|iPod/.test(ua) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
}

/**
 * Absolute URL fetched by the native player over the same LAN connection.
 *
 * A native player cannot send the session cookie, so the access key travels in
 * the query string. `/stream/` and `/dav/` are the only routes that accept a
 * query key; rotating the key invalidates copied links.
 */
export function externalStreamURL(videoID: number): string {
  const url = new URL(`/stream/video/${videoID}`, window.location.origin);
  const key = currentAccessKey();
  if (key) url.searchParams.set("key", key);
  return url.toString();
}

function davURL(segments: string[]): string {
  const path = segments.map((segment) => encodeURIComponent(segment)).join("/");
  const url = new URL(`/dav/${path}`, window.location.origin);
  const key = currentAccessKey();
  if (key) url.searchParams.set("key", key);
  return url.toString();
}

/**
 * WebDAV path segments matching backend/server/webdav.go's virtual tree: a
 * Windows drive becomes a top-level folder (`E:\video\a.mp4` ->
 * `E/video/a.mp4`), and UNC/Unix paths split on both separators. `.` and `..`
 * are resolved without ever letting the path climb above its root.
 */
export function webDAVPathSegments(fullPath: string): string[] {
  const input = fullPath.trim();
  if (!input) return [];
  const normalized = input
    .replace(/\\/g, "/")
    .replace(/^\/\/[?.]\//, "");
  const raw = normalized.split("/");
  const segments: string[] = [];
  let rootDepth = 0;
  for (let i = 0; i < raw.length; i++) {
    const segment = raw[i];
    if (!segment || segment === ".") continue;
    if (segment === "..") {
      if (segments.length > rootDepth) segments.pop();
      continue;
    }
    if (i === 0 && /^[A-Za-z]:$/.test(segment)) {
      segments.push(segment.slice(0, 1));
      rootDepth = segments.length;
      continue;
    }
    segments.push(segment);
  }
  return segments;
}

/**
 * Direct file URL in Muse's read-only WebDAV tree. Returns null for remote
 * cloud favorites and malformed paths so callers can fall back to /stream/.
 */
export function externalWebDAVURL(video: Video): string | null {
  if (video.sourceId > 0) return null;
  const segments = webDAVPathSegments(video.path);
  if (segments.length === 0) return null;
  return davURL(segments);
}

export type SubtitleFormat = "ass" | "srt";

/**
 * URL of the generated sidecar in the WebDAV tree. New subtitles prefer the
 * styled bilingual `<video>.ass`; older records fall back to `<video>.srt`.
 */
export function externalWebDAVSubtitleURL(
  video: Video,
  format: SubtitleFormat = "ass",
): string | null {
  if (video.sourceId > 0) return null;
  const segments = webDAVPathSegments(video.path);
  if (segments.length === 0) return null;
  const name = segments[segments.length - 1];
  const dot = name.lastIndexOf(".");
  const ext = dot >= 0 ? name.slice(dot) : "";
  const base = ext ? name.slice(0, -ext.length) : name;
  return davURL([...segments.slice(0, -1), `${base}.${format}`]);
}

/**
 * URLs for a one-click native-player launch. Local favorites use the WebDAV
 * view (the same paths Infuse sees when added as a WebDAV source); remote or
 * malformed entries fall back to the legacy stream endpoint.
 */
export function externalPlaybackLinks(
  video: Video,
  subtitle: SubtitleFormat | boolean = false,
): ExternalPlaybackLinks {
  const webdavURL = externalWebDAVURL(video);
  if (!webdavURL) return { videoURL: externalStreamURL(video.id) };
  const format: SubtitleFormat | null =
    subtitle === true ? "ass" : subtitle === false ? null : subtitle;
  const subtitleURL = format ? externalWebDAVSubtitleURL(video, format) : null;
  return subtitleURL ? { videoURL: webdavURL, subtitleURL } : { videoURL: webdavURL };
}

export function playerByID(id: ExternalPlayerID): ExternalPlayer {
  return externalPlayers.find((player) => player.id === id) ?? externalPlayers[0];
}

export function loadPreferredPlayer(): ExternalPlayerID | null {
  try {
    const value = window.localStorage.getItem(PREFERRED_PLAYER_KEY);
    return value === "infuse" || value === "vlc" ? value : null;
  } catch {
    return null;
  }
}

export function savePreferredPlayer(id: ExternalPlayerID) {
  try {
    window.localStorage.setItem(PREFERRED_PLAYER_KEY, id);
  } catch {
    // Private browsing may disable localStorage; the launch itself still works.
  }
}

/** Clipboard API first, with a method that also works on plain-HTTP LAN pages. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const input = document.createElement("textarea");
    input.value = text;
    input.setAttribute("readonly", "");
    input.style.position = "fixed";
    input.style.opacity = "0";
    document.body.appendChild(input);
    input.select();
    const copied = document.execCommand("copy");
    input.remove();
    return copied;
  }
}
