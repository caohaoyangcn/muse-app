import { Shuffle } from "lucide-react";

import type { Video } from "../../types";
import { formatDuration, formatFileSize, videoCoverURL, videoResolution } from "../../utils/format";
import { videoDisplayName } from "../../utils/videoName";
import { Badge, IconButton, compactBadgeClass } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { BottomSheet } from "../../ui/sheet";

/**
 * 「抽一部」的移动底部面板（画布 `抽一部 · 04 · 移动 390×844`）。
 *
 * 与桌面弹层共用 `useRandomPick`，只是壳从 Dialog 换成 BottomSheet。手机构图
 * 更窄：封面缩到 112 宽，收藏/上次播放/点赞留在线上的桌面弹层里，面板只保留
 * 判断"看不看"所需的标题、番号、规格、演员和标签。
 */
export function RandomPickSheet({
  video,
  poolSize,
  onClose,
  onPlay,
  onOpenDetail,
  onDrawNext,
}: {
  video: Video | null;
  poolSize: number;
  onClose: () => void;
  onPlay: (video: Video) => void;
  onOpenDetail: (video: Video) => void;
  onDrawNext: () => void;
}) {
  const name = video ? videoDisplayName(video) : "";
  const code = video?.javCode?.trim() ?? "";
  const facts = video
    ? [
        formatDuration(video.durationMs),
        videoResolution(video),
        formatFileSize(video.fileSize),
      ].filter(Boolean)
    : [];
  const actors = video?.actors ?? [];
  const tags = video?.tags ?? [];

  return (
    <BottomSheet
      headerEnd={
        <IconButton
          className="size-8 p-0 text-[var(--muted)]"
          icon={<Icon className="size-4" name="x" />}
          label="关闭随便看看"
          onClick={onClose}
        />
      }
      height="hug"
      onClose={onClose}
      open={video != null}
      subtitle={video ? `从当前筛选的 ${poolSize} 部里抽到` : undefined}
      title="随便看看"
    >
      {video ? (
        <div className="pb-2">
          <div className="flex gap-4 px-2">
            <div className="aspect-[2/3] w-[112px] shrink-0 overflow-hidden rounded-[10px] bg-[var(--media)]">
              <CoverImage className="size-full" src={videoCoverURL(video)} variant="portrait" />
            </div>

            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-start gap-1.5">
                <h3
                  className="line-clamp-2 min-w-0 text-[15px] font-semibold leading-5 text-[var(--text)]"
                  title={name}
                >
                  {name}
                </h3>
                {code ? (
                  <Badge className={compactBadgeClass} label={code} variant="neutral" />
                ) : null}
              </div>

              {facts.length > 0 ? (
                <p className="mt-1 text-[11px] leading-4 text-[var(--muted)]">
                  {facts.join(" · ")}
                </p>
              ) : null}

              {actors.length > 0 ? (
                <p className="mt-2 line-clamp-2 text-[11px] leading-4 text-[var(--text)]">
                  <span className="text-[var(--faint)]">演员 </span>
                  {actors.join(" · ")}
                </p>
              ) : null}

              {tags.length > 0 ? (
                <div className="mt-2 flex flex-wrap gap-1.5">
                  {tags.map((tag) => (
                    <Badge key={tag} label={tag} variant="neutral" />
                  ))}
                </div>
              ) : null}
            </div>
          </div>

          <div className="mt-3 flex flex-col gap-2 px-2">
            <Button className="h-10 w-full" onClick={() => onPlay(video)} variant="primary">
              播放
            </Button>
            <div className="grid grid-cols-2 gap-2">
              <Button className="h-10" onClick={() => onOpenDetail(video)}>
                打开详情
              </Button>
              <Button
                className="h-10 border-[var(--accent)] text-[var(--text)]"
                icon={<Shuffle className="size-3.5" />}
                onClick={onDrawNext}
              >
                再抽一部
              </Button>
            </div>
            <p className="text-center text-[11px] leading-4 text-[var(--faint)]">
              再抽不会重复，抽完自动从头开始
            </p>
          </div>
        </div>
      ) : null}
    </BottomSheet>
  );
}
