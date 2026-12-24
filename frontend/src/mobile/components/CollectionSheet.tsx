import type { Video } from "../../types";
import { collectionTotals, partLabel, type LibraryItem } from "../../utils/collections";
import { formatDuration, formatFileSize, videoCoverURL } from "../../utils/format";
import { videoName } from "../videoDisplay";
import { Badge, ClickableCard, Text, compactBadgeClass } from "../../ui/astryx";
import { BottomSheet } from "../../ui/sheet";
import { CoverImage } from "../../ui/cover";
import { Icon } from "../../ui/icon";
import { Button } from "../../ui/button";

type CollectionItem = Extract<LibraryItem, { kind: "collection" }>;

/**
 * The phone's collection panel (canvas `合集 · 06 · 移动 · 展开（底部面板）`).
 *
 * Astryx's bottom sheet already supplies the full-screen scrim, focus trap,
 * Escape and drag handle, so this module only lays out the header totals and one
 * row per file. A row opens that episode's detail; a bare copy is labelled 全集
 * and copies of the same part stay as separate rows, matching the desktop panel.
 *
 * In a playlist the members are only the episodes that playlist contains, and
 * each row can be added to another playlist or removed from the current one.
 */
export function CollectionSheet({
  item,
  mode = "library",
  playlistBuiltIn = false,
  onClose,
  onOpen,
  onToggleWatchLater,
  onAddToPlaylist,
  onRemoveFromPlaylist,
}: {
  item: CollectionItem | null;
  mode?: "library" | "playlist";
  playlistBuiltIn?: boolean;
  onClose: () => void;
  onOpen: (video: Video) => void;
  onToggleWatchLater: (id: number) => void;
  onAddToPlaylist?: (video: Video) => void;
  onRemoveFromPlaylist?: (video: Video) => void;
}) {
  const totals = item ? collectionTotals(item.members) : null;
  const summary = totals
    ? [
        `${item!.members.length} 集`,
        formatDuration(totals.durationMs),
        formatFileSize(totals.fileSize),
        mode === "playlist"
          ? "仅显示在这个片单里的集数"
          : onAddToPlaylist
            ? "来自收藏库，逐集加入片单"
            : "",
      ]
        .filter(Boolean)
        .join(" · ")
    : "";
  return (
    <BottomSheet
      height="capped"
      onClose={onClose}
      open={item != null}
      title={item ? `合集 · ${item.code}` : "合集"}
    >
      {item && totals ? (
        <div className="flex flex-col gap-1 px-1 pb-1">
          <div className="px-2 pb-1 text-[11px] leading-4 text-[var(--muted)]">{summary}</div>
          {item.members.map((video) => (
            <MemberRow
              key={video.id}
              mode={mode}
              onAddToPlaylist={onAddToPlaylist}
              onOpen={onOpen}
              onRemoveFromPlaylist={onRemoveFromPlaylist}
              onToggleWatchLater={onToggleWatchLater}
              playlistBuiltIn={playlistBuiltIn}
              video={video}
            />
          ))}
        </div>
      ) : null}
    </BottomSheet>
  );
}

function MemberRow({
  video,
  mode,
  playlistBuiltIn,
  onOpen,
  onToggleWatchLater,
  onAddToPlaylist,
  onRemoveFromPlaylist,
}: {
  video: Video;
  mode: "library" | "playlist";
  playlistBuiltIn: boolean;
  onOpen: (video: Video) => void;
  onToggleWatchLater: (id: number) => void;
  onAddToPlaylist?: (video: Video) => void;
  onRemoveFromPlaylist?: (video: Video) => void;
}) {
  const offline = video.volumeOffline === true;
  const missing = !offline && video.status === "missing";
  const sourceOffline = video.sourceId > 0 && video.sourceOffline === true;
  const meta = [formatDuration(video.durationMs), formatFileSize(video.fileSize)]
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
    <ClickableCard
      className="rounded-[10px]"
      label={videoName(video)}
      onClick={() => onOpen(video)}
      padding={0}
      variant="transparent"
    >
      <div className="flex min-w-0 items-start gap-3 p-2">
        <span className="relative block aspect-video w-24 shrink-0 overflow-hidden rounded-[6px] bg-[#101013]">
          {missing ? (
            <span className="flex size-full items-center justify-center">
              <Icon className="size-5 text-[var(--danger)]" name="alert" />
            </span>
          ) : (
            <CoverImage className="size-full" loading="lazy" src={videoCoverURL(video)} variant="landscape" />
          )}
        </span>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="flex min-w-0 items-center gap-1.5">
            <Badge
              className={cnBadge}
              label={partLabel(video.collectionPart ?? "")}
            />
            {status ? <Badge label={status.label} variant={status.variant} /> : null}
          </span>
          <span className="min-w-0 text-[13px] leading-[18px]">
            <Text color="inherit" maxLines={1} type="inherit">
              {videoName(video)}
            </Text>
          </span>
          <span className="truncate text-[11px] leading-4 text-[var(--muted)]">{meta}</span>
          <span className="mt-0.5 flex flex-wrap items-center gap-1">
            {mode === "library" ? (
              <Button
                aria-pressed={video.watchLaterAt > 0}
                className={
                  video.watchLaterAt > 0
                    ? "inline-flex h-6 shrink-0 items-center gap-0.5 rounded bg-[rgba(124,92,255,0.14)] px-1.5 text-[10px] leading-none text-[var(--accent-text)]"
                    : "inline-flex h-6 shrink-0 items-center gap-0.5 rounded px-1.5 text-[10px] leading-none text-[var(--muted)]"
                }
                icon={<Icon className="size-3" name="clock" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onToggleWatchLater(video.id);
                }}
                size="sm"
                variant="ghost"
              >
                {video.watchLaterAt > 0 ? "已加入稍后" : "稍后再看"}
              </Button>
            ) : null}
            {onAddToPlaylist ? (
              <Button
                className="inline-flex h-6 shrink-0 items-center gap-0.5 rounded px-1.5 text-[10px] leading-none text-[var(--accent-text)]"
                icon={<Icon className="size-3" name="list" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onAddToPlaylist(video);
                }}
                size="sm"
                variant="ghost"
              >
                加入片单…
              </Button>
            ) : null}
            {mode === "playlist" && onRemoveFromPlaylist ? (
              <Button
                className="inline-flex h-6 shrink-0 items-center gap-0.5 rounded px-1.5 text-[10px] leading-none text-[var(--muted)] hover:text-[var(--danger)]"
                icon={<Icon className="size-3" name="x" />}
                onClick={(event) => {
                  event.stopPropagation();
                  onRemoveFromPlaylist(video);
                }}
                size="sm"
                variant="ghost"
              >
                {playlistBuiltIn ? "移出" : "移出片单"}
              </Button>
            ) : null}
          </span>
        </span>
      </div>
    </ClickableCard>
  );
}

const cnBadge = `${compactBadgeClass} border-transparent bg-[var(--color-accent-muted)] text-[var(--accent-text)]`;
