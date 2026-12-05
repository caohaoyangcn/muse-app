# 精彩时刻聚合视图 · Penpot 交互稿落板记录

> 本文件记录这次画布写入的**实际状态**，避免下一个人把"计划画的"当成"已经画的"。
> 画布是规格的唯一来源（`docs/design/ui-change-process.md` §0）。

## 1. 画在哪一页

文件 **`Muse Video · 基线 · 核心`**，页 **`Proposed · 其余屏（2026-11）`**
（与"4 批共 23 块"的浏览类补屏同页——「精彩时刻」就是这个家族的浏览视图）。

## 2. 八块板（已全部落板，坐标可直接对）

| 板名 | x | y | 尺寸 | 元素数 |
|---|---|---|---|---|
| `精彩时刻 · 桌面 1440×900` | 2400 | 6900 | 1440×900 | 108 |
| `精彩时刻 · 桌面 · 大图预览` | 3900 | 6900 | 1440×900 | 43 |
| `精彩时刻 · 桌面 · 空` | 5400 | 6900 | 1440×900 | 33 |
| `精彩时刻 · 桌面 · 无结果` | 2400 | 7900 | 1440×900 | 38 |
| `精彩时刻 · 桌面 · 错误` | 3900 | 7900 | 1440×900 | 35 |
| `精彩时刻 · 移动 390×844` | 5400 | 8900 | 390×844 | 34 |
| `精彩时刻 · 移动 · 无结果` | 5840 | 8900 | 390×844 | 18 |
| `精彩时刻 · 移动 · 全屏预览` | 6280 | 8900 | 390×844 | 12 |

页上现有 `23 + 8 = 31` 块板。**重叠自检返回空数组**（`penpot-access.md` §1 那段代码原样跑）。
新板在既有板下方 156px（既有最低底边 6744），板间留 60px。

## 3. 一个必须记住的坑：`createBoard()` 建在**活动页**

`penpotUtils.getPageByName(PAGE)` 只是**读**那个 Page 对象，它**不会**把该页设为活动页。
`createBoard()` / `appendChild()` 等结构操作作用于 `penpot.currentPage`。所以在
"读 A 页、建板"的脚本里必须先：

```js
await penpot.openPage(page);
if (penpot.currentPage.name !== PAGE) throw new Error("wrong active page");
```

不这么做的后果（本次真实发生）：8 块板被建到了 `新 UI · 收藏库（2026-11）` 上，
而且在正确的页上**永远读不到**它们，看起来像"写入被回滚"。已全部清理，收藏库页现为 0 条残留。

## 4. 工具层硬约束（实测）

- `execute_code` 的超时预算 = 布局等待（30s）+ 保存等待（60s）+ 代码，必须落在 MCP
  工具超时（默认 120s）内。108 个元素的板约 55 秒落盘；一次建 6 块板会撞超时。
  **一次一块板**，每块之间留停顿。
- 超时后插件端执行队列会被占住，期间连 `return { ok: 1 }` 都不响应；要么等它自己结束，
  要么在浏览器里重载 Penpot 页（重载会丢掉未保存的改动）。
- 字体：`penpot.fonts.findByName("Sarasa UI SC")` + `font.applyToText(t, variant)`；
  只有 **400 / 600 / 700**；`t.font = …` 会报 "object is not extensible"。
- `fontSize` / `lineHeight` 都是**字符串**，且 `lineHeight` 是**倍数**（`"1.5"`）。
- `fills` 只接受 `#RRGGBB`，透明度用独立字段 `fillOpacity`；`rgba(...)` 和 8 位 hex 都会被拒。
- 矩形类型是 `"rectangle"`（不是 `"rect"`），文本是 `"text"`。

## 5. 渲染核对（导出 PNG 实测）

### 5.1 曾经全部渲染成"一团黑"——根因与修复

第一次落板后，画布上 8 块板全部显示为**一片纯深灰矩形**（`#141418`），元素在图层树里都在，
计数、填充、字体、字号全部"正常"。导出 PNG 一做像素统计就暴露了：

| 指标 | 坏板 | 修好后（桌面默认） |
|---|---|---|
| PNG 字节数 | 5,854 | 39,732 |
| 采样色数 `distinctColors` | 1 | 347 |
| 亮色像素 `brightPixels` | 0 | 1329 |
| 落在板外的子元素 `outsideBoard` | 108 / 108 | 0 / 108 |

**根因：`shape.x/y` 是页面的绝对坐标，不是相对父板的坐标。** 板建在 (2400, 6900) 等位置，
而子元素写的是板内偏移（0…1440），于是每个子元素都落在板外几千像素处，被板的
`clipContent` 全部裁掉 —— 只剩板自己的底色。之前"核对通过"只核了元素数 / 填充 / 字体，
没核几何关系，所以把坏板当成了好板。

修复就是把每个子元素加回板的偏移（存进去的值正好就是当初想写的偏移量）：

```js
for (const child of b.children) {
  if (child.x >= bx - 1 && child.y >= by - 1) continue; // 已是绝对值
  child.x = bx + child.x;
  child.y = by + child.y;
}
```

### 5.2 新的验收口径（此后每块板都必须过）

1. **几何**：`outsideBoard === 0` —— 每个子元素都完整落在自己板的矩形内。
2. **像素**：单板导出 PNG 后，采样（每 2 像素取一点）满足 `distinctColors > 50` 且
   `brightPixels > 0`。纯色坏板必然是 `distinctColors === 1`、`brightPixels === 0`。
3. 两条都过才算"板画出来了"。只数元素个数**不算**。

几何自检脚本（8 块一起跑，几秒返回）：

```js
const page = penpotUtils.getPageByName("Proposed · 其余屏（2026-11）");
return names.map((n) => {
  const b = page.root.children.find((c) => c.name === n);
  const outside = b.children.filter((k) =>
    k.bounds.x < b.bounds.x - 1 || k.bounds.y < b.bounds.y - 1 ||
    k.bounds.x + k.width > b.bounds.x + b.width + 1 ||
    k.bounds.y + k.height > b.bounds.y + b.height + 1).length;
  return { n, total: b.children.length, outside };
});
```

### 5.3 当前结果（2026-12-05 实测）

几何：8 块板全部 `outside: 0`：

| 板 | 子元素 | 图片填充 | `outside` |
|---|---|---|---|
| `精彩时刻 · 桌面 1440×900` | 108 | 8 | 0 |
| `精彩时刻 · 桌面 · 大图预览` | 43 | 2 | 0 |
| `精彩时刻 · 桌面 · 空` | 33 | 0 | 0 |
| `精彩时刻 · 桌面 · 无结果` | 38 | 0 | 0 |
| `精彩时刻 · 桌面 · 错误` | 35 | 0 | 0 |
| `精彩时刻 · 移动 390×844` | 34 | 2 | 0 |
| `精彩时刻 · 移动 · 无结果` | 18 | 0 | 0 |
| `精彩时刻 · 移动 · 全屏预览` | 12 | 3 | 0 |

空 / 无结果 / 错误三块板没有媒体区，`图片填充 0` 是对的。

### 5.4 第二轮："依然黑屏"

把子元素摆回板内后，文字与结构在画布上可见了（用户截图实测 `distinctColors 2187`、
`maxLum 233`），但用户仍然反馈"黑屏"。量出来的真正原因是另一件事：

> **卡片上半的 16:9 媒体区是纯色 `#111114`，板底是 `#141418`，两者亮度几乎相同。**
> 真机上那块是视频画面／截图，稿里却是空色块，所以整张卡读成一个洞。

修复前实测（`board-d1.png` 的卡片媒体区）：`distinctColors 133`、`meanLum 18.9` —— 基本就是
一个纯色块。

**修法：往媒体区填真实图像。** 插件有 `penpot.uploadMediaData(name, bytes, mime)` 与
`fills = [{ fillImage }]`：

```js
const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
const img = await penpot.uploadMediaData("muse-still-warm.png", bytes, "image/png");
shape.fills = [{ fillImage: img, fillOpacity: 1 }];
```

两个坑：

- **`fillImage` 必须传 `uploadMediaData()` 返回的对象**。手写字面量（`{ id, name, width, height }`）
  会被服务端拒为 `Value not valid … Code: :fills`。
- 占位图不能太大（base64 要内联进 `execute_code`）。192×108、8 级色阶的 PNG 每张只有 2–3KB。

填充后实测：卡片媒体区 `distinctColors 133 → 1495`、`meanLum 18.9 → 109.6`；整板 `meanLum
24.4 → 52.6`、`brightPixels 4,824 → 48,292`、`distinctColors 760 → 4,983`。

八块板逐块导出统计：

| 板 | PNG 字节（前 → 后） | meanLum（后） | distinct（后） |
|---|---|---|---|
| 桌面 1440×900 | 39,732 → 151,179 | 52.6 | 4,983 |
| 桌面 · 大图预览 | 38,182 → 128,359 | 72.1 | 6,235 |
| 桌面 · 空 | 26,850（无媒体区） | 23.2 | 561 |
| 桌面 · 无结果 | 31,064（无媒体区） | 23.6 | 745 |
| 桌面 · 错误 | 27,216（无媒体区） | 23.4 | 590 |
| 移动 390×844 | 17,121 → 53,503 | 64.7 | 2,908 |
| 移动 · 无结果 | 13,218（无媒体区） | 24.6 | 410 |
| 移动 · 全屏预览 | 8,267 → 63,792 | 109.7 | 3,979 |

空 / 无结果 / 错误三块板本来就是"没有内容"的状态，它们仍然是暗的（`meanLum ≈ 23`）——这是对的，
不该为了"不黑"而假装有内容。

占位图是自己生成的失焦色块（非真实素材），所以 PNG 只有几十到一百多 KB——这是矢量的正常结果。

> 截图不入库：`docs/design/screenshots/` 已 gitignore，这些 PNG 只在本地比对。

## 6. 评审

- 日期：待定
- 结论：**未评审**（板已齐，但按 `ui-change-process.md` §2 的清单还没逐条过）
- 待办：按 §2 清单评审（信息层级 / 状态完整 / 两端口径 / 文案 / 组件复用 / 可达性 /
  token 一致 / 已知问题）→ 结论写回这里与 `README.md`
