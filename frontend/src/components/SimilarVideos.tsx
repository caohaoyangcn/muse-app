import type { Video } from "../types";
import { useSimilarVideos } from "../views/similar/useSimilarVideos";
import { videoCoverURL } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { ClickableCard, Spinner } from "../ui/astryx";
import { CoverImage } from "../ui/cover";

/**
 * 详情页底部的「类似影片」横排。
 *
 * 只负责展示：取数与状态在 `useSimilarVideos` 里（两端共用），打分在
 * `backend/similar` 里。没有可推荐的影片时整段不渲染——空的标题比没有这段更难看；
 * 加载中才占位，因为那是一次真实存在、马上会结束的等待。
 *
 * 版面按交互稿：一行 4 张紧凑卡（16:9 缩略图 + 一行片名 + 一行推荐理由）。它是
 * 详情页的次要信息，不该用竖版大卡和封面抢地。
 */
export default function SimilarVideos({
  videoId,
  onOpen,
}: {
  videoId: number;
  /** 打开一条推荐：桌面端把它作为一个新的详情标签页。 */
  onOpen: (video: Video) => void;
}) {
  const { items, loading } = useSimilarVideos(videoId);
  if (!loading && items.length === 0) return null;

  return (
    <section className="flex min-w-0 flex-col gap-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold">类似影片</h3>
        <span className="text-[11px] text-[var(--faint)]">按番号、演员与标签推荐</span>
      </div>

      {loading ? (
        <div className="flex min-h-[96px] items-center justify-center">
          <Spinner label="正在挑选类似影片…" />
        </div>
      ) : (
        <div className="flex min-w-0 max-w-full gap-2.5 overflow-x-auto pb-1">
          {items.map((item) => (
            <ClickableCard
              className="w-[179px] shrink-0 overflow-hidden"
              key={item.video.id}
              label={`打开 ${videoDisplayName(item.video)}`}
              onClick={() => onOpen(item.video)}
              padding={0}
            >
              <div className="aspect-video w-full bg-[var(--media)]">
                <CoverImage
                  className="size-full"
                  loading="lazy"
                  src={videoCoverURL(item.video)}
                  variant="landscape"
                />
              </div>
              <div className="px-2.5 pb-2.5 pt-1.5">
                <p className="truncate text-xs font-medium" title={videoDisplayName(item.video)}>
                  {videoDisplayName(item.video)}
                </p>
                <p className="truncate text-[11px] text-[var(--faint)]">
                  {item.reasons.length > 0
                    ? item.reasons.join(" · ")
                    : `${item.video.width}×${item.video.height}`}
                </p>
              </div>
            </ClickableCard>
          ))}
        </div>
      )}
    </section>
  );
}
