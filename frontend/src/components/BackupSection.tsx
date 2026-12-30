import { useCallback, useEffect, useRef, useState } from "react";

import {
  Badge,
  Banner,
  CheckboxInput,
  ProgressBar,
  RadioList,
  RadioListItem,
  Selector,
  Spinner,
  Switch,
} from "../ui/astryx";
import { Button } from "../ui/button";
import { Input } from "../ui/input";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
} from "../ui/dialog";
import { useLiveQuery } from "../hooks/useLiveQuery";
import {
  applyBackupRestore,
  cancelBackupRestore,
  client,
  getBackupRestoreState,
  getBackupState,
  listBackupSnapshots,
  pickBackupRestoreDir,
  pickBackupTargetDir,
  recheckBackupRestic,
  runBackupNow,
  saveBackupTarget,
  setBackupSchedule,
  startBackupRestore,
  testBackupTarget,
} from "../services/desktop";
import { invalidate } from "../services/live";
import { cn } from "../lib/utils";
import type {
  BackupRestoreState,
  BackupSnapshot,
  BackupTargetInput,
  BackupTargetView,
  BackupTestResult,
} from "../types";
import { formatDateTime } from "../utils/datetime";
import { formatFileSize } from "../utils/format";
import {
  BACKUP_SCOPE_META,
  backupPageState,
  backupProgressPercent,
  backupRunKind,
  isLocalTarget,
  latestFailedRun,
  latestSuccessRun,
  restoreStepForPhase,
  shortSnapshotId,
  type BackupRestoreStep,
} from "../utils/backup";

const INTERVAL_OPTIONS = [
  { label: "每 6 小时", value: "6" },
  { label: "每天", value: "24" },
  { label: "每 3 天", value: "72" },
  { label: "每周", value: "168" },
];

const RESTORE_STEPS = ["选择快照", "下载校验", "恢复方式", "完成"];

interface TargetDraft {
  kind: "local" | "r2";
  name: string;
  localPath: string;
  accountId: string;
  bucket: string;
  prefix: string;
  accessKeyId: string;
  secretAccessKey: string;
}

const EMPTY_DRAFT: TargetDraft = {
  kind: "local",
  name: "本地文件夹（ZIP）",
  localPath: "",
  accountId: "",
  bucket: "",
  prefix: "muse-backup",
  accessKeyId: "",
  secretAccessKey: "",
};

function draftFromTarget(target: BackupTargetView | null): TargetDraft {
  if (!target) return { ...EMPTY_DRAFT };
  const kind = target.kind === "local" ? "local" : "r2";
  return {
    kind,
    name: target.name || (kind === "local" ? "本地文件夹（ZIP）" : "Cloudflare R2"),
    localPath: target.localPath || "",
    accountId: target.accountId,
    bucket: target.bucket,
    prefix: target.prefix || "muse-backup",
    accessKeyId: target.accessKeyId,
    secretAccessKey: "",
  };
}

function draftToInput(draft: TargetDraft): BackupTargetInput {
  return {
    kind: draft.kind,
    name: draft.name.trim(),
    localPath: draft.localPath.trim(),
    accountId: draft.accountId.trim(),
    bucket: draft.bucket.trim(),
    prefix: draft.prefix.trim(),
    accessKeyId: draft.accessKeyId.trim(),
    secretAccessKey: draft.secretAccessKey.trim(),
  };
}

function savedTargetInput(target: BackupTargetView): BackupTargetInput {
  return {
    kind: target.kind === "local" ? "local" : "r2",
    name: target.name,
    localPath: target.localPath || "",
    accountId: target.accountId,
    bucket: target.bucket,
    prefix: target.prefix,
    accessKeyId: target.accessKeyId,
    secretAccessKey: "",
  };
}

function progressTexts(restoreState: BackupRestoreState | null) {
  const percent = Math.round(Math.min(1, Math.max(0, restoreState?.percent ?? 0)) * 100);
  const filesDone = restoreState?.filesDone ?? 0;
  const filesTotal = restoreState?.filesTotal ?? 0;
  const bytesDone = formatFileSize(restoreState?.bytesDone ?? 0) || "0 B";
  const bytesTotal = formatFileSize(restoreState?.bytesTotal ?? 0) || "—";
  return { percent, line: `${filesDone} / ${filesTotal} 个文件 · ${bytesDone} / ${bytesTotal}` };
}

/**
 * 设置 → 备份：Cloudflare R2 backup through the bundled restic CLI.
 *
 * The page mirrors docs/design/changes/backup/interaction.html: status card,
 * R2 target card, backup scope, schedule, run history, the target dialog and
 * the four-step restore wizard. Live state flows through useLiveQuery; backend
 * events invalidate it automatically (see services/events.ts).
 */
export default function BackupSection() {
  const query = useLiveQuery(getBackupState, "backup");
  const state = query.data;

  const [notice, setNotice] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [historyExpanded, setHistoryExpanded] = useState(false);

  // Target dialog
  const [targetOpen, setTargetOpen] = useState(false);
  const [draft, setDraft] = useState<TargetDraft>(EMPTY_DRAFT);
  const [targetError, setTargetError] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<BackupTestResult | null>(null);
  const [testing, setTesting] = useState(false);
  const [savingTarget, setSavingTarget] = useState(false);
  const [pickingTargetDir, setPickingTargetDir] = useState(false);

  // Restore wizard
  const [restoreOpen, setRestoreOpen] = useState(false);
  const [restoreStep, setRestoreStep] = useState<BackupRestoreStep>("pick");
  const [selectedSnapshot, setSelectedSnapshot] = useState<BackupSnapshot | null>(null);
  const [restoreMode, setRestoreMode] = useState<"export" | "replace">("export");
  const [exportDir, setExportDir] = useState("");
  const [pauseSubtitles, setPauseSubtitles] = useState(true);
  const [restoreActionError, setRestoreActionError] = useState<string | null>(null);
  const [applyingRestore, setApplyingRestore] = useState(false);
  const [pickingDir, setPickingDir] = useState(false);
  const [restoreResult, setRestoreResult] = useState<BackupRestoreState | null>(null);
  const [verifiedRestore, setVerifiedRestore] = useState<{
    snapshotId: string;
    filesTotal: number;
    bytesTotal: number;
  } | null>(null);
  const lastRestorePhaseRef = useRef("");

  const snapshotQuery = useLiveQuery(listBackupSnapshots, "backup-snapshots", {
    enabled: restoreOpen && restoreStep === "pick",
  });
  const restoreQuery = useLiveQuery(getBackupRestoreState, "backup-restore", {
    enabled: restoreOpen,
  });
  const restoreState = restoreQuery.data;

  useEffect(() => {
    if (!restoreOpen || !restoreState || !selectedSnapshot) return;
    if (restoreState.snapshotId !== selectedSnapshot.id) return;
    if (restoreState.phase === lastRestorePhaseRef.current) return;
    lastRestorePhaseRef.current = restoreState.phase;
    const mapped = restoreStepForPhase(restoreState.phase);
    if (mapped === "progress" || mapped === "mode" || mapped === "error") {
      setRestoreStep(mapped);
    }
    if (restoreState.phase === "ready") {
      setVerifiedRestore({
        snapshotId: restoreState.snapshotId,
        filesTotal: restoreState.filesTotal,
        bytesTotal: restoreState.bytesTotal,
      });
    }
  }, [restoreOpen, restoreState, selectedSnapshot]);

  const runAction = useCallback(async (tag: string, fn: () => Promise<void>) => {
    setBusy(tag);
    setActionError(null);
    setNotice(null);
    try {
      await fn();
      invalidate();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(null);
    }
  }, []);

  const startBackup = () => {
    void runAction("backup", async () => {
      await runBackupNow();
    });
  };

  const cancelActiveBackup = async () => {
    if (!state?.active) return;
    setActionError(null);
    try {
      await client.cancelTask(state.active.taskId);
      invalidate();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    }
  };

  const testSavedTarget = async () => {
    if (!state?.target) return;
    const local = isLocalTarget(state.target);
    await runAction("test", async () => {
      const result = await testBackupTarget(savedTargetInput(state.target as BackupTargetView));
      if (result.ok) {
        setNotice(local ? "检查通过：备份文件夹可写。" : "连接正常：R2 存储桶可访问。");
      } else {
        setActionError(result.error || (local ? "检查文件夹失败" : "连接测试失败"));
      }
    });
  };

  const recheckOffline = () => {
    void runAction("recheck", async () => {
      if (!state?.target) return;
      const local = isLocalTarget(state.target);
      const result = await testBackupTarget(savedTargetInput(state.target));
      if (result.ok) {
        setNotice(local ? "已重新检测备份文件夹。" : "已重新连接 Cloudflare R2。");
      } else {
        setActionError(result.error || (local ? "仍无法访问备份文件夹" : "仍无法连接 Cloudflare R2"));
      }
    });
  };

  const recheckRestic = () => {
    void runAction("recheck", async () => {
      const next = await recheckBackupRestic();
      if (next.restic.available) {
        setNotice(`已找到 restic ${next.restic.version} 组件。`);
      } else {
        setActionError(next.restic.error || "仍未找到 restic 组件");
      }
    });
  };

  const updateSchedule = async (enabled: boolean, intervalHours: number) => {
    setActionError(null);
    setNotice(null);
    setBusy("schedule");
    try {
      await setBackupSchedule(enabled, intervalHours);
      invalidate();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(null);
    }
  };

  const openTargetDialog = () => {
    setDraft(draftFromTarget(state?.target ?? null));
    setTargetError(null);
    setTestResult(null);
    setTargetOpen(true);
  };

  const closeTargetDialog = () => {
    if (testing || savingTarget) return;
    setTargetOpen(false);
  };

  const pickTargetFolder = async () => {
    if (pickingTargetDir) return;
    setPickingTargetDir(true);
    setTargetError(null);
    setTestResult(null);
    try {
      const dir = await pickBackupTargetDir();
      if (dir) {
        setDraft((current) => ({ ...current, localPath: dir }));
      }
    } catch (error) {
      setTargetError(error instanceof Error ? error.message : String(error));
    } finally {
      setPickingTargetDir(false);
    }
  };

  const testDraftTarget = async () => {
    if (testing || savingTarget) return;
    setTesting(true);
    setTargetError(null);
    setTestResult(null);
    try {
      setTestResult(await testBackupTarget(draftToInput(draft)));
      invalidate();
    } catch (error) {
      setTargetError(error instanceof Error ? error.message : String(error));
    } finally {
      setTesting(false);
    }
  };

  const saveTargetDraft = async () => {
    if (testing || savingTarget) return;
    setSavingTarget(true);
    setTargetError(null);
    try {
      await saveBackupTarget(draftToInput(draft));
      setTargetOpen(false);
      setNotice("备份目标已保存。");
      invalidate();
    } catch (error) {
      setTargetError(error instanceof Error ? error.message : String(error));
    } finally {
      setSavingTarget(false);
    }
  };

  const openRestoreWizard = useCallback(() => {
    setRestoreOpen(true);
    setRestoreStep("pick");
    setSelectedSnapshot(null);
    setRestoreMode("export");
    setExportDir("");
    setPauseSubtitles(true);
    setRestoreActionError(null);
    setApplyingRestore(false);
    setRestoreResult(null);
    setVerifiedRestore(null);
    lastRestorePhaseRef.current = "";
    // Clear any leftover staging from an earlier, abandoned wizard. A pending
    // replacement written by a previous "replace" is stored separately and is
    // intentionally left untouched.
    void cancelBackupRestore()
      .catch(() => {})
      .finally(() => invalidate());
  }, []);

  const closeRestoreWizard = useCallback(() => {
    setRestoreOpen(false);
    setSelectedSnapshot(null);
    setRestoreStep("pick");
    setRestoreActionError(null);
    setRestoreResult(null);
    setVerifiedRestore(null);
    void cancelBackupRestore()
      .catch(() => {})
      .finally(() => invalidate());
  }, []);

  const startRestoreFor = async (snapshot: BackupSnapshot) => {
    setSelectedSnapshot(snapshot);
    setRestoreActionError(null);
    setRestoreResult(null);
    setVerifiedRestore(null);
    setRestoreStep("progress");
    lastRestorePhaseRef.current = restoreState?.snapshotId === snapshot.id ? restoreState.phase : "";
    try {
      await startBackupRestore(snapshot.id);
      invalidate();
    } catch (error) {
      setRestoreActionError(error instanceof Error ? error.message : String(error));
      setRestoreStep("error");
    }
  };

  const pickExportDir = async () => {
    setPickingDir(true);
    try {
      const dir = await pickBackupRestoreDir();
      if (dir) setExportDir(dir);
    } catch (error) {
      setRestoreActionError(error instanceof Error ? error.message : String(error));
    } finally {
      setPickingDir(false);
    }
  };

  const applyRestore = async () => {
    if (applyingRestore) return;
    setApplyingRestore(true);
    setRestoreActionError(null);
    try {
      const result = await applyBackupRestore({
        mode: restoreMode,
        destination: restoreMode === "export" ? exportDir.trim() : "",
        pauseSubtitles,
      });
      setRestoreResult(result);
      setRestoreStep("done");
      invalidate();
    } catch (error) {
      setRestoreActionError(error instanceof Error ? error.message : String(error));
      setRestoreStep("error");
    } finally {
      setApplyingRestore(false);
    }
  };

  if (query.loading && !state) {
    return (
      <section data-tour="settings-panel-backup" className="max-w-[760px]">
        <h2 className="m-0 text-[17px] font-semibold leading-6">备份</h2>
        <div className="flex min-h-[320px] items-center justify-center gap-2.5 text-[var(--muted)]">
          <Spinner label="读取备份配置中…" size="sm" />
          正在读取备份配置与记录…
        </div>
      </section>
    );
  }

  if (!state) {
    return (
      <section data-tour="settings-panel-backup" className="max-w-[760px]">
        <h2 className="m-0 text-[17px] font-semibold leading-6">备份</h2>
        <div className="mt-4 flex flex-col gap-3">
          <Banner
            description={query.error ?? "请稍后重试。"}
            status="error"
            title="读取备份配置失败"
          />
          <div>
            <Button onClick={() => query.reload()}>重试</Button>
          </div>
        </div>
      </section>
    );
  }

  const pageState = backupPageState(state);
  const failedRun = latestFailedRun(state);
  const successRun = latestSuccessRun(state);
  const active = state.active;
  const target = state.target;
  const localTarget = isLocalTarget(target);
  const actionsDisabled = !target || (!localTarget && !state.restic.available);
  const completedRuns = state.runs.filter((run) => run.status !== "running");
  const visibleRuns = historyExpanded ? completedRuns : completedRuns.slice(0, 8);
  const refreshBusy = busy !== null;
  const totalScopeBytes = state.scope.reduce((sum, item) => sum + (item.bytes || 0), 0);

  const successMeta = (() => {
    const parts: string[] = [];
    if (successRun) {
      parts.push(formatDateTime(successRun.finishedAt || successRun.startedAt));
      parts.push(backupRunKind(successRun.trigger));
      if (localTarget) {
        parts.push(`导出 zip ${formatFileSize(successRun.addedBytes) || "0 B"}`);
        if (successRun.snapshotId) parts.push(`文件 ${successRun.snapshotId}`);
      } else {
        parts.push(`新增 ${formatFileSize(successRun.addedBytes) || "0 B"}`);
        if (successRun.snapshotId) parts.push(`快照 ${shortSnapshotId(successRun.snapshotId)}`);
      }
    } else if (state.lastSuccessAt > 0) {
      parts.push(formatDateTime(state.lastSuccessAt));
    }
    parts.push(`保留 ${state.retentionCount} 份`);
    return parts.join(" · ");
  })();

  const targetTestLine = localTarget
    ? state.lastTestAt
      ? `上次检查：${formatDateTime(state.lastTestAt)} · ${
          state.lastTestError ? `检查失败（${state.lastTestError}）` : "文件夹可写。每次生成一个自包含 ZIP，保留最近 7 份，不占用云端也不自动上传。"
        }`
      : "尚未检查文件夹。每次生成一个自包含 ZIP，保留最近 7 份，不自动上传。"
    : state.lastTestAt
      ? `上次测试：${formatDateTime(state.lastTestAt)} · ${
          state.lastTestError ? `连接失败（${state.lastTestError}）` : "连接正常（仓库可访问）"
        }。每个设备使用独立仓库，不会互相覆盖。`
      : "尚未测试连接。每个设备使用独立仓库，不会互相覆盖。";

  const restoreProgress = progressTexts(restoreState);
  const restoreErrorText = restoreActionError || restoreState?.error || "恢复失败，请重试。";

  const stepStripIndex =
    restoreStep === "pick"
      ? 0
      : restoreStep === "progress" || restoreStep === "error"
        ? 1
        : restoreStep === "mode"
          ? 2
          : 3;

  return (
    <section data-tour="settings-panel-backup" className="max-w-[760px]">
      <h2 className="m-0 text-[17px] font-semibold leading-6">备份</h2>
      <p className="mb-5 mt-1 max-w-[680px] text-[12px] leading-5 text-[var(--muted)]">
        {localTarget
          ? "把片库资料、爬取结果和已生成的字幕定期打包成 ZIP 保存到本地或网络文件夹，由你自行上传到云端。只备份应用数据，不会上传、移动或删除源视频文件。"
          : "把片库资料、爬取结果和已生成的字幕定期打包备份到 Cloudflare R2。只备份应用数据，不会上传、移动或删除源视频文件。"}
      </p>

      <div className="flex flex-col gap-3.5">
        {pageState === "empty" ? (
          <Banner
            description="选择本地文件夹后，Muse 会按计划把应用数据打包成一个自包含 ZIP 保存在该文件夹，保留最近 7 份；也可以改用 Cloudflare R2 自动上传。"
            status="warning"
            title="尚未配置备份目标"
          />
        ) : null}

        {pageState === "missing" ? (
          <div className="flex flex-col gap-2.5">
            <Banner
              description={
                state.restic.error ||
                "Muse 需要随包分发的 restic（版本 ≥ 0.17）来创建与恢复备份；当前程序目录或 PATH 中都没有找到。请重新安装 Muse，或把 restic 加入 PATH 后重试。"
              }
              status="error"
              title="未找到 restic 组件"
            />
            <div>
              <Button disabled={refreshBusy} onClick={recheckRestic}>
                {busy === "recheck" ? "检测中…" : "重新检测"}
              </Button>
            </div>
          </div>
        ) : null}

        {pageState === "backing" && active ? (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <div className="flex items-start gap-3">
              <Spinner label="正在备份" size="sm" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="m-0 text-[13px] font-semibold">正在备份</h3>
                  <Badge label={`${backupProgressPercent(active)}%`} variant="purple" />
                </div>
                <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
                  {localTarget
                    ? `正在生成 ZIP 备份${
                        active.total > 0
                          ? `（${active.done} / ${active.total} 个文件${active.message ? ` · ${active.message}` : ""}）`
                          : active.step
                            ? ` · ${active.step}`
                            : ""
                      }`
                    : `正在准备暂存快照并增量上传（restic）${active.step ? ` · ${active.step}` : ""}${
                        active.message ? ` · ${active.message}` : ""
                      }`}
                </p>
                <div className="mt-2.5">
                  <ProgressBar
                    isLabelHidden
                    label="备份进度"
                    value={backupProgressPercent(active)}
                    variant="accent"
                  />
                </div>
                <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--faint)]">
                  {localTarget
                    ? "先在暂存区准备 app.db 快照与引用文件，再打包为 ZIP 写到备份文件夹；取消或退出不会留下半成品 zip。"
                    : "先在本机准备 app.db 快照与引用文件，再由 restic 只上传变化的数据块；取消或退出不会提交半成品快照。"}
                </p>
              </div>
              <Button
                className="shrink-0"
                onClick={() => void cancelActiveBackup()}
                size="sm"
              >
                {active.state === "cancelling" ? "取消中…" : "取消备份"}
              </Button>
            </div>
          </section>
        ) : null}

        {pageState === "offline" ? (
          <div className="flex flex-col gap-2.5">
            <Banner
              description={
                failedRun?.error ||
                (localTarget
                  ? "无法访问备份文件夹：请确认磁盘已接入且文件夹可写。恢复后会自动继续按计划备份；已有快照不受影响。"
                  : "无法连接 Cloudflare R2（r2.cloudflarestorage.com）：当前网络不可用或系统代理未开启。恢复后会自动继续按计划备份；已有快照不受影响。")
              }
              status="warning"
              title="备份目标当前不可用"
            />
            <div className="flex flex-wrap gap-2">
              <Button disabled={refreshBusy} onClick={recheckOffline} size="sm">
                {busy === "recheck" ? "检测中…" : "重新检测"}
              </Button>
              <Button onClick={openRestoreWizard} size="sm">
                从已有备份恢复
              </Button>
            </div>
          </div>
        ) : null}

        {pageState === "failed" ? (
          <div className="flex flex-col gap-2.5">
            <Banner
              description={failedRun?.error || "上次备份失败，请检查目标与网络后重试。"}
              status="error"
              title={`上次备份失败${
                failedRun ? ` · ${formatDateTime(failedRun.finishedAt || failedRun.startedAt)}` : ""
              }`}
            />
            <div className="flex flex-wrap gap-2">
              <Button disabled={refreshBusy || actionsDisabled} onClick={startBackup} size="sm" variant="primary">
                {busy === "backup" ? "提交中…" : "重试"}
              </Button>
              <Button onClick={openTargetDialog} size="sm">
                检查目标
              </Button>
            </div>
          </div>
        ) : null}

        {pageState === "default" ? (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <div className="flex items-start gap-3">
              <span aria-hidden="true" className="mt-1.5 size-2 shrink-0 rounded-full bg-[var(--success)]" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="m-0 text-[13px] font-semibold">上次备份成功</h3>
                  <Badge label="正常" variant="success" />
                </div>
                <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">{successMeta}</p>
                <p className="mb-0 mt-1 text-[11px] leading-[1.6] text-[var(--faint)]">
                  {state.nextRunAt > 0
                    ? `下次自动备份：${formatDateTime(state.nextRunAt)}（应用启动后检查）`
                    : "自动备份已关闭或尚未配置目标。"}
                </p>
              </div>
              <Button
                className="shrink-0 whitespace-nowrap"
                disabled={refreshBusy || actionsDisabled}
                onClick={startBackup}
                size="sm"
                variant="primary"
              >
                {busy === "backup" ? "提交中…" : "立即备份"}
              </Button>
            </div>
            {notice ? <p className="mb-0 mt-2.5 text-[12px] text-[var(--success)]">{notice}</p> : null}
          </section>
        ) : null}

        {notice && pageState !== "default" ? (
          <p className="m-0 text-[12px] text-[var(--success)]">{notice}</p>
        ) : null}
        {actionError ? (
          <Banner description={actionError} status="error" title="操作失败" />
        ) : null}

        {/* Backup target card */}
        {pageState === "empty" ? (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <div className="flex items-center gap-2">
              <h3 className="m-0 text-[13px] font-semibold">备份目标</h3>
              <Badge label="未配置" variant="neutral" />
            </div>
            <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
              还没有设置备份目标。支持本地/网络文件夹（生成自包含 ZIP，由你自行上传）或 Cloudflare R2（通过 restic
              自动增量上传）。
            </p>
            <div className="mt-3">
              <Button onClick={openTargetDialog} size="sm" variant="primary">
                配置备份目标
              </Button>
            </div>
          </section>
        ) : target ? (
          <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
            <div className="flex flex-wrap items-start gap-3">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h3 className="m-0 text-[13px] font-semibold">备份目标</h3>
                  <Badge
                    label={pageState === "offline" ? "离线" : "已连接"}
                    variant={pageState === "offline" ? "warning" : "success"}
                  />
                </div>
                <p className="mb-0 mt-1 break-words text-[12px] leading-5 text-[var(--muted)]">
                  {localTarget ? (
                    <>
                      {target.name} · 文件夹{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">
                        {target.localPath}
                      </code>
                    </>
                  ) : (
                    <>
                      {target.name} · 桶{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">{target.bucket}</code>{" "}
                      · 前缀{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">{target.prefix}</code>
                    </>
                  )}
                </p>
                <p className="mb-0 mt-1 break-words text-[11px] leading-[1.6] text-[var(--faint)]">
                  {targetTestLine}
                </p>
              </div>
              <div className="flex shrink-0 flex-wrap gap-2">
                <Button
                  disabled={refreshBusy || pageState === "offline" || pageState === "missing"}
                  onClick={() => void testSavedTarget()}
                  size="sm"
                >
                  {busy === "test" ? "检测中…" : localTarget ? "检查文件夹" : "测试连接"}
                </Button>
                <Button onClick={openTargetDialog} size="sm">
                  编辑目标
                </Button>
              </div>
            </div>
          </section>
        ) : null}

        {/* Backup scope */}
        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">备份内容</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            {localTarget
              ? `只备份应用数据与高成本产物；当前约 ${formatFileSize(totalScopeBytes) || "—"}，将打包为一个自包含 ZIP（数据库与字幕文本压缩，图片与视频原样存储）。`
              : `只备份应用数据与高成本产物；当前约 ${formatFileSize(totalScopeBytes) || "—"}，由 restic 去重压缩上传，首次约 200 MB，之后只上传变化的数据块。`}
          </p>
          <div className="mt-2.5 flex flex-col">
            {state.scope.map((category) => {
              const meta = BACKUP_SCOPE_META[category.key];
              if (!meta) return null;
              return (
                <div
                  key={category.key}
                  className="flex items-start gap-2.5 border-t border-[var(--border)] py-2 first:border-t-0 first:pt-0.5"
                >
                  <span aria-hidden="true" className="mt-0.5 shrink-0 text-[12px] text-[var(--success)]">
                    ✓
                  </span>
                  <div className="min-w-0 flex-1 text-[12px] leading-[1.55]">
                    <span className="font-medium">{meta.label}</span>
                    <small className="block text-[11px] leading-[1.55] text-[var(--faint)]">{meta.description}</small>
                  </div>
                  <span className="shrink-0 whitespace-nowrap pt-0.5 text-[11px] text-[var(--muted)]">
                    {formatFileSize(category.bytes) || "—"}
                  </span>
                </div>
              );
            })}
          </div>
          <div className="my-3.5 h-px bg-[var(--border)]" />
          <p className="m-0 text-[11px] leading-[1.65] text-[var(--muted)]">
            <strong className="font-medium text-[var(--text)]">不备份：</strong>
            源视频文件、视频旁的字幕副本、ASR / LLM 中间缓存、手选封面与缩略图、悬停预览、语音模型、日志与临时工作文件。
          </p>
          <p className="mb-0 mt-1.5 text-[11px] leading-[1.65] text-[var(--muted)]">
            {localTarget
              ? "ZIP 备份不加密，请妥善保管生成的文件。LLM API Key、局域网口令、扩展配对令牌与 R2 密钥不会进入备份；恢复后需要重新填写或重新配对。"
              : "备份不加密（restic 无口令模式），请保持 R2 存储桶私有。LLM API Key、局域网口令、扩展配对令牌与 R2 密钥不会进入备份；恢复后需要重新填写或重新配对。"}
          </p>
        </section>

        {/* Schedule */}
        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <h3 className="m-0 text-[13px] font-semibold">备份计划</h3>
          <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
            {localTarget ? "自动按计划打包为 ZIP 到备份文件夹；更改后立即生效。" : "自动按计划打包并上传；更改后立即生效。"}
          </p>
          <div className="mt-3 flex items-center gap-2.5">
            <Switch
              className="shrink-0"
              isDisabled={busy === "schedule"}
              isLabelHidden
              label="自动备份"
              onChange={(checked) => void updateSchedule(checked, state.intervalHours)}
              size="md"
              value={state.enabled}
            />
            <span className="text-[12px] font-medium">自动备份</span>
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2.5">
            <span className="w-[72px] shrink-0 text-[12px] text-[var(--muted)]">备份频率</span>
            <Selector
              isDisabled={busy === "schedule"}
              isLabelHidden
              label="备份频率"
              onChange={(value) => void updateSchedule(state.enabled, Number(value))}
              options={INTERVAL_OPTIONS}
              value={String(state.intervalHours)}
              width={180}
            />
          </div>
          <p className="mb-0 mt-2.5 text-[11px] leading-[1.6] text-[var(--faint)]">
            应用运行期间约每小时检查一次；到点且应用未运行时，下次启动后会补跑一次。不会暂停正在进行的播放或字幕任务。
          </p>
          <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--faint)]">
            {localTarget
              ? `每个快照是一个自包含 ZIP；保留最近 ${state.retentionCount} 份（约 1.8 GB），超出后自动删除最旧的一份，不会碰文件夹里的其他文件。`
              : `每个快照由 restic 增量存储；保留最近 ${state.retentionCount} 份，超出后自动合并清理（forget --prune），只删除不再被引用的数据块。`}
          </p>
        </section>

        {/* History */}
        <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-4">
          <div className="flex flex-wrap items-start gap-3">
            <div className="min-w-0 flex-1">
              <h3 className="m-0 text-[13px] font-semibold">备份记录</h3>
              <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
                {localTarget
                  ? "每次备份都会在备份文件夹生成一个自包含 ZIP；保留最近 7 份，历史记录列出每次导出的文件与大小。"
                  : "快照以 restic 增量仓库保存在 Cloudflare R2 的当前设备目录下；每次只上传变化的数据块，列表读取 restic 快照元数据。"}
              </p>
            </div>
            <Button
              disabled={actionsDisabled}
              onClick={openRestoreWizard}
              size="sm"
            >
              从备份恢复
            </Button>
          </div>

          {completedRuns.length === 0 ? (
            <p className="mb-0 mt-3 text-[11px] leading-[1.6] text-[var(--faint)]">
              还没有备份记录。配置目标并完成首次备份后，这里会显示历史快照。
            </p>
          ) : (
            <div className="mt-2.5 flex flex-col">
              {visibleRuns.map((run) => {
                const failed = run.status === "failed";
                const cancelled = run.status === "cancelled";
                const meta = failed
                  ? `${localTarget ? "生成失败" : "上传失败"} · ${state.deviceName}`
                  : cancelled
                    ? `已取消 · ${state.deviceName}`
                    : localTarget
                      ? `zip ${formatFileSize(run.addedBytes) || "0 B"} · ${run.snapshotId ? `${run.snapshotId} · ` : ""}${state.deviceName}`
                      : `新增 ${formatFileSize(run.addedBytes) || "0 B"} · ${
                          run.snapshotId ? `快照 ${shortSnapshotId(run.snapshotId)} · ` : ""
                        }${state.deviceName}`;
                return (
                  <div key={run.id} className="border-t border-[var(--border)] py-2.5 first:border-t-0">
                    <div className="flex flex-wrap items-center gap-2.5 text-[12px]">
                      <span className="whitespace-nowrap font-mono text-[11px]">{formatDateTime(run.startedAt)}</span>
                      <Badge
                        label={backupRunKind(run.trigger)}
                        variant={run.trigger === "manual" ? "purple" : "neutral"}
                      />
                      <span className="min-w-0 flex-1 break-words text-[11px] leading-[1.55] text-[var(--muted)]">
                        {meta}
                      </span>
                      <span
                        className={`shrink-0 whitespace-nowrap text-[11px] ${
                          failed ? "text-[var(--danger)]" : cancelled ? "text-[var(--faint)]" : "text-[var(--success)]"
                        }`}
                      >
                        {failed ? "失败" : cancelled ? "已取消" : "成功"}
                      </span>
                      <Button
                        disabled={actionsDisabled || refreshBusy}
                        onClick={failed || cancelled ? startBackup : openRestoreWizard}
                        size="sm"
                      >
                        {failed || cancelled ? "重试" : "恢复"}
                      </Button>
                    </div>
                    {failed && run.error ? (
                      <p className="mb-0 mt-1.5 break-words rounded-lg bg-[var(--panel-2)] px-2 py-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                        {run.error}
                      </p>
                    ) : null}
                  </div>
                );
              })}
            </div>
          )}
          {completedRuns.length > 8 ? (
            <div className="mt-2 flex justify-center">
              <Button onClick={() => setHistoryExpanded((value) => !value)} size="sm" variant="ghost">
                {historyExpanded ? "收起" : `查看全部 ${completedRuns.length} 条记录`}
              </Button>
            </div>
          ) : null}
        </section>
      </div>

      {/* Target dialog */}
      <Dialog
        open={targetOpen}
        onOpenChange={(open) => {
          if (!open) closeTargetDialog();
        }}
        maxHeight="90dvh"
        padding={0}
        purpose="form"
        width={520}
      >
        <DialogContent className="flex max-h-[86dvh] flex-col">
          <DialogHeader className="px-5 pb-3 pt-5" title="配置备份目标" />
          <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-5 pb-2">
            <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
              选择备份保存在哪里：本地/网络文件夹（生成 ZIP 由你自行上传），或 Cloudflare R2（restic
              自动增量上传）。
            </p>
            <div>
              <span className="mb-1.5 block text-[12px] font-medium">存储类型</span>
              <div className="flex flex-wrap gap-1.5">
                <Button
                  aria-pressed={draft.kind === "local"}
                  className={cn(
                    draft.kind === "local" && "border-[var(--accent)] bg-[var(--accent-bg)] text-[var(--text)]",
                  )}
                  disabled={testing || savingTarget}
                  onClick={() => {
                    setTestResult(null);
                    setTargetError(null);
                    setDraft((d) => ({
                      ...d,
                      kind: "local",
                      name: !d.name || d.name === "Cloudflare R2" ? "本地文件夹（ZIP）" : d.name,
                    }));
                  }}
                  size="sm"
                >
                  本地文件夹（ZIP）
                </Button>
                <Button
                  aria-pressed={draft.kind === "r2"}
                  className={cn(
                    draft.kind === "r2" && "border-[var(--accent)] bg-[var(--accent-bg)] text-[var(--text)]",
                  )}
                  disabled={testing || savingTarget}
                  onClick={() => {
                    setTestResult(null);
                    setTargetError(null);
                    setDraft((d) => ({
                      ...d,
                      kind: "r2",
                      name: !d.name || d.name === "本地文件夹（ZIP）" ? "Cloudflare R2" : d.name,
                    }));
                  }}
                  size="sm"
                >
                  Cloudflare R2
                </Button>
              </div>
            </div>
            <div>
              <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-name">
                名称
              </label>
              <Input
                id="backup-target-name"
                className="w-full"
                onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))}
                spellCheck={false}
                value={draft.name}
              />
            </div>
            {draft.kind === "local" ? (
              <div>
                <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-folder">
                  备份文件夹
                </label>
                <div className="flex items-center gap-2.5">
                  <Input
                    id="backup-target-folder"
                    className="min-w-0 flex-1"
                    onChange={(e) => setDraft((d) => ({ ...d, localPath: e.target.value }))}
                    placeholder="例如 D:\\MuseBackup"
                    spellCheck={false}
                    value={draft.localPath}
                  />
                  <Button
                    className="shrink-0 whitespace-nowrap"
                    disabled={pickingTargetDir}
                    onClick={() => void pickTargetFolder()}
                    size="sm"
                  >
                    {pickingTargetDir ? "选择中…" : "选择文件夹…"}
                  </Button>
                </div>
                <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                  每次备份会在该文件夹生成一个自包含 ZIP（含 app.db 快照、字幕成品、刮削封面、演员头像与精彩时刻），保留最近
                  7 份；不会碰文件夹里的其他文件。
                </p>
                <p className="mb-0 mt-1.5 text-[11px] leading-[1.6] text-[var(--muted)]">
                  ZIP 不加密，请妥善保管生成的文件；数据库快照会剥离 API Key、局域网口令与扩展配对令牌等凭据。
                </p>
              </div>
            ) : (
              <>
                <div>
                  <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-account">
                    Account ID
                  </label>
                  <Input
                    id="backup-target-account"
                    className="w-full"
                    onChange={(e) => setDraft((d) => ({ ...d, accountId: e.target.value }))}
                    spellCheck={false}
                    value={draft.accountId}
                  />
                </div>
                <div className="flex flex-wrap gap-2.5">
                  <div className="min-w-[180px] flex-1">
                    <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-bucket">
                      Bucket 名称
                    </label>
                    <Input
                      id="backup-target-bucket"
                      className="w-full"
                      onChange={(e) => setDraft((d) => ({ ...d, bucket: e.target.value }))}
                      spellCheck={false}
                      value={draft.bucket}
                    />
                  </div>
                  <div className="min-w-[180px] flex-1">
                    <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-prefix">
                      备份前缀
                    </label>
                    <Input
                      id="backup-target-prefix"
                      className="w-full"
                      onChange={(e) => setDraft((d) => ({ ...d, prefix: e.target.value }))}
                      spellCheck={false}
                      value={draft.prefix}
                    />
                  </div>
                </div>
                <div>
                  <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-access-key">
                    Access Key ID
                  </label>
                  <Input
                    id="backup-target-access-key"
                    className="w-full"
                    onChange={(e) => setDraft((d) => ({ ...d, accessKeyId: e.target.value }))}
                    spellCheck={false}
                    value={draft.accessKeyId}
                  />
                </div>
                <div>
                  <label className="mb-1.5 block text-[12px] font-medium" htmlFor="backup-target-secret">
                    Secret Access Key
                  </label>
                  <Input
                    id="backup-target-secret"
                    className="w-full"
                    onChange={(e) => setDraft((d) => ({ ...d, secretAccessKey: e.target.value }))}
                    placeholder={target?.hasSecret ? "已保存，留空则不修改" : "粘贴 Secret Access Key"}
                    spellCheck={false}
                    type="password"
                    value={draft.secretAccessKey}
                  />
                </div>
                <p className="m-0 text-[11px] leading-[1.65] text-[var(--muted)]">
                  在 Cloudflare Dashboard → R2 创建存储桶，并在「管理 R2 API 令牌」中创建仅限该桶、拥有 Object Read &amp;
                  Write 权限的令牌。Secret Access Key 只显示一次，保存到系统安全存储后不会回显，也不会进入备份。
                </p>
                <p className="m-0 text-[11px] leading-[1.65] text-[var(--muted)]">
                  不设置备份口令（restic --insecure-no-password），依赖 R2 私有桶与 HTTPS 保护。
                </p>
              </>
            )}
            {testResult ? (
              <Banner
                description={
                  testResult.ok
                    ? `${draft.kind === "local" ? "备份文件夹可写" : "仓库可访问"}（耗时 ${testResult.latencyMs} ms）。`
                    : testResult.error || (draft.kind === "local" ? "检查文件夹失败" : "连接测试失败")
                }
                status={testResult.ok ? "success" : "error"}
                title={
                  testResult.ok
                    ? draft.kind === "local"
                      ? "检查通过"
                      : "连接测试成功"
                    : draft.kind === "local"
                      ? "检查文件夹失败"
                      : "连接测试失败"
                }
              />
            ) : null}
            {targetError ? <Banner description={targetError} status="error" title="保存失败" /> : null}
          </div>
          <DialogFooter className="shrink-0 border-t border-[var(--border)] px-5 py-3">
            <Button disabled={testing || savingTarget} onClick={closeTargetDialog}>
              取消
            </Button>
            <Button disabled={testing || savingTarget} onClick={() => void testDraftTarget()}>
              {testing ? "检测中…" : draft.kind === "local" ? "检查文件夹" : "测试连接"}
            </Button>
            <Button disabled={testing || savingTarget} onClick={() => void saveTargetDraft()} variant="primary">
              {savingTarget ? "保存中…" : "保存"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* Restore wizard */}
      <Dialog
        open={restoreOpen}
        onOpenChange={(open) => {
          if (!open) closeRestoreWizard();
        }}
        maxHeight="88dvh"
        padding={0}
        purpose="form"
        width={660}
      >
        <DialogContent className="flex max-h-[86dvh] flex-col">
          <DialogHeader className="px-5 pb-2 pt-5" title="从备份恢复" />
          <div className="flex min-h-0 flex-1 flex-col overflow-y-auto px-5 pb-2">
            <ol className="mb-3.5 mt-2 flex list-none flex-wrap gap-x-2.5 gap-y-1.5 border-b border-[var(--border)] pb-2.5 p-0 text-[11px] text-[var(--faint)]">
              {RESTORE_STEPS.map((label, index) => {
                const done = index < stepStripIndex;
                const current = index === stepStripIndex;
                return (
                  <li
                    key={label}
                    className={`flex items-center gap-1.5 whitespace-nowrap ${
                      current ? "font-medium text-[var(--text)]" : done ? "text-[var(--muted)]" : ""
                    }`}
                  >
                    <span
                      className={`inline-flex size-[18px] shrink-0 items-center justify-center rounded-full border text-[10px] ${
                        done
                          ? "border-[#2c4437] bg-[rgba(122,217,162,0.12)] text-[var(--success)]"
                          : current
                            ? "border-[var(--accent)] bg-[var(--accent-bg)] text-[var(--accent-text)]"
                            : "border-[var(--border)]"
                      }`}
                    >
                      {done ? "✓" : index + 1}
                    </span>
                    {label}
                  </li>
                );
              })}
            </ol>

            {restoreStep === "pick" ? (
              <>
                <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
                  {localTarget ? (
                    <>
                      选择要恢复的快照。备份文件来自本地备份文件夹{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">
                        {target?.localPath || "—"}
                      </code>
                      （ZIP 快照）。
                    </>
                  ) : (
                    <>
                      选择要恢复的快照。快照来自 Cloudflare R2 · 桶{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">
                        {target?.bucket || "—"}
                      </code>{" "}
                      · 前缀{" "}
                      <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">
                        {target ? `${target.prefix}/${state.deviceId}` : "—"}
                      </code>
                      （restic 仓库），按设备分开存放。
                    </>
                  )}
                </p>
                {snapshotQuery.loading ? (
                  <div className="flex min-h-[180px] items-center justify-center gap-2.5 text-[var(--muted)]">
                    <Spinner label="读取快照列表中…" size="sm" />
                    正在读取快照列表…
                  </div>
                ) : snapshotQuery.error ? (
                  <div className="mt-3 flex flex-col gap-2.5">
                    <Banner
                      description={snapshotQuery.error}
                      status="error"
                      title="读取快照列表失败"
                    />
                    <div>
                      <Button onClick={() => snapshotQuery.reload()} size="sm">
                        重试
                      </Button>
                    </div>
                  </div>
                ) : (snapshotQuery.data ?? []).length === 0 ? (
                  <p className="mb-0 mt-3 text-[12px] leading-5 text-[var(--muted)]">
                    这个备份里还没有快照。先完成一次备份，再从这里恢复。
                  </p>
                ) : (
                  <div className="mt-3 flex flex-col gap-2">
                    {(snapshotQuery.data ?? []).map((snapshot) => (
                      <div
                        key={snapshot.id}
                        className="flex items-center gap-2.5 rounded-[10px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5"
                      >
                        <div className="min-w-0 flex-1">
                          <span className="block text-[12px] font-medium">{formatDateTime(snapshot.time)}</span>
                          <span className="block break-words text-[11px] leading-[1.55] text-[var(--muted)]">
                            {backupRunKind(snapshot.kind)} · {snapshot.hostname || state.deviceName} ·{" "}
                            {localTarget
                              ? `${snapshot.id}${snapshot.sizeBytes > 0 ? ` · ${formatFileSize(snapshot.sizeBytes)}` : ""}`
                              : `快照 ${snapshot.shortId || shortSnapshotId(snapshot.id)}`}
                          </span>
                        </div>
                        <Button
                          disabled={busy === "restore-start"}
                          onClick={() => void startRestoreFor(snapshot)}
                          size="sm"
                          variant="primary"
                        >
                          恢复此快照
                        </Button>
                      </div>
                    ))}
                  </div>
                )}
                <p className="mb-0 mt-3 text-[11px] leading-[1.6] text-[var(--faint)]">
                  {localTarget
                    ? "恢复会先解压 ZIP 到暂存目录并校验所有文件，校验通过前不会改动当前数据。更早的备份可能已被保留策略清理。"
                    : "恢复会先用 restic 把快照恢复到暂存目录并校验所有文件，校验通过前不会改动当前数据。更早的快照可能已被保留策略清理。"}
                </p>
              </>
            ) : null}

            {restoreStep === "progress" ? (
              <>
                <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
                  {localTarget
                    ? restoreState?.phase === "verifying"
                      ? "正在校验 ZIP 内文件与 app.db 完整性，校验通过后才会进入恢复方式。"
                      : "正在读取并校验 ZIP 备份，校验通过后才会进入恢复方式。"
                    : restoreState?.phase === "verifying"
                      ? "正在用 restic 校验快照文件与 app.db 完整性，校验通过后才会进入恢复方式。"
                      : "正在用 restic 恢复快照并校验文件，校验通过后才会写入暂存目录。"}
                </p>
                <div className="mt-3 flex items-center gap-2">
                  <span className="text-[12px] font-medium">
                    {localTarget ? "正在解压并校验" : "正在下载并校验"}
                  </span>
                  <span className="ml-auto">
                    <Badge label={`${restoreProgress.percent}%`} variant="purple" />
                  </span>
                </div>
                <div className="mt-2">
                  <ProgressBar
                    isLabelHidden
                    label="恢复进度"
                    value={restoreProgress.percent}
                    variant="accent"
                  />
                </div>
                <p className="mb-0 mt-2 text-[11px] leading-[1.6] text-[var(--faint)]">
                  {restoreProgress.line}
                  {restoreState?.phase === "verifying"
                    ? localTarget
                      ? " · 正在解压并校验 SHA-256 与 app.db 完整性…"
                      : " · 正在校验 SHA-256 与 app.db 完整性…"
                    : ""}
                </p>
                <div className="mt-3">
                  <Banner
                    description={
                      localTarget
                        ? "Muse 先解压 ZIP 到暂存目录，再校验 manifest 中每个文件的 SHA-256 与 app.db 完整性；校验失败可重试，取消时只删除暂存文件。"
                        : "restic 先恢复到暂存目录，再校验 manifest 中每个文件的 SHA-256 与 app.db 完整性；校验失败可重试，取消时只删除暂存文件。"
                    }
                    status="info"
                    title="不会改动当前数据"
                  />
                </div>
              </>
            ) : null}

            {restoreStep === "mode" ? (
              <>
                <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
                  选择恢复后的数据放在哪里。开始恢复前不会改动当前片库。
                </p>
                <RadioList
                  isLabelHidden
                  label="恢复方式"
                  onChange={(value) => setRestoreMode(value === "replace" ? "replace" : "export")}
                  orientation="vertical"
                  value={restoreMode}
                >
                  <RadioListItem
                    align="first-line"
                    className={cn(
                      "mt-2.5 rounded-[10px] border bg-[var(--panel-2)] p-3",
                      restoreMode === "export" ? "border-[var(--accent)]" : "border-[var(--border)]",
                    )}
                    label={<strong className="text-[12px] font-semibold">导出到文件夹（推荐）</strong>}
                    value="export"
                    description={
                      <div className="text-[11px] leading-[1.65] text-[var(--muted)]">
                        <p className="m-0">
                          把恢复后的数据目录写到一个新文件夹，不改动当前数据；检查后再决定是否替换。
                        </p>
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                          <span className="inline-flex min-w-0 items-center break-all rounded-lg border border-[var(--border)] bg-[var(--panel)] px-2 py-1 text-[11px]">
                            {exportDir || "尚未选择文件夹"}
                          </span>
                          <Button disabled={pickingDir} onClick={() => void pickExportDir()} size="sm">
                            {pickingDir ? "选择中…" : "选择文件夹…"}
                          </Button>
                        </div>
                      </div>
                    }
                  />
                  <RadioListItem
                    align="first-line"
                    className={cn(
                      "mt-2.5 rounded-[10px] border bg-[var(--panel-2)] p-3",
                      restoreMode === "replace" ? "border-[var(--accent)]" : "border-[var(--border)]",
                    )}
                    label={<strong className="text-[12px] font-semibold">恢复到本机（替换当前数据）</strong>}
                    value="replace"
                    description={
                      <div className="text-[11px] leading-[1.65] text-[var(--muted)]">
                        <p className="m-0">
                          先把当前数据目录移到 backup/pre-restore-&lt;时间&gt;，再应用恢复的数据；需要重启 Muse 生效。
                        </p>
                        <ul className="mb-0 mt-1.5 list-disc space-y-0.5 pl-[18px] leading-[1.7] marker:text-[var(--faint)]">
                          <li>手选封面不包含在备份中，恢复后会重新生成自动封面。</li>
                          <li>未完成或失败的字幕任务不会自动续跑，需要时再手动开始。</li>
                          <li>源视频路径如发生变化，恢复后需重新定位源文件夹。</li>
                          <li>API Key、局域网口令、扩展配对令牌需重新填写或重新配对。</li>
                        </ul>
                        <div className="mt-2">
                          <CheckboxInput
                            label="恢复后暂停字幕队列"
                            onChange={setPauseSubtitles}
                            value={pauseSubtitles}
                          />
                        </div>
                      </div>
                    }
                  />
                </RadioList>
                {restoreActionError ? (
                  <div className="mt-3">
                    <Banner description={restoreActionError} status="error" title="恢复失败" />
                  </div>
                ) : null}
              </>
            ) : null}

            {restoreStep === "done" ? (
              <>
                <div className="flex items-start gap-3 pt-1">
                  <span
                    aria-hidden="true"
                    className="inline-flex size-[34px] shrink-0 items-center justify-center rounded-full bg-[rgba(122,217,162,0.14)] text-[17px] text-[var(--success)]"
                  >
                    ✓
                  </span>
                  <div className="min-w-0 flex-1">
                    <h3 className="m-0 text-[14px] font-semibold">
                      {restoreResult?.mode === "replace" ? "已准备好，重启后生效" : "已导出到文件夹"}
                    </h3>
                    <p className="mb-0 mt-1 text-[12px] leading-5 text-[var(--muted)]">
                      {restoreResult?.mode === "replace" ? (
                        "恢复的数据已写入暂存区；关闭 Muse 并重新启动后，会自动把当前数据移到 backup/pre-restore-<时间> 并应用恢复的数据。"
                      ) : (
                        <>
                          恢复的数据已写入{" "}
                          <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px]">
                            {restoreResult?.resultDir || exportDir}
                          </code>
                          ，当前数据没有改变。
                        </>
                      )}
                    </p>
                  </div>
                </div>
                <div className="mt-3 rounded-[9px] border border-[var(--border)] bg-[var(--panel-2)] px-3 py-2.5 text-[11px] leading-[1.7] text-[var(--muted)]">
                  <strong className="font-medium text-[var(--text)]">
                    {verifiedRestore
                      ? `${verifiedRestore.filesTotal} 个文件${
                          formatFileSize(verifiedRestore.bytesTotal) ? `（${formatFileSize(verifiedRestore.bytesTotal)}）` : ""
                        }已校验通过`
                      : "文件已校验通过"}
                  </strong>
                  ，包含 <code className="rounded bg-[var(--panel)] px-1 py-0.5 font-mono text-[10.5px]">app.db</code>
                  、字幕成品、刮削封面、演员头像与精彩时刻。
                  <br />
                  {restoreResult?.mode === "replace"
                    ? "当前数据尚未改动；重启前请不要删除 backup/restore-pending 目录。"
                    : "若要用它替换当前数据：关闭 Muse，先把现有数据目录改名备份，再把导出文件夹的内容复制到数据目录位置后重新启动。"}
                </div>
                <p className="mb-0 mt-2.5 text-[11px] leading-[1.6] text-[var(--faint)]">
                  手选封面与中间缓存不在备份中；源视频需要保持可用，路径变化时恢复后需重新定位。未完成的字幕任务重跑会重新占用 GPU / LLM。
                </p>
              </>
            ) : null}

            {restoreStep === "error" ? (
              <>
                <Banner description={restoreErrorText} status="error" title="恢复失败" />
                <p className="mb-0 mt-3 text-[11px] leading-[1.65] text-[var(--muted)]">
                  可以点「重试」让 restic 重新恢复并校验；如果反复失败，请换一个快照或检查 Cloudflare R2 是否正常。当前数据没有被改动。
                </p>
              </>
            ) : null}
          </div>

          <DialogFooter className="shrink-0 border-t border-[var(--border)] px-5 py-3">
            {restoreStep === "pick" ? (
              <Button onClick={closeRestoreWizard}>取消</Button>
            ) : null}
            {restoreStep === "progress" ? (
              <Button onClick={closeRestoreWizard}>取消恢复</Button>
            ) : null}
            {restoreStep === "mode" ? (
              <>
                <Button
                  className="mr-auto"
                  onClick={() => {
                    setRestoreStep("pick");
                    lastRestorePhaseRef.current = "";
                  }}
                >
                  返回
                </Button>
                <Button disabled={applyingRestore} onClick={closeRestoreWizard}>
                  取消
                </Button>
                <Button
                  disabled={applyingRestore || (restoreMode === "export" && !exportDir.trim())}
                  onClick={() => void applyRestore()}
                  variant="primary"
                >
                  {applyingRestore ? "恢复中…" : "开始恢复"}
                </Button>
              </>
            ) : null}
            {restoreStep === "done" ? (
              <Button onClick={closeRestoreWizard} variant="primary">
                完成
              </Button>
            ) : null}
            {restoreStep === "error" ? (
              <>
                <Button className="mr-auto" onClick={closeRestoreWizard}>
                  取消
                </Button>
                <Button
                  disabled={!selectedSnapshot}
                  onClick={() => {
                    if (selectedSnapshot) void startRestoreFor(selectedSnapshot);
                  }}
                  variant="primary"
                >
                  重试
                </Button>
              </>
            ) : null}
          </DialogFooter>
        </DialogContent>
      </Dialog>

    </section>
  );
}
