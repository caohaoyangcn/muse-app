import { afterEach, describe, expect, it, vi } from "vitest";

import { makeVideo } from "../test/fixtures";
import { loginWithKey } from "../services/web";
import {
  externalPlaybackLinks,
  externalStreamURL,
  externalWebDAVSubtitleURL,
  externalWebDAVURL,
  playerByID,
  webDAVPathSegments,
} from "./externalPlayers";

afterEach(() => {
  vi.unstubAllGlobals();
});

async function signIn() {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      new Response(JSON.stringify({ authenticated: true, key: "abcdefghijklmnop" }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    ),
  );
  await loginWithKey("abcdefghijklmnop");
}

/**
 * A native player cannot send the session cookie, so the URL it receives must
 * carry the key itself. The server accepts that query key on /stream/ (the
 * fallback) and /dav/ (the WebDAV tree used for one-click playback).
 */
describe("externalStreamURL", () => {
  it("carries the session key so a native player can authenticate", async () => {
    await signIn();

    expect(externalStreamURL(7)).toBe(
      `${window.location.origin}/stream/video/7?key=abcdefghijklmnop`,
    );
  });
});

describe("webDAVPathSegments", () => {
  it("mirrors the server's virtual WebDAV folder tree", () => {
    expect(webDAVPathSegments(String.raw`E:\video\2026\SSIS-001.mp4`)).toEqual([
      "E",
      "video",
      "2026",
      "SSIS-001.mp4",
    ]);
    expect(webDAVPathSegments(String.raw`\\nas\share\video\a.mp4`)).toEqual([
      "nas",
      "share",
      "video",
      "a.mp4",
    ]);
    expect(webDAVPathSegments("/media/video/a.mp4")).toEqual(["media", "video", "a.mp4"]);
    expect(webDAVPathSegments(String.raw`E:\video\2026\..\a.mp4`)).toEqual(["E", "video", "a.mp4"]);
    expect(webDAVPathSegments("   ")).toEqual([]);
  });
});

describe("externalPlaybackLinks", () => {
  it("points local videos and their generated subtitle at the WebDAV tree", async () => {
    await signIn();
    const video = makeVideo({
      id: 7,
      path: String.raw`E:\视频 收藏\2026\SSIS-001.mp4`,
      fileName: "SSIS-001.mp4",
    });
    const base = `${window.location.origin}/dav/E/${encodeURIComponent("视频 收藏")}/2026`;

    expect(externalWebDAVURL(video)).toBe(`${base}/SSIS-001.mp4?key=abcdefghijklmnop`);
    expect(externalWebDAVSubtitleURL(video)).toBe(`${base}/SSIS-001.ass?key=abcdefghijklmnop`);
    expect(externalWebDAVSubtitleURL(video, "srt")).toBe(`${base}/SSIS-001.srt?key=abcdefghijklmnop`);
    expect(externalPlaybackLinks(video, true)).toEqual({
      videoURL: `${base}/SSIS-001.mp4?key=abcdefghijklmnop`,
      subtitleURL: `${base}/SSIS-001.ass?key=abcdefghijklmnop`,
    });
    expect(externalPlaybackLinks(video, "srt")).toEqual({
      videoURL: `${base}/SSIS-001.mp4?key=abcdefghijklmnop`,
      subtitleURL: `${base}/SSIS-001.srt?key=abcdefghijklmnop`,
    });
    expect(externalPlaybackLinks(video, false)).toEqual({
      videoURL: `${base}/SSIS-001.mp4?key=abcdefghijklmnop`,
    });
  });

  it("falls back to the stream URL for a remote favorite", async () => {
    await signIn();
    const video = makeVideo({ id: 7, path: "cloud://7/remote.mp4", sourceId: 3 });

    expect(externalPlaybackLinks(video, true)).toEqual({
      videoURL: `${window.location.origin}/stream/video/7?key=abcdefghijklmnop`,
    });
  });
});

describe("Infuse link", () => {
  it("passes the WebDAV video and subtitle URLs to x-callback-url", async () => {
    await signIn();
    const video = makeVideo({
      id: 7,
      path: String.raw`E:\video\SSIS-001.mp4`,
      fileName: "SSIS-001.mp4",
    });
    const links = externalPlaybackLinks(video, true);
    const videoURL = `${window.location.origin}/dav/E/video/SSIS-001.mp4?key=abcdefghijklmnop`;
    const subtitleURL = `${window.location.origin}/dav/E/video/SSIS-001.ass?key=abcdefghijklmnop`;

    expect(links).toEqual({ videoURL, subtitleURL });
    expect(playerByID("infuse").buildURL(video, links)).toBe(
      `infuse://x-callback-url/play?url=${encodeURIComponent(videoURL)}` +
        `&filename=${encodeURIComponent("SSIS-001.mp4")}` +
        `&sub=${encodeURIComponent(subtitleURL)}`,
    );
  });
});
