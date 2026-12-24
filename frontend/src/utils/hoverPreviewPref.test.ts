import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  HOVER_PREVIEW_STORAGE,
  readHoverPreviewEnabled,
  subscribeHoverPreview,
  writeHoverPreviewEnabled,
} from "./hoverPreviewPref";

let unsubscribe: (() => void) | null = null;

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  unsubscribe?.();
  unsubscribe = null;
});

describe("hover preview preference", () => {
  it("starts enabled when nothing was saved or the value is malformed", () => {
    expect(readHoverPreviewEnabled()).toBe(true);
    localStorage.setItem(HOVER_PREVIEW_STORAGE, "maybe");
    expect(readHoverPreviewEnabled()).toBe(true);
  });

  it("turning it off persists and notifies mounted views", () => {
    const listener = vi.fn();
    unsubscribe = subscribeHoverPreview(listener);

    writeHoverPreviewEnabled(false);

    expect(readHoverPreviewEnabled()).toBe(false);
    expect(listener).toHaveBeenCalledTimes(1);

    writeHoverPreviewEnabled(true);

    expect(readHoverPreviewEnabled()).toBe(true);
    expect(listener).toHaveBeenCalledTimes(2);
  });
});
