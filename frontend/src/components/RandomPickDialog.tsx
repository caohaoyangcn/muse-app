import { Shuffle } from "lucide-react";

import type { Video } from "../types";
import { formatDateTime } from "../utils/datetime";
import {
  formatDuration,
  formatFileSize,
  videoCoverURL,
  videoResolution,
} from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { Badge } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Dialog, DialogContent, DialogFooter, DialogHeader } from "../ui/dialog";

/**
 * 「抽一部」的桌面弹层（画布 `抽一部 · 01 · 桌面 1440×900`）。
 *
 * 只负责展示与动作回调，抽取状态在 `views/random/useRandomPick`。封面固定为
 * 240×340 的竖版，右侧信息区至少留到按钮那一行，长评语/多标签在信息区内部
 * 滚动，不把弹层撑出屏幕。
 */
export default function RandomPickDialog({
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
  if (!video) return null;

  const name = videoDisplayName(video);
  const code = video.javCode?.trim() ?? "";
  const facts = [
    formatDuration(video.durationMs),
    videoResolution(video),
    formatFileSize(video.fileSize),
  ].filter(Boolean);
  const actors = video.actors ?? [];
  const tags = video.tags ?? [];

  return (
    <Dialog
      maxHeight="90dvh"
      onOpenChange={(next) => !next && onClose()}
      open
      width={760}
    >
      <DialogContent>
        <DialogHeader
          subtitle={`从当前筛选的 ${poolSize} 部里抽到`}
          title="随便看看"
        />

        <div className="mt-4 flex items-start gap-6">
          <div className="h-[340px] w-[240px] shrink-0 overflow-hidden rounded-[10px] bg-[var(--media)]">
            <CoverImage className="size-full" src={videoCoverURL(video)} variant="portrait" />
          </div>

          <div className="flex min-h-[392px] min-w-0 flex-1 flex-col">
            <div className="min-h-0 flex-1 overflow-y-auto pr-1">
              <div className="flex flex-wrap items-start gap-2">
                <h3
                  className="line-clamp-2 min-w-0 text-xl font-semibold leading-7 text-[var(--text)]"
                  title={name}
                >
                  {name}
                </h3>
                {code ? <Badge label={code} variant="neutral" /> : null}
              </div>

              {facts.length > 0 ? (
                <p className="mt-1.5 text-[12px] leading-5 text-[var(--muted)]">
                  {facts.join(" · ")}
                </p>
              ) : null}

              <div className="my-4 border-t border-[var(--border)]" />

              {actors.length > 0 ? (
                <div>
                  <div className="text-[11px] leading-5 text-[var(--faint)]">演员</div>
                  <div className="mt-0.5 break-words text-[13px] leading-5 text-[var(--text)]">
                    {actors.join(" · ")}
                  </div>
                </div>
              ) : null}

              {tags.length > 0 ? (
                <div className={actors.length > 0 ? "mt-3" : ""}>
                  <div className="text-[11px] leading-5 text-[var(--faint)]">标签</div>
                  <div className="mt-1 flex flex-wrap gap-1.5">
                    {tags.map((tag) => (
                      <Badge key={tag} label={tag} variant="neutral" />
                    ))}
                  </div>
                </div>
              ) : null}

              <p className="mt-4 text-[11px] leading-5 text-[var(--muted)]">
                收藏于 {formatDateTime(video.createdAt)} · 上次播放{" "}
                {video.lastOpenedAt > 0 ? formatDateTime(video.lastOpenedAt) : "未播放"} ·
                点赞 {video.likeCount}
              </p>
            </div>

            <DialogFooter className="mt-3 justify-start gap-2 border-t border-[var(--border)] pt-3">
              <Button className="h-10 px-5" onClick={() => onPlay(video)} variant="primary">
                播放
              </Button>
              <Button className="h-10 px-4" onClick={() => onOpenDetail(video)}>
                打开详情
              </Button>
              <Button
                className="h-10 border-[var(--accent)] px-4 text-[var(--text)]"
                icon={<Shuffle className="size-3.5" />}
                onClick={onDrawNext}
              >
                再抽一部
              </Button>
            </DialogFooter>
          </div>
        </div>

        <p className="mt-2 text-center text-[11px] text-[var(--faint)]">
          再抽不会重复，抽完自动从头开始 · Esc 关闭
        </p>
      </DialogContent>
    </Dialog>
  );
}
