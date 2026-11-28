import { useId, type ReactNode } from "react";

import { cn } from "../lib/utils";
import { Icon } from "./icon";

/**
 * 一行摘要 + 展开体的折叠面板（详情页的「更多信息」）。
 *
 * 为什么不是 `Section`：Section 常开，把 8 个刮削字段摊在首屏正是评审要修的问题；
 * 为什么不是 `Dialog`：那是模态，为了看 `系列` 挡住整页太重。
 *
 * 摘要（`summary`）不是装饰：折叠意味着有一半信息看不见，标题旁必须写清里面有什么
 * （「系列 · 数据来源 · 抓取时间 · 是否无码」），否则用户只能靠点开碰运气。
 *
 * 受控组件（`open` / `onOpenChange`）：详情页不记忆展开状态，但移动端和桌面端要各自
 * 决定初始值，所以状态留在调用方。
 */
export function Disclosure({
  label,
  summary,
  open,
  onOpenChange,
  children,
  className,
}: {
  label: string;
  /** 折叠时可见的「里面有什么」，一句话、用 ` · ` 分隔。 */
  summary?: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
  className?: string;
}) {
  const panelId = useId();

  return (
    <div
      className={cn(
        "overflow-hidden rounded-[8px] border border-[var(--border)] bg-[var(--panel)]",
        className,
      )}
    >
      <button
        aria-controls={panelId}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left"
        onClick={() => onOpenChange(!open)}
        type="button"
      >
        <span className="shrink-0 text-xs font-semibold text-[var(--text)]">{label}</span>
        {summary ? (
          <span className="min-w-0 flex-1 truncate text-[11px] text-[var(--faint)]">{summary}</span>
        ) : (
          <span className="flex-1" />
        )}
        <Icon
          className={cn(
            "size-4 shrink-0 text-[var(--muted)] transition-transform",
            open && "rotate-180",
          )}
          name="chevron-down"
        />
      </button>
      {open && (
        <div className="border-t border-[var(--border)] px-3 py-2.5" id={panelId}>
          {children}
        </div>
      )}
    </div>
  );
}
