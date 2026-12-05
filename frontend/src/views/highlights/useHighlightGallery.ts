import { useMemo } from "react";

import { useLiveQuery } from "../../hooks/useLiveQuery";
import { client } from "../../services/client";
import type { HighlightItem, Video } from "../../types";
import { highlightLabel, isHighlightRange } from "../../utils/highlightTime";
import {
  withSelectedActors,
  withSelectedTags,
  type LibraryFilters,
  type ValueOption,
} from "../../utils/libraryFilter";
import { videoDisplayName } from "../../utils/videoName";

export type HighlightKindFilter = "all" | "range" | "moment";

const NO_ITEMS: HighlightItem[] = [];
const collator = new Intl.Collator("zh-CN", { numeric: true, sensitivity: "base" });

/**
 * 统计每个值覆盖了多少条精彩时刻（同一条影片只算一次），按条数降序、名称升序排列。
 *
 * 与收藏库筛选不同：这里统计的是「精彩时刻条数」而非「影片部数」，所以筛出某位
 * 演员时看到的数字就是点选后真正能刷到的片段/截图数量。
 */
function collectOptionCounts(
  items: readonly HighlightItem[],
  valuesOf: (item: HighlightItem) => readonly string[] | undefined,
): ValueOption[] {
  const counts = new Map<string, number>();
  for (const item of items) {
    for (const name of new Set(valuesOf(item) ?? [])) {
      if (!name) continue;
      counts.set(name, (counts.get(name) ?? 0) + 1);
    }
  }
  return [...counts.entries()]
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count || collator.compare(a.name, b.name));
}

export function collectHighlightActorOptions(items: readonly HighlightItem[]): ValueOption[] {
  return collectOptionCounts(items, (item) => item.video.actors);
}

export function collectHighlightTagOptions(items: readonly HighlightItem[]): ValueOption[] {
  return collectOptionCounts(items, (item) => item.video.tags);
}

function matchesKeyword(item: HighlightItem, needle: string): boolean {
  const v = item.video;
  const haystacks = [
    videoDisplayName(v),
    v.javCode,
    v.fileName,
    v.title,
    v.javTitle,
    v.javTitleZh,
    highlightLabel(item.highlight),
    ...(v.actors ?? []),
    ...(v.tags ?? []),
  ];
  return haystacks.some((text) => text && text.toLowerCase().includes(needle));
}

/**
 * 按类型（全部 / 片段 / 截图）、演员、标签与关键字收窄精彩时刻列表。
 *
 * 演员与标签各自内部取并集，两者之间取交集，与收藏库 `filterVideos` 语义一致。
 */
export function filterHighlightItems(
  items: readonly HighlightItem[],
  options: {
    filters: LibraryFilters;
    kind: HighlightKindFilter;
    keyword: string;
  },
): HighlightItem[] {
  const { filters, kind, keyword } = options;
  const needle = keyword.trim().toLowerCase();
  const actorSet = new Set(filters.actors);
  const tagSet = new Set(filters.tags);

  return items.filter((item) => {
    if (kind === "range" && !isHighlightRange(item.highlight)) return false;
    if (kind === "moment" && isHighlightRange(item.highlight)) return false;
    if (actorSet.size > 0 && !item.video.actors?.some((a) => actorSet.has(a))) return false;
    if (tagSet.size > 0 && !item.video.tags?.some((t) => tagSet.has(t))) return false;
    if (needle !== "" && !matchesKeyword(item, needle)) return false;
    return true;
  });
}

/** 正片当前是否不可播放，用于徽章文案与禁用「打开正片」按钮。 */
export function videoUnavailableReason(video: Video): string | undefined {
  if (video.volumeOffline) return "磁盘未接入";
  if (video.sourceId > 0 && video.sourceOffline) return "网盘离线";
  if (video.status === "missing") return "文件缺失";
  return undefined;
}

/**
 * 全库「精彩时刻」聚合视图的共享视图模型（桌面侧栏与移动端抽屉共用）。
 */
export function useHighlightGallery({
  filters,
  kind,
  keyword,
}: {
  filters: LibraryFilters;
  kind: HighlightKindFilter;
  keyword: string;
}) {
  const { data, loading, error, reload } = useLiveQuery(
    () => client.listHighlights(),
    "highlights:all",
    { keepPreviousData: true },
  );

  const items = data ?? NO_ITEMS;

  const actorOptions = useMemo(
    () => withSelectedActors(collectHighlightActorOptions(items), filters.actors),
    [items, filters.actors],
  );
  const tagOptions = useMemo(
    () => withSelectedTags(collectHighlightTagOptions(items), filters.tags),
    [items, filters.tags],
  );

  const counts = useMemo(() => {
    let ranges = 0;
    let moments = 0;
    for (const item of items) {
      if (isHighlightRange(item.highlight)) ranges++;
      else moments++;
    }
    return { total: items.length, ranges, moments };
  }, [items]);

  const filtered = useMemo(
    () => filterHighlightItems(items, { filters, kind, keyword }),
    [items, filters, kind, keyword],
  );

  return {
    items,
    filtered,
    counts,
    actorOptions,
    tagOptions,
    loading,
    error,
    reload,
  };
}
