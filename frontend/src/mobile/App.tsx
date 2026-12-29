import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import type { Video } from "../types";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { NO_FILTERS, type LibraryFilters } from "../utils/libraryFilter";
import { membershipToastKind } from "../utils/playlists";
import ErrorBoundary from "../ui/error-boundary";
import { Drawer, DrawerHeader, DrawerRow, DrawerSection } from "../ui/drawer";
import { IconButton } from "../ui/astryx";
import { Icon, type MuseIconName } from "../ui/icon";
import { Input } from "../ui/input";
import { invalidate } from "../services/live";
import { client, ApiError, markVideoOpened, webdavEntries } from "../services/web";
import { ActorFilmsView } from "./components/ActorFilmsView";
import { ActorIndexView } from "./components/ActorIndexView";
import { DuplicateView } from "./components/DuplicateView";
import { EditInfoSheet } from "./components/EditInfoSheet";
import { ExternalPlayerSheet } from "./components/ExternalPlayerSheet";
import { HighlightsGalleryView } from "./components/HighlightsGalleryView";
import { LibraryView } from "./components/LibraryView";
import { PlaylistDetailView } from "./components/PlaylistDetailView";
import { PlaylistPickerSheet } from "./components/PlaylistSheets";
import { PlaylistsView } from "./components/PlaylistsView";
import { TaskCenterView } from "./components/TaskCenterView";
import { TrashView } from "./components/TrashView";
import { ConfirmSheet } from "../ui/sheet";
import { ToastStack, type ToastItem } from "../ui/toast";
import { type VideoMenuActions } from "./videoMenu";
import { VideoDetailView } from "./components/VideoDetailView";
import { usePlaylistIndex } from "../views/playlists/usePlaylists";
import {
  copyText,
  externalPlaybackLinks,
  isIOSDevice,
  loadPreferredPlayer,
  playerByID,
  savePreferredPlayer,
  type ExternalPlayerID,
  type SubtitleFormat,
} from "./externalPlayers";
import { parseRoute, routeHref, type Route, type Tab } from "./router";
import { newScrollKey, rememberScroll, restoreScroll } from "./scrollMemory";
import { videoName } from "./videoDisplay";
import type { HighlightKindFilter } from "../views/highlights/useHighlightGallery";
import { EMPTY_TASK_FILTERS, type TaskCenterFilters } from "../utils/taskCenter";

/** The browser-history payload each entry carries. */
type NavState = { museDepth: number; museModal?: boolean; museKey?: string };

function navState(): NavState {
  const raw = window.history.state as {
    museDepth?: unknown;
    museModal?: unknown;
    museKey?: unknown;
  } | null;
  return {
    museDepth: typeof raw?.museDepth === "number" ? raw.museDepth : 0,
    museModal: raw?.museModal === true,
    museKey: typeof raw?.museKey === "string" ? raw.museKey : undefined,
  };
}

function currentHref(): string {
  return window.location.pathname + window.location.search;
}

/**
 * The sections the drawer offers. The split mirrors the desktop sidebar
 * (browse above, tools below), so the two shells name and order the same
 * destinations even though one is a column and the other a panel.
 */
const NAV_ITEMS: {
  tab: Tab;
  label: string;
  icon: MuseIconName;
  section: "browse" | "tools";
}[] = [
  { tab: "library", label: "全部收藏", icon: "star", section: "browse" },
  { tab: "playlists", label: "片单", icon: "list", section: "browse" },
  { tab: "highlights", label: "精彩时刻", icon: "sparkles", section: "browse" },
  { tab: "actors", label: "演员", icon: "users", section: "browse" },
  { tab: "scrape", label: "任务", icon: "list-checks", section: "tools" },
  { tab: "duplicates", label: "查重", icon: "duplicate", section: "tools" },
  { tab: "trash", label: "归档与回收站", icon: "archive", section: "tools" },
];

const BROWSE_ITEMS = NAV_ITEMS.filter((item) => item.section === "browse");
const TOOL_ITEMS = NAV_ITEMS.filter((item) => item.section === "tools");

/**
 * The mobile shell. A slide-out drawer replaces the desktop's fixed sidebar
 * (library / actor index / scrape board / duplicates / trash); video detail and
 * actor film lists are pushed screens with a visible back arrow.
 *
 * The drawer is summoned from the header rather than pinned to the bottom: the
 * tab bar cost a permanent strip of a phone screen for five destinations that
 * are switched far less often than the list is scrolled. Opening the drawer is
 * also a history entry, so the back gesture closes it instead of leaving the
 * app — the same rule the sheets follow.
 *
 * Navigation is owned by the browser's own history rather than an in-memory
 * stack: every push writes the destination to the address bar, so the browser
 * back and forward buttons, the Android back gesture and the header arrow all
 * unwind the same list. A pushed screen's parent is simply the entry the user
 * came from, which also makes 收藏 → 详情 → 演员 → 详情 in four back steps.
 */
export default function App() {
  const [route, setRoute] = useState<Route>(() =>
    parseRoute(window.location.pathname, window.location.search),
  );
  const [keyword, setKeyword] = useState("");
  const [search, setSearch] = useState("");
  // The library's conditions live in the shell so opening a video and coming
  // back does not silently clear them. The sheet itself is an overlay too, so
  // the back gesture closes it instead of leaving the screen.
  const [filters, setFilters] = useState<LibraryFilters>(NO_FILTERS);
  const [filterOpen, setFilterOpen] = useState(false);
  const [highlightFilters, setHighlightFilters] = useState<LibraryFilters>(NO_FILTERS);
  const [highlightFilterOpen, setHighlightFilterOpen] = useState(false);
  const [highlightKind, setHighlightKind] = useState<HighlightKindFilter>("all");
  const [taskFilters, setTaskFilters] = useState<TaskCenterFilters>(EMPTY_TASK_FILTERS);
  const [taskFilterOpen, setTaskFilterOpen] = useState(false);
  // The slide-out drawer is an overlay like the sheets: open while the user is
  // choosing a section, closed by a tap outside, Escape, or the back gesture.
  const [drawerOpen, setDrawerOpen] = useState(false);
  // The drawer's counters are refreshed every time it opens, instead of keeping
  // a second copy of the list synchronized for the whole session.
  const drawerQuery = useLiveQuery(() => client.listVideos(), "mobile:drawer-counts", {
    enabled: drawerOpen,
  });
  const drawerTotal = drawerQuery.data?.length;
  // Same local favorites the /dav tree exposes: used to attach the preferred
  // generated subtitle to a one-click Infuse launch. Newer records carry the
  // styled bilingual .ass; older ones only have the Chinese .srt fallback.
  const webdavQuery = useLiveQuery(() => webdavEntries(), "mobile:webdav-entries");
  const subtitleFormats = useMemo(() => {
    const formats = new Map<number, SubtitleFormat>();
    for (const entry of webdavQuery.data ?? []) {
      if (entry.hasAss) formats.set(entry.id, "ass");
      else if (entry.hasZh) formats.set(entry.id, "srt");
    }
    return formats;
  }, [webdavQuery.data]);
  const playlistIndex = usePlaylistIndex();

  const [playerVideo, setPlayerVideo] = useState<Video | null>(null);
  const [playerNotice, setPlayerNotice] = useState<string | undefined>();
  const [preferredPlayer, setPreferredPlayer] = useState<ExternalPlayerID | null>(() => loadPreferredPlayer());
  const [menuVideo, setMenuVideo] = useState<Video | null>(null);
  const [editVideo, setEditVideo] = useState<Video | null>(null);
  const [pickerVideo, setPickerVideo] = useState<Video | null>(null);
  const [removeTarget, setRemoveTarget] = useState<Video | null>(null);
  const [busy, setBusy] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const toastSeq = useRef(0);
  const launchTimer = useRef<number | null>(null);
  // The history entry currently on screen. Scroll offsets are filed under this
  // key when the entry is left and replayed when it is entered again.
  const currentKey = useRef("");

  const toast = useCallback((message: string, tone: ToastItem["kind"] = "info") => {
    const id = ++toastSeq.current;
    setToasts((prev) => [...prev, { id, message, kind: tone }]);
    // Native error toasts stay until their own close control dismisses them.
    if (tone !== "error") {
      setTimeout(() => setToasts((prev) => prev.filter((t) => t.id !== id)), 2600);
    }
  }, []);

  // Debounce the search box (matching the desktop's 300ms behaviour).
  useEffect(() => {
    const t = setTimeout(() => setKeyword(search.trim()), 300);
    return () => clearTimeout(t);
  }, [search]);

  const activeTab: Tab =
    route.kind === "tab" ? route.tab : route.kind === "playlist" ? "playlists" : "library";
  // The header box searches the library, so it only makes sense while the
  // library list is on screen. The actor views carry their own keyword box, and
  // leaving the library search visible there would present a second, inert
  // field right above it.
  const showSearch =
    route.kind === "tab" && (route.tab === "library" || route.tab === "highlights");

  /** Writes a route to the address bar and the UI in one step. */
  const navigate = useCallback((next: Route, options?: { replace?: boolean }) => {
    const state = navState();
    // File the leaving screen's offsets before its pane is unmounted.
    rememberScroll(state.museKey);

    const href = routeHref(next);
    if (href === currentHref()) {
      // Re-selecting the active tab needs no entry.
      const key = state.museKey ?? newScrollKey();
      window.history.replaceState({ museDepth: state.museDepth, museKey: key }, "", href);
      currentKey.current = key;
    } else if (state.museModal) {
      // A sheet is an entry on top of the URL it was opened from. The
      // destination takes its place, but still counts as one screen above that
      // URL, so back returns to the URL the sheet was opened from. It is a new
      // screen, so it starts with its own (empty) scroll memory.
      const key = newScrollKey();
      window.history.replaceState({ museDepth: state.museDepth + 1, museKey: key }, "", href);
      currentKey.current = key;
    } else if (options?.replace) {
      const key = newScrollKey();
      window.history.replaceState({ museDepth: state.museDepth, museKey: key }, "", href);
      currentKey.current = key;
    } else {
      const key = newScrollKey();
      window.history.pushState({ museDepth: state.museDepth + 1, museKey: key }, "", href);
      currentKey.current = key;
    }
    setRoute(next);
  }, []);

  /**
   * Back from a pushed screen. The browser history is the source of truth; a
   * deep link (or a refresh) has no in-app parent entry, so the screen's
   * natural root replaces it instead of sending the user out of the app.
   */
  const goBack = useCallback(
    (fallback: Route) => {
      rememberScroll(currentKey.current);
      if (navState().museDepth > 0) {
        window.history.back();
      } else {
        navigate(fallback, { replace: true });
      }
    },
    [navigate],
  );

  // Normalise an unknown or non-canonical deep link once, without adding an
  // entry. The route itself is already parsed by the state initialiser.
  useEffect(() => {
    // The shell owns scroll restoration: the browser only knows the document's
    // scroll, while every screen scrolls inside its own pane.
    if ("scrollRestoration" in window.history) {
      window.history.scrollRestoration = "manual";
    }

    const initial = parseRoute(window.location.pathname, window.location.search);
    const href = routeHref(initial);
    const state = navState();
    const key = state.museKey ?? newScrollKey();
    currentKey.current = key;
    // Always replace the initial entry: this canonicalises the URL, gives the
    // entry its scroll key, and drops a stale sheet marker left by a reload.
    window.history.replaceState({ museDepth: state.museDepth, museKey: key }, "", href);
    setRoute(initial);
  }, []);

  // Replay the entering entry's scroll offsets. A pushed screen has a fresh key
  // (nothing to restore); back/forward find the offsets filed when the entry was
  // left. restoreScroll keeps retrying while the screen fetches its rows.
  useEffect(() => restoreScroll(currentKey.current), [route]);

  // Browser/gesture back and forward: the URL is the destination, so parse it
  // and repaint. Open sheets belong to the entry being left, not the one being
  // entered.
  useEffect(() => {
    const onPop = (event: PopStateEvent) => {
      // The old screen is still mounted at this point, so its scroll offsets can
      // be filed before React swaps the pane out.
      rememberScroll(currentKey.current);

      const state = event.state as Partial<NavState> | null;
      const key = typeof state?.museKey === "string" ? state.museKey : newScrollKey();
      currentKey.current = key;
      if (typeof state?.museKey !== "string") {
        // An entry created outside the shell (or by an older build) still needs
        // a key so it can be remembered when the user leaves it again.
        window.history.replaceState(
          { museDepth: state?.museDepth ?? 0, museKey: key },
          "",
          currentHref(),
        );
      }

      setRoute(parseRoute(window.location.pathname, window.location.search));
      setMenuVideo(null);
      setEditVideo(null);
      setPickerVideo(null);
      setRemoveTarget(null);
      setPlayerVideo(null);
      setPlayerNotice(undefined);
      setDrawerOpen(false);
      setFilterOpen(false);
      setHighlightFilterOpen(false);
      setTaskFilterOpen(false);

      if (state?.museModal) {
        // Forward can land on a sheet entry, but the sheet's data is gone.
        // Collapse the entry so it does not become a dead step.
        window.history.replaceState(
          { museDepth: state.museDepth ?? 0, museKey: key },
          "",
          currentHref(),
        );
      }
    };
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  // Sheets and the drawer are history entries too, so Android's back gesture
  // closes the surface before it leaves the screen — matching native
  // navigation. They share the screen's scroll key: closing a surface must not
  // disturb the pane underneath.
  const overlayOpen =
    playerVideo !== null ||
    editVideo !== null ||
    menuVideo !== null ||
    pickerVideo !== null ||
    removeTarget !== null ||
    drawerOpen ||
    filterOpen ||
    highlightFilterOpen ||
    taskFilterOpen;
  useEffect(() => {
    const state = navState();
    if (overlayOpen && !state.museModal) {
      window.history.pushState(
        { museDepth: state.museDepth, museModal: true, museKey: state.museKey },
        "",
        currentHref(),
      );
    } else if (!overlayOpen && state.museModal) {
      window.history.back();
    }
  }, [overlayOpen]);

  const cancelPendingLaunch = useCallback(() => {
    if (launchTimer.current != null) {
      window.clearTimeout(launchTimer.current);
      launchTimer.current = null;
    }
  }, []);

  // iOS offers no API that enumerates installed apps. A hidden/pagehide signal
  // is the best available evidence that Safari handed control to the player.
  useEffect(() => {
    const launched = () => cancelPendingLaunch();
    const onVisibility = () => {
      if (document.visibilityState === "hidden") launched();
    };
    document.addEventListener("visibilitychange", onVisibility);
    window.addEventListener("pagehide", launched);
    window.addEventListener("blur", launched);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      window.removeEventListener("pagehide", launched);
      window.removeEventListener("blur", launched);
      cancelPendingLaunch();
    };
  }, [cancelPendingLaunch]);

  // Returning from an external player (or another app) is when the playback
  // just recorded becomes visible to the list: re-read then, the same way a
  // local write does, so 最近播放 and its date groups are current.
  useEffect(() => {
    const onVisible = () => {
      if (document.visibilityState === "visible") invalidate();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => document.removeEventListener("visibilitychange", onVisible);
  }, []);

  const launchPlayer = useCallback(
    (video: Video, playerID: ExternalPlayerID) => {
      savePreferredPlayer(playerID);
      setPreferredPlayer(playerID);
      cancelPendingLaunch();

      if (!isIOSDevice()) {
        setPlayerNotice("当前设备不执行 iOS 播放器跳转，可复制播放地址到已安装的播放器中打开。");
        setPlayerVideo(video);
        return;
      }

      markVideoOpened(video.id);

      const links = externalPlaybackLinks(video, subtitleFormats.get(video.id) ?? false);
      const uri = playerByID(playerID).buildURL(video, links);
      launchTimer.current = window.setTimeout(() => {
        launchTimer.current = null;
        if (document.visibilityState === "hidden") return;
        setPlayerNotice("未确认播放器已打开。可重试、切换播放器，或复制地址后手动打开。");
        setPlayerVideo(video);
      }, 2000);

      try {
        window.location.href = uri;
      } catch {
        cancelPendingLaunch();
        setPlayerNotice("无法启动播放器。请确认客户端已安装，或复制播放地址后手动打开。");
        setPlayerVideo(video);
      }
    },
    [cancelPendingLaunch, subtitleFormats],
  );

  const requestPlay = useCallback(
    (video: Video) => {
      setPlayerNotice(undefined);
      // Remote playback belongs to OpenList. Open its file page instead of
      // handing a Muse stream URL to a native player.
      if (video.sourceId > 0) {
        const url = video.cloudUrl;
        if (!url) {
          toast("没有可用的 OpenList 地址", "error");
          return;
        }
        markVideoOpened(video.id);
        window.location.href = url;
        return;
      }
      if (!isIOSDevice()) {
        setPlayerNotice("当前仅支持 iPhone/iPad 自动跳转外部播放器，可复制播放地址后手动打开。");
        setPlayerVideo(video);
        return;
      }
      if (!preferredPlayer) {
        setPlayerVideo(video);
        return;
      }
      launchPlayer(video, preferredPlayer);
    },
    [launchPlayer, preferredPlayer, toast],
  );

  const choosePlayer = useCallback(
    (playerID: ExternalPlayerID) => {
      if (!playerVideo) return;
      const video = playerVideo;
      setPlayerVideo(null);
      setPlayerNotice(undefined);
      launchPlayer(video, playerID);
    },
    [launchPlayer, playerVideo],
  );

  const copyPlaybackURL = useCallback(async () => {
    if (!playerVideo) return;
    const copied = await copyText(
      playerVideo.sourceId > 0 && playerVideo.cloudUrl
        ? playerVideo.cloudUrl
        : externalPlaybackLinks(playerVideo, subtitleFormats.get(playerVideo.id) ?? false).videoURL,
    );
    toast(copied ? "已复制播放地址" : "复制失败，请手动复制", copied ? "info" : "error");
  }, [playerVideo, subtitleFormats, toast]);

  const openVideo = useCallback(
    (video: Video) => navigate({ kind: "detail", videoId: video.id }),
    [navigate],
  );
  const openTask = useCallback(
    (taskId: number) => navigate({ kind: "task", taskId }),
    [navigate],
  );
  const openActor = useCallback(
    (name: string) => navigate({ kind: "actor", name }),
    [navigate],
  );

  const confirmRemove = useCallback(async () => {
    if (!removeTarget) return;
    const removedID = removeTarget.id;
    // Close the sheet and drop the target from every screen that could still
    // show it. Done on failure too: the backend answers "already gone" as
    // success, so a failure means the list on screen is out of date and would
    // otherwise keep offering a removal that cannot succeed.
    const forget = () => {
      setRemoveTarget(null);
      setMenuVideo(null);
      setPlayerVideo((cur) => (cur && cur.id === removedID ? null : cur));
      setEditVideo((cur) => (cur && cur.id === removedID ? null : cur));
      invalidate();
    };
    setBusy(true);
    try {
      await client.removeVideo(removedID);
      toast(`已将「${videoName(removeTarget)}」移入回收站`);
      forget();
    } catch (e) {
      forget();
      toast(e instanceof ApiError ? e.message : "移入回收站失败", "error");
    } finally {
      setBusy(false);
    }
  }, [removeTarget, toast]);

  const like = useCallback(
    async (target: Video) => {
      try {
        const next = await client.likeVideo(target.id);
        toast(`已点赞「${videoName(next)}」♥ ${next.likeCount}`);
        invalidate();
        return next;
      } catch (e) {
        toast(e instanceof ApiError ? e.message : "点赞失败", "error");
        return null;
      }
    },
    [toast],
  );

  const toggleWatchLater = useCallback(
    async (video: Video) => {
      const next = !(video.watchLaterAt > 0);
      try {
        await client.setVideoWatchLater(video.id, next);
        toast(
          next
            ? "已加入稍后再看（置顶片单）"
            : "已移出稍后再看，影片仍保留在收藏库",
          next ? "success" : "info",
        );
        invalidate();
      } catch (e) {
        toast(e instanceof ApiError ? e.message : "更新稍后再看失败", "error");
      }
    },
    [toast],
  );

  // The card overflow menu. MoreMenu lives on each card, so the shell only
  // tracks which one is open: that keeps the Android back gesture closing the
  // sheet through the same history entry as the other overlays.
  const menuActions: VideoMenuActions = {
    onPlay: (video) => {
      setMenuVideo(null);
      requestPlay(video);
    },
    onChoosePlayer: (video) => {
      setMenuVideo(null);
      setPlayerNotice(undefined);
      setPlayerVideo(video);
    },
    onDetails: (video) => {
      setMenuVideo(null);
      openVideo(video);
    },
    onToggleWatchLater: (video) => {
      setMenuVideo(null);
      void toggleWatchLater(video);
    },
    onAddToPlaylist: (video) => {
      setMenuVideo(null);
      setPickerVideo(video);
    },
    onLike: (video) => {
      setMenuVideo(null);
      void like(video);
    },
    onEdit: (video) => {
      setMenuVideo(null);
      setEditVideo(video);
    },
    onRemove: (video) => {
      setMenuVideo(null);
      setRemoveTarget(video);
    },
  };

  const handleMenuOpenChange = useCallback((video: Video, open: boolean) => {
    setMenuVideo((current) => {
      if (open) return video;
      return current?.id === video.id ? null : current;
    });
  }, []);

  // The drawer switches the base content. Closing it first keeps the history
  // honest: the drawer's entry is the one navigate() replaces with the
  // destination, so back from the new section returns to the section the drawer
  // was opened from, not to the drawer itself.
  const selectTab = useCallback(
    (next: Tab) => {
      setDrawerOpen(false);
      setFilterOpen(false);
      setHighlightFilterOpen(false);
      setTaskFilterOpen(false);
      setPickerVideo(null);
      setKeyword("");
      setSearch("");
      navigate({ kind: "tab", tab: next });
    },
    [navigate],
  );

  // Reset the content boundary whenever the routed screen changes, so a broken
  // screen never traps the user: switching tabs or going back recovers.
  const contentKey =
    route.kind === "detail"
      ? `detail:${route.videoId}`
      : route.kind === "playlist"
        ? `playlist:${route.playlistId}:${playlistIndex.playlists.length}`
        : route.kind === "actor"
          ? `actor:${route.name}`
          : route.kind === "task"
            ? `task:${route.taskId}`
            : `tab:${activeTab}`;

  return (
    <div className="flex h-[100dvh] flex-col pb-[var(--safe-bottom)] pt-[var(--safe-top)]">
      {/* Header. The drawer trigger takes the logo's slot: the mark moved into
          the drawer header, so the search keeps the width it had while the
          navigation becomes a summonable panel instead of a permanent strip. */}
      <header className="flex items-center gap-3 border-b border-[var(--border)] bg-[var(--panel)] px-4 py-3">
        <IconButton
          className="size-9 shrink-0 rounded-full text-[var(--muted)]"
          icon={<Icon name="menu" className="size-5" />}
          label="打开导航"
          onClick={() => setDrawerOpen(true)}
          size="sm"
          tooltip="打开导航"
          variant="ghost"
        />
        <span className="shrink-0 font-semibold">Muse Video</span>
        {showSearch ? (
          <div className="relative ml-auto min-w-0 flex-1">
            <Input
              aria-label="搜索"
              hasClear
              onChange={(e) => setSearch(e.target.value)}
              placeholder={activeTab === "highlights" ? "搜索精彩时刻" : "搜索"}
              type="search"
              value={search}
            />
          </div>
        ) : null}
      </header>

      {/* Body: the routed screen wins over the active tab. Wrapped so a broken
          screen degrades to a retry card instead of blanking the whole app. */}
      <ErrorBoundary scope="当前页面" resetKey={contentKey} variant="region">
      {route.kind === "detail" ? (
        <VideoDetailView
          key={route.videoId}
          onAddToPlaylist={setPickerVideo}
          onBack={() => goBack({ kind: "tab", tab: "library" })}
          onChoosePlayer={(v) => {
            setPlayerNotice(undefined);
            setPlayerVideo(v);
          }}
          onEdit={setEditVideo}
          onOpenVideo={openVideo}
          onPlay={requestPlay}
          onToggleWatchLater={toggleWatchLater}
          onSelectActor={openActor}
          videoId={route.videoId}
        />
      ) : route.kind === "playlist" ? (
        <PlaylistDetailView
          indexError={playlistIndex.error}
          indexLoading={playlistIndex.loading}
          key={route.playlistId}
          onAddToPlaylist={setPickerVideo}
          onBack={() => goBack({ kind: "tab", tab: "playlists" })}
          onGoLibrary={() => selectTab("library")}
          onNotify={(message, tone) => toast(message, tone)}
          onOpenVideo={openVideo}
          playlistId={route.playlistId}
          playlists={playlistIndex.playlists}
        />
      ) : route.kind === "actor" ? (
        <ActorFilmsView
          key={route.name}
          name={route.name}
          actions={menuActions}
          onBack={() => goBack({ kind: "tab", tab: "actors" })}
          onMenuOpenChange={handleMenuOpenChange}
          onOpenVideo={openVideo}
          openMenuId={menuVideo?.id ?? null}
        />
      ) : route.kind === "task" ? (
        <TaskCenterView
          filters={taskFilters}
          filterOpen={taskFilterOpen}
          onCloseTask={() => goBack({ kind: "tab", tab: "scrape" })}
          onFiltersChange={setTaskFilters}
          onFilterOpenChange={setTaskFilterOpen}
          onOpenLibrary={() => selectTab("library")}
          onNotify={(message, kind) => toast(message, kind)}
          onOpenTask={openTask}
          onOpenVideo={openVideo}
          selectedTaskId={route.taskId}
        />
      ) : activeTab === "library" ? (
        <LibraryView
          filterOpen={filterOpen}
          filters={filters}
          keyword={keyword}
          actions={menuActions}
          onFilterOpenChange={setFilterOpen}
          onFiltersChange={setFilters}
          onMenuOpenChange={handleMenuOpenChange}
          onOpenLibrary={() => selectTab("library")}
          onOpenVideo={openVideo}
          openMenuId={menuVideo?.id ?? null}
        />
      ) : activeTab === "playlists" ? (
        <PlaylistsView
          error={playlistIndex.error}
          loading={playlistIndex.loading}
          onNotify={(message, tone) => toast(message, tone)}
          onOpenPlaylist={(playlistId) => navigate({ kind: "playlist", playlistId })}
          playlists={playlistIndex.playlists}
          reload={playlistIndex.reload}
        />
      ) : activeTab === "highlights" ? (
        <HighlightsGalleryView
          filterOpen={highlightFilterOpen}
          filters={highlightFilters}
          keyword={keyword}
          kind={highlightKind}
          onFilterOpenChange={setHighlightFilterOpen}
          onFiltersChange={setHighlightFilters}
          onKindChange={setHighlightKind}
          onOpenVideo={openVideo}
          onPlay={requestPlay}
        />
      ) : activeTab === "actors" ? (
        <ActorIndexView onSelect={openActor} />
      ) : activeTab === "duplicates" ? (
        <DuplicateView
          onOpenVideo={openVideo}
          onToast={toast}
        />
      ) : activeTab === "trash" ? (
        <TrashView onToast={toast} />
      ) : (
        <TaskCenterView
          filters={taskFilters}
          filterOpen={taskFilterOpen}
          onCloseTask={() => undefined}
          onFiltersChange={setTaskFilters}
          onFilterOpenChange={setTaskFilterOpen}
          onOpenLibrary={() => selectTab("library")}
          onNotify={(message, kind) => toast(message, kind)}
          onOpenTask={openTask}
          onOpenVideo={openVideo}
          selectedTaskId={null}
        />
      )}
      </ErrorBoundary>

      {/* Slide-out navigation. The five destinations live in a drawer rather
          than a bottom tab strip, so the list keeps the full height of the
          screen. Opening it is a history entry, so the back gesture closes the
          drawer instead of leaving the app. */}
      <Drawer
        className="pb-[var(--safe-bottom)] pt-[var(--safe-top)]"
        onClose={() => setDrawerOpen(false)}
        open={drawerOpen}
        title="导航"
      >
        <DrawerHeader
          className="border-b border-[var(--border)] px-4 py-3"
          onOpenChange={() => setDrawerOpen(false)}
          startContent={
            /* 与桌面顶栏同一个字标：26 的 accent 方块 + M。原先这里指向
               /assets/muse-logo.png，那个文件从来不存在，抽屉的头一直是裂图。 */
            <span className="grid size-9 shrink-0 place-items-center rounded-[10px] bg-[var(--accent)] text-[15px] font-semibold leading-none text-white">
              M
            </span>
          }
          subtitle="局域网收藏"
          title="Muse Video"
        />

        <nav aria-label="主导航" className="scroll-area min-h-0 flex-1 px-2 py-1.5">
          <DrawerSection>浏览</DrawerSection>
          {BROWSE_ITEMS.map((item) => (
            <DrawerRow
              active={activeTab === item.tab}
              hint={
                item.tab === "library"
                  ? drawerTotal
                  : item.tab === "playlists"
                    ? playlistIndex.playlists.length
                    : undefined
              }
              icon={<Icon name={item.icon} />}
              key={item.tab}
              label={item.label}
              onClick={() => selectTab(item.tab)}
            />
          ))}
          <DrawerSection className="pt-4">工具</DrawerSection>
          {TOOL_ITEMS.map((item) => (
            <DrawerRow
              active={activeTab === item.tab}
              icon={<Icon name={item.icon} />}
              key={item.tab}
              label={item.label}
              onClick={() => selectTab(item.tab)}
            />
          ))}
        </nav>

        <div className="border-t border-[var(--border)] px-4 py-3 text-[11px] leading-relaxed text-[var(--muted)]">
          片单与稍后再看已合并；添加收藏与刮削仍在桌面端完成。
        </div>
      </Drawer>

      {/* Overlays */}

      {editVideo ? (
        <EditInfoSheet
          busy={busy}
          onClose={() => setEditVideo(null)}
          onSave={async (title, notes) => {
            setBusy(true);
            try {
              await client.updateVideoInfo(editVideo.id, title, notes);
              invalidate();
              setEditVideo(null);
              toast("已保存");
            } catch (e) {
              toast(e instanceof ApiError ? e.message : "保存失败", "error");
            } finally {
              setBusy(false);
            }
          }}
          open
          video={editVideo}
        />
      ) : null}

      <ConfirmSheet
        busy={busy}
        confirmLabel="移入回收站"
        danger
        message="源视频文件不会被删除；移入后可在回收站恢复。"
        onClose={() => setRemoveTarget(null)}
        onConfirm={() => void confirmRemove()}
        open={removeTarget !== null}
        title={`移入回收站「${removeTarget ? videoName(removeTarget) : ""}」？`}
      />

      {pickerVideo ? (
        <PlaylistPickerSheet
          onClose={() => setPickerVideo(null)}
          onDone={(message) => {
            setPickerVideo(null);
            toast(message, membershipToastKind(message));
          }}
          playlists={playlistIndex.playlists}
          video={pickerVideo}
        />
      ) : null}

      {playerVideo ? (
        <ExternalPlayerSheet
          notice={playerNotice}
          onChoose={choosePlayer}
          onClose={() => {
            setPlayerVideo(null);
            setPlayerNotice(undefined);
          }}
          onCopy={() => void copyPlaybackURL()}
          open
          preferred={preferredPlayer}
          video={playerVideo}
        />
      ) : null}

      <ToastStack
        onDismiss={(id) => setToasts((prev) => prev.filter((toast) => toast.id !== id))}
        placement="bottom"
        toasts={toasts}
      />
    </div>
  );
}
