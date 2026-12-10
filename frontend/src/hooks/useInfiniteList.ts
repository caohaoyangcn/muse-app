import { useCallback, useEffect, useRef, useState, type RefObject } from "react";

/** First batch on desktop, and the size of every later batch. */
export const DESKTOP_BATCH_SIZE = 60;
/** First batch on the phone, and the size of every later batch. */
export const MOBILE_BATCH_SIZE = 24;

/** How many list identities keep their loaded depth; the least recent is dropped. */
const LOAD_MEMORY_LIMIT = 64;
const LOAD_MEMORY = new Map<string, number>();

/**
 * One frame-ish of deferral so the status bar can paint before a 60-card batch
 * lands. This is not fake network latency; it keeps the spinner from being
 * skipped when the next batch is appended synchronously.
 */
const LOAD_DELAY_MS = 60;

function rememberedCount(key: string): number | undefined {
  return LOAD_MEMORY.get(key);
}

function rememberCount(key: string, count: number): void {
  LOAD_MEMORY.delete(key);
  LOAD_MEMORY.set(key, count);
  while (LOAD_MEMORY.size > LOAD_MEMORY_LIMIT) {
    const oldest = LOAD_MEMORY.keys().next().value;
    if (oldest === undefined) break;
    LOAD_MEMORY.delete(oldest);
  }
}

function clampCount(count: number, total: number): number {
  return Math.min(Math.max(0, count), Math.max(0, total));
}

function initialCount(key: string, total: number, batchSize: number): number {
  return clampCount(rememberedCount(key) ?? batchSize, total);
}

function batchesToReach(index: number, total: number, batchSize: number): number {
  return Math.min(total, Math.ceil((index + 1) / batchSize) * batchSize);
}

export interface InfiniteListOptions {
  /** Items in the list after sorting and filtering. */
  total: number;
  /** Identity of the list (filters, sort, keyword), used for depth memory. */
  listKey: string;
  /** Items rendered per batch. */
  batchSize?: number;
  /** Item index a keyboard selection just moved to. The loaded window grows
   *  until the item is rendered. */
  revealIndex?: number | null;
  /** Sentinel placed after the rendered items; observing it triggers the next
   *  batch about two screens before the end. */
  sentinelRef?: RefObject<HTMLElement | null>;
}

export interface InfiniteListState {
  /** Number of items currently rendered from the start of the list. */
  loadedCount: number;
  /** There are items beyond the rendered window. */
  hasMore: boolean;
  /** A batch is being appended (or about to be). */
  isLoading: boolean;
  /** Append the next batch. Safe to call repeatedly; no-ops at the end. */
  loadMore: () => void;
}

export function useInfiniteList({
  total,
  listKey,
  batchSize = DESKTOP_BATCH_SIZE,
  revealIndex = null,
  sentinelRef,
}: InfiniteListOptions): InfiniteListState {
  // The key travels with the count so a list that changes identity can never
  // read (or file) its depth under the wrong one. Like the old page memory, the
  // remembered count stays unclamped so an empty first read does not erase it.
  const [staged, setStagedState] = useState(() => ({
    key: listKey,
    count: rememberedCount(listKey) ?? batchSize,
  }));
  const stagedRef = useRef(staged);
  stagedRef.current = staged;
  const totalRef = useRef(total);
  totalRef.current = total;
  const [isLoading, setIsLoading] = useState(false);
  const loadingRef = useRef(false);
  const timerRef = useRef<number | null>(null);

  const loadedCount =
    staged.key === listKey
      ? clampCount(staged.count, total)
      : initialCount(listKey, total, batchSize);
  const hasMore = loadedCount < total;

  const commit = useCallback(
    (target: number) => {
      const max = Math.max(0, totalRef.current);
      const current = stagedRef.current;
      const from =
        current.key === listKey
          ? clampCount(current.count, max)
          : initialCount(listKey, max, batchSize);
      const next = clampCount(Math.max(from, target), max);
      if (next === from && current.key === listKey) return;

      const stagedNext = { key: listKey, count: next };
      stagedRef.current = stagedNext;
      rememberCount(listKey, next);
      setStagedState(stagedNext);
    },
    [batchSize, listKey],
  );

  const loadMore = useCallback(() => {
    if (loadingRef.current) return;
    const max = Math.max(0, totalRef.current);
    const current = stagedRef.current;
    const from =
      current.key === listKey
        ? clampCount(current.count, max)
        : initialCount(listKey, max, batchSize);
    if (from >= max) return;

    loadingRef.current = true;
    setIsLoading(true);
    timerRef.current = window.setTimeout(() => {
      timerRef.current = null;
      loadingRef.current = false;
      commit(from + batchSize);
      setIsLoading(false);
    }, LOAD_DELAY_MS);
  }, [batchSize, commit, listKey]);

  // A pending batch belongs to the list that asked for it. Leaving that list
  // cancels it instead of appending the old batch under the new identity.
  useEffect(() => {
    if (timerRef.current != null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
    loadingRef.current = false;
    setIsLoading(false);
  }, [listKey]);

  useEffect(
    () => () => {
      if (timerRef.current != null) window.clearTimeout(timerRef.current);
    },
    [],
  );

  // Observe the sentinel instead of listening to every scroll pixel. A 600px
  // margin starts the next batch about two screens before the list ends.
  useEffect(() => {
    const node = sentinelRef?.current;
    if (!node || !hasMore || isLoading) return;
    if (typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) loadMore();
      },
      { rootMargin: "600px 0px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [sentinelRef, hasMore, isLoading, loadedCount, loadMore]);

  // Keyboard selection can jump past the rendered window; grow it until the
  // item is present. The initial value is recorded so mounting never overrides
  // a restored depth.
  const revealed = useRef<number | null>(revealIndex);
  useEffect(() => {
    if (revealIndex == null) {
      revealed.current = null;
      return;
    }
    if (revealIndex === revealed.current) return;
    revealed.current = revealIndex;
    if (revealIndex < 0 || revealIndex >= totalRef.current) return;
    const needed = batchesToReach(revealIndex, totalRef.current, batchSize);
    if (needed > loadedCount) commit(needed);
  }, [revealIndex, batchSize, loadedCount, commit]);

  return { loadedCount, hasMore, isLoading, loadMore };
}
