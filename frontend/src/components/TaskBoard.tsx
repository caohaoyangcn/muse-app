import { useEffect, useRef, useState } from "react";

import type { BackgroundTask, JavTaskOverview, Video } from "../types";
import { useLiveQuery } from "../hooks/useLiveQuery";
import { DESKTOP_BATCH_SIZE, useInfiniteList } from "../hooks/useInfiniteList";
import { client, scrapeVideoJav } from "../services/desktop";
import { videoCoverURL } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { scrapeStatusLabel, scrapeStatusTone } from "../utils/scrapeStatus";
import { cn } from "../lib/utils";
import { Badge, EmptyState, ProgressBar, Spinner } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";
import { Input } from "../ui/input";
import { InfiniteListFooter } from "../ui/infinite-list-footer";
import { scrollToTop } from "../utils/scroll";
import { useScrapeTasks } from "../views/scrape/useScrapeTasks";

type QueueFilter = "all" | "waiting" | "running" | "failed" | "succeeded";

const FILTERS: { key: QueueFilter; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "waiting", label: "待刮削" },
  { key: "running", label: "刮削中" },
  { key: "failed", label: "失败" },
  { key: "succeeded", label: "成功" },
];

/** 状态 → 队列过滤器；`queued` 里还要按 status 拆出「正在跑」和「排着队」。 */
function filterOf(task: JavTaskOverview): QueueFilter {
  if (task.category === "failed") return "failed";
  if (task.category === "succeeded") return "succeeded";
  return task.status === "running" ? "running" : "waiting";
}

function hhmm(ms: number): string {
  if (!ms) return "—";
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

const STATE_LABEL: Record<string, string> = { running: "进行中", done: "已完成", failed: "失败" };

/**
 * 任务页（画布 `任务 · 汇总 + 队列（1440×900）`，2026-11-28 评审）。
 *
 * 结构就是画布那套：**上面一排来源卡**（刮削 / 片名翻译 / 文件检测，各带进度），
 * **下面一条统一队列**（状态 chip 过滤 + 搜索 + 创建时间排序 + 无限滚动）。
 * 不再把「后台任务」和「刮削队列」拆成两条列表——用户问的第一个问题永远是
 * "我那条在哪儿"，一条队列 + 过滤器才回答得了。
 */
export default function TaskBoard({
  onOpen,
  onNotify,
}: {
  onOpen: (video: Video) => void;
  onNotify?: (message: string, kind: "success" | "error") => void;
}) {
  const [filter, setFilter] = useState<QueueFilter>("all");
  const [keyword, setKeyword] = useState("");
  const [updatedAt, setUpdatedAt] = useState(() => Date.now());
  const background = useLiveQuery(client.backgroundTasks, "background-tasks");
  const { visible, loading, error, reload, sortDir, toggleSort } = useScrapeTasks({
    status: "queued",
    keyword,
  });

  // useScrapeTasks 只按一个分组取数；队列页要的是全部三组，所以这里再读一次全量。
  const all = useLiveQuery(client.listJavTaskOverviews, "scrape-tasks");
  const tasks = all.data ?? visible;

  useEffect(() => {
    if (all.data) setUpdatedAt(Date.now());
  }, [all.data]);

  const counts = {
    all: tasks.length,
    waiting: tasks.filter((t) => filterOf(t) === "waiting").length,
    running: tasks.filter((t) => filterOf(t) === "running").length,
    failed: tasks.filter((t) => filterOf(t) === "failed").length,
    succeeded: tasks.filter((t) => filterOf(t) === "succeeded").length,
  };

  const shown = filter === "all" ? tasks : tasks.filter((t) => filterOf(t) === filter);
  const listKey = `desktop:tasks:${filter}:${keyword}:${sortDir}`;
  const listTopRef = useRef<HTMLDivElement | null>(null);
  const sentinelRef = useRef<HTMLDivElement | null>(null);
  const list = useInfiniteList({
    total: shown.length,
    listKey,
    batchSize: DESKTOP_BATCH_SIZE,
    sentinelRef,
  });
  const firstListKey = useRef(true);
  useEffect(() => {
    if (firstListKey.current) {
      firstListKey.current = false;
      return;
    }
    listTopRef.current?.scrollIntoView({ block: "start" });
  }, [listKey]);

  const bgTasks = background.data?.tasks ?? [];
  const runningSources = bgTasks.filter((t) => t.state === "running").length;

  return (
    <section className="flex min-h-full w-full flex-col gap-4">
      <header className="flex flex-wrap items-baseline gap-2">
        <h2 className="m-0 text-[17px] font-semibold leading-6">任务</h2>
        <span className="text-[12px] leading-5 text-[var(--muted)]">
          {bgTasks.length} 个来源 · {runningSources} 个进行中
        </span>
        <span className="ml-auto text-[11px] leading-4 text-[var(--faint)]">
          上次更新 {hhmm(updatedAt)}
        </span>
      </header>

      {/* 来源卡：一个执行器一张 */}
      <div className="grid gap-3 sm:grid-cols-3">
        {bgTasks.length === 0 ? (
          <div className="flex min-h-[72px] items-center justify-center rounded-[var(--radius)] border border-[var(--border)] bg-[var(--panel)] sm:col-span-3">
            <Spinner label="正在读取后台任务…" />
          </div>
        ) : (
          bgTasks.map((task) => (
            <SourceCard counts={counts} key={task.id} task={task} />
          ))
        )}
      </div>

      {/* 队列工具栏 */}
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex flex-wrap items-center gap-0.5 rounded-md bg-[var(--panel-2)] p-0.5">
          {FILTERS.map((item) => (
            <Button
              aria-pressed={filter === item.key}
              className={cn(
                "h-6 shrink-0 gap-1 whitespace-nowrap rounded px-2 text-[11px]",
                filter === item.key
                  ? "bg-[var(--card)] font-semibold text-[var(--text)]"
                  : "text-[var(--muted)] hover:text-[var(--text)]",
              )}
              key={item.key}
              onClick={() => {
                setFilter(item.key);
              }}
              variant="ghost"
            >
              {item.label}
              <span className="ml-1 tabular-nums">{counts[item.key]}</span>
            </Button>
          ))}
        </div>

        <div className="ml-auto flex items-center gap-2">
          <div className="flex h-8 w-[200px] items-center gap-2 rounded-md border border-[var(--border)] bg-[var(--panel-2)] px-2.5">
            <Icon className="size-3.5 shrink-0 text-[var(--faint)]" name="search" />
            <Input
              aria-label="按文件名或番号搜索任务"
              className="min-w-0 flex-1 border-0 bg-transparent text-[12px]"
              onChange={(event) => setKeyword(event.target.value)}
              placeholder="按文件名搜索任务"
              type="search"
              value={keyword}
            />
          </div>
          <Button
            className="h-8 shrink-0 whitespace-nowrap px-2.5 text-[12px]"
            icon={<Icon className="size-3.5" name={sortDir === "desc" ? "arrow-down" : "arrow-up"} />}
            onClick={() => toggleSort()}
            variant="default"
          >
            创建时间
          </Button>
        </div>
      </div>

      {error ? (
        <div className="flex items-center gap-2 rounded-md bg-[var(--danger)]/10 px-3 py-2 text-[12px] text-[var(--danger)]">
          <span className="truncate">{error}</span>
          <Button className="ml-auto h-6 px-2 text-[11px]" onClick={reload} variant="ghost">
            重试
          </Button>
        </div>
      ) : loading && shown.length === 0 ? (
        <div className="flex min-h-[160px] items-center justify-center">
          <Spinner label="正在读取任务队列…" />
        </div>
      ) : shown.length === 0 ? (
        <EmptyState
          description={
            keyword.trim() !== ""
              ? `没有匹配「${keyword.trim()}」的任务`
              : filter === "all"
                ? "刮削队列是空的"
                : "这个状态还没有任务"
          }
          title={keyword.trim() !== "" ? "没有匹配的任务" : "队列是空的"}
        />
      ) : (
        <div className="flex flex-col gap-1.5" ref={listTopRef}>
          {shown.slice(0, list.loadedCount).map((task, i) => (
            <QueueRow
              index={i}
              key={task.id}
              onOpen={onOpen}
              onNotify={onNotify}
              task={task}
            />
          ))}
        </div>
      )}

      <div aria-hidden="true" className="h-px w-full" ref={sentinelRef} />
      <InfiniteListFooter
        hasMore={list.hasMore}
        loaded={list.loadedCount}
        loading={list.isLoading}
        onBackToTop={() => scrollToTop(listTopRef.current)}
        total={shown.length}
        unit="条"
      />
    </section>
  );
}

function SourceCard({
  task,
  counts,
}: {
  task: BackgroundTask;
  counts: { waiting: number; running: number; failed: number };
}) {
  const active = task.state === "running";
  const pct = task.total > 0 ? Math.min(1, task.done / task.total) : active ? 0.35 : 1;
  const isScrape = String(task.kind || task.id || "").indexOf("scrape") >= 0;
  const detail = isScrape
    ? `刮削中 ${counts.running} · 排队 ${counts.waiting} · 待重试 ${counts.failed}`
    : task.total > 0
      ? `${task.done} / ${task.total}${task.unit ? ` ${task.unit}` : ""}`
      : task.current || task.message || "";
  return (
    <div
      className={cn(
        "flex flex-col gap-2 rounded-[var(--radius)] border bg-[var(--panel)] px-3.5 py-3",
        active ? "border-[var(--accent)]" : "border-[var(--border)]",
      )}
    >
      <div className="flex items-baseline gap-2">
        <span className="text-[13px] font-semibold">{task.title}</span>
        <span
          className={cn(
            "text-[11px] tabular-nums",
            task.state === "failed" ? "text-[var(--danger)]" : "text-[var(--muted)]",
          )}
        >
          {STATE_LABEL[task.state] ?? task.state}
        </span>
      </div>
      <span className="truncate text-[11px] leading-4 text-[var(--muted)]">{detail}</span>
      <ProgressBar isLabelHidden label={task.title} value={pct} />
    </div>
  );
}

function QueueRow({
  task,
  index,
  onOpen,
  onNotify,
}: {
  task: JavTaskOverview;
  index: number;
  onOpen: (video: Video) => void;
  onNotify?: (message: string, kind: "success" | "error") => void;
}) {
  const { video } = task;
  const error = task.lastError.trim();
  const kind = filterOf(task);
  const tone = scrapeStatusTone(task.status);
  const hasCover = video.thumbnailPath !== "";

  const meta =
    kind === "waiting"
      ? `创建于 ${hhmm(task.createdAt)} · 队列第 ${index + 1} 位`
      : kind === "running"
        ? `创建于 ${hhmm(task.createdAt)} · 尝试 ${task.attempts}/${task.maxAttempts} · 正在抓取详情`
        : kind === "succeeded"
          ? `完成于 ${hhmm(task.updatedAt)} · 尝试 ${task.attempts} 次`
          : `创建于 ${hhmm(task.createdAt)} · 尝试 ${task.attempts}/${task.maxAttempts}`;

  const retry = () => {
    scrapeVideoJav(video.id, true)
      .then(() => onNotify?.("已重新加入刮削队列", "success"))
      .catch((e: unknown) => onNotify?.(`重新入队失败：${String(e)}`, "error"));
  };

  return (
    <div className="flex items-center gap-3 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] px-3 py-2.5">
      <Button
        aria-label={`打开 ${videoDisplayName(video)}`}
        className="block w-[96px] shrink-0 overflow-hidden rounded-md p-0"
        onClick={() => onOpen(video)}
        variant="ghost"
      >
        <span className="block aspect-video w-full bg-[var(--media)]">
          {hasCover ? (
            <CoverImage className="block size-full" src={videoCoverURL(video)} variant="landscape" />
          ) : (
            <span className="flex size-full items-center justify-center text-[var(--muted)]">
              <Icon className="size-4" name="grid" />
            </span>
          )}
        </span>
      </Button>

      <div className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-[13px] font-semibold">{videoDisplayName(video)}</span>
        <span className="truncate text-[11px] leading-4 text-[var(--muted)]">{meta}</span>
        {error !== "" && kind === "failed" ? (
          <span className="truncate text-[11px] leading-4 text-[var(--danger)]">{error}</span>
        ) : null}
      </div>

      <div className="flex shrink-0 items-center gap-2">
        {kind === "failed" ? (
          <Button className="h-7 shrink-0 whitespace-nowrap px-2 text-[11px]" onClick={retry}>
            重试
          </Button>
        ) : null}
        <Badge
          label={kind === "waiting" ? "待刮削" : kind === "running" ? "刮削中" : scrapeStatusLabel(task.status)}
          variant={tone === "success" ? "success" : tone === "danger" ? "error" : tone === "warning" ? "warning" : "neutral"}
        />
      </div>
    </div>
  );
}
