import type { ComponentProps } from "react";
import type { ViewMode } from "../types";
import { groupVideos } from "../utils/collections";
import type { RecentPlayedGroup } from "../utils/recent";
import VideoGrid from "./VideoGrid";
import VideoList from "./VideoList";

type VideoItemProps = Omit<ComponentProps<typeof VideoGrid>, "items">;

/**
 * The 最近播放 history, split into age groups. Each group renders the same
 * grid/list the library uses, so opening, playing, selecting, dragging and the
 * context menu behave identically; only the data set differs. Empty groups are
 * dropped by groupRecentlyPlayed, so a heading is never shown with zero rows.
 *
 * Groups are folded into cards the same way the library folds them: an episode
 * set watched together stays one collection inside its age group.
 */
export default function RecentlyPlayedView({
  groups,
  view,
  memoryKey,
  ...itemProps
}: { groups: RecentPlayedGroup[]; view: ViewMode; memoryKey: string } & VideoItemProps) {
  return (
    <div className="flex flex-col gap-6 pb-2">
      {groups.map((group) => (
        <section key={group.key} aria-labelledby={`recent-group-${group.key}`}>
          <div className="mb-2 flex items-baseline gap-2 border-b border-[var(--border)] pb-1.5">
            <h3
              id={`recent-group-${group.key}`}
              className="m-0 text-sm font-semibold tracking-[0.1px] text-[var(--text)]"
            >
              {group.label}
            </h3>
            <span className="text-xs text-[var(--muted)]">{group.videos.length} 个视频</span>
          </div>
          {view === "grid" ? (
            <VideoGrid
              {...itemProps}
              items={groupVideos(group.videos)}
              memoryKey={`${memoryKey}:${group.key}`}
            />
          ) : (
            <VideoList
              {...itemProps}
              items={groupVideos(group.videos)}
              showLastPlayed
              memoryKey={`${memoryKey}:${group.key}`}
            />
          )}
        </section>
      ))}
    </div>
  );
}
