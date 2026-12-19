import { useState } from "react";

import type { TaskRecord } from "../../types";
import { client } from "../../services/client";
import { invalidate } from "../../services/live";
import {
  taskCanCancel,
  taskCanResume,
  taskCanRetry,
} from "../../utils/taskCenter";
import { cn } from "../../lib/utils";
import { Spinner } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { Icon } from "../../ui/icon";

type Command = "resume" | "cancel" | "retry";

const SUCCESS_MESSAGE: Record<Command, string> = {
  resume: "已继续任务",
  cancel: "已请求取消任务",
  retry: "已创建新的重试任务",
};

export function TaskActions({
  task,
  onNotify,
  className,
}: {
  task: TaskRecord;
  onNotify?: (message: string, kind: "success" | "error") => void;
  className?: string;
}) {
  const [busy, setBusy] = useState<Command | null>(null);
  const [feedback, setFeedback] = useState<{
    kind: "success" | "error";
    message: string;
  } | null>(null);
  const run = async (command: Command) => {
    setBusy(command);
    setFeedback(null);
    try {
      if (command === "resume") await client.resumeTask(task.id);
      else if (command === "cancel") await client.cancelTask(task.id);
      else await client.retryTask(task.id);
      invalidate();
      setFeedback({ kind: "success", message: SUCCESS_MESSAGE[command] });
      onNotify?.(SUCCESS_MESSAGE[command], "success");
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      const text = `${SUCCESS_MESSAGE[command].replace(/^已/, "")}失败：${message}`;
      setFeedback({ kind: "error", message: text });
      onNotify?.(text, "error");
    } finally {
      setBusy(null);
    }
  };

  const canResume = taskCanResume(task);
  const canCancel = taskCanCancel(task);
  const canRetry = taskCanRetry(task);
  if (!canResume && !canCancel && !canRetry) return null;

  return (
    <div className={cn("flex flex-wrap items-center gap-1.5", className)}>
      {canResume ? (
        <Button
          disabled={busy !== null}
          icon={<Icon className="size-3.5" name="play" />}
          onClick={() => void run("resume")}
          size="sm"
          variant="primary"
        >
          {busy === "resume" ? "继续中…" : "继续"}
        </Button>
      ) : null}
      {canRetry ? (
        <Button
          disabled={busy !== null}
          icon={<Icon className="size-3.5" name="history" />}
          onClick={() => void run("retry")}
          size="sm"
          variant="primary"
        >
          {busy === "retry" ? "创建中…" : "重试"}
        </Button>
      ) : null}
      {canCancel ? (
        <Button
          disabled={busy !== null}
          onClick={() => void run("cancel")}
          size="sm"
          variant="danger"
        >
          {busy === "cancel" ? "取消中…" : "取消"}
        </Button>
      ) : null}
      {feedback ? (
        <span
          className={
            feedback.kind === "error"
              ? "w-full text-[11px] leading-4 text-[var(--danger)]"
              : "w-full text-[11px] leading-4 text-[var(--muted)]"
          }
          role={feedback.kind === "error" ? "alert" : "status"}
        >
          {feedback.message}
        </span>
      ) : null}
    </div>
  );
}

/**
 * Row-level retry entry for the task center list. It deliberately renders only
 * the retry command: resume/cancel stay in the detail panel, while terminal
 * failed/partial/cancelled rows get a direct path back into the queue.
 */
export function TaskRetryButton({
  task,
  onNotify,
  className,
}: {
  task: TaskRecord;
  onNotify?: (message: string, kind: "success" | "error") => void;
  className?: string;
}) {
  const [busy, setBusy] = useState(false);
  if (!taskCanRetry(task)) return null;

  const run = async () => {
    if (busy) return;
    setBusy(true);
    try {
      await client.retryTask(task.id);
      invalidate();
      onNotify?.(SUCCESS_MESSAGE.retry, "success");
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      const text = `${SUCCESS_MESSAGE.retry.replace(/^已/, "")}失败：${message}`;
      onNotify?.(text, "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <Button
      aria-label={`重试任务：${task.title}`}
      className={cn(
        "h-8 w-[72px] shrink-0 justify-center px-0 text-[11px]",
        className,
      )}
      disabled={busy}
      icon={
        busy ? (
          <Spinner aria-hidden shade="inherit" size="sm" />
        ) : (
          <Icon className="size-3.5" name="history" />
        )
      }
      onClick={() => void run()}
      size="sm"
      variant="default"
    >
      {busy ? "创建中…" : "重试"}
    </Button>
  );
}
