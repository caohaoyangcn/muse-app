import { describe, expect, it } from "vitest";

import type { SubtitlePipelineState, VideoSubtitleState } from "../types";
import {
  subtitlePercent,
  subtitlePhase,
  subtitlePipelineSummary,
  subtitleSidecarNames,
  subtitleSummary,
} from "./subtitle";

function state(overrides: Partial<VideoSubtitleState> = {}): VideoSubtitleState {
  return { pipelinePaused: false, ...overrides };
}

type SubtitleTask = NonNullable<VideoSubtitleState["task"]>;

const baseTask = {
  id: 1,
  type: "subtitle",
  state: "running",
  progress: { done: 1, total: 3, failed: 0, unit: "段", current: "语音识别 · 第 1/3 段" },
} as unknown as SubtitleTask;

const taskWithState = (state: string): SubtitleTask =>
  ({ ...baseTask, state }) as unknown as SubtitleTask;

const baseRecord = {
  videoId: 7,
  status: "ready",
  language: "ja",
  hasJa: true,
  hasZh: true,
  durationMs: 1000,
  segmentCount: 1284,
  progress: 1,
  createdAt: 1,
  updatedAt: 1,
  sidecarFiles: ["D:\\lib\\SSIS-001.ja.srt", "D:\\lib\\SSIS-001.zh.srt"],
} as unknown as NonNullable<VideoSubtitleState["record"]>;

describe("subtitlePhase", () => {
  it("is idle without a record or task", () => {
    expect(subtitlePhase(null)).toBe("idle");
    expect(subtitlePhase(state())).toBe("idle");
  });

  it("prefers an active task over a ready record", () => {
    expect(
      subtitlePhase(state({ record: baseRecord, task: taskWithState("queued") })),
    ).toBe("queued");
    expect(subtitlePhase(state({ record: baseRecord, task: baseTask }))).toBe("running");
    expect(
      subtitlePhase(state({ record: baseRecord, task: taskWithState("paused") })),
    ).toBe("paused");
  });

  it("falls back to the durable record", () => {
    const finished = taskWithState("finished");
    expect(subtitlePhase(state({ record: baseRecord, task: finished }))).toBe("ready");
    expect(
      subtitlePhase(state({ record: { ...baseRecord, status: "partial" }, task: finished })),
    ).toBe("partial");
    expect(
      subtitlePhase(state({ record: { ...baseRecord, status: "failed" }, task: finished })),
    ).toBe("failed");
    expect(
      subtitlePhase(state({ record: { ...baseRecord, status: "cancelled" }, task: finished })),
    ).toBe("idle");
  });
});

describe("subtitlePercent", () => {
  it("uses task progress while active", () => {
    expect(
      subtitlePercent(state({ record: baseRecord, task: { ...baseTask, progress: { done: 1, total: 3, failed: 0, unit: "段", current: "" } } as SubtitleTask })),
    ).toBe(33);
  });

  it("uses record progress and completion fallbacks", () => {
    const finished = { ...baseTask, state: "finished" } as VideoSubtitleState["task"];
    expect(
      subtitlePercent(state({ record: { ...baseRecord, progress: 0.42 }, task: finished })),
    ).toBe(42);
    expect(subtitlePercent(state({ record: baseRecord, task: finished }))).toBe(100);
    expect(subtitlePercent(state({ record: { ...baseRecord, status: "failed", progress: 0 } }))).toBeNull();
  });
});

describe("sidecar names and summaries", () => {
  it("shows basenames of sidecars written next to the video", () => {
    expect(subtitleSidecarNames(state({ record: baseRecord }))).toEqual([
      "SSIS-001.ja.srt",
      "SSIS-001.zh.srt",
    ]);
  });

  it("summarizes ready and partial records", () => {
    expect(subtitleSummary(state({ record: baseRecord }))).toContain("1,284 条");
    expect(
      subtitleSummary(state({ record: { ...baseRecord, status: "partial", hasZh: false } })),
    ).toContain("未生成中文字幕");
  });

  it("summarizes the pipeline pause switch", () => {
    const pipeline = (overrides: Partial<SubtitlePipelineState>): SubtitlePipelineState => ({
      paused: false,
      queued: 0,
      running: 0,
      pausedTasks: 0,
      ready: 0,
      partial: 0,
      failed: 0,
      ...overrides,
    });
    expect(subtitlePipelineSummary(pipeline({ paused: true, pausedTasks: 2 }))).toContain("2 条等待继续");
    expect(subtitlePipelineSummary(pipeline({ running: 1, queued: 2 }))).toContain("2 条排队");
    expect(subtitlePipelineSummary(pipeline({}))).toBe("");
  });
});
