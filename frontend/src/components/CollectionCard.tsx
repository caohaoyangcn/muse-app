import type { Video } from "../types";
import type { LibraryItem } from "../utils/collections";
import { collectionTotals } from "../utils/collections";
import { formatDuration, formatFileSize, videoCoverURL } from "../utils/format";
import { videoDisplayName } from "../utils/videoName";
import { cn } from "../lib/utils";
import { Badge, ClickableCard, Spinner, Text } from "../ui/astryx";
import { CoverImage } from "../ui/cover";
import { Icon } from "../ui/icon";

export type CollectionItem = Extract<LibraryItem, { kind: "collection" }>;

/**
 * A multi-part work's grid card (canvas `合集 · 01 · 桌面 · 默认（叠层卡）`).
 *
 * The work is drawn as a pile: the first episode's cover in front, two card
 * edges offset to the top-right. A 24px offset (not the 6–12px of an ordinary
 * "stacked" hint) is what keeps the card from reading as a single favorite in a
 * four-column grid — the review rejected anything subtler. The count badge sits
 * on the cover, and the body carries work-level totals instead of one file's
 * resolution and size.
 *
 * Clicking expands the panel instead of opening a favorite: a collection is not
 * playable. Double-clicking a member (in the panel) plays that episode.
 */
export default function CollectionCard({
  item,
  focused,
  expanded,
  onToggle,
  onContextMenu,
}: {
  item: CollectionItem;
  focused: boolean;
  expanded: boolean;
  onToggle: (item: CollectionItem, anchor: DOMRect) => void;
  onContextMenu: (e: React.MouseEvent, video: Video) => void;
}) {
  const first = item.members[0];
  const totals = collectionTotals(item.members);
  // The work's own state is whatever its first member shows; member-level
  // warnings live in the panel, where each file is listed.
  const offline = first.volumeOffline === true;
  const missing = !offline && first.status === "missing";
  const hasThumb = !missing && first.thumbnailPath !== "";
  const duration = formatDuration(totals.durationMs);
  const size = formatFileSize(totals.fileSize);
  const watchLaterCount = item.members.filter((video) => video.watchLaterAt > 0).length;

  return (
    <ClickableCard
      className={cn(
        "group relative overflow-hidden transition-colors",
        "scroll-mt-28",
        focused && "shadow-[inset_0_0_0_2px_var(--accent)]",
        expanded && "shadow-[inset_0_0_0_2px_var(--accent)]",
      )}
      data-collection-key={item.key}
      data-video-id={first.id}
      label={`合集 ${item.code}，${item.members.length} 集`}
      onClick={(event) => onToggle(item, event.currentTarget.getBoundingClientRect())}
      onContextMenu={(event) => onContextMenu(event, first)}
      padding={0}
    >
      <div className="relative aspect-video w-full bg-[var(--media)]">
        {/* The two edges behind the cover. They carry no content: they only say
            "more than one file" at a glance. */}
        <span aria-hidden="true" className="absolute right-0 top-0 h-[calc(100%-12px)] w-[calc(100%-24px)] rounded-[8px] bg-[#55555F]" />
        <span aria-hidden="true" className="absolute right-[12px] top-[12px] h-[calc(100%-12px)] w-[calc(100%-24px)] rounded-[8px] bg-[#3F3F49]" />
        <div className="absolute bottom-0 left-0 top-[24px] w-[calc(100%-24px)] overflow-hidden rounded-[6px]">
          {hasThumb ? (
            <CoverImage className="block size-full" src={videoCoverURL(first)} variant="landscape" />
          ) : (
            <div className="flex size-full items-center justify-center opacity-60">
              {missing ? (
                <Icon className="size-7 text-[var(--danger)]" name="alert" />
              ) : (
                <Spinner size="lg" shade="subtle" />
              )}
            </div>
          )}
          <span className="absolute left-2 top-2">
            <Badge
              className="border-transparent bg-[var(--accent)] text-white"
              label={`合集 · ${item.members.length} 集`}
            />
          </span>
          {offline ? (
            <span className="absolute bottom-1.5 right-1.5">
              <Badge label="磁盘未接入" variant="error" />
            </span>
          ) : null}
        </div>
        {watchLaterCount > 0 ? (
          <span className="absolute right-2 top-2 z-10">
            <Badge
              className="border-transparent bg-[rgba(42,38,66,0.92)] text-[var(--accent-text)]"
              icon={<Icon className="size-3" name="clock" />}
              label={`${watchLaterCount} 集已加入`}
            />
          </span>
        ) : null}
      </div>

      <div className="px-3 pb-3 pt-2.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <div className="min-w-0 text-[14px] leading-[22px]">
            {/* The work's name is the first episode's display name; the badge
                already says the card is a collection. */}
            <Text color="inherit" maxLines={1} type="inherit">
              {videoDisplayName(first)}
            </Text>
          </div>
        </div>
        <div className="mt-0.5 flex items-center gap-2 text-[11px] leading-4 text-[var(--muted)]">
          <span className="truncate">
            {[`${item.members.length} 集`, duration, size].filter(Boolean).join(" · ")}
          </span>
        </div>
      </div>
    </ClickableCard>
  );
}
