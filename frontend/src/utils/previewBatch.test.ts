import { describe, expect, it } from "vitest";
import { makePreviewBatchState } from "../test/fixtures";
import {
  formatBatchCount,
  formatBatchDuration,
  previewBatchPercent,
  previewBatchPhase,
} from "./previewBatch";

describe("previewBatchPhase", () => {
  it("maps a finished scan with no videos to the empty state", () => {
    expect(previewBatchPhase(makePreviewBatchState({ status: "done", total: 0, checked: 0 }))).toBe(
      "empty",
    );
  });

  it("keeps a finished scan with processed videos in the done state", () => {
    expect(
      previewBatchPhase(makePreviewBatchState({ status: "done", total: 12, checked: 12 })),
    ).toBe("done");
  });

  it("keeps off and paused distinct from running and error", () => {
    expect(previewBatchPhase(makePreviewBatchState({ status: "off", auto: false }))).toBe("off");
    expect(previewBatchPhase(makePreviewBatchState({ status: "paused" }))).toBe("paused");
    expect(previewBatchPhase(makePreviewBatchState({ status: "running" }))).toBe("running");
    expect(
      previewBatchPhase(makePreviewBatchState({ status: "error", auto: true, error: "磁盘不可写" })),
    ).toBe("error");
  });
});

describe("previewBatchPercent", () => {
  it("rounds and clamps progress to a whole 0–100 percentage", () => {
    expect(previewBatchPercent(makePreviewBatchState({ total: 3, checked: 1 }))).toBe(33);
    expect(previewBatchPercent(makePreviewBatchState({ total: 3, checked: 3 }))).toBe(100);
    expect(previewBatchPercent(makePreviewBatchState({ total: 3, checked: 99 }))).toBe(100);
  });

  it("reports 100 for a finished empty scan and 0 while totals are unknown", () => {
    expect(previewBatchPercent(makePreviewBatchState({ status: "done", total: 0, checked: 0 }))).toBe(
      100,
    );
    expect(previewBatchPercent(makePreviewBatchState({ status: "running", total: 0, checked: 0 }))).toBe(
      0,
    );
  });
});

describe("formatBatchDuration", () => {
  it("rounds sub-hour durations to whole minutes", () => {
    expect(formatBatchDuration(20_000)).toBe("约 1 分钟");
    expect(formatBatchDuration(18 * 60_000)).toBe("约 18 分钟");
  });

  it("keeps the remaining minutes once an hour has passed", () => {
    expect(formatBatchDuration(42 * 60_000)).toBe("约 42 分钟");
    expect(formatBatchDuration(100 * 60_000)).toBe("约 1 小时 40 分钟");
    expect(formatBatchDuration(120 * 60_000)).toBe("约 2 小时");
  });

  it("returns an empty string while the duration is unknown", () => {
    expect(formatBatchDuration(0)).toBe("");
    expect(formatBatchDuration(-5)).toBe("");
  });
});

describe("formatBatchCount", () => {
  it("separates thousands and never prints negatives", () => {
    expect(formatBatchCount(1423)).toBe("1,423");
    expect(formatBatchCount(-2)).toBe("0");
  });
});
