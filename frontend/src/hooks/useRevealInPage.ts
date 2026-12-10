import { useEffect, useRef, type RefObject } from "react";

/**
 * Scrolls a keyboard-selected item into view once its page is mounted.
 *
 * The desktop grid and list let the arrow keys move the single selection across
 * the whole list. `useInfiniteList` grows the rendered window when the selection
 * moves past it; this hook waits for that item to appear and then brings it into
 * the viewport. It acts only on a change of `revealIndex`, so loading a batch
 * never yanks the pane to a selection the user did not just move to.
 */
export function useRevealInPage({
  listRef,
  items,
  startIndex,
  endIndex,
  revealIndex,
}: {
  /** The rendered page's wrapper, searched for `data-video-id`. */
  listRef: RefObject<HTMLElement | null>;
  /** The full list, indexed by `revealIndex`. */
  items: readonly { id: number }[];
  startIndex: number;
  endIndex: number;
  revealIndex: number | null;
}): void {
  const pending = useRef<number | null>(null);
  const firstRun = useRef(true);

  useEffect(() => {
    if (firstRun.current) {
      firstRun.current = false;
      return;
    }
    if (revealIndex != null) pending.current = revealIndex;
  }, [revealIndex]);

  useEffect(() => {
    const target = pending.current;
    if (target == null || target < startIndex || target >= endIndex) return;
    const item = items[target];
    if (!item) return;
    const element = listRef.current?.querySelector<HTMLElement>(`[data-video-id="${item.id}"]`);
    if (!element) return;
    pending.current = null;
    element.scrollIntoView({ block: "nearest" });
  }, [listRef, items, startIndex, endIndex]);
}
