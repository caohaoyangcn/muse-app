import { describe, expect, it } from "vitest";

import { makePreviewState, makeVideo } from "../test/fixtures";
import { videoPreviewURL } from "./format";
import { videoPreviewEligible } from "./preview";

describe("videoPreviewEligible", () => {
  it("allows a local available favorite", () => {
    expect(videoPreviewEligible(makeVideo())).toBe(true);
  });

  it("skips missing, detached, remote and deleted favorites", () => {
    expect(videoPreviewEligible(makeVideo({ status: "missing" }))).toBe(false);
    expect(videoPreviewEligible(makeVideo({ volumeOffline: true }))).toBe(false);
    expect(videoPreviewEligible(makeVideo({ sourceId: 2 }))).toBe(false);
    expect(videoPreviewEligible(makeVideo({ deletedAt: 1 }))).toBe(false);
  });
});

describe("videoPreviewURL", () => {
  it("points at the cached preview file with its update version", () => {
    const state = makePreviewState({ mediaPath: "previews/pv-7.mp4", updatedAt: 1700000000123 });

    expect(videoPreviewURL(state)).toBe("/previews/pv-7.mp4?v=1700000000123");
  });

  it("has no URL when the state is not ready", () => {
    expect(videoPreviewURL(makePreviewState({ status: "pending", mediaPath: "" }))).toBe("");
  });
});
