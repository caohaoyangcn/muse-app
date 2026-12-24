import { describe, expect, it } from "vitest";
import type { Playlist, Video } from "../types";
import { makeVideo } from "../test/fixtures";
import {
  filterPlaylistVideos,
  membershipChanges,
  membershipToast,
  membershipToastKind,
  playlistErrorMessage,
  playlistNameError,
  playlistRuleText,
  playlistSections,
} from "./playlists";

const playlist = (id: number, name: string, builtIn = false): Playlist => ({
  id,
  name,
  builtIn,
  count: 0,
  createdAt: 0,
  updatedAt: 0,
});

describe("playlistNameError", () => {
  const playlists = [playlist(0, "稍后再看", true), playlist(1, "周末")];

  it("rejects an empty or whitespace-only name", () => {
    expect(playlistNameError("   ", playlists)).toBe("请输入片单名称");
  });

  it("counts characters, not UTF-16 units, for the 30-character limit", () => {
    expect(playlistNameError("片".repeat(30), playlists)).toBeNull();
    expect(playlistNameError("片".repeat(31), playlists)).toBe("片单名称最多 30 个字");
  });

  it("rejects a name already used by another playlist regardless of case", () => {
    expect(playlistNameError(" 周末 ", playlists)).toBe("已经有同名片单了，换一个名字");
    expect(playlistNameError("稍后再看", playlists)).toBe("已经有同名片单了，换一个名字");
  });

  it("lets a playlist keep its own name while renaming", () => {
    expect(playlistNameError("周末", playlists, 1)).toBeNull();
  });
});

describe("playlist helpers", () => {
  it("splits the pinned playlist from custom ones in backend order", () => {
    const sections = playlistSections([
      playlist(0, "稍后再看", true),
      playlist(3, "A"),
      playlist(2, "B"),
    ]);
    expect(sections.pinned?.id).toBe(0);
    expect(sections.custom.map((item) => item.name)).toEqual(["A", "B"]);
  });

  it("describes the pinned ordering differently from custom playlists", () => {
    expect(playlistRuleText({ builtIn: true })).toBe("最新加入在前");
    expect(playlistRuleText({ builtIn: false })).toBe("按加入时间倒序");
  });

  it("filters playlist videos by code, title and actor", () => {
    const videos: Video[] = [
      makeVideo({ id: 1, javCode: "ABC-123", title: "深夜列车", actors: ["演员甲"] }),
      makeVideo({ id: 2, javCode: "XYZ-999", title: "清晨", actors: ["演员乙"] }),
    ];
    expect(filterPlaylistVideos(videos, "abc").map((video) => video.id)).toEqual([1]);
    expect(filterPlaylistVideos(videos, "演员乙").map((video) => video.id)).toEqual([2]);
    expect(filterPlaylistVideos(videos, "  ").map((video) => video.id)).toEqual([1, 2]);
  });
});

describe("picker membership changes", () => {
  const playlists = [
    playlist(0, "稍后再看", true),
    playlist(1, "周末"),
    playlist(2, "旅行"),
  ];

  it("turns the checkbox diff into add/remove operations", () => {
    expect(membershipChanges(playlists, [1], [0, 2])).toEqual([
      { playlistId: 0, name: "稍后再看", add: true },
      { playlistId: 1, name: "周末", add: false },
      { playlistId: 2, name: "旅行", add: true },
    ]);
  });

  it("names the affected playlists in the toast", () => {
    expect(membershipToast([{ playlistId: 1, name: "周末", add: true }])).toBe(
      "已加入「周末」",
    );
    expect(membershipToast([{ playlistId: 1, name: "周末", add: false }])).toBe(
      "已从「周末」移出，影片仍保留在收藏库",
    );
    expect(
      membershipToast([
        { playlistId: 0, name: "稍后再看", add: true },
        { playlistId: 1, name: "周末", add: false },
      ]),
    ).toBe("已加入 1 个片单、移出 1 个片单");
    expect(membershipToast([])).toBe("片单未变化");
  });

  it("maps backend duplicate and built-in errors to user-facing messages", () => {
    expect(playlistErrorMessage(new Error("playlist name already exists"))).toBe(
      "已经有同名片单了，换一个名字",
    );
    expect(playlistErrorMessage(new Error("the built-in playlist cannot be changed"))).toBe(
      "稍后再看是置顶片单，不能重命名、删除或手动加入",
    );
    expect(membershipToastKind("已从「周末」移出，影片仍保留在收藏库")).toBe("info");
    expect(membershipToastKind("已加入「周末」")).toBe("success");
  });
});
