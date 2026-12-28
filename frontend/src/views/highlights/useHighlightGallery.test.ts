import { describe, expect, it } from "vitest";

import { makeHighlightItem, makeVideo } from "../../test/fixtures";
import { NO_FILTERS } from "../../utils/libraryFilter";
import {
  collectHighlightActorOptions,
  collectHighlightTagOptions,
  filterHighlightItems,
  videoUnavailableReason,
} from "./useHighlightGallery";

describe("collectHighlightActorOptions / collectHighlightTagOptions", () => {
  it("按精彩时刻条数统计演员与标签并降序排列", () => {
    const items = [
      makeHighlightItem({ id: 1 }, { id: 1, actors: ["演员甲", "演员乙"], tags: ["剧情", "单体作品"] }),
      makeHighlightItem({ id: 2 }, { id: 1, actors: ["演员甲", "演员甲"], tags: ["单体作品"] }),
      makeHighlightItem({ id: 3 }, { id: 2, actors: ["演员丙"], tags: ["单体作品", "美少女"] }),
    ];

    expect(collectHighlightActorOptions(items)).toEqual([
      { name: "演员甲", count: 2 },
      { name: "演员丙", count: 1 },
      { name: "演员乙", count: 1 },
    ]);
    expect(collectHighlightTagOptions(items)).toEqual([
      { name: "单体作品", count: 3 },
      { name: "剧情", count: 1 },
      { name: "美少女", count: 1 },
    ]);
  });
});

describe("filterHighlightItems", () => {
  const clipA = makeHighlightItem(
    { id: 1, kind: "range", startMs: 10_000, endMs: 18_000, mediaPath: "highlights/h-1-1-1.mp4" },
    { id: 1, javCode: "SSIS-001", javTitleZh: "温柔姐姐", actors: ["演员甲"], tags: ["单体作品", "剧情"] },
  );
  const shotA = makeHighlightItem(
    { id: 2, kind: "moment", startMs: 65_000, endMs: 0, mediaPath: "highlights/h-1-2-2.jpg" },
    { id: 1, javCode: "SSIS-001", javTitleZh: "温柔姐姐", actors: ["演员甲"], tags: ["单体作品", "剧情"] },
  );
  const clipB = makeHighlightItem(
    { id: 3, kind: "range", startMs: 30_000, endMs: 40_000, mediaPath: "highlights/h-2-3-3.mp4" },
    { id: 2, javCode: "IPX-999", javTitleZh: "海边假日", actors: ["演员乙"], tags: ["外景"] },
  );
  const all = [clipA, shotA, clipB];

  it("按类型筛选全部 / 片段 / 截图", () => {
    expect(filterHighlightItems(all, { filters: NO_FILTERS, kind: "all", keyword: "" })).toHaveLength(3);
    expect(
      filterHighlightItems(all, { filters: NO_FILTERS, kind: "range", keyword: "" }).map((x) => x.highlight.id),
    ).toEqual([1, 3]);
    expect(
      filterHighlightItems(all, { filters: NO_FILTERS, kind: "moment", keyword: "" }).map((x) => x.highlight.id),
    ).toEqual([2]);
  });

  it("演员内部取并集，与标签之间取交集", () => {
    const res = filterHighlightItems(all, {
      filters: { actors: ["演员甲", "演员乙"], tags: ["外景"], disks: [], subtitles: [] },
      kind: "all",
      keyword: "",
    });
    expect(res.map((x) => x.highlight.id)).toEqual([3]);
  });

  it("按关键字匹配番号、译名或演员", () => {
    expect(
      filterHighlightItems(all, { filters: NO_FILTERS, kind: "all", keyword: "ipx" }).map((x) => x.highlight.id),
    ).toEqual([3]);
    expect(
      filterHighlightItems(all, { filters: NO_FILTERS, kind: "all", keyword: "演员甲" }).map((x) => x.highlight.id),
    ).toEqual([1, 2]);
  });
});

describe("videoUnavailableReason", () => {
  it("按离线磁盘、网盘离线、文件缺失顺序给出原因", () => {
    expect(videoUnavailableReason(makeVideo({ volumeOffline: true, status: "missing" }))).toBe("磁盘未接入");
    expect(videoUnavailableReason(makeVideo({ sourceId: 1, sourceOffline: true }))).toBe("网盘离线");
    expect(videoUnavailableReason(makeVideo({ status: "missing" }))).toBe("文件缺失");
    expect(videoUnavailableReason(makeVideo())).toBeUndefined();
  });
});
