import { describe, expect, it } from "vitest";

import type { BackupActiveTask, BackupRun, BackupState } from "../types";
import {
  backupPageState,
  backupProgressPercent,
  backupRunKind,
  latestFailedRun,
  latestSuccessRun,
  restoreStepForPhase,
  shortSnapshotId,
} from "./backup";

function makeState(overrides: Partial<BackupState> = {}): BackupState {
  return {
    enabled: true,
    intervalHours: 24,
    target: {
      kind: "r2",
      name: "Cloudflare R2",
      localPath: "",
      accountId: "acct",
      bucket: "muse-backup",
      prefix: "muse-backup",
      accessKeyId: "AKIA",
      hasSecret: true,
      endpoint: "s3:https://acct.r2.cloudflarestorage.com/muse-backup/muse-backup/device",
    },
    deviceId: "device",
    deviceName: "DESKTOP-TEST",
    restic: { available: true, version: "0.20.0", path: "restic.exe", error: "" },
    lastSuccessAt: 1000,
    nextRunAt: 2000,
    lastTestAt: 0,
    lastTestError: "",
    retentionCount: 7,
    runs: [],
    active: null,
    scope: [],
    ...overrides,
  };
}

const active: BackupActiveTask = {
  taskId: 1,
  state: "running",
  percent: 0.58,
  done: 4,
  total: 8,
  unit: "个文件",
  step: "增量上传",
  message: "58%",
};

describe("backupPageState", () => {
  it("is empty until a target exists", () => {
    expect(backupPageState(makeState({ target: null }))).toBe("empty");
  });

  it("shows progress while a backup task is active", () => {
    expect(backupPageState(makeState({ active }))).toBe("backing");
  });

  it("shows missing when the restic component is unavailable", () => {
    expect(
      backupPageState(
        makeState({ restic: { available: false, version: "", path: "", error: "未找到 restic" } }),
      ),
    ).toBe("missing");
  });

  it("never shows missing for a local ZIP target without restic", () => {
    const state = makeState({
      target: { ...makeState().target!, kind: "local", localPath: "D:\\MuseBackup" },
      restic: { available: false, version: "", path: "", error: "未找到 restic" },
    });
    expect(backupPageState(state)).toBe("default");
  });

  it("distinguishes an unreachable target from other failures", () => {
    const failed: BackupRun = {
      id: 1,
      snapshotId: "",
      trigger: "schedule",
      status: "failed",
      startedAt: 10,
      finishedAt: 20,
      addedBytes: 0,
      fileCount: 0,
      errorCode: "network",
      error: "dial tcp timeout",
    };
    expect(backupPageState(makeState({ runs: [failed] }))).toBe("offline");
    expect(backupPageState(makeState({ runs: [{ ...failed, errorCode: "offline" }] }))).toBe("offline");
    expect(backupPageState(makeState({ runs: [{ ...failed, errorCode: "auth" }] }))).toBe("failed");
    expect(backupPageState(makeState({ runs: [{ ...failed, status: "succeeded" }] }))).toBe("default");
  });
});

describe("restoreStepForPhase", () => {
  it.each([
    ["downloading", "progress"],
    ["verifying", "progress"],
    ["ready", "mode"],
    ["done", "done"],
    ["error", "error"],
    ["idle", null],
    ["cancelled", null],
    ["", null],
  ] as const)("maps %s to %s", (phase, step) => {
    expect(restoreStepForPhase(phase)).toBe(step);
  });
});

describe("backupProgressPercent", () => {
  it("clamps and rounds the backend percent", () => {
    expect(backupProgressPercent(null)).toBe(0);
    expect(backupProgressPercent(active)).toBe(58);
    expect(backupProgressPercent({ ...active, percent: 1.4 })).toBe(100);
    expect(backupProgressPercent({ ...active, percent: -0.2 })).toBe(0);
    expect(backupProgressPercent({ ...active, percent: Number.NaN })).toBe(0);
  });
});

describe("run helpers", () => {
  const ok: BackupRun = {
    id: 2,
    snapshotId: "abcdef1234567890",
    trigger: "schedule",
    status: "succeeded",
    startedAt: 20,
    finishedAt: 30,
    addedBytes: 4200,
    fileCount: 8,
    errorCode: "",
    error: "",
  };
  it("labels triggers and shortens snapshot ids", () => {
    expect(backupRunKind("schedule")).toBe("自动");
    expect(backupRunKind("manual")).toBe("手动");
    expect(shortSnapshotId(ok.snapshotId)).toBe("abcdef12");
    expect(shortSnapshotId("")).toBe("");
  });

  it("finds the latest failed/successful run regardless of newer running rows", () => {
    const failed: BackupRun = { ...ok, id: 3, status: "failed", errorCode: "auth" };
    const state = makeState({ runs: [failed, ok] });
    expect(latestFailedRun(state)?.id).toBe(3);
    expect(latestSuccessRun(state)?.id).toBe(2);
    expect(latestFailedRun(makeState({ runs: [ok] }))).toBeNull();
    expect(latestSuccessRun(makeState({ runs: [failed] }))).toBeNull();
  });
});
