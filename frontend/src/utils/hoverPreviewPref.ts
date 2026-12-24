// Desktop hover-preview preference. It is a per-device UI choice with no LAN
// meaning: the LAN mobile shell has its own long-press gesture and ignores it.
// A blocked or full localStorage falls back to enabled instead of breaking the
// cards.

export const HOVER_PREVIEW_STORAGE = "muse.hoverPreview";

const listeners = new Set<() => void>();

/** Default on; only an explicit false-like value turns hover previews off. */
export function readHoverPreviewEnabled(): boolean {
  try {
    const raw = localStorage.getItem(HOVER_PREVIEW_STORAGE);
    return raw !== "false" && raw !== "0" && raw !== "off";
  } catch {
    return true;
  }
}

export function writeHoverPreviewEnabled(enabled: boolean): void {
  try {
    localStorage.setItem(HOVER_PREVIEW_STORAGE, enabled ? "true" : "false");
  } catch {
    /* storage unavailable; the choice still applies to mounted views */
  }
  for (const listener of listeners) listener();
}

export function subscribeHoverPreview(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}
