import { useSyncExternalStore } from "react";

import {
  readHoverPreviewEnabled,
  subscribeHoverPreview,
} from "../utils/hoverPreviewPref";

/** Desktop hover-preview preference, reactive across cards and settings. */
export function useHoverPreviewPref(): boolean {
  return useSyncExternalStore(
    subscribeHoverPreview,
    readHoverPreviewEnabled,
    readHoverPreviewEnabled,
  );
}
