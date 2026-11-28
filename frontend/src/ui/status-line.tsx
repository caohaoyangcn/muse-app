import type { ReactNode } from "react";

import { cn } from "../lib/utils";

/**
 * 一条「状态行」：语义点 + 一句（或两行）说明 + 右端的动作/计数。
 *
 * 为什么不是 `Banner`：Banner 是**事件**（出错、失败、被拒绝）的告示，视觉上要抢注意力；
 * 详情页顶部要的是**常态**——「已刮削 · JavBus · 10-09 15:53」这种一直在那儿的陈述。
 * 用 Banner 会让每张详情页看起来都在报警。这里只有一个 6px 的点：绿=成功、
 * 黄=未开始/待重试、红=失败、灰=进行中或无状态。
 *
 * 移动端与桌面端共用：`children` 里放文案（可两行），`endContent` 放右端（`尝试 1/3`
 * 这类计数，或一个次级按钮）。
 */
export type StatusTone = "success" | "warning" | "danger" | "neutral";

const DOT: Record<StatusTone, string> = {
  success: "bg-[var(--success)]",
  warning: "bg-[var(--warning)]",
  danger: "bg-[var(--danger)]",
  neutral: "bg-[var(--faint)]",
};

/** 右端计数/抬头的文字样式，和左端正文区分开。 */
export const statusLineMetaClass = "shrink-0 text-[11px] text-[var(--faint)]";

export function StatusLine({
  tone = "neutral",
  children,
  endContent,
  className,
}: {
  tone?: StatusTone;
  children: ReactNode;
  endContent?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex items-center gap-2.5 rounded-[8px] border border-[var(--border)] bg-[var(--panel)] px-3 py-2",
        className,
      )}
    >
      <span aria-hidden="true" className={cn("size-1.5 shrink-0 rounded-full", DOT[tone])} />
      <div className="min-w-0 flex-1">{children}</div>
      {endContent}
    </div>
  );
}
