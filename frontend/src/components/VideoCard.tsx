import { useEffect, useState } from "react";

import type { Video } from "../types";
import { VideoMetadataHoverCard } from "./MetadataPopup";
import { useHoverPreview } from "./useHoverPreview";
import { useHoverPreviewPref } from "../hooks/useHoverPreviewPref";
import { usePrefersReducedMotion } from "../hooks/usePrefersReducedMotion";
import { formatDuration, formatFileSize, videoCoverURL, videoResolution } from "../utils/format";
import { videoPreviewEligible } from "../utils/preview";
import { videoDisplayName } from "../utils/videoName";
import { cn } from "../lib/utils";
import { Badge, ClickableCard, Spinner, Text, compactBadgeClass } from "../ui/astryx";
import { Button } from "../ui/button";
import { LoopingClip } from "../ui/clip";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";

/**
 * 收藏库的卡片（画布 `01 · 收藏库 · 桌面 1440×900`）。
 *
 * 版式：16:9 封面 + 右下角时长、两行正文（片名一行 + 分辨率·大小），悬停时封面中央
 * 浮出一个 ▶。播放是可见的一级动作，但不能再给卡片塞一个真按钮——卡片本身就是按钮，
 * 按钮不能嵌套，所以 ▶ 是一个 `aria-hidden` 的视觉浮层，真正可点的入口是双击卡片与
 * 右键菜单的「打开」。
 *
 * 多选在第二轮评审里整个撤销了，这里不再有勾选框。
 */
export default function VideoCard({
  video,
  focused,
  onOpen,
  onPlay,
  onContextMenu,
  onLike,
  onToggleWatchLater,
}: {
  video: Video;
  /** 键盘导航当前落在这一张上（不再是"选中"，没有批量操作）。 */
  focused: boolean;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onLike: (id: number) => void;
  onToggleWatchLater: (id: number) => void;
}) {
  // A favorite on an unplugged drive is not a missing file: the card keeps its
  // thumbnail and metadata, and the only addition is the warning badge. The
  // detached volume takes precedence over a stale "missing" status.
  const offline = video.volumeOffline === true;
  const remote = video.sourceId > 0;
  const sourceOffline = remote && video.sourceOffline === true;
  const missing = !offline && video.status === "missing";
  const hasThumb = !missing && video.thumbnailPath !== "";
  const duration = formatDuration(video.durationMs);
  const meta = [videoResolution(video), formatFileSize(video.fileSize)].filter(Boolean).join(" · ");

  const previewEligible = videoPreviewEligible(video);
  const hoverPreviewEnabled = useHoverPreviewPref();
  const reducedMotion = usePrefersReducedMotion();
  const preview = useHoverPreview(
    video.id,
    previewEligible,
    hoverPreviewEnabled && !reducedMotion,
  );
  const [previewBlocked, setPreviewBlocked] = useState(false);
  useEffect(() => {
    if (preview.phase !== "ready") setPreviewBlocked(false);
  }, [preview.phase]);
  const previewLoading = preview.phase === "loading";
  const previewPlaying = preview.phase === "ready" && !previewBlocked;

  return (
    <VideoMetadataHoverCard video={video}>
      <ClickableCard
        className={cn(
          "group relative isolate overflow-hidden transition-colors",
          "scroll-mt-28",
          missing && "opacity-75",
          focused && "shadow-[inset_0_0_0_2px_var(--accent)]",
        )}
        data-video-id={video.id}
        label={videoDisplayName(video)}
        onClick={() => onOpen(video)}
        onContextMenu={(event) => onContextMenu(event, video)}
        onDoubleClick={() => onPlay(video)}
        onMouseEnter={preview.onMouseEnter}
        onMouseLeave={preview.onMouseLeave}
        padding={0}
      >
        <div className="relative aspect-video w-full bg-[var(--media)]">
          {hasThumb ? (
            <CoverImage className="block size-full" src={videoCoverURL(video)} variant="landscape" />
          ) : (
            <div className="flex size-full items-center justify-center opacity-60">
              {missing ? (
                <Icon className="size-7 text-[var(--danger)]" name="alert" />
              ) : (
                <Spinner size="lg" shade="subtle" />
              )}
            </div>
          )}

          {/* 预览片整帧铺满封面；只在 ready 时淡入，离开或松手淡出后回到封面。 */}
          {preview.mediaURL ? (
            <div
              aria-hidden="true"
              className={cn(
                "pointer-events-none absolute inset-0 z-[1] overflow-hidden bg-[#111114] transition-opacity duration-[180ms] ease-out",
                previewPlaying ? "opacity-100" : "opacity-0",
              )}
            >
              <LoopingClip
                active={previewPlaying}
                aspect={null}
                className="size-full"
                fit="cover"
                label={`${videoDisplayName(video)} 预览`}
                onBlockedChange={setPreviewBlocked}
                showPlayButton={false}
                src={preview.mediaURL}
              />
            </div>
          ) : null}

          {/* ▶ 浮层：只在悬停/键盘聚焦时出现；加载或播放预览时让位。 */}
          {!missing && (
            <span
              aria-hidden="true"
              className={cn(
                "pointer-events-none absolute inset-0 z-[6] grid place-items-center bg-black/20 opacity-0 transition-opacity",
                !previewLoading && !previewPlaying &&
                  "group-hover:opacity-100 group-focus-visible:opacity-100",
              )}
            >
              <span className="grid size-10 place-items-center rounded-full bg-black/60 pl-0.5">
                <span className="size-0 border-y-[7px] border-l-[11px] border-y-transparent border-l-white" />
              </span>
            </span>
          )}

          {previewLoading ? (
            <span
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 z-[7] flex flex-col items-center justify-center gap-2 bg-black/35"
            >
              <span className="grid size-10 place-items-center rounded-full bg-black/60">
                <Spinner shade="onMedia" size="lg" />
              </span>
              <span className="text-[11px] font-medium leading-none text-white/90">
                正在生成预览…
              </span>
            </span>
          ) : null}

          <div className="absolute bottom-1.5 right-1.5 z-10 flex items-center gap-1">
            {duration ? (
              <Badge
                className={cn(compactBadgeClass, "border-transparent bg-black/75 text-white")}
                label={duration}
              />
            ) : null}
            {offline ? <Badge label="磁盘未接入" variant="error" /> : null}
          </div>
          {video.javdbRating > 0 ? (
            <span
              className="absolute left-2 top-2 z-10 inline-flex items-center gap-1 rounded-full bg-black/75 px-1.5 py-0.5 text-[11px] font-semibold leading-none text-[#f2c94c] shadow-sm"
              title={`JavDB 评分 ${video.javdbRating.toFixed(2)} / 5${video.javdbRatingCount > 0 ? `（${video.javdbRatingCount} 人评价）` : ""}`}
            >
              <span aria-hidden="true">★</span>
              <span className="tabular-nums">{video.javdbRating.toFixed(2)}</span>
            </span>
          ) : null}
          {video.watchLaterAt > 0 ? (
            <span className="absolute right-2 top-2 z-10">
              <Badge
                className={compactBadgeClass}
                icon={<Icon className="size-3" name="clock" />}
                label="稍后再看"
                variant="purple"
              />
            </span>
          ) : null}
          {missing ? (
            <span className={cn("z-10", video.javdbRating > 0 ? "absolute left-2 top-9" : "absolute left-2 top-2")}>
              <Badge label="文件缺失" variant="error" />
            </span>
          ) : null}
          {remote ? (
            <Badge
              className={cn(compactBadgeClass, "absolute bottom-1.5 left-1.5 z-10 max-w-[calc(100%-16px)]")}
              label={sourceOffline ? "网盘离线" : `${video.sourceName || "网盘"}`}
              variant={sourceOffline ? "warning" : "neutral"}
            />
          ) : null}
        </div>

        <div className="px-3 pb-3 pt-2.5">
          <div className="flex min-w-0 items-center gap-1.5">
            <div className="min-w-0 text-[14px] leading-[22px]">
              <Text color="inherit" maxLines={1} type="inherit">
                {videoDisplayName(video)}
              </Text>
            </div>
            {video.mosaicRestored ? (
              <Badge className={compactBadgeClass} label="马赛克破解" variant="purple" />
            ) : null}
            {video.backedUp ? (
              <Badge className={compactBadgeClass} label="已备份" variant="success" />
            ) : null}
          </div>
          <div className="mt-0.5 flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
            <span className="truncate">{missing ? "找不到文件" : meta}</span>
            <div className="ml-auto flex shrink-0 items-center gap-0.5">
              <Button
                aria-label={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
                className={
                  video.watchLaterAt > 0
                    ? "inline-flex h-5 shrink-0 items-center gap-0.5 rounded bg-[rgba(124,92,255,0.14)] px-1 text-[11px] leading-none text-[var(--accent-text)]"
                    : "inline-flex h-5 shrink-0 items-center gap-0.5 px-1 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--accent-text)]"
                }
                icon={<Icon className="size-3" name="clock" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onToggleWatchLater(video.id);
                }}
                size="sm"
                tooltip={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
                variant="ghost"
              >
                <span>{video.watchLaterAt > 0 ? "已加入" : "稍后"}</span>
              </Button>
              <Button
                aria-label="点赞"
                className="inline-flex h-5 shrink-0 items-center gap-0.5 px-1 text-[11px] leading-none text-[var(--muted)] hover:text-[var(--accent-text)]"
                icon={<Icon className="size-3" name="heart" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onLike(video.id);
                }}
                size="sm"
                tooltip="点赞（可多次点赞）"
                variant="ghost"
              >
                <span className="tabular-nums">{video.likeCount || 0}</span>
              </Button>
            </div>
          </div>
        </div>
      </ClickableCard>
    </VideoMetadataHoverCard>
  );
}
