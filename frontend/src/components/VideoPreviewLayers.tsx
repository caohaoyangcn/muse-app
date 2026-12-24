import { cn } from "../lib/utils";
import { Spinner } from "../ui/astryx";
import { LoopingClip } from "../ui/clip";
import type { VideoHoverPreview } from "./useHoverPreview";

/**
 * 桌面悬停预览的两层叠加：整帧预览 <video> 与生成中提示。
 *
 * 放在卡片的 aspect-video 封面容器内。预览层只在 ready 时淡入，离开立即停止；
 * 调用方的角标需要 z-10 才不会被预览或加载层盖住。
 */
export function VideoPreviewLayers({
  label,
  mediaURL,
  loading,
  playing,
  onBlockedChange,
}: {
  label: string;
  mediaURL: string | null;
  loading: boolean;
  playing: boolean;
  onBlockedChange: VideoHoverPreview["onBlockedChange"];
}) {
  return (
    <>
      {mediaURL ? (
        <div
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute inset-0 z-[1] overflow-hidden bg-[#111114] transition-opacity duration-[180ms] ease-out",
            playing ? "opacity-100" : "opacity-0",
          )}
        >
          <LoopingClip
            active={playing}
            aspect={null}
            className="size-full"
            fit="cover"
            label={`${label} 预览`}
            onBlockedChange={onBlockedChange}
            showPlayButton={false}
            src={mediaURL}
          />
        </div>
      ) : null}

      {loading ? (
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
    </>
  );
}
