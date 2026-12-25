import { useEffect, useState, type ReactNode } from "react";
import { Film, Pause as PauseIcon } from "lucide-react";
import { Banner, EmptyState, ProgressBar, Skeleton, Spinner, Switch } from "../ui/astryx";
import { Button } from "../ui/button";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { invalidate } from "../services/live";
import {
  getPreviewBatchState,
  pausePreviewBatch,
  recheckPreviewBatch,
  resumePreviewBatch,
  setPreviewBatchAuto,
} from "../services/desktop";
import type { PreviewBatchState } from "../types";
import {
  formatBatchCount,
  formatBatchDuration,
  previewBatchPercent,
  previewBatchPhase,
  type PreviewBatchPhase,
} from "../utils/previewBatch";
import { cn } from "../lib/utils";

type BatchAction = "auto" | "pause" | "resume" | "recheck";

const PILL: Record<PreviewBatchPhase, { label: string; className: string }> = {
  loading: {
    label: "读取中",
    className: "bg-[rgba(155,155,165,0.14)] text-[var(--muted)]",
  },
  running: {
    label: "后台生成中",
    className: "bg-[rgba(124,92,255,0.16)] text-[var(--accent-text)]",
  },
  paused: {
    label: "已暂停",
    className: "bg-[rgba(224,182,79,0.13)] text-[var(--warning)]",
  },
  done: {
    label: "已完成",
    className: "bg-[rgba(122,217,162,0.12)] text-[var(--success)]",
  },
  empty: {
    label: "无可处理视频",
    className: "bg-[rgba(155,155,165,0.14)] text-[var(--muted)]",
  },
  off: {
    label: "未开启",
    className: "bg-[rgba(155,155,165,0.14)] text-[var(--muted)]",
  },
  error: {
    label: "状态不可用",
    className: "bg-[rgba(229,83,75,0.13)] text-[var(--danger)]",
  },
};

const DESCRIPTION: Record<PreviewBatchPhase, string> = {
  loading: "正在读取后台预处理状态与进度…",
  running:
    "启动后在后台按顺序为全库视频生成预览，不进入任务中心。已生成的指纹一致缓存直接复用；网盘、缺失、离线与不足 1 秒的视频自动跳过。",
  paused: "后台作业已暂停，不会继续占用 CPU；已生成的预览和当前进度都会保留。",
  done: "启动后在后台按顺序为全库视频生成预览，不进入任务中心。已生成的指纹一致缓存直接复用。",
  empty:
    "启动后在后台按顺序为全库视频生成预览；网盘、缺失、离线与不足 1 秒的视频不会进入后台队列。",
  off: "后台不会主动预处理，也不会显示进度。开启后立即检查全库并开始，之后每次启动自动续跑；悬停与长按仍会按需生成单条预览。",
  error: "后台预处理无法读取当前进度；已有预览缓存和按需悬停不受影响。",
};

/**
 * Settings → 界面: the daemon-like library-wide preview pass. It shows the
 * backend snapshot, polls only while the pass is running, and keeps every
 * action as one call followed by a state replace, so pausing or disabling
 * reflects the backend's decision rather than a local guess.
 */
export default function PreviewBatchPanel() {
  const { data: state, error: queryError, reload, mutate } = useLiveQuery(
    getPreviewBatchState,
    "preview-batch",
  );
  const [busy, setBusy] = useState<BatchAction | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const backendError =
    state?.status === "error" ? state.error || "后端暂未返回具体原因" : null;
  const errorText = actionError ?? backendError ?? queryError;
  const phase: PreviewBatchPhase = errorText
    ? "error"
    : !state
      ? "loading"
      : previewBatchPhase(state);

  // Poll only while progress can move. Pausing, switching off, or an action in
  // flight stops the timer; the next mutation or reload starts a fresh one.
  const shouldPoll = state?.status === "running" && busy === null && !actionError;
  useEffect(() => {
    if (!shouldPoll) return;
    const timer = window.setInterval(() => reload(), 1000);
    return () => window.clearInterval(timer);
  }, [shouldPoll, reload]);

  const runAction = async (
    kind: BatchAction,
    request: () => Promise<PreviewBatchState>,
  ) => {
    if (busy) return;
    setBusy(kind);
    setActionError(null);
    try {
      const next = await request();
      mutate(next);
      invalidate();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(null);
    }
  };

  const handleAutoChange = (enabled: boolean) => {
    void runAction("auto", () => setPreviewBatchAuto(enabled));
  };

  const handleRetry = () => {
    if (busy) return;
    if (state?.status === "error") {
      // A scan failure keeps the switch on; rechecking rebuilds the plan and
      // retries the read instead of only refreshing the same error snapshot.
      void runAction("recheck", recheckPreviewBatch);
      return;
    }
    setActionError(null);
    reload();
  };

  return (
    <div className="mt-4 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-5">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="m-0 text-[14px] font-semibold leading-5">全库预览预处理</h3>
            <StatusPill phase={phase} />
          </div>
          <p className="mb-0 mt-1 max-w-[560px] text-[12px] leading-5 text-[var(--muted)]">
            {DESCRIPTION[phase]}
          </p>
        </div>
        <div className="ml-auto flex shrink-0 items-center gap-2">
          <span className="whitespace-nowrap text-[12px] text-[var(--muted)]">启动时自动续跑</span>
          <Switch
            className="shrink-0"
            isDisabled={!state || phase === "loading" || busy !== null}
            isLabelHidden
            label="启动时自动续跑"
            onChange={handleAutoChange}
            size="md"
            value={state?.auto ?? false}
          />
        </div>
      </div>

      <div className="mt-4">
        {phase === "loading" ? (
          <BatchLoading />
        ) : phase === "error" ? (
          <BatchError errorText={errorText ?? "无法读取后台预处理状态"} retrying={busy === "recheck"} onRetry={handleRetry} />
        ) : phase === "off" || phase === "empty" ? (
          <BatchIdle phase={phase} />
        ) : state ? (
          <BatchRunView
            busy={busy}
            phase={phase}
            state={state}
            onPause={() => void runAction("pause", pausePreviewBatch)}
            onRecheck={() => void runAction("recheck", recheckPreviewBatch)}
            onResume={() => void runAction("resume", resumePreviewBatch)}
          />
        ) : null}
      </div>
    </div>
  );
}

function StatusPill({ phase }: { phase: PreviewBatchPhase }) {
  const meta = PILL[phase];
  return (
    <span
      className={cn(
        "inline-flex h-[22px] shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full px-2 text-[11px] leading-none",
        meta.className,
      )}
    >
      {phase === "running" ? (
        <Spinner aria-hidden="true" shade="inherit" size="sm" />
      ) : null}
      {meta.label}
    </span>
  );
}

function BatchLoading() {
  return (
    <div aria-busy="true">
      <Skeleton height={16} radius={1} width={180} />
      <Skeleton className="mt-2" height={6} index={1} radius="rounded" width="100%" />
      <Skeleton className="mt-3" height={36} index={2} radius={2} width="100%" />
      <div className="mt-2.5 grid grid-cols-3 gap-2">
        <Skeleton height={30} index={3} radius={2} />
        <Skeleton height={30} index={4} radius={2} />
        <Skeleton height={30} index={5} radius={2} />
      </div>
      <Skeleton className="mt-3.5" height={14} index={6} radius={1} width="58%" />
    </div>
  );
}

function BatchError({
  errorText,
  retrying,
  onRetry,
}: {
  errorText: string;
  retrying: boolean;
  onRetry: () => void;
}) {
  return (
    <>
      <Banner
        description={errorText}
        role="alert"
        status="error"
        title="无法读取后台预处理状态"
      />
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <Button disabled={retrying} onClick={onRetry} size="sm">
          重试
        </Button>
      </div>
      <BatchFoot>
        重试只会重新读取状态并补查缺口，不会重新编码已经就绪的预览。
      </BatchFoot>
    </>
  );
}

function BatchIdle({ phase }: { phase: "off" | "empty" }) {
  if (phase === "off") {
    return (
      <>
        <EmptyState
          description="打开右侧开关即可从当前缓存缺口开始检查；已有预览不会删除，按需预览继续可用。"
          icon={<Film aria-hidden="true" className="size-4 text-[var(--muted)]" />}
          isCompact
          title="后台预处理已关闭"
        />
        <BatchFoot>
          只读源视频，预览只写入数据目录 <CachePath />。
        </BatchFoot>
      </>
    );
  }
  return (
    <>
      <EmptyState
        description="收藏库为空，或视频源文件不可用（网盘、缺失、磁盘离线、时长过短）。"
        icon={<Film aria-hidden="true" className="size-4 text-[var(--muted)]" />}
        isCompact
        title="暂无需要预处理的视频"
      />
      <BatchFoot>开关保持开启；今后加入视频并重启应用后，会自动续跑检查。</BatchFoot>
    </>
  );
}

function BatchRunView({
  busy,
  phase,
  state,
  onPause,
  onRecheck,
  onResume,
}: {
  busy: BatchAction | null;
  phase: "running" | "paused" | "done";
  state: PreviewBatchState;
  onPause: () => void;
  onRecheck: () => void;
  onResume: () => void;
}) {
  const percent = previewBatchPercent(state);
  return (
    <>
      <div className="flex items-baseline justify-between gap-3 text-[12px] text-[var(--muted)]">
        <span className="min-w-0">
          已检查{" "}
          <strong className="font-semibold tabular-nums text-[var(--text)]">
            {formatBatchCount(state.checked)}
          </strong>{" "}
          / {formatBatchCount(state.total)} 部视频
        </span>
        <span className="shrink-0 font-semibold tabular-nums text-[var(--text)]">{percent}%</span>
      </div>
      <ProgressBar
        className="mt-2"
        isLabelHidden
        label="全库预览预处理进度"
        max={100}
        value={percent}
      />

      {phase === "running" || phase === "paused" ? (
        <CurrentItem phase={phase} state={state} />
      ) : null}

      <BatchStats state={state} />

      {phase === "done" ? (
        <Banner
          className="mt-3"
          description={
            state.failed > 0
              ? "失败条目已记录 10 分钟冷却；稍后可点「重新检查」重试。新增收藏会在下次启动或重新检查时补入。"
              : "新增收藏会在下次启动或重新检查时补入。"
          }
          role="status"
          status="success"
          title="全部视频已检查，无需再处理"
        />
      ) : null}

      <div className="mt-3 flex flex-wrap items-center gap-2">
        {phase === "running" ? (
          <Button disabled={busy !== null} onClick={onPause} size="sm">
            暂停
          </Button>
        ) : null}
        {phase === "paused" ? (
          <Button disabled={busy !== null} onClick={onResume} size="sm" variant="primary">
            继续
          </Button>
        ) : null}
        {phase === "done" ? (
          <Button disabled={busy !== null} onClick={onRecheck} size="sm">
            重新检查
          </Button>
        ) : null}
      </div>

      <BatchFoot>
        <BatchFootCopy phase={phase} state={state} />
      </BatchFoot>
    </>
  );
}

function CurrentItem({
  phase,
  state,
}: {
  phase: "running" | "paused";
  state: PreviewBatchState;
}) {
  const paused = phase === "paused";
  const name = state.currentName?.trim();
  const label = paused ? "已暂停在" : name ? "正在生成" : "正在检查";
  const display = name || (paused ? "—" : "正在准备下一条…");
  return (
    <div className="mt-3 flex min-h-[34px] items-center gap-2 rounded-[8px] border border-[var(--border)] bg-[var(--bg)] px-2.5 py-[7px]">
      {paused ? (
        <PauseIcon
          aria-hidden="true"
          className="size-3.5 shrink-0 text-[var(--warning)]"
          fill="currentColor"
        />
      ) : (
        <Spinner aria-hidden="true" className="shrink-0" size="md" />
      )}
      <div className="min-w-0 flex-1">
        <span className="block text-[10px] leading-[14px] text-[var(--faint)]">{label}</span>
        <span
          className="line-clamp-2 break-words text-[12px] leading-[17px] text-[var(--text)]"
          title={name || undefined}
        >
          {display}
        </span>
      </div>
      <span className="shrink-0 whitespace-nowrap text-[11px] text-[var(--muted)]">
        {paused ? "继续后从这条接着生成" : "悬停 / 长按优先插队"}
      </span>
    </div>
  );
}

function BatchStats({ state }: { state: PreviewBatchState }) {
  const stats = [
    { label: "新生成", value: state.generated, danger: false },
    { label: "跳过", value: state.skipped, danger: false },
    { label: "失败", value: state.failed, danger: state.failed > 0 },
  ];
  return (
    <div className="mt-2.5 grid grid-cols-3 gap-2">
      {stats.map((stat) => (
        <div
          className="flex min-w-0 items-baseline gap-1.5 whitespace-nowrap rounded-[8px] bg-[var(--panel-2)] px-2.5 py-[7px] text-[11px] text-[var(--muted)]"
          key={stat.label}
        >
          <b
            className={cn(
              "overflow-hidden text-ellipsis text-[13px] font-semibold tabular-nums text-[var(--text)]",
              stat.danger && "text-[var(--danger)]",
            )}
          >
            {formatBatchCount(stat.value)}
          </b>
          <span>{stat.label}</span>
        </div>
      ))}
    </div>
  );
}

function BatchFootCopy({
  phase,
  state,
}: {
  phase: "running" | "paused" | "done";
  state: PreviewBatchState;
}) {
  if (phase === "paused") {
    return (
      <>
        点击「继续」会从当前视频接着生成。关闭「启动时自动续跑」会停止本次作业，并在下次启动时保持关闭。
      </>
    );
  }
  if (phase === "done") {
    return (
      <>
        预览写至数据目录 <CachePath />，只读源视频；关闭「启动时自动续跑」不会删除任何缓存。
      </>
    );
  }
  const elapsed = formatBatchDuration(state.elapsedMs ?? 0);
  const eta = formatBatchDuration(state.etaMs ?? 0);
  const timing =
    elapsed && eta
      ? `已用${elapsed}，预计还需${eta}。`
      : elapsed
        ? `已用${elapsed}。`
        : "";
  return (
    <>
      {timing}
      预览写至数据目录 <CachePath />，只读源视频；按 640p / 15 秒规格，单条约 0.5 MB。退出或暂停会保留已生成的缓存。
      {state.failed > 0
        ? `失败累计 ${formatBatchCount(state.failed)} 条，均保留冷却记录。`
        : ""}
    </>
  );
}

function BatchFoot({ children }: { children: ReactNode }) {
  return (
    <p className="mb-0 mt-3 text-[11px] leading-[17px] text-[var(--muted)]">{children}</p>
  );
}

function CachePath() {
  return (
    <code className="rounded bg-[var(--panel-2)] px-1 py-0.5 font-mono text-[10.5px] text-[var(--text)]">
      previews/
    </code>
  );
}
