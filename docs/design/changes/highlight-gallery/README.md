# 精彩时刻聚合视图（侧栏 + 移动端抽屉）

> 状态：**实现已落地（2026-12-05）；Penpot 交互稿 8 块板已画齐**（桌面默认 / 大图预览 /
> 空 / 无结果 / 错误，移动默认 / 无结果 / 全屏预览），全部落在
> `Proposed · 其余屏（2026-11）`，坐标与实测见 [`penpot-boards.md`](penpot-boards.md)。
> **评审尚未进行**——按 `ui-change-process.md` §2 的清单还没逐条过，因此本文的状态清单
> 仍是"待评审的提案"，不是"已通过的规格"。

## 1. 目标

精彩时刻（截图 + 1–20 秒循环 MP4）此前只能进入单部影片详情页查看，资产利用率低。
本次把全库已生成的精彩时刻汇总为一个可筛选的浏览视图，并在侧栏（桌面）与抽屉（移动端）
提供入口；看到心仪的片段可以**一键打开正片**，也可以跳进该影片详情。

## 2. 受影响的路由 / 视图

| 端 | 入口 | 视图 |
|---|---|---|
| 桌面 | 侧栏「浏览」区第二项「精彩时刻」（`ViewFilter.kind === "highlights"`） | `components/HighlightsGalleryView.tsx` |
| 移动 | 抽屉「浏览」区第二项「精彩时刻」（路由 `/highlights`） | `mobile/components/HighlightsGalleryView.tsx` |
| 两端共享 | — | `views/highlights/useHighlightGallery.ts`（取数 + 筛选 + 选项计数） |

数据源：门面新增 `ListHighlights()`（`GET /api/highlights`），返回全库**有效收藏**中
`ready` 的条目，按完成时间倒序，每条带所属影片读模型（`HighlightItem`）。

## 3. 状态清单

| 状态 | 桌面 | 移动 | 说明 |
|---|---|---|---|
| 默认（有内容） | 卡片网格（`minmax(280px, 1fr)`，1440 下 4 列）+ 分页 | 单列流 20 条/页，`sm` 起双列、`lg` 三列 | 片段自动循环播放（`LoopingClip` 仅在视口内播放），截图是 `<img>` |
| 空（全库没有精彩时刻） | EmptyState「还没有精彩时刻」+ 指路文案 | 同 | 指向详情页「新增精彩时刻」 |
| 筛选无结果 | EmptyState「没有匹配的精彩时刻」+「清除筛选与搜索」 | 同 + 「清除筛选」 | 与空库区分 |
| 读取失败 | EmptyState + 重试 | 同 | |
| 加载中（首次） | 居中 Spinner | 同 | 已有数据时静默刷新，不闪空页 |
| 大图 / 播放预览 | Dialog（最大 1040 宽，片段循环、截图等比） | 全屏 Dialog（底部条：详情 / 打开正片） | |
| 正片不可播放 | 卡片左上角错误/Warning 徽标，「打开正片」禁用并写明原因 | 同 | 磁盘未接入 / 网盘离线 / 文件缺失 |
| 超长内容 | 片名与「时刻/时间段 · 演员」各单行截断，`title` 给全文 | 同 | |

待补板（画布）：无——8 块板已全部落在 `Proposed · 其余屏（2026-11）`，
板名与坐标见 [`penpot-boards.md`](penpot-boards.md) §2。

## 4. 与现状的差异

1. 侧栏 / 抽屉各多一个入口（「浏览」区，位于「全部收藏」之后、「最近播放」之前/「演员」之前）。
2. 新增「类型」分段（全部 / 片段 / 截图），各段带条数。
3. 筛选面板复用了收藏库的 `FilterSections` / `FilterChips`，但只开放**演员**与**标签**
   两段（精彩时刻不按硬盘归属浏览），因此给两者加了可选的 `segments` 参数。
4. 移动端顶部搜索框扩展为两个标签共用：在「精彩时刻」下按片名/番号/演员/时刻文案搜索。

## 5. 代价与取舍

- **筛选在前端做**：接口一次返回全库已生成条目；条数上限受用户逐条新增控制（每片 20 秒
  上限），比按演员/标签再开后端过滤更简单，且两端筛选逻辑只写一份。
- **只展示 `ready`**：失败与排队条目仍只在详情页出现；聚合视图是"看成品"的地方，
  混入不可播放的占位会让躺刷体验变差。
- **回收站中的影片不出现**：精彩时刻文件随影片保留，恢复后自动回到列表。
- **两端的预览交互不同**：桌面是居中 Dialog（便于继续看同屏其它卡片），移动端是全屏
  （单手持机时全屏才是正确的一步）。

## 6. 待决问题

1. 是否需要「按影片分组」视图（同一部片的多个时刻横排）？当前是纯时间倒序平铺。
2. 是否要在聚合视图里直接新增/删除精彩时刻（现在只有详情页有写入口）？
3. ~~演员/标签分段的顺序与收藏库一致（演员在前），落入画布时需确认。~~ 已在画布上按「演员在前」画定（见 `penpot-boards.md` §2）。

## 7. 画布与渲染核对

**画布**：8 块板已全部落在 `Proposed · 其余屏（2026-11）`，坐标、元素数与
「`createBoard()` 建在活动页」这个坑写在 [`penpot-boards.md`](penpot-boards.md)。
页上 `23 + 8 = 31` 块板，重叠自检返回空数组。

> 2026-12-05 修正：这批板第一次落成时**全部渲染成一片纯色矩形**——子元素写的是板内偏移，
> 而 `shape.x/y` 是页面绝对坐标，于是全被 `clipContent` 裁掉。已按 `penpot-boards.md` §5.1
> 修正，8 块板几何 `outsideBoard === 0`。此前"核对通过"的结论作废。
>
> 2026-12-05 二次修正：位置回正后屏幕仍然"黑"，因为卡片媒体区是 `#111114`、板底 `#141418`，
> 两者几乎同色。已用 `uploadMediaData` + `fillImage` 给媒体区填上画面占位，
> 带内容的 4 块板 `image fills` 分别为 8 / 2 / 2 / 3，空与无结果三块板本就没有媒体区。
> 验收口径见 `penpot-boards.md` §5.2–5.4。

**设计预览**：`npm run dev:design` + 真实 Chrome（桌面 1440×900 / 移动 390×844）：

| 检查 | 结果 |
|---|---|
| 侧栏 / 抽屉入口 | 都有，位置在「全部收藏」之后 |
| 默认渲染 | 4 张卡片、4 个角落徽标（循环 N 秒 / 截图）、4 个「打开正片」 |
| 类型分段 | 「截图」把 4 条筛到 3 条 |
| 关键字搜索 | `AURA` 筛到 1 条 |
| 预览弹窗 | 打开正常，含「查看详情」与「打开正片」 |
| 筛选面板 | 只有「演员」「标签」两段，无「硬盘」 |
| 裂图 | 无 |

> 一个不明显的坑：Astryx `ClickableCard` 在卡片 div 里放的是一个 **1×1 的隐藏按钮**，
> 圆心落在圆角外侧；自动化点那个按钮会被外层 grid 拦住。拍图/脚本要点击卡片本体
> （`.astryx-clickable-card`），不要点它的可访问名按钮。

## 8. 实现记录（2026-12-05）

- 后端：`video.VideoRepository.ListReadyHighlights`（JOIN videos 过滤 `deleted_at`、跳过
  `media_path` 为空的行）、`video.Service.ListReadyHighlights`、`api.Library.ListHighlights`
  （按需只读持有精彩时刻的那几部影片并附加读模型，不扫全库）、`app.go` Wails 方法、
  `GET /api/highlights` 路由（默认受 `withLANAuth` 保护，`auth_test.go` 已把该路径加入拒绝清单）。
- 前端：`client.listHighlights`（Wails + HTTP 两个 adapter）、`useHighlightGallery`
  （筛选 + 计数，带 Vitest 用例）、两个 `HighlightsGalleryView`、侧栏与抽屉入口、
  路由 `/highlights`、`views/manifest.json` 新条目；`FilterSections` / `FilterSheet` /
  `FilterDialog` 增加可选的 `segments`，聚合视图只开放演员与标签两段。
- 顺带修正：MP4 之前留下的 `.gif` 片段在三处播放位都按 `<img>` 展示（`isHighlightVideo`），
  避免 `<video>` 拿到 GIF 字节后黑屏；`highlightTime.test.ts` 钉住该规则。
- 校验：`go test ./...`、`go test -tags integration ./backend/server`、`golangci-lint run ./...`、
  `npm run lint`、`npm test`（158 条全绿）、`npm run build:all`（重建 `backend/server/webui/`）。
- 设计预览：mock 数据新增一条 `.gif` 命名的循环片段（预览服务器现在也响应 `/highlights/*`），
  `capture-design.mjs` 增加 `27-highlights` 与 `28-mobile-highlights` 两张截图的步骤。
