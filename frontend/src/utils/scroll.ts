/**
 * Scrolls the pane that contains `from` back to the top.
 *
 * Desktop lists live inside the window or a tab pane, while the phone scrolls
 * each screen in its own `.scroll-area`. Walking up to the first element that
 * actually owns vertical overflow covers both shells without a platform prop.
 */
export function scrollToTop(from: HTMLElement | null): void {
  let node = from;
  while (node) {
    const overflowY = getComputedStyle(node).overflowY;
    if (overflowY === "auto" || overflowY === "scroll") {
      node.scrollTo({ top: 0, behavior: "smooth" });
      return;
    }
    node = node.parentElement;
  }
  window.scrollTo({ top: 0, behavior: "smooth" });
}
