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
 */
export function CollectionSheet({
  item,
  onClose,
  onOpen,
  onToggleWatchLater,
}: {
  item: CollectionItem | null;
  onClose: () => void;
  onOpen: (video: Video) => void;
  onToggleWatchLater: (id: number) => void;
}) {
  const totals = item ? collectionTotals(item.members) : null;
  return (
    <BottomSheet
      height="capped"
      onClose={onClose}
      open={item != null}
      title={item ? `合集 · ${item.code}` : "合集"}
    >
      {item && totals ? (
        <div className="flex flex-col gap-1 px-1 pb-1">
          <div className="px-2 pb-1 text-[11px] leading-4 text-[var(--muted)]">
            {[`${item.members.length} 集`, formatDuration(totals.durationMs), formatFileSize(totals.fileSize)]
              .filter(Boolean)
              .join(" · ")}
          </div>
          {item.members.map((video) => (
            <MemberRow
              key={video.id}
              onOpen={onOpen}
              onToggleWatchLater={onToggleWatchLater}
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
  onOpen,
  onToggleWatchLater,
}: {
  video: Video;
  onOpen: (video: Video) => void;
  onToggleWatchLater: (id: number) => void;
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
      <div className="flex min-w-0 items-center gap-3 p-2">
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
        </span>
        <Button
          aria-label={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
          className={
            video.watchLaterAt > 0
              ? "size-8 shrink-0 rounded-full bg-[rgba(124,92,255,0.14)] text-[var(--accent-text)]"
              : "size-8 shrink-0 rounded-full text-[var(--muted)]"
          }
          icon={<Icon className="size-3.5" name="clock" />}
          onClick={(event) => {
            event.stopPropagation();
            onToggleWatchLater(video.id);
          }}
          size="sm"
          tooltip={video.watchLaterAt > 0 ? "移出稍后再看" : "加入稍后再看"}
          variant="ghost"
        />
      </div>
    </ClickableCard>
  );
}

const cnBadge = `${compactBadgeClass} border-transparent bg-[var(--color-accent-muted)] text-[var(--accent-text)]`;
