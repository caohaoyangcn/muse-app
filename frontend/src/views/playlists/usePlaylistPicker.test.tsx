import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { configureClient, type MuseClient } from "../../services/client";
import type { Playlist } from "../../types";
import { usePlaylistPicker } from "./usePlaylists";

let latest: ReturnType<typeof usePlaylistPicker> | null = null;
let root: Root | null = null;
let host: HTMLElement | null = null;

function state(): ReturnType<typeof usePlaylistPicker> {
  if (!latest) throw new Error("the picker has not rendered yet");
  return latest;
}

function playlist(id: number, name: string, builtIn = false): Playlist {
  return { id, name, builtIn, count: 0, createdAt: 0, updatedAt: 0 };
}

function Probe({ videoId, playlists }: { videoId: number; playlists: Playlist[] }) {
  latest = usePlaylistPicker(videoId, playlists);
  return null;
}

async function mount(
  playlists: Playlist[],
  membership: number[],
  overrides: Partial<MuseClient> = {},
): Promise<void> {
  configureClient({
    playlistsForVideo: async () => membership,
    createPlaylist: async () => {
      throw new Error("unexpected createPlaylist");
    },
    setPlaylistMembership: async () => undefined,
    ...overrides,
  } as unknown as MuseClient);
  host = document.createElement("div");
  document.body.appendChild(host);
  root = createRoot(host);
  await act(async () => {
    root?.render(<Probe playlists={playlists} videoId={7} />);
  });
  await act(async () => {});
}

async function submitNew(name: string): Promise<boolean> {
  act(() => {
    state().startCreate();
    state().updateNewName(name);
  });
  let ok = false;
  await act(async () => {
    ok = await state().create();
  });
  return ok;
}

async function confirm(): Promise<string | null> {
  let message: string | null = null;
  await act(async () => {
    message = await state().confirm();
  });
  return message;
}

beforeAll(() => {
  (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
});

afterAll(() => {
  delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
});

afterEach(async () => {
  latest = null;
  await act(async () => {
    root?.unmount();
  });
  root = null;
  host?.remove();
  host = null;
});

describe("usePlaylistPicker", () => {
  it("弹窗内新建的片单会立即勾选，并在完成时把影片加入它", async () => {
    const createPlaylist = vi.fn(async (name: string) => playlist(9, name));
    const setPlaylistMembership = vi.fn(async () => undefined);
    await mount([playlist(0, "稍后再看", true), playlist(1, "周末")], [], {
      createPlaylist,
      setPlaylistMembership,
    });

    expect(await submitNew("旅行")).toBe(true);
    expect(createPlaylist).toHaveBeenCalledWith("旅行");
    expect(state().selected?.has(9)).toBe(true);
    expect(state().ordered.map((item) => item.name)).toEqual(["稍后再看", "周末", "旅行"]);

    expect(await confirm()).toBe("已加入「旅行」");
    expect(setPlaylistMembership).toHaveBeenCalledWith(9, [7], true);
  });

  it("同名片单在弹窗内就被拦下，不请求后端", async () => {
    const createPlaylist = vi.fn(async () => playlist(9, "周末"));
    await mount([playlist(0, "稍后再看", true), playlist(1, "周末")], [], { createPlaylist });

    expect(await submitNew("  周末 ")).toBe(false);
    expect(state().createError).toBe("已经有同名片单了，换一个名字");
    expect(createPlaylist).not.toHaveBeenCalled();
  });

  it("后端拒绝重名时也显示同一条错误", async () => {
    const createPlaylist = vi.fn(async () => {
      throw new Error("playlist name already exists");
    });
    await mount([playlist(0, "稍后再看", true)], [], { createPlaylist });

    expect(await submitNew("旅行")).toBe(false);
    expect(state().createError).toBe("已经有同名片单了，换一个名字");
    expect(state().creating).toBe(true);
  });

  it("新建后取消勾选再完成，仍提示片单已新建且不写关联", async () => {
    const setPlaylistMembership = vi.fn(async () => undefined);
    await mount([playlist(0, "稍后再看", true)], [], {
      createPlaylist: async (name: string) => playlist(9, name),
      setPlaylistMembership,
    });

    expect(await submitNew("旅行")).toBe(true);
    act(() => state().toggle(9));

    expect(await confirm()).toBe("已新建片单「旅行」");
    expect(setPlaylistMembership).not.toHaveBeenCalled();
  });

  it("确认时把勾选差异换算成加入或移出", async () => {
    const setPlaylistMembership = vi.fn(async () => undefined);
    await mount([playlist(0, "稍后再看", true), playlist(1, "周末")], [1], {
      setPlaylistMembership,
    });

    act(() => {
      state().toggle(1);
      state().toggle(0);
    });

    expect(await confirm()).toBe("已加入 1 个片单、移出 1 个片单");
    expect(setPlaylistMembership).toHaveBeenCalledWith(0, [7], true);
    expect(setPlaylistMembership).toHaveBeenCalledWith(1, [7], false);
  });
});
