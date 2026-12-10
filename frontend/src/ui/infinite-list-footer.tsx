import { cn } from "../lib/utils";
import { Spinner } from "./astryx";
import { Button } from "./button";
import { Icon } from "./icon";

export interface InfiniteListFooterProps {
  loaded: number;
  total: number;
  /** Measure word for `total` ("部", "位", "条", "项", "组"). */
  unit?: string;
  hasMore: boolean;
  loading?: boolean;
  /** `desktop` keeps a sticky status bar; `mobile` swaps to an inline end block
   *  once every item is rendered, matching the reviewed interaction. */
  variant?: "desktop" | "mobile";
  onBackToTop: () => void;
  className?: string;
}

/**
 * The single bottom status used by every infinite list.
 *
 * The loaded count is always visible, including the end state; the back-to-top
 * control lives in this bar instead of floating over the last card. On the
 * phone the loading state is a sticky bar, while the end state is an inline
 * block after the final item.
 */
export function InfiniteListFooter({
  loaded,
  total,
  unit,
  hasMore,
  loading = false,
  variant = "desktop",
  onBackToTop,
  className,
}: InfiniteListFooterProps) {
  if (total <= 0) return null;
  const suffix = unit ? ` ${unit}` : "";
  const count = `${loaded} / ${total}${suffix}`;

  if (variant === "mobile" && !hasMore) {
    return (
      <div className={cn("flex flex-col items-center gap-2 pb-3 pt-5", className)}>
        <span className="text-[12px] leading-4 text-[var(--muted)] tabular-nums">
          — 已加载 {count} · 已到底 —
        </span>
        <Button
          className="h-8 rounded-full border border-[var(--border)] px-3 text-[12px]"
          icon={<Icon className="size-3" name="arrow-up" />}
          onClick={onBackToTop}
          size="sm"
          variant="ghost"
        >
          回到顶部
        </Button>
      </div>
    );
  }

  const mobile = variant === "mobile";
  return (
    <nav
      aria-label="列表加载状态"
      className={cn(
        "sticky bottom-0 z-[6] mt-4 flex items-center justify-between gap-3 border-t border-[var(--border)] bg-[var(--bg)]",
        mobile ? "h-14 px-4" : "h-11 px-5",
        className,
      )}
    >
      <span
        aria-live="polite"
        className="flex min-w-0 items-center gap-2 text-[12px] leading-4 text-[var(--muted)]"
      >
        {hasMore ? (
          loading ? (
            <Spinner shade="subtle" size="sm" />
          ) : (
            <span aria-hidden="true" className="size-1.5 shrink-0 rounded-full bg-[var(--faint)]" />
          )
        ) : null}
        <span className="truncate">
          {hasMore
            ? loading
              ? "正在加载更多…"
              : "向下滚动加载更多"
            : `— 已到底 · 共 ${total}${suffix} —`}
        </span>
      </span>

      <span className="flex shrink-0 items-center gap-3 text-[11px] leading-none text-[var(--muted)] tabular-nums">
        <span>已加载 {count}</span>
        <Button
          aria-label="回到顶部"
          className={cn(
            "border border-[var(--border)] text-[var(--text)]",
            mobile ? "size-7 rounded-full p-0" : "h-6 rounded-full px-2.5 text-[11px]",
          )}
          icon={<Icon className={mobile ? "size-3.5" : "size-3"} name="arrow-up" />}
          onClick={onBackToTop}
          size="sm"
          variant="ghost"
        >
          {mobile ? null : "回到顶部"}
        </Button>
      </span>
    </nav>
  );
}
