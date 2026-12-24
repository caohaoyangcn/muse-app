import type { Video } from "../types";
import { VideoMetadataHoverCard } from "./MetadataPopup";
import { collectionTotals, partLabel, type LibraryItem } from "../utils/collections";
import { formatDuration, formatFileSize, videoCoverURL } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { cn } from "../lib/utils";
import { useVideoHoverPreview } from "./useHoverPreview";
import { VideoPreviewLayers } from "./VideoPreviewLayers";
import { Badge, ClickableCard, Text } from "../ui/astryx";
import { Button } from "../ui/button";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";

type CollectionItem = Extract<LibraryItem, { kind: "collection" }>;

/**
 * The expanded panel of a multi-part work (canvas `合集 · 02/03/04/07`).
 *
 * It is a modal layer anchored under the card: a 45% scrim covers the whole main
 * column — toolbar included, per review — while the sidebar and top bar stay
 * live. The panel lists one card per file, so a bare copy (全集), a numeric or
 * letter episode, and two copies of the same part all appear side by side.
 *
 * Clicking the scrim, the close button, or pressing Esc collapses it; clicking a
 * member opens that episode's detail.
 */
export default function CollectionPanel({
  item,
  anchor,
  scrim,
  mode = "library",
  playlistBuiltIn = false,
  onClose,
  onOpen,
  onPlay,
  onContextMenu,
  onToggleWatchLater,
  onAddToPlaylist,
  onRemoveFromPlaylist,
}: {
  item: CollectionItem;
  anchor: { left: number; top: number; bottom: number };
  scrim: { left: number; top: number; width: number; height: number };
  /** Library collections wrap every part; playlist collections show the parts in that playlist. */
  mode?: "library" | "playlist";
  playlistBuiltIn?: boolean;
  onClose: () => void;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onToggleWatchLater: (id: number) => void;
  onAddToPlaylist?: (video: Video) => void;
  onRemoveFromPlaylist?: (video: Video) => void;
}) {
  const totals = collectionTotals(item.members);
  const width = 644;
  const viewport = typeof window === "undefined" ? 1200 : window.innerWidth;
  const height = typeof window === "undefined" ? 800 : window.innerHeight;
  const left = Math.max(8, Math.min(anchor.left, viewport - width - 8));
  const top = Math.max(8, Math.min(anchor.bottom + 8, height - 320));
  const maxHeight = Math.max(240, height - top - 12);
  const summary = [
    `${item.members.length} 集`,
    formatDuration(totals.durationMs),
    formatFileSize(totals.fileSize),
    mode === "playlist"
      ? "仅显示在这个片单里的集数"
      : onAddToPlaylist
        ? "来自收藏库，逐集加入片单"
        : "",
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <>
      <div
        aria-hidden="true"
        className="fixed z-40 bg-black/45"
        onClick={onClose}
        style={{ left: scrim.left, top: scrim.top, width: scrim.width, height: scrim.height }}
      />
      <div
        aria-label={`合集 ${item.code}，${item.members.length} 集`}
        aria-modal="true"
        className="fixed z-50 flex flex-col overflow-hidden rounded-[12px] border border-[var(--border)] bg-[var(--panel)] shadow-[0_6px_20px_#00000066]"
        data-collection-panel={item.key}
        role="dialog"
        style={{ left, top, width, maxHeight }}
      >
        <div className="flex items-start gap-3 px-4 pb-1 pt-3.5">
          <div className="min-w-0">
            <div className="text-[15px] font-semibold leading-5 text-[var(--text)]">{`合集 · ${item.code}`}</div>
            <div className="mt-0.5 text-[11px] leading-4 text-[var(--muted)]">{summary}</div>
          </div>
          <Button
            aria-label="收起合集"
            autoFocus
            className="ml-auto inline-flex size-6 shrink-0 items-center justify-center text-[var(--muted)] hover:text-[var(--text)]"
            icon={<Icon className="size-3.5" name="x" />}
            onClick={onClose}
            size="sm"
            variant="ghost"
          />
        </div>

        <div className="grid grid-cols-3 gap-3 overflow-y-auto p-4">
          {item.members.map((video) => (
            <MemberCard
              key={video.id}
              mode={mode}
              onAddToPlaylist={onAddToPlaylist}
              onContextMenu={onContextMenu}
              onOpen={onOpen}
              onPlay={onPlay}
              onRemoveFromPlaylist={onRemoveFromPlaylist}
              onToggleWatchLater={onToggleWatchLater}
              playlistBuiltIn={playlistBuiltIn}
              video={video}
            />
          ))}
        </div>
      </div>
    </>
  );
}

function MemberCard({
  video,
  mode,
  playlistBuiltIn,
  onOpen,
  onPlay,
  onContextMenu,
  onToggleWatchLater,
  onAddToPlaylist,
  onRemoveFromPlaylist,
}: {
  video: Video;
  mode: "library" | "playlist";
  playlistBuiltIn: boolean;
  onOpen: (video: Video) => void;
  onPlay: (video: Video) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
  onToggleWatchLater: (id: number) => void;
  onAddToPlaylist?: (video: Video) => void;
  onRemoveFromPlaylist?: (video: Video) => void;
}) {
  const offline = video.volumeOffline === true;
  const missing = !offline && video.status === "missing";
  const sourceOffline = video.sourceId > 0 && video.sourceOffline === true;
  const hasThumb = !missing && video.thumbnailPath !== "";
  const preview = useVideoHoverPreview(video);
  const meta = [
    formatDuration(video.durationMs),
    formatFileSize(video.fileSize),
  ]
    .filter(Boolean)
    .join(" · ");
  const status = missing
    ? { label: "文件缺失", variant: "error" as const }
    : offline
      ? { label: "磁盘未接入", variant: "error" as const }
      : sourceOffline
        ? { label: "网盘离线", variant: "warning" as const }
        : video.backedUp
          ? { label: "已备份", variant: "success" as const }
          : null;

  return (
    <VideoMetadataHoverCard video={video}>
      <ClickableCard
        className={cn(
          "group relative isolate overflow-hidden rounded-[8px] border border-[var(--border)] bg-[var(--card)]",
          missing && "opacity-90",
        )}
        data-video-id={video.id}
        label={videoDisplayName(video)}
        onContextMenu={(event) => onContextMenu(event, video)}
        onDoubleClick={() => onPlay(video)}
        onClick={() => onOpen(video)}
        onMouseEnter={preview.onMouseEnter}
        onMouseLeave={preview.onMouseLeave}
        padding={0}
      >
        <div className="relative aspect-video w-full bg-[var(--media)]">
          {hasThumb ? (
            <CoverImage className="block size-full" src={videoCoverURL(video)} variant="landscape" />
          ) : (
            <div className="flex size-full items-center justify-center">
              <Icon className={cn("size-6", missing ? "text-[var(--danger)]" : "text-[var(--muted)]")} name="alert" />
            </div>
          )}
          <VideoPreviewLayers
            label={videoDisplayName(video)}
            loading={preview.loading}
            mediaURL={preview.mediaURL}
            onBlockedChange={preview.onBlockedChange}
            playing={preview.playing}
          />
          <span className="absolute left-2 top-2 z-10">
            <Badge
              className="border-transparent bg-[var(--color-accent-muted)] text-[var(--accent-text)]"
              label={partLabel(video.collectionPart ?? "")}
            />
          </span>
          {status ? (
            <span className="absolute right-2 top-2 z-10">
              <Badge label={status.label} variant={status.variant} />
            </span>
          ) : null}
          {missing ? (
            <span className="absolute inset-0 z-10 grid place-items-center bg-black/45 text-[11px] font-semibold text-white">
              文件缺失
            </span>
          ) : null}
        </div>
        <div className="px-3 pb-2.5 pt-2">
          <div className="min-w-0 text-[13px] leading-[18px]">
            <Text color="inherit" maxLines={1} type="inherit">
              {videoDisplayName(video)}
            </Text>
          </div>
          <div className="mt-1 flex flex-wrap items-center gap-1 text-[11px] leading-4 text-[var(--muted)]">
            <span className="min-w-0 flex-1 truncate">{meta}</span>
            {mode === "library" ? (
              <Button
                aria-label={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
                className={
                  video.watchLaterAt > 0
                    ? "inline-flex h-5 shrink-0 items-center gap-0.5 rounded bg-[rgba(124,92,255,0.14)] px-1 text-[10px] leading-none text-[var(--accent-text)]"
                    : "inline-flex h-5 shrink-0 items-center gap-0.5 px-1 text-[10px] leading-none text-[var(--muted)]"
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
                <span>{video.watchLaterAt > 0 ? "已加入稍后" : "稍后再看"}</span>
              </Button>
            ) : null}
            {onAddToPlaylist ? (
              <Button
                className="inline-flex h-5 shrink-0 items-center gap-0.5 rounded px-1 text-[10px] leading-none text-[var(--accent-text)]"
                icon={<Icon className="size-3" name="list" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onAddToPlaylist(video);
                }}
                size="sm"
                variant="ghost"
              >
                <span>加入片单…</span>
              </Button>
            ) : null}
            {mode === "playlist" && onRemoveFromPlaylist ? (
              <Button
                className="inline-flex h-5 shrink-0 items-center gap-0.5 rounded px-1 text-[10px] leading-none text-[var(--muted)] hover:text-[var(--danger)]"
                icon={<Icon className="size-3" name="x" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onRemoveFromPlaylist(video);
                }}
                size="sm"
                variant="ghost"
              >
                <span>{playlistBuiltIn ? "移出" : "移出片单"}</span>
              </Button>
            ) : null}
          </div>
        </div>
      </ClickableCard>
    </VideoMetadataHoverCard>
  );
}
