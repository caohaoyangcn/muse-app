import type { DiskOption } from "../utils/diskFilter";
import {
  filterCount,
  type LibraryFilters,
  type ValueOption,
} from "../utils/libraryFilter";
import { Button } from "../ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader } from "../ui/dialog";
import { FilterSections, type FilterSegment } from "../views/library/FilterSections";

/**
 * The desktop app's filter surface. It mirrors the phone's FilterSheet: tags,
 * actors, disks and subtitles, live selection (no draft), and closing never
 * discards a condition. Only the shell differs — a dialog here, a bottom sheet
 * there.
 */
export default function FilterDialog({
  open,
  onClose,
  tags,
  actors,
  disks,
  subtitles,
  filters,
  segments,
  hiddenTags = [],
  onChange,
  onUnhideTag,
  onClearHiddenTags,
  onReset,
}: {
  open: boolean;
  onClose: () => void;
  tags: ValueOption[];
  actors: ValueOption[];
  disks: DiskOption[];
  subtitles?: ValueOption[];
  filters: LibraryFilters;
  segments?: readonly FilterSegment[];
  /** Quick tags hidden from the sidebar; restorable from this dialog. */
  hiddenTags?: string[];
  onChange: (next: LibraryFilters) => void;
  onUnhideTag?: (tag: string) => void;
  onClearHiddenTags?: () => void;
  onReset: () => void;
}) {
  const count = filterCount(filters);
  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()} width={520}>
      <DialogContent>
        <DialogHeader
          title="筛选"
          subtitle={
            count === 0
              ? "同一栏内可多选，不同栏之间取交集。"
              : `已选 ${count} 个条件；同一栏内取并集，不同栏之间取交集。`
          }
        />
        <div className="max-h-[60vh] overflow-y-auto pr-1">
          <FilterSections
            actors={actors}
            disks={disks}
            filters={filters}
            hiddenTags={hiddenTags}
            onChange={onChange}
            onClearHiddenTags={onClearHiddenTags}
            onUnhideTag={onUnhideTag}
            open={open}
            segments={segments}
            subtitles={subtitles}
            tags={tags}
          />
        </div>
        <DialogFooter className="mt-3 border-t border-[var(--border)] pt-3">
          <Button className="mr-auto" disabled={count === 0} onClick={onReset} variant="ghost">
            清空
          </Button>
          <Button onClick={onClose}>取消</Button>
          <Button onClick={onClose} variant="primary">
            应用筛选{count > 0 ? ` · ${count}` : ""}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
