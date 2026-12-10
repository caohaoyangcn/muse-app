# 接上 Penpot 画布（每个会话先读这一页）

> 设计稿只在 Penpot 云端，不在仓库里。任何"要改界面"的任务，先按这一页把画布连上、
> 确认自己连的是**同一份稿、同一个页**，再动手画。
>
> 相关文档：[`ui-change-process.md`](ui-change-process.md)（流程与例外）、
> [`penpot-baseline.md`](penpot-baseline.md)（基线是什么、刷新三步、导入硬规则）。

## 1. 这份稿在哪

| | 值 |
|---|---|
| 文件 | **`Muse Video · 基线 · 核心`** |
| file-id | `e7ca6b81-c0d3-8029-8009-022825477e5f` |
| team-id | `7d3e61e0-34c6-81f6-8009-00b95ee1cb1e` |
| 直接打开 | `https://design.penpot.app/?screen=workspace&team-id=<team-id>&file-id=<file-id>` |
| 账号 | 维护者本人的 Penpot 账号（草稿是私有的；别人看不到，需要被邀请进团队项目） |

**页与板（改稿前先对一遍，新加板要回写这张表）**

| 页 | 用途 | 板 |
|---|---|---|
| `新 UI · 收藏库（2026-11）` | 收藏库基线、设计基元 + 同屏提案 | `01 · 收藏库 · 桌面 1440×900`、`03 · 收藏库 · 移动 390×844`、`00 · Design tokens`（`02 · （已移除：不再支持多选）` 已隐藏，别删，用来对照历史）；合集卡提案 9 块（x 0–2960 / y 1900–4800，见 [`changes/collection-cards/README.md`](changes/collection-cards/README.md)）：`合集 · 00 · 卡片对照`、`合集 · 01 · 桌面 · 默认（叠层卡）`、`合集 · 02 · 桌面 · 展开（浮层）`、`合集 · 03 · 桌面 · 展开 · 12 段（长内容）`、`合集 · 04 · 桌面 · 展开 · 分段状态`、`合集 · 05 · 移动 · 默认（叠层卡）`、`合集 · 06 · 移动 · 展开（底部面板）`、`合集 · 07 · 桌面 · 展开 · 裸番号与同段多拷贝`、`合集 · 08 · 筛选命中（合集 vs 单集）`；抽一部提案 4 块（x 0–2260 / y 4880–6060，见 [`changes/random-pick/README.md`](changes/random-pick/README.md)）：`抽一部 · 01 · 桌面 1440×900`、`抽一部 · 02 · 工具栏（1100 窗口）`、`抽一部 · 03 · 空池禁用态`、`抽一部 · 04 · 移动 390×844`；**无限滚动提案 8 块**（2026-12-10，已实现；基线截图与 `.design-dom` 已重导，Penpot 基线导入待 MCP 连接，x 0–3430 / y 6200–8892，见 Obsidian `work/muse-app/2026/12/W50/infinite-scroll.md`）：`无限滚动 · 00 · 交互说明与范围`（0,8160）、`无限滚动 · 01 · 桌面 · 网格（滚动中）`（0,6200）、`无限滚动 · 02 · 桌面 · 网格（已到底）`（1520,6200）、`无限滚动 · 03 · 桌面 · 列表（滚动中）`（0,7180）、`无限滚动 · 04 · 桌面 · 加载失败`（1520,7180）、`无限滚动 · 05 · 移动 · 网格（滚动中）`（3040,6200）、`无限滚动 · 06 · 移动 · 网格（已到底）`（3040,7124）、`无限滚动 · 07 · 移动 · 列表（滚动中）`（3040,8048） |
| `Proposed · 任务视图（2026-11-28）` | 任务视图提议稿 + 局部规格 | `任务 · 汇总 + 队列（1440×900）`、`任务 · 空闲态（1440×900）`、`查重页 · 顶部状态行`、`演员页 · 顶部状态行`、`收藏库 · 侧栏（精简后）`、`收藏库 · 列表视图`、`04 · 状态屏（空 / 加载 / 无结果 / 错误）`、`详情 · 工作区标签条` |
| `新 UI · 详情页（2026-11）` | 影片详情页交互稿（桌面 1440 / 桌面 1100 / 移动 / 状态） | `详情 · 桌面 1440×900`、`详情 · 桌面 · 未刮削 1440×900`、`详情 · 状态屏（加载 / 加载失败 / 文件缺失 / 磁盘未接入）`、`详情 · 右栏规格（刮削状态 4 态 + 更多信息展开）`、`详情 · 移动 390×844`、`详情 · 移动 · 状态（加载中 / 加载失败 / 未刮削）`、`详情 · 超长内容（长标题 / 多演员 / 多标签 / 长路径）`、`详情 · 1100·B · 默认 / 未刮削 / 续屏 / 超长内容`（1100×720 档位，方案 B 已定）、`详情 · ⋯ 菜单（编辑 / 定位 / 复制番号 / 复制路径 / 移入回收站）`；`1100 档 · 方案 A / B / C` 是选型时的示意图，已标注「已否决 / 已选」并**隐藏** |
| `Proposed · 其余屏（2026-11）` | 补齐全站缺失屏（4 批共 23 块，已画齐） | 收藏库家族 4：`收藏库 · 桌面 1100×720`、`收藏库 · 筛选面板（1100×720）`、`收藏库 · 卡片右键菜单`、`编辑信息 · 弹窗`；设置 10：`设置 · 新手引导 / 服务器 / 目录监控 / 回收站 / 网盘 / 网络代理 / JavBus / FC2CMADB / 片名翻译 / 浏览器扩展`；浏览类 4：`查重 · 同番号 / 内容重复`、`最近播放（1440×900）`、`演员 · 索引（1440×900）`、`归档与回收站（1440×900）`；移动与浮层 5：`移动 · 抽屉导航（390×844）`、`移动 · 演员（390×844）`、`移动 · 回收站（390×844）`、`添加视频 · 对话框（920×620）`、`引导浮层（1100×720）`；**精彩时刻 8 块**（2026-12，x 2400–6280 / y 6900–8900，见 [`changes/highlight-gallery/penpot-boards.md`](changes/highlight-gallery/penpot-boards.md)）：`精彩时刻 · 桌面 1440×900`、`精彩时刻 · 桌面 · 大图预览`、`精彩时刻 · 桌面 · 空`、`精彩时刻 · 桌面 · 无结果`、`精彩时刻 · 桌面 · 错误`、`精彩时刻 · 移动 390×844`、`精彩时刻 · 移动 · 无结果`、`精彩时刻 · 移动 · 全屏预览` |

> 无限滚动同批同步（2026-12-10，实现已落地）：`Proposed · 任务视图` 的 `任务 · 汇总 + 队列`；`Proposed · 其余屏` 的 `收藏库 · 桌面 1100×720`、`收藏库 · 筛选面板`、`查重 · 同番号 / 内容重复`、`最近播放`、`演员 · 索引`、`归档与回收站`、`移动 · 演员`、`移动 · 回收站`、`精彩时刻 · 桌面 1440×900`、`精彩时刻 · 移动 390×844`，以及 `引导浮层` 内嵌收藏库的底栏。分页条均已替换为加载 / 已到底状态条或内联结束态，回顶按钮与卡片错开。
>
> 收藏库基线板（`01 · 收藏库`、`03 · 收藏库`、抽一部、合集系列）在 Penpot 画布上仍保留旧分页；本次已用 `dump-design-dom.mjs` 重导 24 屏 DOM（`.design-dom/`，截图在 `docs/design/screenshots/`），画布导入需等 Penpot MCP 重新连接后执行，不手改。

> 页坐标约定：板之间留 ≥40px，**每块板必须显式写 `x/y`**——Penpot 新建板默认落在 (0,0)，
> 一批建板不写坐标就会全叠在原点（**已经发生过三次**：两次是忘了写，一次是内联 helper 漏了
> `b.x = o.x` 两行，两块板双双落在 (0,0) 压住收藏库板）。摆位表见
> [`changes/task-view-proposal/README.md`](changes/task-view-proposal/README.md) 与
> [`changes/detail-page/README.md`](changes/detail-page/README.md)。
>
> **每批画完必须跑一次重叠自检**（不要靠肉眼看缩略图）：
>
> ```js
> const boards = penpotUtils.getPageByName(PAGE).root.children.filter((c) => c.type === "board");
> const hits = [];
> for (let i = 0; i < boards.length; i++)
>   for (let j = i + 1; j < boards.length; j++) {
>     const a = boards[i], b = boards[j];
>     const ox = Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x);
>     const oy = Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y);
>     if (ox > 0 && oy > 0) hits.push(`${a.name} × ${b.name} (${Math.round(ox)}×${Math.round(oy)})`);
>   }
> return hits; // 必须是空数组
> ```
>
> 同时把每块板的 `x/y` 列表贴进对应 `changes/<slug>/README.md` 的板清单，评审时能直接对坐标。

## 2. 60 秒健康检查（动手前必做）

1. **浏览器里打开文件页**（不是 dashboard）：插件只在文件页激活，标签页要留在前台。
2. Penpot 内 `主菜单 → MCP 服务器` 显示 **已连接**；显示「连接」就点一下。
3. 调一次 `mcp__penpot__execute_code`（读一次页面名即可）：

   ```js
   return { file: penpot.currentFile.name, pages: penpotUtils.getPages() };
   ```

   返回里包含上表两个页名、`file` 是 `Muse Video · 基线 · 核心`，才算连对了。**别只看"调用成功"**——
   服务端对任何 token 的 `initialize` 都回 200，只有 `execute_code` 会暴露不匹配。
4. 画完/改完用 `mcp__penpot__export_shape` **单板导出**看图；整页导出在远程模式下不可用。

## 3. 连不上的两类错误，处理方式完全不同

| 报错 | 含义 | 处理 |
|---|---|---|
| `No Penpot instance connected for user token` | 凭证与实际插件实例不匹配：key 换过 / 抄错 / 插件没连 | 见 §4 的凭证规则；然后在浏览器里 `主菜单 → MCP 服务器 → 连接` |
| `plugin tab appears to be suspended (no heartbeat for Ns)` | 标签页被浏览器挂起（后台、休眠、被别的页面挤下去） | 把 Penpot 标签页切到前台点一下再重试；长期方案是把这个站点加进浏览器的"始终保持活动" |
| `fetch failed / SocketError: other side closed` | 单次 `execute_code` 做得太多，插件调用超时 | 拆成小批（一次改 ≤4 块板的样式），拆完再继续 |
| `Cloudflare 504` / 导出超时 | 文件图层过多，源站处理超时 | 等 120 秒再试，先读一次确认改动是否已落盘，不要重跑整批 |

## 4. 凭证规则（踩过坑，别自由发挥）

- 需要的是 `Your account → Integrations → MCP Server` 里那条 URL 的 **`userToken` 原文**。
- **不要手打/手抄**：一次抄写丢了 2 个字符（352 vs 354），服务端仍能 `initialize`，只在 `execute_code` 报"没有实例"。
  最可靠的取法是让页面自己说：打开文件页，用 CDP 读插件连的
  `wss://design.penpot.app/mcp/ws?userToken=…`（`Network.webSocketCreated` 事件），把那段原文写进凭据。
- 本机（DeepSeek Harness）存法：`~/.dsh/.credentials.yaml` 的 `refs.PENPOT_MCP_KEY`（权限 600，**不入库**），
  profile 的 MCP 条目用 `${credential:PENPOT_MCP_KEY}` 展开成 `https://design.penpot.app/mcp/stream?userToken=…`。
- **改完必须重载那一行**，否则运行中的客户端还用旧值（模板在构造期展开）：

  ```
  plugin_manager set_plugin include:penpot-mcp enabled=false → enabled=true
  ```
- 其它客户端（Cursor/Claude 等）不需要 header，把整条 URL 填进 `url` 即可。

## 5. 画布上的硬约束（工具层，不是审美）

- `text.lineHeight` 是**倍数**（`36/24 = 1.5`），不是像素；填 `24` 会得到 24 倍行高。
- **`getPageByName()` 只读，不切换活动页**：`createBoard()` / `appendChild()` 等结构操作
  作用于 `penpot.currentPage`。脚本里先 `await penpot.openPage(page)`，再校验
  `penpot.currentPage.name`。踩过一次：8 块板被建到了收藏库页，正确页上永远读不到，
  看起来像"写入被回滚"（实际是写到了别处）。
- **`shape.x/y` 是页面绝对坐标，不是相对父板的坐标**：把 `appendChild()` 进板里的元素按"板内偏移"
  写 `x/y`（0…1440 这种），元素会落到板外几十万像素处，被 `clipContent` 裁掉——**整块板渲染成一片
  纯色矩形**，但元素计数、填充、字体全都"正常"，只有导出 PNG 才看得出来（2026-12 精彩时刻 8 块板
  全中，见 [`changes/highlight-gallery/penpot-boards.md`](changes/highlight-gallery/penpot-boards.md) §5）。
  建板时若用的是 `b.x = ox; b.y = oy`（绝对摆位），子元素必须同样加偏移：

  ```js
  for (const child of b.children) {
    if (child.x >= bx - 1 && child.y >= by - 1) continue; // 已是绝对坐标，别重复加
    child.x = bx + child.x;
    child.y = by + child.y;
  }
  ```

  验收不能只数元素：`children.every(inBoardBounds)` 必须全真，并单板导出 PNG 看像素（纯色板的
  `distinctColors` 只有 1）。
- **媒体区不要用与底色接近的纯色**：卡片封面 / 视频画面那块如果画成 `#111114`，而板底是
  `#141418`，两者亮度几乎相同，缩略图位置会读成一个"洞"，整屏看起来就是黑的。
  用 `penpot.uploadMediaData(name, bytes, mime)` + `shape.fills = [{ fillImage: img }]`
  填真实图像（尺寸控制在 192×108、8 级色阶，base64 只有 2–3KB）。
  **`fillImage` 必须传 `uploadMediaData()` 返回的对象**，手写字面量会被拒为
  `Value not valid … Code: :fills`。
- **字体用 `font.applyToText(t, variant)`**：`t.font = …` 会报 "object is not extensible"；
  `fontSize` / `lineHeight` 都是字符串。
- `fills` 只接受 `#RRGGBB`，透明度用独立字段 `fillOpacity`；`rgba(...)` 与 8 位 hex 都会被拒。
- 矩形 `type` 是 `"rectangle"`（不是 `"rect"`）。
- Sarasa UI SC 只有 **400 / 600 / 700** 三档，写 500 会直接报错。
- **从 flex 容器 `remove()` 子元素后不会自动重排**：剩下的兄弟停在原处留出空白，
  必须踢一下布局（`rowGap` +1 再改回去 + `waitForLayoutUpdate`）再导出，否则图上会"中间空一块"。
- 板里放东西前先确认它有 layout（`penpotUtils.addFlexLayout`），否则子元素按绝对坐标漂在页面原点。
- 板默认落在 (0,0)：**建板就写 `x/y`**。
- 一次 `execute_code` 别建/改太多东西（经验值：一次 ≤4 块板或 ≤12 个卡片级组合），否则连接会断。

## 6. 画完之后

- 板 = 规格，**截图不入库**（`docs/design/screenshots/` 已 gitignore）；
- 变更说明写 Obsidian `work/muse-app/<YYYY>/<MM>/<Www>/<slug>.md`：目标 / 受影响视图 / 板清单（页名 + 每块板名）/ 待决问题 / 评审结论；
- 评审通过后把「评审：通过（日期）」写进那份笔记，它就是"可以开始写 `frontend/src/`"的凭据；
- 新页/新板要回写 §1 的两张表，别让下一个人再靠猜。
