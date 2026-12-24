import { useState } from "react";
import {
  CheckCircle2,
  Funnel,
  LockKeyhole,
  MessageSquareText,
  Puzzle,
  RefreshCw,
  Star,
  ThumbsUp,
  TriangleAlert,
} from "lucide-react";

import type { JavDBComment, JavDBSnapshot } from "../../types";
import { cn } from "../../lib/utils";
import { Badge } from "../../ui/astryx";
import { Button } from "../../ui/button";
import {
  javdbCommentStateLabel,
  javdbCommentsState,
  javdbCommentStateTone,
  javdbRatingStatus,
  type JavDBCommentsState,
} from "../../utils/javdb";

type Platform = "desktop" | "mobile";

function stateCopy(
  state: JavDBCommentsState,
  snapshot: JavDBSnapshot | null,
  platform: Platform,
): { title: string; text: string } {
  const checked = snapshot?.candidatesChecked ?? 0;
  switch (state) {
    case "not_synced":
      return {
        title: "尚未同步 JavDB 数据",
        text:
          platform === "mobile"
            ? "请在已登录 JavDB 的桌面浏览器中打开这部作品的 JavDB 详情页，采集后这里会自动更新。"
            : "在浏览器中打开这部作品的 JavDB 详情页时会自动采集并更新；也可以点右上角「重新同步」标记待刷新。",
      };
    case "pending":
      return {
        title: "等待同步",
        text: "任务已加入队列；在浏览器打开这部作品的 JavDB 详情页时会自动采集。",
      };
    case "waiting_extension":
      return {
        title: "等待打开 JavDB 页面",
        text:
          platform === "mobile"
            ? "请在已登录 JavDB 的桌面浏览器中打开这部作品的 JavDB 详情页，采集后这里会自动更新。"
            : snapshot && snapshot.rating > 0
              ? "已获取评分；在浏览器打开这部作品的 JavDB 详情页时会自动更新评论。"
              : "在浏览器打开这部作品的 JavDB 详情页时会自动采集评分和评论。",
      };
    case "login_required":
      return {
        title: "需要登录 JavDB",
        text:
          platform === "mobile"
            ? "请在桌面浏览器中登录 JavDB，再打开这部作品的详情页；采集后会自动同步到手机。"
            : "请在浏览器中登录 JavDB，再重新打开这部作品的详情页。",
      };
    case "blocked":
      return {
        title: "被 JavDB 验证拦截",
        text:
          snapshot?.errorMessage ||
          "请在浏览器中打开这部作品的 JavDB 页面完成验证，然后重新打开详情页。",
      };
    case "failed":
      return {
        title: "获取失败",
        text:
          snapshot?.errorMessage ||
          "JavDB 返回了异常响应，已保留上一次成功的数据。",
      };
    case "empty":
      return {
        title: "暂无评论",
        text:
          checked > 0
            ? `已检查 ${checked} 条候选，这部影片目前没有可展示的短评。`
            : "这部影片还没有短评，或评论尚未同步。",
      };
    case "filtered_empty":
      return {
        title: "过滤后没有相关内容",
        text: `已检查 ${checked} 条候选，未发现与影片内容直接相关的评价。`,
      };
    case "disabled":
      return {
        title: "评论抓取已关闭",
        text: "可以在设置中重新开启「最热评论」；已同步的评分不受影响。",
      };
    case "ready":
      return { title: "", text: "" };
  }
}

export function JavDBRatingCard({
  snapshot,
  platform = "desktop",
}: {
  snapshot: JavDBSnapshot | null;
  platform?: Platform;
}) {
  const rating = snapshot?.rating ?? 0;
  const count = snapshot?.ratingCount ?? 0;
  if (platform === "mobile") {
    return (
      <div className="flex items-center gap-2 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3 py-2.5 text-[12px]">
        <Star className="size-4 shrink-0 fill-[var(--warning)] text-[var(--warning)]" aria-hidden="true" />
        <span className="text-[var(--muted)]">JavDB 评分</span>
        <span className="ml-auto font-semibold text-[var(--text)]">
          {rating > 0 ? `${rating.toFixed(2)} / 5` : "暂无评分"}
        </span>
        {rating > 0 && count > 0 ? (
          <span className="text-[11px] text-[var(--faint)]">{count} 人</span>
        ) : null}
      </div>
    );
  }

  return (
    <section className="rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-3.5 py-3">
      <div className="flex items-baseline gap-2">
        <h3 className="text-[11px] font-semibold text-[var(--faint)]">JavDB 评分</h3>
      </div>
      <div className="mt-2 flex flex-wrap items-baseline gap-1.5">
        <Star className="size-4 self-center fill-[var(--warning)] text-[var(--warning)]" aria-hidden="true" />
        {rating > 0 ? (
          <>
            <span className="text-xl font-semibold leading-6 text-[var(--text)] tabular-nums">
              {rating.toFixed(2)}
            </span>
            <span className="text-[11px] text-[var(--muted)]">
              / 5{count > 0 ? ` · ${count} 人评价` : ""}
            </span>
          </>
        ) : (
          <span className="text-sm font-medium text-[var(--muted)]">暂无评分</span>
        )}
      </div>
      <p className={cn(
        "mt-2 text-[11px] leading-4",
        snapshot?.syncStatus === "failed" || snapshot?.errorCode === "login_required"
          ? "text-[var(--warning)]"
          : "text-[var(--faint)]",
      )}>
        {javdbRatingStatus(snapshot)}
      </p>
    </section>
  );
}

export function JavDBCommentsCard({
  snapshot,
  platform = "desktop",
  onOpenSettings,
  onRetry,
  retrying = false,
  onRefresh,
}: {
  snapshot: JavDBSnapshot | null;
  platform?: Platform;
  onOpenSettings?: () => void;
  onRetry?: () => void;
  retrying?: boolean;
  onRefresh?: () => void;
}) {
  const state = javdbCommentsState(snapshot);
  const comments = snapshot?.comments ?? [];
  const copy = stateCopy(state, snapshot, platform);
  const tone = javdbCommentStateTone(state);
  const showStatus = state !== "ready" || comments.length === 0;
  const showComments = comments.length > 0;
  const checked = snapshot?.candidatesChecked ?? 0;
  const filterHint = snapshot?.llmFallback
    ? "LLM 不可用，已用规则过滤"
    : snapshot?.llmUsed
      ? "规则过滤 + LLM 复核"
      : state === "filtered_empty" || state === "ready"
        ? "已过滤无关内容"
        : "";
  const compact = platform === "mobile";

  return (
    <section className={cn(
      "rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)]",
      compact ? "px-3 py-3" : "px-3.5 py-3",
    )}>
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <h3 className={cn("m-0 font-semibold", compact ? "text-[12px]" : "text-[11px] text-[var(--faint)]")}>
            热门评论
          </h3>
          <Badge
            label={comments.length > 0 ? `${comments.length} 条` : javdbCommentStateLabel(state)}
            variant={comments.length > 0 ? "success" : tone}
          />
        </div>
        <div className="ml-auto flex items-center gap-1.5">
          {filterHint ? <span className="text-[11px] text-[var(--faint)]">{filterHint}</span> : null}
          {onRefresh ? (
            <Button
              aria-label="重新同步 JavDB 数据"
              className="size-7 shrink-0 p-0"
              disabled={retrying}
              icon={<RefreshCw className={cn("size-3.5", retrying && "animate-spin")} />}
              onClick={onRefresh}
              size="sm"
              tooltip="重新同步"
              variant="ghost"
            />
          ) : null}
        </div>
      </div>

      {showComments ? (
        <div className={cn("mt-2 divide-y divide-[var(--border)]", compact && "mt-2.5")}>
          {comments.map((comment, index) => (
            <CommentEntry comment={comment} key={`${comment.author}-${index}`} />
          ))}
        </div>
      ) : null}

      {showStatus ? (
        <StatusPanel
          actions={
            platform === "desktop" ? (
              <>
                {state === "waiting_extension" || state === "login_required" || state === "not_synced" ? (
                  onOpenSettings ? (
                    <Button onClick={onOpenSettings} size="sm">查看扩展设置</Button>
                  ) : null
                ) : null}
                {(state === "failed" || state === "blocked") && onRetry ? (
                  <Button disabled={retrying} onClick={onRetry} size="sm" variant="primary">
                    {retrying ? "提交中…" : "重试"}
                  </Button>
                ) : null}
              </>
            ) : null
          }
          compact={compact}
          state={state}
          text={copy.text}
          title={copy.title}
        />
      ) : null}

      {showComments && state === "ready" && checked > 0 && filterHint === "已过滤无关内容" ? (
        <p className="mt-2 text-[11px] text-[var(--faint)]">已检查 {checked} 条候选</p>
      ) : null}
    </section>
  );
}

function CommentEntry({ comment }: { comment: JavDBComment }) {
  const [expanded, setExpanded] = useState(false);
  const long = comment.content.length > 140;
  return (
    <article className="py-2.5 first:pt-1 last:pb-0">
      <p className={cn(
        "m-0 whitespace-pre-wrap break-words text-[12px] leading-5 text-[var(--text)]",
        long && !expanded && "line-clamp-4",
      )}>
        {comment.content}
      </p>
      {long ? (
        <Button
          className="mt-1 h-auto px-0 py-0 text-[11px] font-normal text-[var(--accent-text)]"
          onClick={() => setExpanded((value) => !value)}
          variant="ghost"
        >
          {expanded ? "收起" : "展开全文"}
        </Button>
      ) : null}
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-[var(--faint)]">
        {comment.author ? <span>{comment.author}</span> : null}
        {comment.usefulCount > 0 ? (
          <span className="inline-flex items-center gap-1">
            <ThumbsUp className="size-3" aria-hidden="true" />
            {comment.usefulCount} 有用
          </span>
        ) : null}
        {comment.postedAt ? <span>{comment.postedAt}</span> : null}
      </div>
    </article>
  );
}

function StatusPanel({
  compact,
  state,
  title,
  text,
  actions,
}: {
  compact: boolean;
  state: JavDBCommentsState;
  title: string;
  text: string;
  actions?: React.ReactNode;
}) {
  const Icon = statusIcon(state);
  const warning = state === "waiting_extension" || state === "login_required" || state === "blocked" || state === "failed";
  const danger = state === "blocked" || state === "failed";
  return (
    <div className={cn(
      "mt-3 flex items-start gap-2.5 rounded-[var(--radius)] border px-3 py-3",
      danger
        ? "border-[var(--danger)]/25 bg-[var(--danger)]/8"
        : warning
          ? "border-[var(--warning)]/25 bg-[var(--warning)]/8"
          : "border-[var(--border)] bg-[var(--panel-2)]",
    )}>
      <Icon
        className={cn(
          "mt-0.5 size-4 shrink-0",
          danger ? "text-[var(--danger)]" : warning ? "text-[var(--warning)]" : "text-[var(--muted)]",
        )}
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1">
        <strong className={cn("block font-semibold", compact ? "text-[12px]" : "text-[12px]")}>{title}</strong>
        <p className="mb-0 mt-1 text-[11px] leading-4 text-[var(--muted)]">{text}</p>
        {actions ? <div className="mt-2 flex flex-wrap gap-2">{actions}</div> : null}
      </div>
    </div>
  );
}

function statusIcon(state: JavDBCommentsState) {
  switch (state) {
    case "waiting_extension":
    case "pending":
      return Puzzle;
    case "login_required":
      return LockKeyhole;
    case "blocked":
    case "failed":
      return TriangleAlert;
    case "filtered_empty":
      return Funnel;
    case "empty":
    case "disabled":
    case "ready":
      return MessageSquareText;
    default:
      return CheckCircle2;
  }
}
