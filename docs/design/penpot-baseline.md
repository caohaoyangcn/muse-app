# Penpot 基线与导图规则

> 文件、页与板索引、凭证、连接排障见 [`penpot-access.md`](penpot-access.md)。本文只管两件事：
> 基线是什么，以及怎么把实现导进画布。

基线是**当前实现的镜像**：结构、间距、颜色都取自浏览器实测值，由
`frontend/scripts/dump-design-dom.mjs` 从真实组件生成。它只由代码重导，不手改。

**分工**：基线屏是实现的派生物；新 UI 的规格以画布上的变更稿为准，**Penpot 是规格的唯一来源**，
仓库里不存设计稿，也不存截图。

历史文件 `Muse Video`（`Muse Video · 设计基元` / `Components / 从截图临摹` /
`Screens / HiFi（DOM 实测）` 25 屏）是下面第 1 节那轮尝试的产物，**已停用**：不再重导、不再手改。
需要查历史时可以去翻，但不要拿它当规格——现在改稿的地方是 `penpot-access.md` §1 列的那两页。

## 1. 为什么是"镜像"，不是"可编辑的布局"

这条是踩出来的，别重走。

- 绝对定位能把"看"做到 97%（01 屏与真实截图逐像素比，平均通道差 3.03/255），代价是**失去布局关系**：
  改一个容器尺寸邻居不重排；没法回答"窄屏怎么办"；内容变长会压住邻居，而不是把下面的推下去；
  25 屏约 2800 个裸对象，组件完全没用上。
- 试过把 DOM 的 flex/grid 翻译成真布局（auto-layout）：补上结构节点后 01 屏 164 → 291 个节点、
  25 屏约 4800；卡片被 `fill` 拉成 1205 宽、宽度又不回退，手工 resize 后整页偏移、顶栏侧栏跑到画外。
  **每修一处换一处错。**
- 根因不是某行代码：CSS 的布局语义（块级默认撑满、`flex:1`、`min-width`、百分比宽度、grid 的列与行高
  由内容决定）在设计工具的 flex 模型里没有一一对应，每一条都要单独翻译，翻错了只能靠几何自检发现。
  继续做等于写一个独立的"CSS → 设计工具"映射引擎——那是独立工程，不是收尾项。
- 结论：**保真解决"看"，可编辑解决"改"**。目标是改版，所以不做翻译：新 UI 直接在画布上按真实布局画，
  评审通过后再实现。
- 三条明确不再做：不再给实现"拍一张可编辑的照片"；不再把截图当设计交付（截图只能当参照）；
  不再靠读 JSX 或看截图猜布局——要看就量 `getBoundingClientRect` 与 `getComputedStyle`。

## 2. 刷新流程（改完 UI 必须重导）

源码是唯一真相，画布是派生物。三步：

```bash
# 1. 起预览（真组件 + mock 传输层，两端同一份源码）
npm --prefix frontend run dev:design

# 2. 把每屏的几何与样式抓成 JSON
PLAYWRIGHT_MODULE=/path/to/playwright node frontend/scripts/dump-design-dom.mjs

# 3. 用 Penpot MCP 把 .design-dom/*.json 写成 board（规则见第 3 节）
```

`.design-dom/` 是中间产物，已在 `.gitignore` 里，不要提交。抓哪几屏、每屏怎么进入它的状态
（右键菜单、多选、四态……）写在 `frontend/scripts/capture-design.mjs` 里，重导时照抄它的交互步骤。

## 3. 写进 Penpot 时的八条硬规则

这些是踩过坑得出的，改导入逻辑时逐条核对：

1. **坐标是页面绝对坐标**。`shape.x/y` 不是相对父级的；先算好 `board.x + node.x`，
   否则子元素全落在画框外、导出是空白。
2. **父容器有 flex 就会覆盖坐标**。往带 flex 的容器里放画框，必须先
   `layoutChild.absolute = true`，**再**写 `x/y`；顺序反了会被布局到 (0,0)。
3. **`resize()` 不接受 0**。高度未知时给 1，或改用 `horizontalSizing: 'fill'`。
4. **背景 alpha 不能丢**。`rgba(124,92,255,.12)` 要写成 `{ fillColor, fillOpacity: .12 }`，
   直接取 RGB 会让侧栏选中态变成整块实心紫。
5. **图标导成矢量，不要用字符代替**。`penpot.createShapeFromSvg(svg.outerHTML)`，
   之后把 path 的 `fills` 清空、只保留 stroke（lucide 是描边图标）。
6. **文本框宽度按实测值给，单行文本按字符估算兜底**。若设计工具与运行时的字体不同，
   按实测宽度会换行（「保存」会竖排）。宽度取 `max(实测宽, 按字符估算宽) + 4`，
   CJK 按 `fs × 1.02`、拉丁按 `fs × 0.54` 估；或者干脆把字体随包分发，两边同字。
7. **长文本要在抓取时截断**。CSS 的 `text-overflow: ellipsis` 在设计工具里没有等价能力，
   直接把完整字符串导进去只会折行或溢出。`dump-design-dom.mjs` 会按浏览器实测的
   `clientWidth` 二分裁剪并补 `…`，导入后位置和长度都与实现一致。
8. **封面要按 `object-fit` 语义裁剪**。`CoverImage` 的 `portrait` 只露右半、`landscape`
   等比填充。导入时用一个固定尺寸的裁剪容器包住海报：竖框按高度缩放并右对齐，横框按
   `max(宽比, 高比)` 缩放并居中，否则海报里的文字会跑到卡片中间。

## 4. 最容易复发的三个坑

1. **预览 mock 与真实契约脱节**。`frontend/src/design/mock/client.ts` 曾漏了 `listVideoHighlights`，
   详情页整块报 `is not a function`，而这个错误状态被一起抓进了设计稿。新增 mock 方法时对照
   `frontend/src/services/client.ts` 逐项补。
2. **字体取不到就静默回退**。预览配置是 `publicDir: false`，字体放在 `public/` 请求到的是
   `index.html`，截图与基线于是全是回退字形。字体走 `src/assets/` 的 Vite 资源管线，
   抓图与抓 DOM 都等 `document.fonts.ready`。
3. **截图与基线落后于代码**。照旧图导进画布，画布自然就是旧 UI。改完 UI 必须重拍 + 重导，
   否则"稿 = 实现"立刻失效（流程见 [`ui-change-process.md`](ui-change-process.md) §4）。

## 5. 连接与并发

插件绑定在**一个浏览器标签页**上：两台机器同时连会互相抢占，切换前先关掉一边；浏览器会把后台
标签页挂起，写入时 Penpot 必须在前台。错误分类与处理见 [`penpot-access.md`](penpot-access.md) §3。
