import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { EventsOn, OnFileDrop, OnFileDropOff } from "../../wailsjs/runtime";
import ActorFilmsView from "../components/ActorFilmsView";
import AddSourceDialog from "../components/AddSourceDialog";
import CloudBrowserDialog from "../components/CloudBrowserDialog";
import ActorIndexView from "../components/ActorIndexView";
import CollectionPanel from "../components/CollectionPanel";
import type { CollectionItem } from "../components/CollectionCard";
import ConfirmDialog from "../components/ConfirmDialog";
import ContextMenu, { type MenuAction } from "../components/ContextMenu";
import DropOverlay from "../components/DropOverlay";
import DuplicateView from "../components/DuplicateView";
import EditVideoDialog from "../components/EditVideoDialog";
import PlaylistsView from "../components/PlaylistsView";
import { AddToPlaylistDialog } from "../components/PlaylistDialogs";
import { EmptyState, Spinner } from "../ui/astryx";
import ErrorBoundary from "../ui/error-boundary";
import FilterDialog from "../components/FilterDialog";
import HighlightsGalleryView from "../components/HighlightsGalleryView";
import LibraryToolbar from "../components/LibraryToolbar";
import RandomPickDialog from "../components/RandomPickDialog";
import Sidebar from "../components/Sidebar";
import TabContextMenu, { type TabMenuAction } from "../components/TabContextMenu";
import TopBar from "../components/TopBar";
import TaskBoard from "../components/TaskBoard";
import TrashView from "../components/TrashView";
import { ToastStack, type ToastItem } from "../ui/toast";
import { ReportBanner, type Notice, type ReportItem } from "../ui/report";
import VideoGrid from "../components/VideoGrid";
import VideoList from "../components/VideoList";
import VideoDetailPanel, { type DetailAction } from "../components/VideoDetailPanel";
import RecentlyPlayedView from "../components/RecentlyPlayedView";
import WorkspaceTabs, {
  VerticalWorkspaceTabs,
  type WorkspaceStripEntry,
  type WorkspaceTabItem,
} from "../components/WorkspaceTabs";
import { client, addVideos, addWatchDir, copyPath, getHiddenTags, listCloudConnections, openContainingFolder, openCloudPage, openVideo, pickVideoFiles, pickWatchDir, refreshStatus, refreshVolumes, setHiddenTags as saveHiddenTags } from "../services/desktop";
import { invalidate } from "../services/live";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { cn } from "../lib/utils";
import type {
  AddVideoResult,
  SortDir,
  SortKey,
  Video,
  ViewFilter,
  ViewMode,
  WorkspaceTab,
  WorkspaceTabsOrientation,
} from "../types";
import type { HighlightKindFilter } from "../views/highlights/useHighlightGallery";
import { actorTabID, actorTabName } from "../types";
import { findItemIndex, groupVideos, itemVideos } from "../utils/collections";
import { baseName } from "../utils/format";
import {
  collectDiskOptions,
} from "../utils/diskFilter";
import {
  buildFilterChips,
  chipKindLabel,
  collectActorOptions,
  collectSubtitleOptions,
  collectTagOptions,
  filterCount,
  filterVideos,
  NO_FILTERS,
  withSelectedActors,
  withSelectedDisks,
  withSelectedTags,
  withSelectedValues,
  type LibraryFilters,
} from "../utils/libraryFilter";
import { groupRecentlyPlayed } from "../utils/recent";

import { copyText } from "../utils/clipboard";
import { compareJavDBRating, compareLastOpened } from "../utils/sortVideos";
import { planActorTabGroups, toggleCollapsedActorGroup } from "../utils/tabGroups";
import { videoDisplayName } from "../utils/videoName";
import { FilterChips } from "../views/library/FilterChips";
import { useRandomPick } from "../views/random/useRandomPick";
import { usePlaylistIndex } from "../views/playlists/usePlaylists";
import { membershipToastKind } from "../utils/playlists";
import {
  readSortDir,
  readSortKey,
  readViewMode,
  writeSortDir,
  writeSortKey,
  writeViewMode,
} from "../utils/viewPrefs";

import { Button } from "../ui/button";
import { Icon } from "../ui/icon";
import { watchLaterVideos } from "../utils/watchLater";


// Upper bound on the browser-style visit history, so a long session cannot grow
// the stacks without limit.
const HISTORY_LIMIT = 50;

// How long a returning tab may wait for its asynchronously loaded rows before
// the remembered scroll offset clamps to the new content height.
const SCROLL_RESTORE_TIMEOUT_MS = 4000;

// Upper bound on workspace tabs that are not the 影片库 home tab. Video and
// actor tabs share it; the least recently activated one is closed when a new
// tab pushes the strip over the limit. The active tab is never evicted.
const MAX_OPEN_TABS = 12;

// Stable identities for the empty answers, so the memos below do not recompute
// on every render before the first read lands.
const NO_VIDEOS: Video[] = [];
const NO_HIDDEN_TAGS: string[] = [];

export default function Library({
  onOpenSettings,
  onWorkspaceRailWidthChange,
  workspaceOrientation,
  workspaceRailWidth,
}: {
  /** `section` opens Settings directly on that submenu (the tour replay lives
   *  under 新手引导). */
  onOpenSettings: (section?: string) => void;
  onWorkspaceRailWidthChange: (width: number) => void;
  workspaceOrientation: WorkspaceTabsOrientation;
  workspaceRailWidth: number;
}) {
  const verticalTabs = workspaceOrientation === "vertical";
  const [keyword, setKeyword] = useState("");
  // What the list actually queries. Debounced so typing does not issue a read
  // per keystroke; cleared instantly.
  const [debouncedKeyword, setDebouncedKeyword] = useState("");
  const [filter, setFilter] = useState<ViewFilter>({ kind: "all" });
  // Tags, actors and disks narrow the loaded list. They live in the shell (not
  // localStorage) because they describe the current view, not a display
  // preference; a user switching views starts from the unfiltered list.
  const [filters, setFilters] = useState<LibraryFilters>(NO_FILTERS);
  const [highlightFilters, setHighlightFilters] = useState<LibraryFilters>(NO_FILTERS);
  const [highlightKind, setHighlightKind] = useState<HighlightKindFilter>("all");
  const [highlightKeyword, setHighlightKeyword] = useState("");
  // Tags removed from the sidebar shortcut. A display preference persisted in
  // the app database; the full filter dialog still offers every tag.
  const [filterOpen, setFilterOpen] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [reports, setReports] = useState<ReportItem[]>([]);
  const [menu, setMenu] = useState<{ x: number; y: number; video: Video } | null>(null);
  const [removeTarget, setRemoveTarget] = useState<Video | null>(null);
  const [missingOpen, setMissingOpen] = useState<Video | null>(null);
  const [editVideo, setEditVideo] = useState<Video | null>(null);
  const [pickerVideo, setPickerVideo] = useState<Video | null>(null);
  const [activePlaylistId, setActivePlaylistId] = useState<number>(0);
  const [detailTabs, setDetailTabs] = useState<Video[]>([]);
  // Actors whose groups were triggered, in first-open order, plus the session's
  // collapsed groups. Groups are derived from these and the open detail tabs.
  const [groupActors, setGroupActors] = useState<string[]>([]);
  const [collapsedTabGroups, setCollapsedTabGroups] = useState<Set<string>>(
    () => new Set(),
  );
  const [activeTab, setActiveTab] = useState<WorkspaceTab>("library");
  const activeActorName = actorTabName(activeTab);
  // Browser-style visit history over the tab strip: `backStack` holds the tabs
  // we came from, `forwardStack` the ones we stepped back out of. Kept as two
  // stacks rather than an index because pruning closed tabs then needs no index
  // fix-up.
  const [backStack, setBackStack] = useState<WorkspaceTab[]>([]);
  const [forwardStack, setForwardStack] = useState<WorkspaceTab[]>([]);
  const [tabMenu, setTabMenu] = useState<{ x: number; y: number; tab: WorkspaceTab } | null>(null);
  const mainRef = useRef<HTMLElement | null>(null);
  const scrollPositionsRef = useRef(new Map<WorkspaceTab, number>());
  // The tab whose scroll restore is still waiting for its content to load. Its
  // remembered position must not be replaced by the 0 it currently shows.
  const pendingRestoreRef = useRef<WorkspaceTab | null>(null);
  // Least-recently-activated first. Bumped by activateTab, which every way of
  // switching tabs goes through; the auto-close effect reads it newest-last.
  const tabRecencyRef = useRef(new Map<WorkspaceTab, number>());
  const tabClockRef = useRef(0);

  // Actor groups triggered by opening actor pages. Actor pages stay outside the
  // groups; films with multiple matching actors appear in each matching group.
  const actorTabPlan = useMemo(
    () => planActorTabGroups({ detailTabs, groupActors, activeActor: activeActorName }),
    [detailTabs, groupActors, activeActorName],
  );

  // Visual strip order for library and video tabs, also what Ctrl+Tab and
  // close-neighbour selection walk. Actor pages are views, not strip entries,
  // and shared films keep a single entry even though each group renders its own
  // copy of that film.
  const tabOrder = useMemo<WorkspaceTab[]>(() => {
    const ordered: WorkspaceTab[] = ["library"];
    const seen = new Set<WorkspaceTab>(ordered);
    const push = (tab: WorkspaceTab) => {
      if (seen.has(tab)) return;
      seen.add(tab);
      ordered.push(tab);
    };
    for (const group of actorTabPlan.groups) {
      group.tabs.forEach((video) => push(video.id));
    }
    actorTabPlan.ungrouped.forEach((video) => push(video.id));
    return ordered;
  }, [actorTabPlan]);

  // The list's keyword box, rendered in the list toolbar. Ctrl/Cmd+F focuses it
  // from anywhere in the library after switching back to a video list.
  const searchInputRef = useRef<HTMLInputElement | null>(null);
  // Bumped by that shortcut; the focus effect below runs after the view that
  // must show the box has rendered (the box is unmounted on some panels).
  const [searchFocusToken, setSearchFocusToken] = useState(0);
  const [dragActive, setDragActive] = useState(false);
  const [addSourceOpen, setAddSourceOpen] = useState(false);
  const [cloudBrowserOpen, setCloudBrowserOpen] = useState(false);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  // The expanded collection card: its key plus the geometry captured when it
  // opened (the scrim covers the main column, the panel hangs under the card).
  // Only one panel is open at a time.
  const [expandedCollection, setExpandedCollection] = useState<{
    key: string;
    anchor: { left: number; top: number; bottom: number };
    scrim: { left: number; top: number; width: number; height: number };
  } | null>(null);
  // Grid ordering: field + direction, applied in the frontend over whatever
  // list the active view/search produced. Defaults match the backend order
  // (newest added first).
  const [sortBy, setSortBy] = useState<SortKey>(readSortKey);
  const [sortDir, setSortDir] = useState<SortDir>(readSortDir);
  // Grid vs list rendering, remembered across sessions in localStorage (best
  // effort: a blocked store just falls back to the grid default).
  const [view, setView] = useState<ViewMode>(readViewMode);
  // Card width in px, shared by both view modes and remembered the same way.

  const toastSeq = useRef(0);
  const reportSeq = useRef(0);

  const pushReport = useCallback((notice: Notice) => {
    const id = ++reportSeq.current;
    setReports((prev) => [{ ...notice, id }, ...prev].slice(0, 20));
  }, []);

  // One-liners stay toasts; anything with detail lines becomes a persistent
  // report Banner. Every call site can keep passing `details` through here.
  const pushNotice = useCallback((notice: Notice, ttl = 4000) => {
    if (notice.details && notice.details.length > 0) {
      pushReport(notice);
      return;
    }
    const id = ++toastSeq.current;
    setToasts((prev) => [...prev, { id, kind: notice.kind, message: notice.message }]);
    // Native error toasts persist until dismissed; only the transient kinds
    // carry the shell's own expiry timer.
    if (notice.kind !== "error") {
      window.setTimeout(() => setToasts((prev) => prev.filter((x) => x.id !== id)), ttl);
    }
  }, [pushReport]);

  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((x) => x.id !== id));
  }, []);

  const dismissReports = useCallback(() => setReports([]), []);

  // Debounced search: instant on clear, 300ms while typing.
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedKeyword(keyword.trim()), keyword ? 300 : 0);
    return () => window.clearTimeout(timer);
  }, [keyword]);

  // The list read model: the whole library or a search result. Tags, actors
  // and disks narrow it locally; there is no server-side group selection.
  const fetchLibraryVideos = useCallback(async (view: ViewFilter, search: string) => {
    // 一次读全量，视图收窄放在前端做：侧栏的「全部收藏 / 演员」要的是库的规模，
    // 「最近播放」要的是全量里 lastOpenedAt > 0 的那部分——同一份数据既能算总数
    // 也能算当前屏，就不用为计数再发一次同样的读取。
    void view;
    return search ? await client.searchVideos(search) : await client.listVideos();
  }, []);

  const playlistIndex = usePlaylistIndex();
  const playlists = playlistIndex.playlists;

  const panelView =
    filter.kind === "highlights" ||
    filter.kind === "tasks" ||
    filter.kind === "actors" ||
    filter.kind === "playlists" ||
    filter.kind === "duplicates" ||
    filter.kind === "trash";

  // The grid list is the shell's own live query. A panel view loads its own
  // data, so this one is skipped — except while a video tab is open, because
  // that tab shows a record from this list and has to follow edits and fresh
  // covers even when a panel owns the content.
  const library = useLiveQuery(
    () => fetchLibraryVideos(filter, debouncedKeyword),
    `library:${filter.kind}:${debouncedKeyword}`,
    {
      enabled: !panelView || detailTabs.length > 0,
      keepPreviousData: true,
      onError: (e) => pushNotice({ kind: "error", message: "加载收藏库失败", details: [String(e)] }),
    },
  );

  // Only the add-source dialog needs this summary. It is a local read (the
  // backend never touches the network here), so it is cheap enough to keep
  // mounted and refresh after cloud:status invalidations.
  const cloudQuery = useLiveQuery(listCloudConnections, "cloud-connections");

  // The sidebar shortcut preference lives in the settings table, not
  // localStorage: a rebuild or a reset webview profile must not lose it.
  const hiddenTagsQuery = useLiveQuery(getHiddenTags, "hidden-tags", {
    onError: (e) =>
      pushNotice({ kind: "error", message: "加载隐藏标签失败", details: [String(e)] }),
  });
  const hiddenTags = hiddenTagsQuery.data ?? NO_HIDDEN_TAGS;
  const { mutate: mutateHiddenTags, reload: reloadHiddenTags } = hiddenTagsQuery;

  // 读到的是全量（搜索时是搜索结果），「最近播放」只是一次前端收窄。
  const allVideos = library.data ?? NO_VIDEOS;
  const videos = useMemo(() => {
    if (filter.kind === "recent") return allVideos.filter((v) => v.lastOpenedAt > 0);
    if (filter.kind === "watchLater") return watchLaterVideos(allVideos);
    return allVideos;
  }, [allVideos, filter.kind]);
  const loading = library.loading;

  // 侧栏说的是"库里有多少"，不是"这一屏有多少"：搜索会把列表变窄，若直接用
  // videos.length，切到最近播放时「全部收藏」的徽标会从上千掉到几十。
  // 每次拿到未搜索的全量时记一份快照，窄视图沿用。
  const [libraryTotals, setLibraryTotals] = useState({
    total: 0,
    watchLater: 0,
    actors: 0,
    missing: 0,
  });
  useEffect(() => {
    if (library.data == null) return;
    if (debouncedKeyword.trim() !== "") return;
    const data = library.data;
    setLibraryTotals({
      total: data.length,
      watchLater: watchLaterVideos(data).length,
      actors: collectActorOptions(data).length,
      missing: data.filter((v) => v.status === "missing" || v.volumeOffline).length,
    });
  }, [library.data, debouncedKeyword]);

  // The list is the only read model carrying a full record, so it is what keeps
  // an open video tab current: a title edit, a new cover or a like lands here
  // without closing the tab. A deleted favorite keeps its tab until the shell
  // closes it.
  useEffect(() => {
    const found = library.data;
    if (!found) return;
    setDetailTabs((prev) => {
      let changed = false;
      const next = prev.map((tab) => {
        const fresh = found.find((v) => v.id === tab.id);
        if (!fresh || fresh === tab) return tab;
        changed = true;
        return fresh;
      });
      return changed ? next : prev;
    });
  }, [library.data]);

  // One monotonic clock for tab usage. The home tab is never evicted, so it
  // does not need a stamp.
  const touchTab = useCallback((tab: WorkspaceTab) => {
    if (tab === "library") return;
    tabClockRef.current += 1;
    tabRecencyRef.current.set(tab, tabClockRef.current);
  }, []);

  // Switch the active tab without touching history. Used by history navigation
  // itself and by Ctrl+Tab, which in a browser cycles tabs without recording a
  // visit.
  const activateTab = useCallback((next: WorkspaceTab) => {
    touchTab(next);
    if (next === activeTab) return;
    const main = mainRef.current;
    // A tab whose content is still loading shows 0 at the moment; filing that
    // would erase the position its in-flight restore is about to apply.
    if (main && pendingRestoreRef.current !== activeTab) {
      scrollPositionsRef.current.set(activeTab, main.scrollTop);
    }
    setActiveTab(next);
  }, [activeTab, touchTab]);

  // User navigation: switch tabs and remember where we came from. This is what
  // feeds the browser-style back/forward buttons.
  const selectTab = useCallback((next: WorkspaceTab) => {
    if (next === activeTab) return;
    setBackStack((prev) => [...prev, activeTab].slice(-HISTORY_LIMIT));
    setForwardStack([]);
    activateTab(next);
  }, [activeTab, activateTab]);

  const goBack = useCallback(() => {
    const target = backStack[backStack.length - 1];
    if (target == null) return;
    setBackStack((prev) => prev.slice(0, -1));
    setForwardStack((prev) => [...prev, activeTab].slice(-HISTORY_LIMIT));
    activateTab(target);
  }, [backStack, activeTab, activateTab]);

  const goForward = useCallback(() => {
    const target = forwardStack[forwardStack.length - 1];
    if (target == null) return;
    setForwardStack((prev) => prev.slice(0, -1));
    setBackStack((prev) => [...prev, activeTab].slice(-HISTORY_LIMIT));
    activateTab(target);
  }, [forwardStack, activeTab, activateTab]);

  // Drop closed tabs from both stacks so back/forward can never point at a tab
  // that no longer exists.
  const forgetTabs = useCallback((ids: WorkspaceTab[]) => {
    if (ids.length === 0) return;
    const dead = new Set(ids);
    setBackStack((prev) => prev.filter((tab) => !dead.has(tab)));
    setForwardStack((prev) => prev.filter((tab) => !dead.has(tab)));
  }, []);

  // Navigating to an actor page (including history Back/Forward) triggers its
  // group, matching the rule that opening the page creates the group.
  useEffect(() => {
    if (activeActorName == null) return;
    setGroupActors((prev) =>
      prev.includes(activeActorName) ? prev : [...prev, activeActorName],
    );
  }, [activeActorName]);

  // A left page's group disappears once its last film closes. Drop its trigger
  // and collapse state too, so opening a matching film later cannot resurrect
  // a group without opening the actor page again.
  useEffect(() => {
    const liveGroups = new Set(actorTabPlan.groups.map((group) => group.id));
    setGroupActors((prev) => {
      const next = prev.filter((name) => liveGroups.has(name));
      return next.length === prev.length ? prev : next;
    });
    setCollapsedTabGroups((prev) => {
      let changed = false;
      const next = new Set<string>();
      for (const id of prev) {
        if (liveGroups.has(id)) next.add(id);
        else changed = true;
      }
      return changed ? next : prev;
    });
  }, [actorTabPlan]);

  // Keep the usage clock bounded: forget tabs that were closed by any path.
  useEffect(() => {
    const alive = new Set<WorkspaceTab>(detailTabs.map((tab) => tab.id as WorkspaceTab));
    if (activeActorName != null) alive.add(activeTab);
    for (const tab of tabRecencyRef.current.keys()) {
      if (!alive.has(tab)) tabRecencyRef.current.delete(tab);
    }
  }, [detailTabs, activeActorName, activeTab]);

  // Bound the strip. When a new tab pushes the count over, close the least
  // recently activated non-active video tabs and say so. Actor pages are views,
  // not tabs, so they neither count toward nor get evicted by this limit. The
  // active tab is never a candidate. One state update removes them all, so a
  // burst of opens cannot leave the strip over the limit or close twice.
  useEffect(() => {
    const total = detailTabs.length;
    if (total <= MAX_OPEN_TABS) return;
    const candidates: WorkspaceTab[] = detailTabs
      .map((tab) => tab.id as WorkspaceTab)
      .filter((tab) => tab !== activeTab);
    if (candidates.length === 0) return;

    candidates.sort(
      (a, b) => (tabRecencyRef.current.get(a) ?? 0) - (tabRecencyRef.current.get(b) ?? 0),
    );
    const victims = candidates.slice(0, Math.min(total - MAX_OPEN_TABS, candidates.length));
    const dead = new Set(victims);
    const labels = victims.map((tab) => {
      const video = detailTabs.find((candidate) => candidate.id === tab);
      return video ? videoDisplayName(video) : String(tab);
    });
    victims.forEach((tab) => {
      scrollPositionsRef.current.delete(tab);
      tabRecencyRef.current.delete(tab);
    });
    forgetTabs(victims);
    setDetailTabs((prev) => prev.filter((tab) => !dead.has(tab.id)));
    pushNotice({
      kind: "info",
      message: `标签页超过 ${MAX_OPEN_TABS} 个，已自动关闭 ${victims.length} 个最旧标签页`,
      details: labels,
    });
  }, [detailTabs, activeTab, forgetTabs, pushNotice]);

  useEffect(() => {
    const target = scrollPositionsRef.current.get(activeTab) ?? 0;
    pendingRestoreRef.current = activeTab;
    let cancelled = false;
    let frame = 0;
    // Actor films and 查重 fetch their rows after the tab mounts. Restoring on
    // the first frame would clamp to 0 while the pane is still empty, so wait
    // for enough content to hold the remembered offset. The deadline stops the
    // loop when the list genuinely shrank; the position then clamps to its end.
    const deadline = performance.now() + SCROLL_RESTORE_TIMEOUT_MS;
    const finish = () => {
      if (pendingRestoreRef.current === activeTab) pendingRestoreRef.current = null;
    };
    const attempt = () => {
      if (cancelled) return;
      const main = mainRef.current;
      if (!main) {
        if (performance.now() < deadline) {
          frame = window.requestAnimationFrame(attempt);
        } else {
          finish();
        }
        return;
      }
      const max = main.scrollHeight - main.clientHeight;
      if (target > 0 && max < target) {
        if (performance.now() < deadline) {
          frame = window.requestAnimationFrame(attempt);
        } else {
          main.scrollTop = max;
          finish();
        }
        return;
      }
      if (Math.abs(main.scrollTop - target) > 1) main.scrollTop = target;
      if (Math.abs(main.scrollTop - target) > 1 && performance.now() < deadline) {
        frame = window.requestAnimationFrame(attempt);
        return;
      }
      finish();
    };
    frame = window.requestAnimationFrame(attempt);
    return () => {
      cancelled = true;
      window.cancelAnimationFrame(frame);
      // Keep the remembered target: the entry is being left while its restore
      // has not finished, and activateTab relies on pendingRestoreRef to avoid
      // overwriting it with the empty pane's 0.
    };
  }, [activeTab]);

  // Ctrl/Cmd+F focus. Runs a frame later so the search box exists even when the
  // same keypress just switched to a view that renders it.
  useEffect(() => {
    if (searchFocusToken === 0) return;
    const frame = window.requestAnimationFrame(() => {
      const input = searchInputRef.current;
      if (!input) return;
      input.focus();
      // Select the current query so the next keystroke starts a new one, the
      // way a browser's own find box behaves.
      input.select();
    });
    return () => window.cancelAnimationFrame(frame);
  }, [searchFocusToken]);

  const openDetail = useCallback((video: Video) => {
    setDetailTabs((prev) => {
      const existing = prev.find((tab) => tab.id === video.id);
      return existing ? prev.map((tab) => (tab.id === video.id ? video : tab)) : [...prev, video];
    });
    selectTab(video.id);
  }, [selectTab]);

  // Open (or focus) an actor's film list as a workspace view, not a tab.
  // Re-clicking an actor entry reuses the current view rather than stacking a
  // duplicate, and opening the page also triggers (or revives) its film group.
  const openActor = useCallback((name: string) => {
    setGroupActors((prev) => (prev.includes(name) ? prev : [...prev, name]));
    selectTab(actorTabID(name));
  }, [selectTab]);

  const toggleTabGroup = useCallback((groupID: string) => {
    setCollapsedTabGroups((prev) => toggleCollapsedActorGroup(prev, groupID));
  }, []);

  // After a merge/unmerge the actor grouping changes. Groups keyed by the old
  // canonical names are stale, so drop them and any actor views from history;
  // the index can then reopen the merged actor under its new name. Video tabs
  // are untouched.
  const handleActorsMerged = useCallback(() => {
    setGroupActors([]);
    setCollapsedTabGroups(new Set());
    for (const tab of [...scrollPositionsRef.current.keys()]) {
      if (actorTabName(tab) != null) scrollPositionsRef.current.delete(tab);
    }
    for (const tab of [...tabRecencyRef.current.keys()]) {
      if (actorTabName(tab) != null) tabRecencyRef.current.delete(tab);
    }
    const pruneActorViews = (tabs: WorkspaceTab[]) =>
      tabs.filter((tab) => actorTabName(tab) == null);
    setBackStack(pruneActorViews);
    setForwardStack(pruneActorViews);
    if (activeActorName != null) activateTab("library");
  }, [activeActorName, activateTab]);

  const closeDetail = useCallback((videoID: number) => {
    const index = tabOrder.indexOf(videoID);
    const nextActive = activeTab === videoID
      ? tabOrder[Math.max(0, index - 1)]
      : activeTab;
    if (nextActive !== activeTab) selectTab(nextActive);
    scrollPositionsRef.current.delete(videoID);
    forgetTabs([videoID]);
    setDetailTabs((prev) => prev.filter((tab) => tab.id !== videoID));
  }, [activeTab, tabOrder, selectTab, forgetTabs]);

  // Ctrl+Tab / Ctrl+PageUp/Down walk the tab strip in order (wrapping at both
  // ends) without recording history — the browser behaviour for these keys.
  const cycleTab = useCallback((delta: 1 | -1) => {
    if (tabOrder.length < 2) {
      if (activeTab !== "library") activateTab("library");
      return;
    }
    const index = tabOrder.indexOf(activeTab);
    if (index < 0) {
      activateTab(delta === 1 ? tabOrder[0] : tabOrder[tabOrder.length - 1]);
      return;
    }
    activateTab(tabOrder[(index + delta + tabOrder.length) % tabOrder.length]);
  }, [activeTab, tabOrder, activateTab]);

  // Close every video tab, keeping the library view (the "home page") active.
  const closeAllTabs = useCallback(() => {
    selectTab("library"); // select first so it saves the outgoing scroll position
    detailTabs.forEach((tab) => scrollPositionsRef.current.delete(tab.id));
    forgetTabs(detailTabs.map((tab) => tab.id));
    setDetailTabs([]);
  }, [detailTabs, selectTab, forgetTabs]);

  // Keep the right-clicked tab and drop the rest. The library tab can never be
  // closed, so keeping it means closing everything else.
  const closeOtherTabs = useCallback((keep: WorkspaceTab) => {
    selectTab(keep); // select first so it saves the outgoing scroll position
    const keepVideoId = typeof keep === "number" ? keep : null;
    const dropped: WorkspaceTab[] = [];
    detailTabs.forEach((tab) => {
      if (tab.id !== keepVideoId) {
        scrollPositionsRef.current.delete(tab.id);
        dropped.push(tab.id);
      }
    });
    forgetTabs(dropped);
    setDetailTabs((prev) => prev.filter((tab) => tab.id === keepVideoId));
  }, [detailTabs, selectTab, forgetTabs]);

  // Close every tab to the right of `keep`, keeping `keep` itself. The library
  // tab is always first, so right-clicking it closes the whole strip.
  const closeTabsRight = useCallback((keep: WorkspaceTab) => {
    const index = tabOrder.indexOf(keep);
    if (index < 0) return;
    const closing = tabOrder.slice(index + 1);
    if (closing.length === 0) return;
    // Select first so the outgoing tab's scroll position is saved before its
    // state is dropped.
    if (closing.includes(activeTab)) selectTab(keep);
    const closingVideos = new Set<number>();
    for (const tab of closing) {
      if (typeof tab === "number") {
        closingVideos.add(tab);
        scrollPositionsRef.current.delete(tab);
      }
    }
    forgetTabs(closing);
    setDetailTabs((prev) => prev.filter((tab) => !closingVideos.has(tab.id)));
  }, [tabOrder, activeTab, selectTab, forgetTabs]);

  const handleTabMenuAction = useCallback((action: TabMenuAction, tab: WorkspaceTab) => {
    if (action === "close" && typeof tab === "number") closeDetail(tab);
    else if (action === "closeOthers") closeOtherTabs(tab);
    else if (action === "closeRight") closeTabsRight(tab);
    else if (action === "closeAll") closeAllTabs();
  }, [closeDetail, closeOtherTabs, closeTabsRight, closeAllTabs]);

  const selectFilter = useCallback((next: ViewFilter) => {
    selectTab("library");
    setExpandedCollection(null);
    setMenu(null);
    // 稍后再看并入片单后不再有独立视图；旧入口一律落到置顶片单。
    if (next.kind === "watchLater") {
      setActivePlaylistId(0);
      setFilter({ kind: "playlists" });
      return;
    }
    setFilter(next);
  }, [selectTab]);



  // The visible list is the loaded list re-sorted in place (the grid is fully
  // rendered, so an in-memory sort covers every view). fileName uses a
  // locale-aware collator with numeric ordering so "2" sorts before "10"
  // across Chinese/English names; createdAt ties break by id to mirror the
  // backend's `created_at DESC, id DESC`.
  const nameCollator = useMemo(
    () => new Intl.Collator(undefined, { numeric: true, sensitivity: "base" }),
    [],
  );
  const sortedVideos = useMemo(() => {
    const list = [...videos];
    // 稍后再看是固定队列：最新加入的排在最前，排序菜单不参与。
    if (filter.kind === "watchLater") return list;
    // 最近播放 fixes its own order: the age groups are the organisation, so a
    // second sort inside them would only fight the history.
    if (filter.kind === "recent") {
      return list.sort((a, b) => compareLastOpened(a, b, "desc"));
    }
    const dir = sortDir === "asc" ? 1 : -1;
    list.sort((a, b) => {
      if (sortBy === "javdbRating") return compareJavDBRating(a, b, sortDir);
      if (sortBy === "lastOpenedAt") return compareLastOpened(a, b, sortDir);
      let c: number;
      if (sortBy === "fileName") c = nameCollator.compare(a.fileName, b.fileName);
      else if (sortBy === "fileSize") c = a.fileSize - b.fileSize;
      else if (sortBy === "likeCount") c = a.likeCount - b.likeCount || a.id - b.id;
      else c = a.createdAt - b.createdAt || a.id - b.id;
      return c * dir;
    });
    return list;
  }, [videos, sortBy, sortDir, nameCollator, filter.kind]);

  const handleSortChange = useCallback((key: SortKey, dir: SortDir) => {
    setSortBy(key);
    setSortDir(dir);
    writeSortKey(key);
    writeSortDir(dir);
  }, []);

  // Every condition runs over the already-loaded list. Options come from the
  // unfiltered list (before tags/actors/disks), so a user can always add a
  // condition even when the current intersection is empty.
  const tagOptions = useMemo(
    () => withSelectedTags(collectTagOptions(videos), filters.tags),
    [videos, filters.tags],
  );
  const actorOptions = useMemo(
    () => withSelectedActors(collectActorOptions(videos), filters.actors),
    [videos, filters.actors],
  );
  const diskOptions = useMemo(
    () => withSelectedDisks(collectDiskOptions(videos), filters.disks),
    [videos, filters.disks],
  );
  const subtitleOptions = useMemo(
    () => withSelectedValues(collectSubtitleOptions(videos), filters.subtitles),
    [videos, filters.subtitles],
  );
  const shownVideos = useMemo(() => filterVideos(sortedVideos, filters), [sortedVideos, filters]);
  // 抽一部只从当前筛选里挑，并跳过肯定打不开的影片；网盘离线仍可由播放路径
  // 给出提示，所以不在这里剔除（与交互稿一致）。
  const drawPool = useMemo(
    () =>
      filter.kind === "watchLater"
        ? []
        : shownVideos.filter((video) => video.status !== "missing" && video.volumeOffline !== true),
    [filter.kind, shownVideos],
  );
  const randomPick = useRandomPick(drawPool);
  // The grid renders cards, not files: a work split across several visible
  // files collapses into one collection card. Folding after filtering is what
  // makes "a filter narrowed it to one episode" show that episode on its own.
  const shownItems = useMemo(() => groupVideos(shownVideos), [shownVideos]);
  const focusedItemIndex = useMemo(() => {
    if (selectedIds.size !== 1) return -1;
    return findItemIndex(shownItems, [...selectedIds][0]);
  }, [selectedIds, shownItems]);
  const focusedItemKey = focusedItemIndex >= 0 ? shownItems[focusedItemIndex].key : null;
  const expandedItem = useMemo<CollectionItem | null>(() => {
    if (!expandedCollection) return null;
    return (
      shownItems.find(
        (item): item is CollectionItem =>
          item.kind === "collection" && item.key === expandedCollection.key,
      ) ?? null
    );
  }, [expandedCollection, shownItems]);

  const closeCollection = useCallback(() => setExpandedCollection(null), []);
  const toggleCollection = useCallback((item: CollectionItem, anchor: DOMRect) => {
    setExpandedCollection((current) => {
      if (current && current.key === item.key) return null;
      const main = mainRef.current;
      const rect = main
        ? main.getBoundingClientRect()
        : { left: 0, top: 0, width: window.innerWidth, height: window.innerHeight };
      return {
        key: item.key,
        anchor: { left: anchor.left, top: anchor.top, bottom: anchor.bottom },
        scrim: { left: rect.left, top: rect.top, width: rect.width, height: rect.height },
      };
    });
  }, []);

  // A filter, a re-read or a tab switch can remove the expanded work from the
  // visible list; the panel must not outlive its card.
  useEffect(() => {
    if (expandedCollection && !expandedItem) setExpandedCollection(null);
  }, [expandedCollection, expandedItem]);

  useEffect(() => {
    if (!expandedCollection) return;
    const onResize = () => setExpandedCollection(null);
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, [expandedCollection]);

  /* 侧栏底部那一行：画布上是「D: 已接入 · 4 部未刮削」，那需要磁盘卷接口；
     先用库里已有的两个事实（条数、缺失数）说同一件事，等卷状态进了取数层再换。
     记在 changes/library-redesign 的差异里。 */
  const sideFootNote = useMemo(() => {
    if (libraryTotals.total === 0) return "还没有收藏";
    return libraryTotals.missing > 0
      ? `${libraryTotals.total} 部 · ${libraryTotals.missing} 部文件缺失`
      : `${libraryTotals.total} 部已入库`;
  }, [libraryTotals]);


  // Persist the shortcut preference once per change; the setter stays pure.
  // Optimistic write: the filter panel reacts immediately, then the preference
  // is persisted. A failure restores the authoritative list instead of leaving a
  // preference that only exists on screen. The sidebar no longer lists tags, but
  // the filter panel still lets a hidden tag be restored, so the plumbing stays.
  const persistHiddenTags = useCallback(
    async (next: string[]) => {
      mutateHiddenTags(next);
      try {
        await saveHiddenTags(next);
      } catch (e) {
        reloadHiddenTags();
        pushNotice({ kind: "error", message: "保存隐藏标签失败", details: [String(e)] });
      }
    },
    [mutateHiddenTags, reloadHiddenTags, pushNotice],
  );

  const unhideTag = useCallback(
    (tag: string) => {
      void persistHiddenTags(hiddenTags.filter((name) => name !== tag));
    },
    [hiddenTags, persistHiddenTags],
  );

  const clearHiddenTags = useCallback(() => {
    void persistHiddenTags([]);
  }, [persistHiddenTags]);

  const clearViewFilters = useCallback(() => setFilters(NO_FILTERS), []);

  // The age buckets are relative to "now", so a page left open has to move an
  // entry across a boundary eventually. A minute is far below the smallest
  // boundary (one day), and the interval only runs while the view is shown.
  const [recentNow, setRecentNow] = useState(() => Date.now());
  useEffect(() => {
    if (filter.kind !== "recent") return;
    setRecentNow(Date.now());
    const timer = window.setInterval(() => setRecentNow(Date.now()), 60_000);
    return () => window.clearInterval(timer);
  }, [filter.kind]);

  const recentGroups = useMemo(
    () => (filter.kind === "recent" ? groupRecentlyPlayed(shownVideos, recentNow) : []),
    [filter.kind, shownVideos, recentNow],
  );

  const filtering = filterCount(filters) > 0;
  const filterSummary = useMemo(
    () =>
      buildFilterChips(filters, diskOptions)
        .map((chip) => `${chipKindLabel(chip.kind)} ${chip.label}`)
        .join("、"),
    [filters, diskOptions],
  );

  // A filter can hide an already-selected card. Drop those ids so the "已选"
  // badge and any batch action only ever describe videos the user can see.
  useEffect(() => {
    setSelectedIds((prev) => {
      if (prev.size === 0) return prev;
      const visible = new Set(shownVideos.map((v) => v.id));
      const next = new Set([...prev].filter((id) => visible.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [shownVideos]);

  const handleViewChange = useCallback((v: ViewMode) => {
    setView(v);
    writeViewMode(v);
  }, []);

  // Remove one id from the selection (a removed favorite must not linger as a
  // phantom highlight).
  const dropFromSelection = useCallback((id: number) => {
    setSelectedIds((prev) => {
      if (!prev.has(id)) return prev;
      const next = new Set(prev);
      next.delete(id);
      return next;
    });
  }, []);

  // 查重 removed some versions: close their detail tabs (they no longer have a
  // record to show) and refresh the library and sidebar counts, exactly as a
  // removal from the grid does.
  const handleDuplicatesResolved = useCallback((removedIds: number[]) => {
    removedIds.forEach(closeDetail);
    removedIds.forEach(dropFromSelection);
    invalidate();
  }, [closeDetail, dropFromSelection]);

  // Which disks are attached is a property of the machine, so the read model
  // can only carry what the last observation saw. Ask once after mounting: a
  // card whose drive is unplugged gets its warning on the first screen instead
  // of after the next background poll. Best effort — the poll is the safety net.
  useEffect(() => {
    refreshVolumes()
      .then((volumes) => {
        // Reload when a disk is away, or when the probe saw one come back
        // (the backend already revived the favorites on it).
        if (volumes.some((volume) => !volume.online || volume.changed)) invalidate();
      })
      .catch(() => {
        /* the background poll retries */
      });
  }, []);

  // The list re-reads itself when `filter` (part of the query key) changes:
  // 最近播放 and 全部收藏 each load their own source list; tags/actors/disks then
  // narrow it locally.

  const showAddSummary = useCallback(
    (results: AddVideoResult[] | null) => {
      if (!results || results.length === 0) return;
      const added = results.filter((r) => r.success);
      // A reconnected favorite is not a new one: the library already had these
      // bytes, under a path the file has left.
      const relinked = added.filter((r) => r.relocated);
      const fresh = added.length - relinked.length;
      const skipped = results.filter((r) => !r.success);
      const summary = [
        fresh > 0 ? `已添加 ${fresh} 个视频` : "",
        relinked.length > 0 ? `重连 ${relinked.length} 个已移动的文件` : "",
      ]
        .filter(Boolean)
        .join("，");
      if (skipped.length === 0) {
        pushNotice({
          kind: "success",
          message: summary,
        });
        return;
      }
      const details = skipped
        .slice(0, 5)
        .map((r) => `${baseName(r.path)} — ${r.error ?? "失败"}`);
      if (skipped.length > 5) details.push(`…以及另外 ${skipped.length - 5} 个`);
      if (added.length === 0) {
        pushNotice({ kind: "error", message: "未添加任何内容", details }, 6000);
      } else {
        pushNotice(
          { kind: "info", message: `${summary}，跳过 ${skipped.length} 个`, details },
          6000,
        );
      }
    },
    [pushNotice],
  );

  // Data freshness is handled once in services/events.ts; this subscription is
  // only what the user needs to be *told* about a volume reconciliation that
  // removed records (or deliberately kept them).
  useEffect(() => {
    const off = EventsOn(
      "video:missing:swept",
      (data?: { root?: string; removed?: number; skipped?: number }) => {
        if (!data) return;
        const where = data.root ? [`卷：${data.root}`] : [];
        if (data.removed) {
          pushNotice({
            kind: "info",
            message: `已自动将 ${data.removed} 个文件缺失的收藏移入回收站`,
            details: [...where, "可在回收站恢复；源文件未被删除"],
          });
        }
        if (data.skipped) {
          pushNotice({
            kind: "error",
            message: `有 ${data.skipped} 个文件缺失的收藏未自动移入回收站`,
            details: [
              ...where,
              "该磁盘上的收藏全部找不到文件，已保留记录以防磁盘未正确接入；请确认后手动移入回收站",
            ],
          });
        }
      },
    );
    return off;
  }, [pushNotice]);

  // Data freshness is handled once in services/events.ts; this subscription is
  // only what the user needs to be *told* about a folder-watch pass.
  useEffect(() => {
    const off = EventsOn(
      "watch:scanned",
      (data?: { path?: string; added?: number; relocated?: number; failed?: number }) => {
        if (!data || !(data.added || data.relocated || data.failed)) return;
        if (data.added) {
          pushNotice({
            kind: "success",
            message: `目录监控：已自动添加 ${data.added} 个视频`,
            details: data.path ? [data.path] : undefined,
          });
        }
        if (data.relocated) {
          pushNotice({
            kind: "success",
            message: `目录监控：已重新连接 ${data.relocated} 个移动的文件`,
            details: data.path ? [data.path] : undefined,
          });
        }
        if (data.failed) {
          pushNotice({
            kind: "error",
            message: `目录监控：${data.failed} 个文件添加失败`,
            details: data.path ? [data.path] : undefined,
          });
        }
      },
    );
    return off;
  }, [pushNotice]);

  // Native drag & drop of video files onto the window (spec-v1.1.md).
  useEffect(() => {
    OnFileDrop(async (_x: number, _y: number, paths: string[]) => {
      // Wails delivers file drops through its native event channel, which may
      // not emit the browser-level `drop` event used by the visual overlay.
      // Clear the overlay at this boundary so success, empty drops, and
      // failures cannot leave the drop hint stuck on screen.
      setDragActive(false);
      setAddSourceOpen(false);
      const validPaths = (paths ?? []).filter((path) => path.trim() !== "");
      if (validPaths.length === 0) return;
      try {
        const results = await addVideos(validPaths);
        showAddSummary(results);
        invalidate();
      } catch (e) {
        pushNotice({ kind: "error", message: "添加视频失败", details: [String(e)] });
      }
    }, true);
    return () => OnFileDropOff();
  }, [showAddSummary, pushNotice]);

  // Drag-over visuals for file drops.
  useEffect(() => {
    let depth = 0;
    const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes("Files");
    const onEnter = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      depth++;
      setDragActive(true);
    };
    const onOver = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      e.preventDefault();
    };
    const onLeave = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setDragActive(false);
    };
    const onDrop = () => {
      depth = 0;
      setDragActive(false);
    };
    document.addEventListener("dragenter", onEnter);
    document.addEventListener("dragover", onOver);
    document.addEventListener("dragleave", onLeave);
    document.addEventListener("drop", onDrop);
    return () => {
      document.removeEventListener("dragenter", onEnter);
      document.removeEventListener("dragover", onOver);
      document.removeEventListener("dragleave", onLeave);
      document.removeEventListener("drop", onDrop);
    };
  }, []);

  const handleAddLocal = async () => {
    // Close the source router first: the native picker is the next layer, and
    // a cancelled picker should leave the user on the library, not behind a
    // now-irrelevant modal.
    setAddSourceOpen(false);
    try {
      const paths = await pickVideoFiles();
      if (paths && paths.length > 0) {
        const results = await addVideos(paths);
        showAddSummary(results);
        invalidate();
      }
    } catch (e) {
      pushNotice({ kind: "error", message: "添加视频失败", details: [String(e)] });
    }
  };

  const handleAddFolder = async () => {
    setAddSourceOpen(false);
    let dir: string;
    try {
      dir = await pickWatchDir();
    } catch (e) {
      pushNotice({ kind: "error", message: "无法选择文件夹", details: [String(e)] });
      return;
    }
    if (!dir) return;

    try {
      await addWatchDir(dir);
      pushNotice({
        kind: "success",
        message: "已加入目录监控，正在扫描…",
        details: [dir],
      });
      // The scan runs asynchronously; watch:scanned reports the added count,
      // reconnects and failures when it finishes.
      invalidate();
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e);
      if (/already|已在/.test(message)) {
        pushNotice({
          kind: "info",
          message: "该目录已在目录监控中",
          details: [dir],
        });
      } else {
        pushNotice({ kind: "error", message: "添加监控目录失败", details: [message] });
      }
    }
  };

  const handleAddCloud = () => {
    setAddSourceOpen(false);
    setCloudBrowserOpen(true);
  };

  const handleCloudAdded = (results: AddVideoResult[]) => {
    showAddSummary(results);
    invalidate();
  };

  const handleOpen = useCallback(async (video: Video) => {
    if (video.volumeOffline) {
      pushNotice({
        kind: "error",
        message: "磁盘未接入",
        details: [`${video.volumeRoot || "磁盘"} 未接入，插回移动硬盘后即可播放`, video.path],
      });
      return;
    }
    try {
      await openVideo(video.id);
    } catch (e) {
      // The backend marks a file missing only when its volume is attached (or,
      // for a WebDAV source, when the remote path answers 404). Ask it which
      // case this was so a network failure never offers to remove a favorite
      // whose remote file is safe.
      invalidate();
      const checked = await refreshStatus(video.id).catch(() => null);
      if (checked?.volumeOffline) {
        pushNotice({
          kind: "error",
          message: "磁盘未接入",
          details: [`${checked.volumeRoot || "磁盘"} 未接入，插回后即可播放`, video.path],
        });
        return;
      }
      if (video.sourceId > 0) {
        if (checked?.sourceOffline) {
          pushNotice({
            kind: "error",
            message: "网盘未连接",
            details: [`「${video.sourceName || "网盘"}」当前离线，恢复后即可播放`, video.remotePath],
          });
          return;
        }
        if (checked?.status === "missing") {
          setMissingOpen(video);
          return;
        }
        pushNotice({
          kind: "error",
          message: "网盘视频播放失败",
          details: [String(e)],
        });
        return;
      }
      setMissingOpen(video);
    }
  }, [pushNotice]);

  // Reveal a file in the OS file manager. A failure (usually a missing file)
  // makes the backend mark it missing, so refresh the views and report it.
  const handleRevealPath = useCallback((video: Video) => {
    openContainingFolder(video.id).catch((e) => {
      invalidate();
      pushNotice({
        kind: "error",
        message: video.volumeOffline ? "磁盘未接入" : "无法定位文件",
        details: [String(e)],
      });
    });
  }, [pushNotice]);

  // ---- Single-selection keyboard control ----
  // With exactly one card selected: arrow keys move the selection, Enter opens
  // it, Delete opens the remove confirmation. Ctrl/Cmd+A selects every video in
  // the current list. Active only while a video view is showing and no
  // dialog/menu is open; any text field or focused button keeps its own keys.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // The panel views (task center, actor index, 查重) show no video cards, so
      // card navigation and Ctrl+A must not act on the stale grid list behind
      // them.
      const panelView = filter.kind === "highlights" || filter.kind === "tasks" ||
        filter.kind === "actors" || filter.kind === "playlists" ||
        filter.kind === "duplicates" || filter.kind === "trash";
      if (
        activeTab !== "library" || panelView || menu || filterOpen ||
        removeTarget || editVideo || tabMenu
      ) {
        return;
      }
      const el = document.activeElement as HTMLElement | null;
      if (el) {
        const tag = el.tagName;
        if (tag === "INPUT" || tag === "TEXTAREA" || tag === "BUTTON" || el.isContentEditable) {
          return;
        }
      }

      // Esc — close the expanded collection first, otherwise drop the cursor.
      if (e.key === "Escape") {
        if (expandedCollection) {
          e.preventDefault();
          closeCollection();
          return;
        }
        if (selectedIds.size > 0) {
          e.preventDefault();
          setSelectedIds(new Set());
        }
        return;
      }

      // Modified keys belong to the app-level shortcuts (tab navigation and
      // friends) handled by their own listener below.
      if (e.altKey || e.ctrlKey || e.metaKey) return;

      if (selectedIds.size !== 1) return;
      const idx = focusedItemIndex;
      if (idx < 0) return;
      const current = shownItems[idx];
      if (!current) return;
      // Enter on a collection opens its panel; a favorite opens its detail.
      if (e.key === "Enter") {
        e.preventDefault();
        if (current.kind === "collection") {
          const card = document.querySelector<HTMLElement>(`[data-collection-key="${current.key}"]`);
          toggleCollection(current, card ? card.getBoundingClientRect() : new DOMRect());
        } else {
          openDetail(current.video);
        }
        return;
      }
      // Delete/Space act on one file. A collection has no single file to
      // remove or edit, so the keys do nothing while its card is focused.
      if (current.kind === "collection") return;
      if (e.key === "Delete") {
        e.preventDefault();
        setRemoveTarget(current.video);
        return;
      }
      if (e.key === " ") {
        e.preventDefault();
        setEditVideo(current.video);
        return;
      }

      // Vertical step: one row of the grid (resolved column count from the
      // rendered CSS grid); the list view is single-column so step by one.
      let step = 1;
      if (view === "grid" && (e.key === "ArrowUp" || e.key === "ArrowDown")) {
        const grid = document.querySelector(".grid");
        const cols = grid
          ? getComputedStyle(grid).gridTemplateColumns.split(" ").filter(Boolean).length
          : 1;
        step = Math.max(1, cols);
      }
      let next: number;
      if (e.key === "ArrowRight") next = idx + 1;
      else if (e.key === "ArrowLeft") next = idx - 1;
      else if (e.key === "ArrowDown") next = idx + step;
      else if (e.key === "ArrowUp") next = idx - step;
      else return;

      e.preventDefault();
      if (next < 0 || next >= shownItems.length) return;
      // Selecting the item's first file is enough: the infinite window grows
      // until that item is rendered, the grid/list scrolls it into view, and
      // the item key (collection or video) follows from the selected id.
      setSelectedIds(new Set([itemVideos(shownItems[next])[0].id]));
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [
    selectedIds, shownItems, focusedItemIndex, expandedCollection, closeCollection,
    toggleCollection, view, filter, handleOpen, openDetail, activeTab,
    menu, filterOpen, removeTarget, editVideo, tabMenu,
  ]);

  // ---- Workspace tab navigation ----
  // Alt+←/→ are the browser's back/forward and replay visit history (the same
  // thing the header buttons do); Ctrl+Tab and Ctrl+PageUp/Down cycle the tab
  // strip without recording history. Modifiers keep these distinct from the
  // plain arrow keys that move the grid selection, and a text field or open
  // dialog keeps the keys for itself.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (menu || tabMenu || filterOpen || removeTarget || editVideo) {
        return;
      }
      const el = document.activeElement as HTMLElement | null;
      if (el && (el.tagName === "INPUT" || el.tagName === "TEXTAREA" || el.isContentEditable)) return;

      if (e.altKey && !e.ctrlKey && !e.shiftKey && e.key === "ArrowLeft") {
        e.preventDefault();
        goBack();
        return;
      }
      if (e.altKey && !e.ctrlKey && !e.shiftKey && e.key === "ArrowRight") {
        e.preventDefault();
        goForward();
        return;
      }

      let delta: 1 | -1 | null = null;
      if (e.ctrlKey && e.key === "Tab") delta = e.shiftKey ? -1 : 1;
      else if (e.ctrlKey && e.key === "PageDown") delta = 1;
      else if (e.ctrlKey && e.key === "PageUp") delta = -1;
      if (delta == null) return;

      e.preventDefault();
      cycleTab(delta);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [
    goBack, goForward, cycleTab, menu, tabMenu, filterOpen,
    removeTarget, editVideo,
  ]);

  // ---- Ctrl/Cmd+F: find a video ----
  // The library has no find bar of its own, and the WebView's native find only
  // sees what is on screen. The shortcut therefore always lands on a video list
  // — leaving a video/actor tab behind, and stepping out of the 演员 / 查重 /
  // 刮削任务 panels, which are not the video list (their filters would leave the
  // box searching something other than videos). The current list (全部收藏, a
  // group, or 最近播放) is kept; the list's box is focused with its query
  // selected.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey) return;
      if (e.key.toLowerCase() !== "f") return;
      if (menu || tabMenu || filterOpen || removeTarget || editVideo) {
        return;
      }
      e.preventDefault();
      if (activeTab !== "library") selectTab("library");
      if (filter.kind !== "all" && filter.kind !== "recent" && filter.kind !== "watchLater") {
        setFilter({ kind: "all" });
      }
      setSearchFocusToken((n) => n + 1);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [
    activeTab, filter.kind, selectTab, menu, tabMenu, filterOpen,
    removeTarget, editVideo,
  ]);

  const setWatchLater = useCallback(
    async (video: Video) => {
      const next = !(video.watchLaterAt > 0);
      try {
        await client.setVideoWatchLater(video.id, next);
        pushNotice({
          kind: next ? "success" : "info",
          message: next
            ? "已加入稍后再看（置顶片单）"
            : "已移出稍后再看，影片仍保留在收藏库",
        });
        invalidate();
      } catch (e) {
        pushNotice({ kind: "error", message: "更新稍后再看失败", details: [String(e)] });
      }
    },
    [pushNotice],
  );

  const handleToggleWatchLater = useCallback(
    (id: number) => {
      const video = allVideos.find((candidate) => candidate.id === id);
      if (video) void setWatchLater(video);
    },
    [allVideos, setWatchLater],
  );

  const handleMenuAction = (action: MenuAction, video: Video) => {
    switch (action) {
      case "open":
        void handleOpen(video);
        break;
      case "details":
        openDetail(video);
        break;
      case "playlist":
        setPickerVideo(video);
        break;
      case "openFolder":
        if (video.sourceId > 0) {
          openCloudPage(video.id).catch((e) =>
            pushNotice({ kind: "error", message: "无法打开 OpenList 管理页", details: [String(e)] }),
          );
        } else {
          handleRevealPath(video);
        }
        break;
      case "copyCode": {
        const code = (video.javCode ?? "").trim();
        if (code === "") break;
        copyText(code)
          .then(() => pushNotice({ kind: "success", message: `番号 ${code} 已复制` }))
          .catch((e) => pushNotice({ kind: "error", message: "复制番号失败", details: [String(e)] }));
        break;
      }
      case "copyPath":
        copyPath(video.id)
          .then(() => pushNotice({ kind: "success", message: "路径已复制" }))
          .catch((e) => pushNotice({ kind: "error", message: String(e) }));
        break;
      case "edit":
        setEditVideo(video);
        break;
      case "remove":
        setRemoveTarget(video);
        break;
    }
  };

  // 详情页标题行的 `⋯`：编辑/定位/复制/回收站都复用右键菜单那套动作，
  // 只有「复制番号」与「在任务中查看」是详情页独有的。
  const handleDetailAction = (action: DetailAction, video: Video) => {
    if (action === "openTasks") {
      selectFilter({ kind: "tasks" });
      return;
    }
    if (action === "copyCode") {
      const code = (video.javCode ?? "").trim();
      if (!code) return;
      copyText(code)
        .then(() => pushNotice({ kind: "success", message: `番号 ${code} 已复制` }))
        .catch((e) => pushNotice({ kind: "error", message: "复制番号失败", details: [String(e)] }));
      return;
    }
    handleMenuAction(action, video);
  };

  // A failed removal means the record it named is not in the library any more,
  // so the screens showing it have to follow the backend: close its detail tab
  // and re-read the list and duplicate panels.
  const dropStaleCard = useCallback((id: number) => {
    closeDetail(id);
    dropFromSelection(id);
    invalidate();
  }, [closeDetail, dropFromSelection]);

  const confirmRemove = async () => {
    if (!removeTarget) return;
    const target = removeTarget;
    setRemoveTarget(null);
    dropFromSelection(target.id);
    try {
      await client.removeVideo(target.id);
      closeDetail(target.id);
      pushNotice({ kind: "info", message: `已将“${videoDisplayName(target)}”移入回收站` });
      // The removed video's card has to leave the grid, the sidebar counts and
      // any open panel.
      invalidate();
    } catch (e) {
      // The list this card came from is evidently out of date: the backend
      // answers "already gone" as success, so only a stale card can fail here.
      // Follow the backend instead of leaving something the user cannot dismiss
      // (a removed duplicate, another window, the LAN client).
      dropStaleCard(target.id);
      pushNotice({ kind: "error", message: "移除失败", details: [String(e)] });
    }
  };

  const confirmRemoveMissing = async () => {
    if (!missingOpen) return;
    const target = missingOpen;
    setMissingOpen(null);
    dropFromSelection(target.id);
    try {
      await client.removeVideo(target.id);
      closeDetail(target.id);
      pushNotice({ kind: "info", message: `已将“${videoDisplayName(target)}”移入回收站` });
      invalidate();
    } catch (e) {
      // Same as confirmRemove: never leave behind a stale card that can only
      // fail again.
      dropStaleCard(target.id);
      pushNotice({ kind: "error", message: "移除失败", details: [String(e)] });
    }
  };

  // Like a video: the backend increments its counter (repeated likes stack).
  // The click only writes; the live query re-reads the count.
  const handleLike = useCallback(
    (id: number) => {
      client.likeVideo(id)
        .then(() => invalidate())
        .catch((e) => pushNotice({ kind: "error", message: "点赞失败", details: [String(e)] }));
    },
    [pushNotice],
  );

  // Identity of the infinite list. A different filter, sort, keyword or condition
  // selection is a different list, and each one remembers its loaded depth.
  // The view mode is deliberately not part of it: grid and list use the same
  // window, so switching between them keeps the same items on screen.
  const filterIdentity = filter.kind;
  const libraryKey = useMemo(
    () =>
      [
        "desktop:library",
        filterIdentity,
        debouncedKeyword,
        sortBy,
        sortDir,
        [...filters.tags].sort().join(","),
        [...filters.actors].sort().join(","),
        [...filters.disks].sort().join(","),
        [...filters.subtitles].sort().join(","),
      ].join("|"),
    [filterIdentity, debouncedKeyword, sortBy, sortDir, filters],
  );

  // A new list starts at its top, not at whatever offset the previous one had
  // scrolled to. The first render is skipped so the tab/scroll restore below is
  // not overridden, and a pending restore wins over this reset.
  const firstLibraryKey = useRef(true);
  useEffect(() => {
    if (firstLibraryKey.current) {
      firstLibraryKey.current = false;
      return;
    }
    const main = mainRef.current;
    if (main && pendingRestoreRef.current == null) main.scrollTo({ top: 0 });
  }, [libraryKey]);

  // Both views (grid/list) share the exact same data and interaction wiring.
  // `items` is passed separately: the 最近播放 view renders one instance per
  // age group. Declared after the handlers it references.
  const videoItemProps = {
    memoryKey: libraryKey,
    /* 多选撤销后只剩一个键盘游标；网格与列表共用这一份契约。 */
    focusedKey: focusedItemKey,
    onOpen: openDetail,
    onPlay: handleOpen,
    onContextMenu: (e: React.MouseEvent, v: Video) => {
      e.preventDefault();
      setMenu({ x: e.clientX, y: e.clientY, video: v });
    },
    onLike: handleLike,
    onToggleWatchLater: handleToggleWatchLater,
  };
  const gridItemProps = {
    ...videoItemProps,
    expandedKey: expandedCollection?.key ?? null,
    onToggleCollection: toggleCollection,
  };

  // The list's own heading. It is the one piece of the toolbar that says where
  // the reader is; the count beside it stays secondary text.
  const viewTitle =
    filter.kind === "recent"
      ? "最近播放"
      : filter.kind === "watchLater"
        ? "稍后再看"
        : "全部收藏";
  const viewCountText = filtering
    ? `匹配 ${shownVideos.length} / 共 ${videos.length} 个视频`
    : filter.kind === "watchLater"
      ? `${videos.length} 个视频 · 按加入时间倒序`
      : `${videos.length} 个视频`;

  // What <main> currently shows. The content error boundary uses it to recover
  // when the user navigates somewhere else, so a broken panel cannot trap them
  // on a dead screen.
  const contentKey =
    activeActorName != null
      ? `actor:${activeActorName}`
      : activeTab !== "library"
        ? `video:${activeTab}`
        : filter.kind === "playlists"
          ? `filter:playlists:${activePlaylistId}`
          : `filter:${filter.kind}`;

  // Visual strip entries: the library home, each actor group, and finally films
  // outside every actor group. Actor pages are opened from their group head
  // and never become strip entries.
  const tabStrip = useMemo<WorkspaceStripEntry[]>(() => {
    const item = (video: Video): WorkspaceTabItem => ({
      tab: video.id as WorkspaceTab,
      label: videoDisplayName(video),
    });
    const entries: WorkspaceStripEntry[] = [
      { kind: "tab", tab: { tab: "library", label: "影片库" } },
    ];
    for (const group of actorTabPlan.groups) {
      entries.push({
        kind: "group",
        group: {
          id: group.id,
          label: group.label,
          actorPageActive: group.actorPageActive,
          collapsed: collapsedTabGroups.has(group.id),
          tabs: group.tabs.map((video) => item(video)),
        },
      });
    }
    for (const video of actorTabPlan.ungrouped) {
      entries.push({ kind: "tab", tab: item(video) });
    }
    return entries;
  }, [actorTabPlan, collapsedTabGroups]);

  // Title shown in the tab context menu; the library tab is the home page.
  const tabMenuVideo = tabMenu && typeof tabMenu.tab === "number"
    ? detailTabs.find((tab) => tab.id === tabMenu.tab)
    : undefined;
  const tabMenuLabel = tabMenuVideo ? videoDisplayName(tabMenuVideo) : "影片库";
  const tabMenuIndex = tabMenu ? tabOrder.indexOf(tabMenu.tab) : -1;
  const tabMenuRightCount = tabMenuIndex < 0 ? 0 : tabOrder.length - tabMenuIndex - 1;
  // The video shown in the active detail tab, if the active tab is a video tab.
  const activeVideoTab = typeof activeTab === "number"
    ? detailTabs.find((tab) => tab.id === activeTab)
    : undefined;

  return (
    <div className="flex h-full flex-col" data-workspace-orientation={workspaceOrientation}>
      <TopBar
        canGoBack={backStack.length > 0}
        canGoForward={forwardStack.length > 0}
        onAddVideo={() => setAddSourceOpen(true)}
        onBack={goBack}
        onForward={goForward}
        onOpenHelp={() => onOpenSettings("guide")}
        onOpenSettings={() => onOpenSettings()}
      />

      {reports.length > 0 ? (
        <div className="px-5 pt-3">
          <ReportBanner reports={reports} onDismiss={dismissReports} />
        </div>
      ) : null}

      {!verticalTabs ? (
        <WorkspaceTabs
          active={activeTab}
          entries={tabStrip}
          onOpenActor={openActor}
          onSelect={selectTab}
          onClose={(tab) => {
            if (typeof tab === "number") closeDetail(tab);
          }}
          onContextMenu={(e, tab) => {
            e.preventDefault();
            e.stopPropagation();
            setTabMenu({ x: e.clientX, y: e.clientY, tab });
          }}
          onToggleGroup={toggleTabGroup}
        />
      ) : null}

      <div className={cn("flex min-h-0 flex-1", verticalTabs && "workspace-vertical")}>
        <Sidebar
          actorCount={libraryTotals.actors}
          collapsed={verticalTabs || filter.kind === "playlists"}
          filter={filter}
          footNote={sideFootNote}
          onSelect={selectFilter}
          playlistCount={playlists.length}
          totalCount={libraryTotals.total}
        />

        {verticalTabs ? (
          <VerticalWorkspaceTabs
            active={activeTab}
            entries={tabStrip}
            onOpenActor={openActor}
            onClose={(tab) => {
              if (typeof tab === "number") closeDetail(tab);
            }}
            onContextMenu={(e, tab) => {
              e.preventDefault();
              e.stopPropagation();
              setTabMenu({ x: e.clientX, y: e.clientY, tab });
            }}
            onSelect={selectTab}
            onToggleGroup={toggleTabGroup}
            onWidthChange={onWorkspaceRailWidthChange}
            width={workspaceRailWidth}
          />
        ) : null}

        <main ref={mainRef} className="min-w-0 flex-1 overflow-y-auto px-5 pb-8 pt-0 @container">
          {/* Nothing outside this boundary (sidebar, tabs, dialogs, toasts)
              should disappear because one panel failed to render. */}
          <ErrorBoundary scope="当前页面" resetKey={contentKey} variant="region">
          {activeActorName != null ? (
            <ActorFilmsView
              name={activeActorName}
              onAddToPlaylist={(video) => setPickerVideo(video)}
              onBack={() => selectFilter({ kind: "actors" })}
              onOpen={openDetail}
              onPlay={handleOpen}
              onContextMenu={(e, v) => {
                e.preventDefault();
                setMenu({ x: e.clientX, y: e.clientY, video: v });
              }}
              onNotify={(message, kind) => pushNotice({ kind, message })}
            />
          ) : activeTab !== "library" ? (
            activeVideoTab ? (
              <VideoDetailPanel
                video={activeVideoTab}
                onOpenSettings={onOpenSettings}
                onVideoChanged={invalidate}
                onSelectActor={openActor}
                onOpen={openDetail}
                onPlay={() => void handleOpen(activeVideoTab)}
                onToggleWatchLater={() => void setWatchLater(activeVideoTab)}
                onAddToPlaylist={(video) => setPickerVideo(video)}
                onAction={(action) => handleDetailAction(action, activeVideoTab)}
              />
            ) : null
          ) : filter.kind === "playlists" ? (
            <PlaylistsView
              activeId={activePlaylistId}
              error={playlistIndex.error}
              loading={playlistIndex.loading}
              onActiveChange={setActivePlaylistId}
              onContextMenu={(e, v) => {
                e.preventDefault();
                setMenu({ x: e.clientX, y: e.clientY, video: v });
              }}
              onGoLibrary={() => selectFilter({ kind: "all" })}
              onNotify={pushNotice}
              onOpenDetail={openDetail}
              onPickVideo={(video) => setPickerVideo(video)}
              onPlay={handleOpen}
              onToggleWatchLater={(video) => void setWatchLater(video)}
              playlists={playlists}
              reload={playlistIndex.reload}
            />
          ) : filter.kind === "highlights" ? (
            <HighlightsGalleryView
              filters={highlightFilters}
              keyword={highlightKeyword}
              kind={highlightKind}
              onFiltersChange={setHighlightFilters}
              onKeywordChange={setHighlightKeyword}
              onKindChange={setHighlightKind}
              onOpenDetail={openDetail}
              onPlay={handleOpen}
            />
          ) : filter.kind === "tasks" ? (
            <TaskBoard
              onNotify={(message, kind) => pushNotice({ kind, message })}
              onOpen={openDetail}
              onOpenLibrary={() => selectFilter({ kind: "all" })}
            />
          ) : filter.kind === "actors" ? (
            <ActorIndexView
              onOpenActor={openActor}
              onMerged={handleActorsMerged}
              onNotify={(message, kind) => pushNotice({ kind, message })}
            />
          ) : filter.kind === "duplicates" ? (
            <DuplicateView
              onOpen={openDetail}
              onContextMenu={(e, v) => {
                e.preventDefault();
                setMenu({ x: e.clientX, y: e.clientY, video: v });
              }}
              onResolved={handleDuplicatesResolved}
              onNotify={(message, kind) => pushNotice({ kind, message })}
            />
          ) : filter.kind === "trash" ? (
            <TrashView
              onNotify={pushNotice}
              onOpenSettings={onOpenSettings}
            />
          ) : (
            <>
              <LibraryToolbar
                canDraw={drawPool.length > 0}
                countText={viewCountText}
                filterCount={filterCount(filters)}
                keyword={keyword}
                onClearFilters={clearViewFilters}
                onDraw={() => randomPick.draw()}
                onKeyword={setKeyword}
                onOpenFilters={() => setFilterOpen(true)}
                onReload={() => invalidate()}
                onSortChange={handleSortChange}
                onViewChange={handleViewChange}
                queueMode={filter.kind === "watchLater"}
                searchInputRef={searchInputRef}
                sortBy={sortBy}
                sortDir={sortDir}
                title={viewTitle}
                view={view}
              />
              {filtering ? (
                <FilterChips
                  className="mb-2"
                  disks={diskOptions}
                  filters={filters}
                  onChange={setFilters}
                  onClear={clearViewFilters}
                />
              ) : null}
              {loading ? (
                <div className="flex h-full min-h-[320px] items-center justify-center">
                  <Spinner label="正在读取收藏库…" size="lg" />
                </div>
              ) : library.error ? (
                <EmptyState
                  actions={
                    <Button onClick={() => void library.reload()} size="sm">
                      重试
                    </Button>
                  }
                  className="min-h-[320px]"
                  description={library.error}
                  title="读取收藏库失败"
                />
              ) : filter.kind === "recent" && !keyword.trim() && videos.length === 0 ? (
                <EmptyState
                  actions={
                    <Button onClick={() => selectFilter({ kind: "all" })} size="sm">
                      去收藏库看看
                    </Button>
                  }
                  className="min-h-[320px]"
                  description="播放过的视频会按 1 天、3 天、7 天、14 天分组出现在这里"
                  title="还没有播放记录"
                />
              ) : filter.kind === "watchLater" && !keyword.trim() && videos.length === 0 ? (
                <EmptyState
                  actions={
                    <Button
                      onClick={() => {
                        clearViewFilters();
                        selectFilter({ kind: "all" });
                      }}
                      size="sm"
                      variant="primary"
                    >
                      去全部收藏
                    </Button>
                  }
                  className="min-h-[320px]"
                  description="在收藏库的卡片、详情页或右键菜单中加入稍后再看；队列为空时，这里会安静地等你回来。"
                  icon={<Icon className="size-8 text-[var(--accent-text)]" name="clock" />}
                  title="还没有稍后再看的影片"
                />
              ) : videos.length === 0 ? (
                <EmptyState
                  actions={
                    keyword.trim() ? (
                      <Button onClick={() => setKeyword("")} size="sm">
                        清空搜索
                      </Button>
                    ) : (
                      <Button onClick={() => setAddSourceOpen(true)} size="sm" variant="primary">
                        添加视频
                      </Button>
                    )
                  }
                  className="min-h-[320px]"
                  description={
                    keyword.trim()
                      ? `没有标题、番号或演员匹配“${keyword.trim()}”的视频`
                      : "把视频文件或文件夹拖进窗口，或者点右上角「添加视频」。收藏只记路径，不会移动文件。"
                  }
                  title={keyword.trim() ? "没有匹配的影片" : "还没有收藏"}
                />
              ) : shownVideos.length === 0 ? (
                <EmptyState
                  actions={
                    <Button
                      onClick={() => {
                        clearViewFilters();
                        if (keyword.trim() !== "") setKeyword("");
                      }}
                      size="sm"
                    >
                      清除筛选与搜索
                    </Button>
                  }
                  className="min-h-[320px]"
                  description={filterSummary || "没有符合当前筛选条件的视频"}
                  title="没有匹配的影片"
                />
              ) : filter.kind === "recent" ? (
                <RecentlyPlayedView groups={recentGroups} view={view} {...gridItemProps} />
              ) : view === "grid" ? (
                <VideoGrid items={shownItems} {...gridItemProps} />
              ) : (
                <VideoList items={shownItems} {...videoItemProps} />
              )}
            </>
          )}
          </ErrorBoundary>
        </main>
      </div>

      {expandedItem && expandedCollection ? (
        <CollectionPanel
          anchor={expandedCollection.anchor}
          item={expandedItem}
          onAddToPlaylist={(video) => setPickerVideo(video)}
          onClose={closeCollection}
          onContextMenu={(e, v) => {
            e.preventDefault();
            setMenu({ x: e.clientX, y: e.clientY, video: v });
          }}
          onOpen={openDetail}
          onPlay={handleOpen}
          onToggleWatchLater={handleToggleWatchLater}
          scrim={expandedCollection.scrim}
        />
      ) : null}

      {pickerVideo ? (
        <AddToPlaylistDialog
          onClose={() => setPickerVideo(null)}
          onDone={(message) => {
            setPickerVideo(null);
            pushNotice({ kind: membershipToastKind(message), message });
          }}
          playlists={playlists}
          video={pickerVideo}
        />
      ) : null}

      {dragActive && <DropOverlay />}

      <AddSourceDialog
        open={addSourceOpen}
        onPickLocal={() => void handleAddLocal()}
        onPickFolder={() => void handleAddFolder()}
        onPickCloud={handleAddCloud}
        cloud={{
          count: cloudQuery.data?.filter((c) => c.enabled).length ?? 0,
          onlineCount: cloudQuery.data?.filter((c) => c.enabled && c.online).length ?? 0,
          loading: cloudQuery.loading,
          error: cloudQuery.error,
        }}
        onClose={() => setAddSourceOpen(false)}
      />

      <CloudBrowserDialog
        open={cloudBrowserOpen}
        onClose={() => setCloudBrowserOpen(false)}
        onOpenSettings={() => onOpenSettings("cloud")}
        onAdded={handleCloudAdded}
      />

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          video={menu.video}
          onAction={handleMenuAction}
          onClose={() => setMenu(null)}
        />
      )}

      <FilterDialog
        actors={actorOptions}
        disks={diskOptions}
        filters={filters}
        hiddenTags={hiddenTags}
        onChange={setFilters}
        onClearHiddenTags={clearHiddenTags}
        onClose={() => setFilterOpen(false)}
        onReset={clearViewFilters}
        onUnhideTag={unhideTag}
        open={filterOpen}
        subtitles={subtitleOptions}
        tags={tagOptions}
      />

      {tabMenu && (
        <TabContextMenu
          x={tabMenu.x}
          y={tabMenu.y}
          tab={tabMenu.tab}
          label={tabMenuLabel}
          tabCount={detailTabs.length}
          rightCount={tabMenuRightCount}
          onAction={handleTabMenuAction}
          onClose={() => setTabMenu(null)}
        />
      )}

      {removeTarget && (
        <ConfirmDialog
          title="移入回收站"
          message={`确定将“${videoDisplayName(removeTarget)}”移入回收站吗？\n\n可随时从回收站恢复；原始视频文件不会被删除。`}
          confirmLabel="移入回收站"
          cancelLabel="取消"
          danger
          onConfirm={() => void confirmRemove()}
          onCancel={() => setRemoveTarget(null)}
        />
      )}

      {missingOpen && (
        <ConfirmDialog
          title="文件缺失"
          message={`找不到文件：\n${missingOpen.path}\n\n要将其移入回收站吗？`}
          confirmLabel="移入回收站"
          cancelLabel="保留"
          danger
          onConfirm={() => void confirmRemoveMissing()}
          onCancel={() => setMissingOpen(null)}
        />
      )}

      {editVideo && (
        <EditVideoDialog
          video={editVideo}
          onClose={() => setEditVideo(null)}
          onSaved={(v) => {
            // Keep the dialog's own copy current (clearing likes happens in
            // place); the grid, the sidebar and any open video tab follow the
            // write through the live query.
            setEditVideo(v);
            invalidate();
          }}
        />
      )}

      <RandomPickDialog
        onClose={randomPick.close}
        onDrawNext={randomPick.drawNext}
        onOpenDetail={(video) => {
          randomPick.close();
          openDetail(video);
        }}
        onPlay={(video) => {
          randomPick.close();
          void handleOpen(video);
        }}
        poolSize={drawPool.length}
        video={randomPick.current}
      />

      <ToastStack toasts={toasts} onDismiss={dismissToast} />
    </div>
  );
}
