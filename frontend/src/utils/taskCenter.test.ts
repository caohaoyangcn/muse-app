import { describe, expect, it } from "vitest";

import { makeTask, makeVideo } from "../test/fixtures";
import type { TaskCenterItem } from "../types";
import {
  buildTaskQuery,
  EMPTY_TASK_FILTERS,
  groupTasksByVideo,
  TASK_TYPE_ORDER,
  taskCanCancel,
  taskCanRetry,
  taskCurrentText,
  taskFilterCount,
  taskDisplayStatus,
  taskProgressPercent,
} from "./taskCenter";

function makeItem(task = makeTask(), video = makeVideo()): TaskCenterItem {
  return { task, video };
}

describe("groupTasksByVideo", () => {
  it("keeps independent tasks in sorted order under their favorite and isolates actor tasks", () => {
    const video = makeVideo({ id: 42, javCode: "ABC-123", fileName: "ABC-123.mp4" });
    const items = [
      makeItem(makeTask({ id: 1, videoId: 42, updatedAt: 100 }), video),
      {
        task: makeTask({
          id: 3,
          type: "actor_fill",
          subjectKind: "actor",
          subjectId: "葵つかさ",
          subjectTitle: "葵つかさ",
          updatedAt: 50,
        }),
      },
      makeItem(
        makeTask({ id: 2, type: "title_translation", videoId: 42, updatedAt: 200 }),
        video,
      ),
    ];

    const groups = groupTasksByVideo(items);
    const film = groups[0];
    const actor = groups[1];

    expect(groups).toHaveLength(2);
    expect(film?.videoId).toBe(42);
    expect(film?.tasks.map((item) => item.task.id)).toEqual([1, 2]);
    expect(film?.tasks.every((item) => item.task.videoId === 42)).toBe(true);
    expect(actor?.key).toBe("subject:actor:葵つかさ");
    expect(actor?.video).toBeUndefined();
    expect(actor?.code).toBe("演员");
    expect(actor?.tasks.map((item) => item.task.id)).toEqual([3]);
  });
});

describe("taskDisplayStatus", () => {
  it.each([
    [{ state: "queued" }, "queued"],
    [{ state: "running" }, "running"],
    [{ state: "waiting" }, "waiting"],
    [{ state: "paused" }, "paused"],
    [{ state: "cancelling" }, "cancelling"],
    [{ state: "finished", outcome: "succeeded" }, "succeeded"],
    [{ state: "finished", outcome: "partial" }, "partial"],
    [{ state: "finished", outcome: "failed" }, "failed"],
    [{ state: "finished", outcome: "cancelled" }, "cancelled"],
  ] as const)("maps %o to %s", (overrides, expected) => {
    expect(taskDisplayStatus(makeTask(overrides))).toBe(expected);
  });
});

describe("taskCanRetry", () => {
  it.each([
    [{ state: "queued" }, false],
    [{ state: "running" }, false],
    [{ state: "paused" }, false],
    [{ state: "cancelling" }, false],
    [{ state: "finished" }, false],
    [{ state: "finished", outcome: "" }, false],
    [{ state: "finished", outcome: "succeeded" }, false],
    [{ state: "finished", outcome: "partial" }, true],
    [{ state: "finished", outcome: "failed" }, true],
    [{ state: "finished", outcome: "cancelled" }, true],
  ] as const)("maps %o to %s", (overrides, expected) => {
    expect(taskCanRetry(makeTask(overrides))).toBe(expected);
  });
});

describe("waiting JavDB tasks", () => {
  it("can still be cancelled while parked on the browser extension", () => {
    expect(taskCanCancel(makeTask({ state: "waiting" }))).toBe(true);
    expect(taskCanCancel(makeTask({ state: "finished", outcome: "succeeded" }))).toBe(false);
  });

  it("explains that the task is waiting for external collection", () => {
    expect(taskCurrentText(makeTask({ state: "waiting" }))).toBe(
      "打开该作品的 JavDB 详情页后自动采集",
    );
  });
});

describe("buildTaskQuery", () => {
  it("omits empty filters and carries pagination", () => {
    expect(buildTaskQuery({ ...EMPTY_TASK_FILTERS, keyword: "   " }, 200, 40)).toEqual({
      keyword: undefined,
      types: undefined,
      statuses: undefined,
      triggers: undefined,
      retryable: undefined,
      sort: "updated_desc",
      limit: 200,
      offset: 40,
    });
  });

  it("trims the keyword and preserves selected filters", () => {
    const query = buildTaskQuery(
      {
        keyword: "  abc-123 ",
        types: ["scrape"],
        statuses: ["failed", "running"],
        triggers: ["rule"],
        retryable: true,
        sort: "failed",
      },
      50,
    );

    expect(query).toMatchObject({
      keyword: "abc-123",
      types: ["scrape"],
      statuses: ["failed", "running"],
      triggers: ["rule"],
      retryable: true,
      sort: "failed",
      limit: 50,
      offset: 0,
    });
  });

  it("sends the retryable filter only when it is enabled", () => {
    expect(buildTaskQuery(EMPTY_TASK_FILTERS, 200).retryable).toBeUndefined();
    expect(
      buildTaskQuery({ ...EMPTY_TASK_FILTERS, retryable: true }, 200).retryable,
    ).toBe(true);
  });
});

describe("taskFilterCount", () => {
  it("counts the retryable toggle with the other active conditions", () => {
    expect(taskFilterCount(EMPTY_TASK_FILTERS)).toBe(0);
    expect(
      taskFilterCount({
        ...EMPTY_TASK_FILTERS,
        statuses: ["failed"],
        retryable: true,
      }),
    ).toBe(2);
  });
});

describe("taskProgressPercent", () => {
  it("returns null while a task has no known total", () => {
    expect(
      taskProgressPercent(makeTask({ state: "running", progress: { done: 3, total: 0, failed: 0 } })),
    ).toBeNull();
  });

  it("returns 100 for a successfully finished task without a total", () => {
    expect(
      taskProgressPercent(
        makeTask({
          state: "finished",
          outcome: "succeeded",
          progress: { done: 0, total: 0, failed: 0 },
        }),
      ),
    ).toBe(100);
  });

  it("rounds a known ratio to a percentage", () => {
    expect(
      taskProgressPercent(makeTask({ progress: { done: 1, total: 3, failed: 0 } })),
    ).toBe(33);
  });
});

describe("TASK_TYPE_ORDER", () => {
  it("does not surface retired scans or highlights as task types", () => {
    expect(TASK_TYPE_ORDER).not.toContain("content_scan");
    expect(TASK_TYPE_ORDER).not.toContain("file_scan");
    expect(TASK_TYPE_ORDER).not.toContain("highlight");
  });
});
