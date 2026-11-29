import { useRef, useState } from "react";

import type { JavTaskOverview, Video } from "../types";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { usePagedList } from "../hooks/usePagedList";
import { client } from "../services/desktop";
import { formatDateTime } from "../utils/datetime";
import { videoCoverURL } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { scrapeStatusLabel } from "../utils/scrapeStatus";
import { taskEtaText, taskProgressText } from "../utils/tasks";
import { cn } from "../lib/utils";
import { Badge, EmptyState, ProgressBar, Spinner } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";
import { Input } from "../ui/input";
import { Pagination } from "../ui/pagination";
import { useScrapeTasks, type ScrapeTaskCategory } from "../views/scrape/useScrapeTasks";

const PAGE_SIZE = 50;

const CATEGORIES: { key: ScrapeTaskCategory; label: string }[] = [
  { key: "queued", label: "进行中" },
  { key: "succeeded", label: "已完成" },
  { key: "failed", label: "失败" },
];

function backgroundLabel(state: string): { label: string; variant: "info" | "success" | "error" } {
  if (state === "running") return { label: "进行中", variant: "info" };
  if (state === "done") return { label: "已完成", variant: "success" };
  return { label: "失败", variant: "error" };
}

/**
 * 任务页（画布 `任务 · 汇总 + 队列（1440×900）`）。
 *
 * 一页管所有后台工作：顶部四个汇总数字，下面两条队列。以前分成「刮削任务」与
 * 「后台任务」两个入口，用户的第一个问题永远是"我那条在哪个队列里"——现在没有
 * 第二个入口了：后台任务在上（按执行器聚合），刮削队列在下（按影片，可翻页、可搜索）。
 *
 * 只读：发起/取消仍留在各自的入口（设置、详情页、开始刮削），这里只显示状态。
 */
export default function TaskBoard({ onOpen }: { onOpen: (video: Video) => void }) {
  const [category, setCategory] = useState<ScrapeTaskCategory>("queued");
  const [keyword, setKeyword] = useState("");
  const background = useLiveQuery(client.backgroundTasks, "background-tasks");
  const { counts, visible, loading, error, reload } = useScrapeTasks({ status: category, keyword });
  const paging = usePagedList({
    total: visible.length,
    listKey: `desktop:tasks:${category}:${keyword}`,
    pageSize: PAGE_SIZE,
  });
  const listTopRef = useRef<HTMLDivElement | null>(null);

  const bgTasks = background.data?.tasks ?? [];
  const running = bgTasks.filter((task) => task.state === "running").length;
  const failedBg = bgTasks.filter((task) => task.state === "failed").length;

  const summary = [
    { label: "进行中", value: running, tone: "accent" },
    { label: "排队", value: counts.queued, tone: "neutral" },
    { label: "已完成", value: counts.succeeded, tone: "success" },
    { label: "失败", value: counts.failed + failedBg, tone: "danger" },
  ];

  return (
    <section className="flex min-h-full w-full flex-col gap-4">
      <header className="flex flex-wrap items-center gap-2">
        <h2 className="m-0 text-[17px] font-semibold leading-6">任务</h2>
        <p className="m-0 text-[12px] leading-5 text-[var(--muted)]">
          刮削、翻译、内容扫描与资料补齐都在这一页；关掉窗口也会继续跑。
        </p>
        <div className="ml-auto flex items-center gap-2">
          <div className="flex h-8 w-[200px] items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
            <Icon className="size-3.5 text-[var(--faint)]" name="search" />
            <Input
              aria-label="按文件名或番号搜索任务"
              className="min-w-0 flex-1 border-0 bg-transparent text-[12px]"
              onChange={(event) => setKeyword(event.target.value)}
              placeholder="搜索任务"
              type="search"
              value={keyword}
            />
          </div>
          <Button className="h-8 px-2.5 text-[12px]" onClick={reload} variant="ghost">
            刷新
          </Button>
        </div>
      </header>

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {summary.map((item) => (
          <div
            className="flex flex-col gap-1 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] px-4 py-3"
            key={item.label}
          >
            <span className="text-[11px] leading-4 text-[var(--muted)]">{item.label}</span>
            <span
              className={cn(
                "text-[22px] font-semibold leading-7 tabular-nums",
                item.tone === "success" && "text-[var(--success)]",
                item.tone === "danger" && "text-[var(--danger)]",
                item.tone === "accent" && "text-[var(--accent-text)]",
              )}
            >
              {item.value}
            </span>
          </div>
        ))}
      </div>

      <section className="flex flex-col gap-2">
        <div className="flex items-baseline gap-2">
          <h3 className="m-0 text-[14px] font-semibold leading-5">后台任务</h3>
          <span className="text-[11px] leading-4 text-[var(--faint)]">刮削 · 翻译 · 内容扫描 · 资料补齐</span>
        </div>
        {background.loading && bgTasks.length === 0 ? (
          <div className="flex min-h-[72px] items-center justify-center">
            <Spinner label="正在读取后台任务…" />
          </div>
        ) : bgTasks.length === 0 ? (
          <p className="m-0 text-[13px] text-[var(--muted)]">现在没有后台任务</p>
        ) : (
          <div className="flex flex-col gap-1.5">
            {bgTasks.map((task) => {
              const meta = backgroundLabel(task.state);
              const pct = task.total > 0 ? Math.min(1, task.done / task.total) : 0;
              return (
                <div
                  className="flex items-center gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] px-3 py-2.5"
                  key={task.id}
                >
                  <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <div className="flex items-center gap-2">
                      <span className="truncate text-[13px] font-semibold">{task.title}</span>
                      <Badge label={meta.label} variant={meta.variant} />
                    </div>
                    <div className="flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
                      <span className="truncate">{taskProgressText(task)}</span>
                      <span className="shrink-0">{taskEtaText(task)}</span>
                    </div>
                  </div>
                  <span className="w-[160px] shrink-0">
                    <ProgressBar isLabelHidden label={task.title} value={pct} />
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <section className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="m-0 text-[14px] font-semibold leading-5">刮削队列</h3>
          <div className="flex items-center gap-0.5 rounded-md bg-[var(--panel-2)] p-0.5">
            {CATEGORIES.map((item) => (
              <Button
                aria-pressed={category === item.key}
                className={cn(
                  "h-6 shrink-0 gap-1 whitespace-nowrap rounded px-2 text-[11px]",
                  category === item.key
                    ? "bg-[var(--card)] font-semibold text-[var(--text)]"
                    : "text-[var(--muted)] hover:text-[var(--text)]",
                )}
                key={item.key}
                onClick={() => {
                  setCategory(item.key);
                  listTopRef.current?.scrollIntoView({ block: "start" });
                }}
                variant="ghost"
              >
                {item.label}
                <span className="tabular-nums">{counts[item.key]}</span>
              </Button>
            ))}
          </div>
          <span className="text-[11px] leading-4 text-[var(--faint)]">{visible.length} 条</span>
        </div>

        {error ? (
          <div className="flex items-center gap-2 rounded-md bg-[var(--danger)]/10 px-3 py-2 text-[12px] text-[var(--danger)]">
            <span className="truncate">{error}</span>
            <Button className="ml-auto h-6 px-2 text-[11px]" onClick={reload} variant="ghost">
              重试
            </Button>
          </div>
        ) : loading && visible.length === 0 ? (
          <div className="flex min-h-[96px] items-center justify-center">
            <Spinner label="正在读取刮削队列…" />
          </div>
        ) : visible.length === 0 ? (
          <EmptyState
            description={keyword.trim() !== "" ? `没有匹配「${keyword.trim()}」的任务` : "这个分组还没有任务"}
            title={keyword.trim() !== "" ? "没有匹配的任务" : "队列是空的"}
          />
        ) : (
          <div className="flex flex-col gap-1.5" ref={listTopRef}>
            {visible.slice(paging.startIndex, paging.endIndex).map((task) => (
              <ScrapeRow key={task.id} onOpen={onOpen} task={task} />
            ))}
          </div>
        )}
        <Pagination
          onPageChange={paging.goToPage}
          page={paging.page}
          pageCount={paging.pageCount}
          total={visible.length}
          unit="条"
        />
      </section>
    </section>
  );
}

function ScrapeRow({ task, onOpen }: { task: JavTaskOverview; onOpen: (video: Video) => void }) {
  const { video } = task;
  const error = task.lastError.trim();
  const hasCover = video.thumbnailPath !== "";
  return (
    <Button
      className="h-auto w-full shrink-0 justify-start gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] px-3 py-2.5 text-left"
      onClick={() => onOpen(video)}
      variant="ghost"
    >
      <span className="block w-24 shrink-0 overflow-hidden rounded-md bg-[var(--media)]">
        <span className="block aspect-video w-full">
          {hasCover ? (
            <CoverImage className="block size-full" src={videoCoverURL(video)} variant="landscape" />
          ) : (
            <span className="flex size-full items-center justify-center text-[var(--muted)]">
              <Icon className="size-4" name="grid" />
            </span>
          )}
        </span>
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-[13px] font-semibold">{videoDisplayName(video)}</span>
        <span className="flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
          <span className="shrink-0">{formatDateTime(task.createdAt)}</span>
          <span className="shrink-0">
            尝试 {task.attempts}/{task.maxAttempts}
          </span>
          {error !== "" ? <span className="truncate text-[var(--danger)]">{error}</span> : null}
        </span>
      </span>
      <Badge
        label={scrapeStatusLabel(task.status)}
        variant={task.category === "failed" ? "error" : task.category === "succeeded" ? "success" : "info"}
      />
    </Button>
  );
}
