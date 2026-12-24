# UI 变更流程：先交付本地 HTML 稿，评审对齐后再改代码

任何改变用户可见界面的工作（布局、层级、组件结构、新增/删除入口、状态与文案），
都按本文的顺序推进。**没通过评审的本地 HTML 稿，不进前端代码。** 不再使用 Penpot 画稿。

目的很直接：UI 的返工成本几乎全在写完代码之后。文字表述读不出「挤不挤」「看不看得懂」，
一旦落地成 `tsx` 才讨论，改动就变成删代码 + 重排组件 + 补测试；而在本地 HTML 稿阶段改一个
区块的位置，成本接近零。

## 0. 稿子与记录在哪里

| 东西 | 位置 |
|---|---|
| 本轮交互稿 / 状态稿 | `docs/design/changes/<slug>/interaction.html`（单文件，浏览器直接打开） |
| 本次变更的目标、决策、代价、待决问题 | Obsidian `work/muse-app/<YYYY>/<MM>/<Www>/<slug>.md`（纯文字） |
| token 的机器可读镜像 | `docs/design/tokens.json` |
| 实现期截图 | **本地生成，不入库**（`docs/design/screenshots/` 已被 `.gitignore` 忽略） |

- `<slug>` 用简短的小写 kebab-case，例如 `watch-later`。
- `interaction.html` 是**这一轮 UI 变更的规格来源**：先评审它，再写 `frontend/src/`。
- 评审期间可以在本地迭代；进入实现前，它必须落到 `docs/design/changes/<slug>/` 并随改动一起提交，
  PR 直接链接该文件。
- 已经落地的变更目录原样保留，作为决策记录；后续再改同一屏时新建一个 `<slug>`，不改旧稿。
- 样例：`docs/design/changes/javdb-rating-comments/interaction.html`。

## 1. 出本地 HTML 稿

交付物是 `docs/design/changes/<slug>/interaction.html`：**单文件、自包含、浏览器直接打开**，
不需要外部设计工具、账号、构建步骤或本地服务器。评审前先自己在 Chrome / Edge 里逐态打开一遍。

要求：

- **状态可切换**：稿子顶部放固定的评审栏，带标题、日期 / 版本、状态切换（默认 / 空 / 加载 / 错误 /
  超长内容 / 权限或未接入）与视口切换（桌面 1440×900 / 移动 390×844）。评审者点按钮就能看每个状态，
  不需要改代码或读说明。
- **覆盖全状态**：默认、空、加载、错误、超长内容、权限 / 未接入（如「磁盘未接入」「网盘离线」）。
  哪些状态适用由本次变更决定，但每个状态都要在稿内有一个可到达的入口，并在变更说明里逐条对应。
- **两端都给**：桌面与移动都有的界面同时给 1440×900 与 390×844；只影响一端的说明原因。
- **保留真实上下文**：默认按真实页面布局搭稿，带出侧栏、顶栏或周边控件，让评审能看出位置关系；
  只改局部时也不要把组件孤立在空白页上。
- **文案写最终稿**，不写「标题1」「按钮A」这类占位。
- **复用真实基元与 token**：颜色、圆角、间距、字号取自 `docs/design/tokens.json` 与
  `frontend/src/theme.css`；控件形态对齐 `frontend/src/ui/` 里的现有基元（`Button`、`Input`、
  `Dialog`、`CoverImage` 等）。需要新基元的，在变更说明里单独列出并说明为什么现有基元不够。
- **多步交互可点**：有菜单、弹窗、加载中、重试成功 / 失败等过程态时，稿内要能点出关键路径，
  不能只放一张静态图。
- **字体**：用随包的 `Sarasa UI SC`，相对路径引用
  `frontend/src/assets/fonts/SarasaUiSC-Regular.woff2`，保证本地打开时字宽与实现一致：

  ```css
  @font-face {
    font-family: "Sarasa UI SC";
    src: url("../../../../frontend/src/assets/fonts/SarasaUiSC-Regular.woff2") format("woff2");
    font-weight: 400;
    font-display: block;
  }
  ```

- 稿内图片优先用内联 SVG / CSS / data URL；**不要用截图代替稿子**，也不要把 PNG / JPG 提交进
  `docs/design/changes/`（`.gitignore` 已忽略这些后缀）。

变更说明写 Obsidian `work/muse-app/<YYYY>/<MM>/<Www>/<slug>.md`：

| 文件 | 内容 |
|---|---|
| `<slug>.md` | 目标、受影响的路由 / 视图、状态清单（每个状态对应稿内哪个按钮 / 入口）、与现状的差异点、代价、待决问题 |
| `<slug>-flow.md` | 只在多步交互时写：进入条件、关键操作序列、返回 / 取消路径 |

## 2. 评审与对齐

评审对象是浏览器里打开的本地 HTML 稿，不是实现。让评审者在桌面 1440×900 与移动 390×844 下把状态
切换都点一遍，逐条确认：

- [ ] 信息层级：主操作是否唯一、是否在首屏
- [ ] 状态完整：空 / 加载 / 错误 / 边界是否都能在稿内切到
- [ ] 两端口径：桌面与移动的差异是否可解释（不是「顺手不一样」）
- [ ] 文案：用词与现有界面一致，没有未定义术语
- [ ] 组件复用：新基元的必要性成立，不会和 `ui/` 现有实现重复
- [ ] 可达性：键盘焦点顺序、对比度、点击区 ≥ 32px
- [ ] 与既有设计系统一致：颜色 / 圆角 / 间距取自 `docs/design/tokens.json`，不引入新数值
- [ ] 已知问题排查：不把现有缺陷（如状态值未本地化、文案中英混排）当成设计沿用

需要看真组件对照时，本地跑 `npm --prefix frontend run dev:design`；它是实现侧预览，不替代 HTML 稿。
评审意见直接反馈在 HTML 稿上（改文件再打开看），不写进代码。

评审结论写回该笔记：

```md
## 评审结论
- 日期：2026-12-24
- 结论：通过 / 驳回（附原因）
- HTML 稿：`docs/design/changes/<slug>/interaction.html`
- 待办：[…]
```

## 3. 对齐通过后才改代码

- 代码改动按评审通过的 `interaction.html` 实现；实现时发现稿子不可行（技术限制、需要新依赖、动到其他模块），
  **停下来回到第 1 步改 HTML 稿并重新对齐**，而不是在代码里悄悄改布局。
- PR 描述必须链接该 Obsidian 笔记与 `interaction.html`，并写一句「与 HTML 稿的差异」——没有差异就写「无」。
- 稿子里被评审否掉的方案不要顺手实现。

## 4. 落地后验证与记录

代码合并前：

1. 用真组件核对：`npm --prefix frontend run dev:design` 起预览，再用
   `frontend/scripts/capture-design.mjs` 重拍受影响屏（产物落在 `docs/design/screenshots/`，
   该目录 gitignored，只作本地比对、不提交）；新屏 / 新状态按需补进 `capture-design.mjs` 的操作步骤。
2. 与 `interaction.html` 并排比对；有用户可见差异时，先确认是代码没按稿实现，还是稿子需要改。
   需要改稿的，回到第 1 步更新 HTML 并重新对齐，不留「代码与稿不一致」。
3. 评审通过的 `interaction.html` 留在 `docs/design/changes/<slug>/` 作为决策记录，不改写成实现快照；
   后续变化另起 `<slug>`。

> 本地预览注意事项：`frontend/src/design/mock/client.ts` 必须与 `frontend/src/services/client.ts`
> 的契约同步，否则设计预览会出现假错误；字体走 `src/assets/` 的 Vite 资源管线，截图前等
> `document.fonts.ready`。

## 例外

- **纯文案 / 颜色 / 图标替换**，不改布局结构、不增删元素：可跳过 HTML 稿，但 PR 必须说明「结构未变」。
- **缺陷修复**（布局错位、溢出、遮挡）：以复现截图 + 修复后截图代 HTML 稿，两张图贴 PR 描述即可。
- **内部重构**（不改变用户可见界面）：不需要 HTML 稿，但要说明「用户可见差异为零」的依据。

## 相关文档

- 设计 token：`docs/design/tokens.json`
- 真组件预览：`frontend/src/design/`（`npm --prefix frontend run dev:design`）
- 跨平台共享层规则：`AGENTS.md`「开发注意事项」
- HTML 稿样例：`docs/design/changes/javdb-rating-comments/interaction.html`
