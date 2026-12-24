import { useState, type ReactNode } from "react";

import type {
  TaskAttempt,
  TaskCenterDetail,
  TaskCenterItem,
  TaskRecord,
  TaskWorkItem,
  Video,
} from "../../types";
import { formatDateTime } from "../../utils/datetime";
import { formatDuration, videoCoverURL } from "../../utils/format";
import {
  taskCurrentText,
  taskCanRetry,
  taskDisplayStatus,
  taskProgressPercent,
  taskProgressText,
  taskStatusMeta,
  taskTriggerLabel,
  taskTypeMeta,
  taskVideoLabel,
  type TaskVideoGroup,
} from "../../utils/taskCenter";
import { videoDisplayName } from "../../utils/videoName";
import { cn } from "../../lib/utils";
import { Badge, EmptyState, ProgressBar, Spinner } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { TaskActions, TaskRetryButton } from "./TaskActions";

type BadgeTone = "neutral" | "purple" | "success" | "warning" | "error";

const ATTEMPT_STATE_META: Record<string, { label: string; tone: BadgeTone }> = {
  running: { label: "执行中", tone: "purple" },
  waiting: { label: "等待访问 JavDB", tone: "warning" },
  succeeded: { label: "成功", tone: "success" },
  partial: { label: "部分完成", tone: "warning" },
  failed: { label: "失败", tone: "error" },
  retryable: { label: "等待重试", tone: "warning" },
  interrupted: { label: "已中断", tone: "neutral" },
  cancelled: { label: "已取消", tone: "neutral" },
};

const WORK_ITEM_STATE_META: Record<string, { label: string; tone: BadgeTone }> = {
  queued: { label: "排队中", tone: "neutral" },
  running: { label: "执行中", tone: "purple" },
  succeeded: { label: "已完成", tone: "success" },
  failed: { label: "失败", tone: "error" },
  cancelled: { label: "已取消", tone: "neutral" },
};

function stateMeta(
  map: Record<string, { label: string; tone: BadgeTone }>,
  value: string,
) {
  return map[value] ?? { label: value || "未知", tone: "neutral" as BadgeTone };
}

function progressVariant(task: TaskRecord): "accent" | "success" | "warning" | "error" | "neutral" {
  switch (taskDisplayStatus(task)) {
    case "succeeded":
      return "success";
    case "partial":
    case "waiting":
    case "paused":
    case "cancelling":
      return "warning";
    case "failed":
      return "error";
    case "cancelled":
      return "neutral";
    default:
      return "accent";
  }
}

function taskTime(value: number | undefined, empty: string) {
  return value ? formatDateTime(value) : empty;
}

export function TaskTypeBadge({
  type,
  className,
  iconOnly = false,
}: {
  type: string;
  className?: string;
  iconOnly?: boolean;
}) {
  const meta = taskTypeMeta(type);
  return (
    <span
      className={cn(
        "inline-flex shrink-0 items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium leading-4",
        iconOnly && "size-7 justify-center px-0",
        className,
      )}
      style={{
        backgroundColor: meta.background,
        borderColor: meta.border,
        color: meta.color,
      }}
    >
      <Icon className={iconOnly ? "size-3.5" : "size-3"} name={meta.icon} />
      {iconOnly ? null : (
        <span>{meta.taskName}</span>
      )}
    </span>
  );
}

export function TaskStatusBadge({ task }: { task: TaskRecord }) {
  const meta = taskStatusMeta(task);
  return <Badge label={meta.label} variant={meta.variant} />;
}

export function TaskProgressBar({
  task,
  className,
}: {
  task: TaskRecord;
  className?: string;
}) {
  const percent = taskProgressPercent(task);
  const indeterminate =
    percent === null && (task.state === "running" || task.state === "cancelling");
  if (percent === null && !indeterminate) return null;
  return (
    <ProgressBar
      className={className}
      isIndeterminate={indeterminate}
      isLabelHidden
      label={`${task.title} 进度`}
      value={percent ?? 0}
      variant={progressVariant(task)}
    />
  );
}

export function TaskVideoGroupHeader({
  group,
  onOpenVideo,
  compact = false,
}: {
  group: TaskVideoGroup;
  onOpenVideo?: (video: Video) => void;
  compact?: boolean;
}) {
  const video = group.video;
  const meta = [group.subtitle, `${group.tasks.length} 条任务`].filter(Boolean).join(" · ");
  const hasCover = Boolean(video?.thumbnailPath || video?.scrapedCoverPath);
  return (
    <div className="flex min-w-0 items-center gap-3">
      <div
        className={cn(
          "shrink-0 overflow-hidden rounded-[7px] bg-[var(--media)]",
          compact ? "h-14 w-10" : "h-16 w-12",
        )}
      >
        {video && hasCover ? (
          <CoverImage
            className="block size-full"
            loading="lazy"
            src={videoCoverURL(video)}
            variant="portrait"
          />
        ) : (
          <div className="flex size-full items-center justify-center text-[var(--muted)]">
            <Icon className="size-4" name="grid" />
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <div className="truncate text-[11px] font-semibold uppercase tracking-wide text-[var(--accent-text)]">
          {group.code}
        </div>
        <div className="mt-0.5 truncate text-[13px] font-semibold leading-5">
          {group.title}
        </div>
        <div className="mt-0.5 truncate text-[11px] leading-4 text-[var(--muted)]">{meta}</div>
      </div>
      {video && onOpenVideo ? (
        compact ? (
          <Button
            aria-label={`打开原影片 ${videoDisplayName(video)}`}
            className="size-8 shrink-0 p-0"
            icon={<Icon className="size-3.5" name="chevron-right" />}
            onClick={() => onOpenVideo(video)}
            size="sm"
            tooltip="打开原影片"
            variant="ghost"
          />
        ) : (
          <Button
            className="h-8 shrink-0 whitespace-nowrap px-3 text-[11px]"
            icon={<Icon className="size-3.5" name="grid" />}
            onClick={() => onOpenVideo(video)}
            size="sm"
            variant="ghost"
          >
            打开原影片
          </Button>
        )
      ) : null}
    </div>
  );
}

export function TaskRow({
  item,
  selected = false,
  compact = false,
  onSelect,
  onNotify,
}: {
  item: TaskCenterItem;
  selected?: boolean;
  compact?: boolean;
  onSelect: (taskId: number) => void;
  onNotify?: (message: string, kind: "success" | "error") => void;
}) {
  const task = item.task;
  const meta = taskTypeMeta(task.type);
  const failed = taskDisplayStatus(task) === "failed";
  const waiting = taskDisplayStatus(task) === "waiting";
  const retryable = taskCanRetry(task);
  const progressKnown = taskProgressPercent(task) !== null;
  return (
    <div
      className={cn(
        "group flex min-h-12 w-full min-w-0 items-center gap-2.5 rounded-[var(--radius)] border px-2.5 py-2 transition-colors",
        selected
          ? "border-[var(--accent)] bg-[var(--accent-bg)]"
          : "border-[var(--border)] bg-[var(--card)] hover:border-[var(--accent)]/50",
      )}
    >
      <Button
        aria-pressed={selected}
        className="h-auto min-h-0 min-w-0 flex-1 justify-start gap-2.5 rounded-none border-0 bg-transparent px-0 py-0 text-left hover:bg-transparent"
        onClick={() => onSelect(task.id)}
        variant="ghost"
      >
        <span
          className="flex size-7 shrink-0 items-center justify-center rounded-[7px]"
          style={{ backgroundColor: meta.background, color: meta.color }}
        >
          <Icon className="size-3.5" name={meta.icon} />
        </span>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <span className={cn("min-w-0 truncate font-medium", compact ? "text-[12px]" : "text-[13px]")}>
              {meta.taskName}
            </span>
            <TaskStatusBadge task={task} />
          </span>
          <span
            className={cn(
              "truncate text-[11px] leading-4",
              failed ? "text-[var(--danger)]" : waiting ? "text-[var(--warning)]" : "text-[var(--muted)]",
            )}
          >
            {taskCurrentText(task)}
          </span>
          {compact ? null : <TaskProgressBar className="mt-1" task={task} />}
        </span>
        {compact ? (
          retryable ? null : (
            <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="chevron-right" />
          )
        ) : retryable && !progressKnown ? null : (
          <span className="flex w-[92px] shrink-0 flex-col items-end gap-1">
            <span className="text-[11px] tabular-nums text-[var(--muted)]">
              {taskProgressText(task)}
            </span>
            <TaskProgressBar className="w-full" task={task} />
          </span>
        )}
      </Button>
      {retryable ? <TaskRetryButton onNotify={onNotify} task={task} /> : null}
    </div>
  );
}

export function TaskVideoLinkCard({
  task,
  video,
  onOpenVideo,
  compact = false,
}: {
  task: TaskRecord;
  video?: Video;
  onOpenVideo?: (video: Video) => void;
  compact?: boolean;
}) {
  if (!video) {
    const subject =
      task.subjectKind === "actor"
        ? "演员"
        : task.videoId
          ? "原影片"
          : "资料库";
    const title = task.subjectTitle || taskVideoLabel(undefined, task);
    const detail = task.videoId ? `原影片 #${task.videoId} 已不在收藏库` : "该任务不关联原影片";
    return (
      <div className="flex min-w-0 items-center gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3 py-2.5">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-[8px] bg-[var(--panel-2)] text-[var(--muted)]">
          <Icon className="size-4" name={task.subjectKind === "actor" ? "users" : "list-checks"} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="text-[11px] text-[var(--faint)]">关联{subject}</div>
          <div className="truncate text-[13px] font-semibold">{title}</div>
          <div className="mt-0.5 truncate text-[11px] text-[var(--muted)]">{detail}</div>
        </div>
      </div>
    );
  }

  const meta = [
    formatDuration(video.durationMs),
    video.actors?.slice(0, 2).join(" / "),
    videoDisplayName(video) !== (video.javCode || video.collectionCode || video.fileName)
      ? video.javCode || video.collectionCode || video.fileName
      : "",
  ]
    .filter(Boolean)
    .join(" · ");
  const hasCover = Boolean(video.thumbnailPath || video.scrapedCoverPath);
  return (
    <div className="flex min-w-0 items-center gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3 py-2.5">
      <div
        className={cn(
          "shrink-0 overflow-hidden rounded-[7px] bg-[var(--media)]",
          compact ? "h-14 w-10" : "h-16 w-12",
        )}
      >
        {hasCover ? (
          <CoverImage
            className="block size-full"
            loading="lazy"
            src={videoCoverURL(video)}
            variant="portrait"
          />
        ) : (
          <div className="flex size-full items-center justify-center text-[var(--muted)]">
            <Icon className="size-4" name="grid" />
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--accent-text)]">
          {video.javCode || video.collectionCode || video.fileName}
        </div>
        <div className="mt-0.5 truncate text-[13px] font-semibold">
          {videoDisplayName(video)}
        </div>
        <div className="mt-0.5 truncate text-[11px] text-[var(--muted)]">
          {meta ? `${meta} · 原影片` : "原影片"}
        </div>
      </div>
      {onOpenVideo ? (
        <Button
          className="h-8 shrink-0 whitespace-nowrap px-2.5 text-[11px]"
          onClick={() => onOpenVideo(video)}
          size="sm"
          variant="default"
        >
          打开
        </Button>
      ) : null}
    </div>
  );
}

export function TaskDetailHeading({
  task,
  video,
  compact = false,
}: {
  task: TaskRecord;
  video?: Video;
  compact?: boolean;
}) {
  const meta = taskTypeMeta(task.type);
  const linked = video
    ? video.javCode || video.collectionCode || video.fileName
    : task.subjectTitle || taskVideoLabel(undefined, task);
  return (
    <div className="min-w-0 flex-1">
      <div className="flex min-w-0 items-center gap-1.5 text-[11px] text-[var(--faint)]">
        <Icon className="size-3" name={meta.icon} />
        <span>{meta.label}</span>
        <span>·</span>
        <span className="truncate">{linked}</span>
      </div>
      <h2 className={cn("m-0 mt-0.5 truncate font-semibold", compact ? "text-[14px]" : "text-[15px]")}>
        {meta.taskName}
      </h2>
    </div>
  );
}

function DetailSection({
  title,
  children,
  className,
}: {
  title: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section
      className={cn(
        "rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] p-3.5",
        className,
      )}
    >
      <h3 className="m-0 mb-2.5 text-[12px] font-semibold text-[var(--text)]">{title}</h3>
      {children}
    </section>
  );
}

function MetaRow({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-3">
      <dt className="shrink-0 text-[11px] text-[var(--faint)]">{label}</dt>
      <dd className="m-0 min-w-0 truncate text-right text-[12px] text-[var(--text)]">{value}</dd>
    </div>
  );
}

function TaskProgressSection({ task }: { task: TaskRecord }) {
  const percent = taskProgressPercent(task);
  const meta = taskTypeMeta(task.type);
  const current = taskCurrentText(task);
  const status = taskDisplayStatus(task);
  return (
    <div className="flex flex-col gap-3">
      <DetailSection title="任务进度">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <div className="text-[11px] text-[var(--muted)]">
              {percent !== null ? "完成进度" : "当前状态"}
            </div>
            <div className="mt-0.5 text-[22px] font-semibold leading-7 tabular-nums">
              {percent !== null ? `${percent}%` : taskProgressText(task)}
            </div>
          </div>
          <div className="min-w-0 text-right">
            <div className="text-[11px] text-[var(--faint)]">执行器</div>
            <div className="mt-0.5 max-w-[160px] truncate text-[12px] font-medium">
              {task.executor || "—"}
            </div>
          </div>
        </div>
        <TaskProgressBar className="mt-2.5" task={task} />
        <div className="mt-2.5 flex items-start gap-2 text-[12px] leading-5">
          <Icon
            className={cn(
              "mt-0.5 size-3.5 shrink-0",
              status === "failed"
                ? "text-[var(--danger)]"
                : status === "waiting"
                  ? "text-[var(--warning)]"
                  : "text-[var(--accent-text)]",
            )}
            name={status === "failed" ? "alert" : status === "waiting" ? "star" : "list-checks"}
          />
          <span className="min-w-0 break-words">{current}</span>
        </div>
        {task.description ? (
          <p className="mb-0 mt-2 whitespace-pre-wrap break-words text-[11px] leading-relaxed text-[var(--muted)]">
            {task.description}
          </p>
        ) : null}
        {task.error ? (
          <div
            className="mt-2.5 whitespace-pre-wrap break-words rounded-[8px] border border-[var(--danger)]/30 bg-[var(--danger)]/10 px-2.5 py-2 text-[11px] leading-5 text-[var(--danger)]"
            role="alert"
          >
            {task.errorCode ? `${task.errorCode} · ` : ""}
            {task.error}
          </div>
        ) : null}
      </DetailSection>

      <DetailSection title="任务信息">
        <dl className="m-0 grid gap-x-5 gap-y-2 sm:grid-cols-2">
          <MetaRow label="任务类型" value={meta.label} />
          <MetaRow label="触发来源" value={taskTriggerLabel(task.trigger)} />
          <MetaRow label="尝试次数" value={`${task.attempts} / ${task.maxAttempts}`} />
          <MetaRow label="优先级" value={task.priority} />
          <MetaRow label="创建时间" value={taskTime(task.createdAt, "未提供")} />
          <MetaRow label="最近更新" value={taskTime(task.updatedAt, "未提供")} />
          <MetaRow label="开始时间" value={taskTime(task.startedAt, "未开始")} />
          <MetaRow label="结束时间" value={taskTime(task.finishedAt, "未结束")} />
          {task.retryOf ? (
            <MetaRow label="重试来源" value={`任务 #${task.retryOf}`} />
          ) : null}
          {task.batchId ? <MetaRow label="批次" value={task.batchId} /> : null}
        </dl>
      </DetailSection>
    </div>
  );
}

function AttemptRow({ attempt }: { attempt: TaskAttempt }) {
  const meta = stateMeta(ATTEMPT_STATE_META, attempt.state);
  return (
    <li className="flex gap-2.5 border-b border-[var(--border)] pb-3 last:border-b-0 last:pb-0">
      <span className="flex size-7 shrink-0 items-center justify-center rounded-full bg-[var(--panel-2)] text-[11px] font-semibold tabular-nums">
        {attempt.number}
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 flex-wrap items-center gap-1.5">
          <span className="text-[12px] font-medium">第 {attempt.number} 次执行</span>
          <Badge label={meta.label} variant={meta.tone} />
          <span className="ml-auto text-[11px] tabular-nums text-[var(--faint)]">
            {taskTime(attempt.startedAt, "未开始")}
            {attempt.finishedAt ? ` – ${taskTime(attempt.finishedAt, "")}` : ""}
          </span>
        </div>
        {attempt.message ? (
          <p className="mb-0 mt-1 break-words text-[11px] leading-5 text-[var(--muted)]">
            {attempt.message}
          </p>
        ) : null}
        {attempt.error ? (
          <p className="mb-0 mt-1 break-words text-[11px] leading-5 text-[var(--danger)]">
            {attempt.errorCode ? `${attempt.errorCode} · ` : ""}
            {attempt.error}
          </p>
        ) : null}
      </div>
    </li>
  );
}

function WorkItemRow({ item }: { item: TaskWorkItem }) {
  const meta = stateMeta(WORK_ITEM_STATE_META, item.state);
  return (
    <li className="rounded-[8px] border border-[var(--border)] bg-[var(--panel-2)] px-2.5 py-2">
      <div className="flex min-w-0 items-center gap-2">
        <code className="min-w-0 flex-1 truncate text-[11px] text-[var(--text)]">{item.key}</code>
        <Badge label={meta.label} variant={meta.tone} />
      </div>
      <div className="mt-1 text-[11px] text-[var(--faint)]">
        尝试 {item.attempts} 次 · 更新于 {formatDateTime(item.updatedAt)}
      </div>
      {item.result ? (
        <p className="mb-0 mt-1 break-words text-[11px] leading-5 text-[var(--muted)]">{item.result}</p>
      ) : null}
      {item.error ? (
        <p className="mb-0 mt-1 break-words text-[11px] leading-5 text-[var(--danger)]">{item.error}</p>
      ) : null}
    </li>
  );
}

function TaskExecutionSection({
  attempts,
  workItems,
}: {
  attempts: TaskAttempt[];
  workItems: TaskWorkItem[];
}) {
  return (
    <div className="flex flex-col gap-3">
      <DetailSection title={`执行记录（${attempts.length}）`}>
        {attempts.length === 0 ? (
          <p className="m-0 text-[12px] text-[var(--muted)]">还没有执行记录。</p>
        ) : (
          <ol className="m-0 flex list-none flex-col gap-3 p-0">
            {attempts.map((attempt) => (
              <AttemptRow attempt={attempt} key={attempt.id} />
            ))}
          </ol>
        )}
      </DetailSection>
      {workItems.length > 0 ? (
        <DetailSection title={`工作项（${workItems.length}）`}>
          <ul className="m-0 flex list-none flex-col gap-2 p-0">
            {workItems.map((item) => (
              <WorkItemRow item={item} key={item.id} />
            ))}
          </ul>
        </DetailSection>
      ) : null}
    </div>
  );
}

export function TaskDetailBody({
  task,
  video,
  detail,
  loading,
  error,
  reload,
  onOpenVideo,
  compact = false,
}: {
  task: TaskRecord;
  video?: Video;
  detail: TaskCenterDetail | null;
  loading: boolean;
  error: string | null;
  reload: () => void;
  onOpenVideo?: (video: Video) => void;
  compact?: boolean;
}) {
  const [tab, setTab] = useState<"progress" | "execution">("progress");
  const currentTask = detail?.task ?? task;
  const linkedVideo = detail?.video ?? video;
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <TaskVideoLinkCard
        compact={compact}
        onOpenVideo={onOpenVideo}
        task={currentTask}
        video={linkedVideo}
      />
      <div className="flex items-center gap-1 border-b border-[var(--border)]">
        <Button
          aria-pressed={tab === "progress"}
          className={cn(
            "h-8 rounded-none border-b-2 px-2.5 text-[12px]",
            tab === "progress"
              ? "border-[var(--accent)] font-semibold text-[var(--text)]"
              : "border-transparent text-[var(--muted)]",
          )}
          onClick={() => setTab("progress")}
          variant="ghost"
        >
          任务进度
        </Button>
        <Button
          aria-pressed={tab === "execution"}
          className={cn(
            "h-8 rounded-none border-b-2 px-2.5 text-[12px]",
            tab === "execution"
              ? "border-[var(--accent)] font-semibold text-[var(--text)]"
              : "border-transparent text-[var(--muted)]",
          )}
          onClick={() => setTab("execution")}
          variant="ghost"
        >
          执行记录
        </Button>
      </div>
      {error && !detail ? (
        <DetailSection title="无法读取任务详情">
          <p className="m-0 break-words text-[12px] leading-5 text-[var(--danger)]">{error}</p>
          <Button className="mt-3" onClick={reload} size="sm" variant="primary">
            重新加载
          </Button>
        </DetailSection>
      ) : loading && !detail ? (
        <div className="flex min-h-[120px] items-center justify-center">
          <Spinner label="正在读取任务详情…" />
        </div>
      ) : tab === "progress" ? (
        <TaskProgressSection task={currentTask} />
      ) : (
        <TaskExecutionSection
          attempts={detail?.attempts ?? []}
          workItems={detail?.workItems ?? []}
        />
      )}
    </div>
  );
}

export function TaskInlineDetail({
  task,
  video,
  detail,
  loading,
  error,
  reload,
  onClose,
  onOpenVideo,
}: {
  task: TaskRecord;
  video?: Video;
  detail: TaskCenterDetail | null;
  loading: boolean;
  error: string | null;
  reload: () => void;
  onClose: () => void;
  onOpenVideo?: (video: Video) => void;
}) {
  const currentTask = detail?.task ?? task;
  const linkedVideo = detail?.video ?? video;
  return (
    <section
      aria-label="任务详情"
      className="mt-2 rounded-[var(--radius)] border border-[var(--accent)]/50 bg-[var(--panel)] p-3.5"
    >
      <div className="flex min-w-0 flex-wrap items-start gap-2">
        <TaskDetailHeading task={currentTask} video={linkedVideo} />
        <div className="flex items-center gap-1.5">
          <TaskStatusBadge task={currentTask} />
          <Button
            aria-label="关闭任务详情"
            className="size-8 shrink-0 p-0"
            icon={<Icon className="size-3.5" name="x" />}
            onClick={onClose}
            size="sm"
            tooltip="关闭详情"
            variant="ghost"
          />
        </div>
      </div>
      <div className="my-2.5">
        <TaskActions task={currentTask} />
      </div>
      <TaskDetailBody
        detail={detail}
        error={error}
        loading={loading}
        onOpenVideo={onOpenVideo}
        reload={reload}
        task={currentTask}
        video={linkedVideo}
      />
    </section>
  );
}

export function TaskCenterEmpty({
  filtered,
  onClearFilters,
  onOpenLibrary,
  compact = false,
}: {
  filtered: boolean;
  onClearFilters: () => void;
  onOpenLibrary?: () => void;
  compact?: boolean;
}) {
  return (
    <div className={cn("flex w-full justify-center", compact ? "py-10" : "py-16")}>
      <EmptyState
        actions={
          filtered ? (
            <Button onClick={onClearFilters} variant="default">
              清空筛选
            </Button>
          ) : onOpenLibrary ? (
            <Button onClick={onOpenLibrary} variant="default">
              打开收藏库
            </Button>
          ) : undefined
        }
        description={
          filtered
            ? "试试减少任务类型、状态或触发来源筛选，或者清空搜索关键词。"
            : "从影片详情发起刮削或翻译，或让后台任务开始运行后，任务会按原影片出现在这里。"
        }
        icon={<Icon className="size-6 text-[var(--muted)]" name={filtered ? "filter" : "list-checks"} />}
        title={filtered ? "没有符合当前条件的任务" : "还没有任务"}
      />
    </div>
  );
}

export function TaskCenterError({
  error,
  reload,
  compact = false,
}: {
  error: string;
  reload: () => void;
  compact?: boolean;
}) {
  return (
    <div className={cn("flex w-full justify-center", compact ? "py-10" : "py-16")}>
      <EmptyState
        actions={
          <Button onClick={reload} variant="primary">
            重新加载
          </Button>
        }
        description={`无法读取任务状态：${error}`}
        icon={<Icon className="size-6 text-[var(--danger)]" name="alert" />}
        title="加载任务失败"
      />
    </div>
  );
}

export function TaskCenterLoading({ compact = false }: { compact?: boolean }) {
  return (
    <div className={cn("flex w-full items-center justify-center", compact ? "py-16" : "py-24")}>
      <Spinner label="正在读取任务…" size="lg" />
    </div>
  );
}
