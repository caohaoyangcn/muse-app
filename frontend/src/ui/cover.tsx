import * as React from "react";

import { cn } from "../lib/utils";

/**
 * The two ways Muse presents a cover. Every framed cover goes through this
 * component and names its variant, so a new card, row or preview picks one of
 * the two instead of quietly inventing a third fit.
 *
 * Covers in this library are often wide packshots: the front cover and the back
 * cover side by side. That leaves two honest presentations:
 *
 * - `portrait` (竖版, the 3:4 poster): crop from the right, so the frame shows
 *   the front cover only. A centre crop lands exactly on the seam and shows
 *   half of each — the failure this variant exists to prevent.
 * - `landscape` (横版, the 16:9 card and row thumbnail): fit the whole artwork
 *   inside the frame, front cover and back cover together. Cropping a packshot
 *   that already fits would cut it in half for nothing.
 *
 * `className` supplies the frame (width/height, aspect ratio, radius,
 * background) and everything else passes through to the `<img>`. The variant's
 * fit is appended last, so a stray object-fit/object-position utility cannot
 * undo it.
 *
 * `alt` stays empty: the artwork is decorative, and the surrounding card, row or
 * link carries the accessible name.
 */
const FIT = {
  portrait: "object-cover object-right",
  landscape: "object-contain",
} as const;

export type CoverVariant = keyof typeof FIT;

export interface CoverImageProps
  extends Omit<React.ImgHTMLAttributes<HTMLImageElement>, "alt" | "draggable" | "src"> {
  src: string;
  /** 竖版只露封面（右对齐裁切）；横版露完整封面+封底（等比收进框内）。 */
  variant: CoverVariant;
}

export function CoverImage({ className, src, variant, ...props }: CoverImageProps) {
  return (
    <img
      {...props}
      alt=""
      className={cn(className, FIT[variant])}
      draggable={false}
      src={src}
    />
  );
}

export interface MediaWellProps {
  src: string;
  /** 外框：宽高、圆角、留白由调用方给（详情首屏 / 封面查看器尺寸不同）。 */
  className?: string;
  /** 图片自身的额外类（例如限制最大高度）。 */
  imageClassName?: string;
}

/**
 * 按原比例展示整张封面：深色媒体底 + `object-contain`，不裁切、不拉伸。
 *
 * 这是第三种展示方式，和 `CoverImage` 的两种裁切规则并列而不是替代它：
 * `portrait` / `landscape` 回答的是「带框缩略图怎么裁」，`MediaWell` 回答的是
 * 「要看清整张图时怎么放」。详情首屏与封面查看器都属于后者——那里的目标是看图，
 * 不是排卡片，所以没有裁切决策，也就不该手写裸 `<img>`（评审把它记成
 * `CoverImage` 白名单里的例外，一处一记太容易漏）。
 */
export function MediaWell({ className, imageClassName, src }: MediaWellProps) {
  return (
    <div
      className={cn(
        "flex items-center justify-center overflow-hidden rounded-[var(--radius)] bg-[var(--media)]",
        className,
      )}
    >
      <img
        alt=""
        className={cn("max-h-full max-w-full object-contain", imageClassName)}
        draggable={false}
        src={src}
      />
    </div>
  );
}
