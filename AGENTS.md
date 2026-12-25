# 仓库指南

> 这里只放**始终成立**的上下文：模块边界、命令、约束与红线。阶段性的进展、决策过程、
> 踩过的坑不进仓库：实现意图写进代码注释，跨会话仍需保留的写 Obsidian `work/muse-app/`。

Muse Video 是一个面向 Windows / macOS 的本地视频收藏管理器，基于 Wails v2 构建（Go 后端 + React 19/TypeScript 前端 + SQLite）。核心原则：**收藏 ≠ 文件** —— 数据库只保存引用，绝不复制、移动或删除源视频。

## 项目结构与模块组织

- `main.go`、`app.go` —— 程序入口与 Wails 绑定 API（`ListVideos`、`AddVideos`、`OpenVideo` 等）
- `backend/api/` —— 唯一的业务门面 `Library`，桌面端与局域网 HTTP 服务共用
- `cmd/muse-cli/`、`backend/cli/` —— 只读命令行工具 `muse-cli`：复用 `api.Library` 及其只读服务查询片库（`list`、`show`、`playlists`、`tasks`、`task`、`previews` 等），不写库、不迁移、不触发后台任务
- `backend/database/` —— SQLite 打开与 schema 迁移
- `backend/video/`、`backend/jav/`、`backend/watch/`、`backend/thumbnail/`、`backend/settings/` —— 各领域模型的 model/repository/service 代码，测试（`*_test.go`）与源码同目录
- `backend/server/` —— 局域网 Web 服务（SPA + JSON API + Range 串流，数据端点受访问口令保护）；`webui/` 内嵌静态资源
- `frontend/src/` —— 两种客户端共用一份源码：`ui/` 是跨平台基元层（`Button`、`Input`、`Dialog` 等），`components/` 是桌面专属业务组件，`mobile/` 是局域网移动壳；`services/client.ts` 是两端共用契约、`services/desktop.ts` / `services/web.ts` 是平台门面（壳的唯一取数入口），`types.ts`、`utils/`、`hooks/` 为共享代码；`frontend/wailsjs/` 为生成产物，勿手改
- `browser-extension/` —— JavDB 浏览器扩展（MV3，无构建步骤）：番号只读页面渲染的 `.video-title strong`，不做正则解析；卡片收藏状态调用只读端点 `POST /api/extension/check`，评分与热门评论通过配对令牌调用 `/api/extension/javdb/*`（Cookie 只留在浏览器，见 `docs/spec/javdb-browser-extension.md`）。改站点匹配域名时必须同步 `backend/server/extension.go` 的来源白名单，`scripts/check-extension.mjs` 会检查
- `docs/spec/` 只保留仍被代码或脚本引用的契约（`lan-auth`、`astryx-design-system`、`javdb-browser-extension`）；根目录 `spec-v1.md` / `spec-v1.1.md` 是产品契约，不再新增 § 引用

## 构建、测试与开发命令

环境要求：Go 1.25+、Node 22+、Wails v2 CLI、ffmpeg/ffprobe 在 PATH 中。

命令行工具约定：优先使用 Git Bash 执行命令；只有在 Git Bash 无法完成任务时才使用 PowerShell，并说明原因。

- `wails dev` —— 热重载开发模式；自动重新生成 `frontend/wailsjs/` 绑定
- `wails build` —— 产出 `build/bin/Muse.exe`
- `go build -o build/bin/muse-cli.exe ./cmd/muse-cli` —— 编译只读命令行工具；`go test ./backend/cli/...` 跑其回归测试
- `scripts/package-windows.sh` —— 交叉编译并打包 Windows 分发 zip（含 FFmpeg、首次运行说明），产出 `dist/Muse-<版本>-win64.zip`；细节见 `docs/distribution-windows.md`
- `go test ./...` —— 后端单元测试（默认不跑集成测试）
- 每次修改代码后必须运行对应范围的静态检查；修改 Go 代码必须运行 `golangci-lint run ./...`，修改前端代码必须运行 `npm run lint`、`npm run build` 与 `npm test`（均在 `frontend/` 下），并在提交前处理所有静态检查问题
- 每完成一个边界清晰且可验证的模块，必须立即运行该模块的针对性验证并单独提交；提交应保持单一职责，不要把多个已完成模块攒成一个提交
- `go test -tags integration ./...` —— 集成测试（真实 ffmpeg，显式指定才运行）
- `npm run build`（在 `frontend/` 下）—— `tsc` 类型检查 + Vite 构建
- `npm test`（在 `frontend/` 下）—— Vitest（jsdom）回归测试，秒级完成；写法见下文「测试指南」
- `npm run lint`（在 `frontend/` 下）—— ESLint 检查 `src/` 中的 TypeScript、React Hooks 与 Fast Refresh 规则，随后跑 `scripts/check-shared-ui.mjs` 校验跨平台目录规则（`ui/` 不依赖业务、`mobile/` 不 import 桌面组件、两端各引自己的传输层、每个共享视图模型两端都被引用、裸 `<button>` 不新增）；lint 必须无错误、无警告

## 编码风格与命名约定

- Go：遵循 `gofmt` 格式与 `go vet` 规范；包名为单个小写单词（`video`、`jav`）；文件用 snake_case（`repository.go`）
- 前端：组件用 PascalCase（`VideoCard.tsx`），变量/处理器用 camelCase；构建时由 `tsc` 强制类型检查

## 测试指南

- 后端：使用 Go `testing`，按行为编写表驱动测试，共享辅助代码放在 `testhelpers_test.go`
- 集成测试（-tags integration）会使用真实 SQLite + ffmpeg，需要这些工具在 PATH 中
- 运行 `go test ./...`；覆盖率用 `go test ./... -cover`
- 前端：`frontend/` 下跑 `npm test`（Vitest + jsdom）。测试写在源码旁的 `*.test.ts(x)`，夹具在 `src/test/fixtures.ts`。按行为断言，优先覆盖那些「错了不会报错、只是界面悄悄不对」的共享逻辑（分页与夹取、筛选、排序、命名这类）；修这类 bug 时，先补一条能复现的测试再改实现。具体哪些模块有测试、各自钉住什么，看源码旁的测试文件本身。
- 断言的写法：一条测试只钉一个行为，名称描述用户可见的结果，不测实现细节（不写「调用了 setRows」，写「滚动后窗口跟着移动」）

## UI 变更流程（先本地 HTML 稿，后编码）

- **任何影响用户可见界面的改动**（布局、层级、组件结构、新增/删除入口、状态与文案），先交付一个**本地 HTML 交互稿**并评审对齐，**再动 `frontend/src/`**；不再使用 Penpot。流程与例外见 `docs/design/ui-change-process.md`，token 见 `docs/design/tokens.json`
- 交互稿放 `docs/design/changes/<slug>/interaction.html`：单文件、浏览器直接打开、无需构建；稿内用评审栏切换每个屏的**状态**（默认/空/加载/错误/超长内容/未接入）与视口（1440×900 / 390×844，两端都有的界面）。变更说明写 Obsidian `work/muse-app/<YYYY>/<MM>/<Www>/`（目标、受影响视图、状态与稿内入口的对应、待决问题；多步交互可另开 `-flow.md`）。**HTML 稿是本轮 UI 规格的来源，截图不入库**
- 实现中发现稿子不可行，**回到 HTML 稿改并重新对齐**，不要在代码里悄悄改布局；PR 必须链接该 Obsidian 笔记与 `interaction.html`，并写明「与 HTML 稿的差异」（无差异写"无"）
- 落地后用 `npm --prefix frontend run dev:design` 起真组件预览，再用 `frontend/scripts/capture-design.mjs` 重拍受影响屏（产物落在 `docs/design/screenshots/`，已 gitignore，只作本地比对、不提交）核对实现；评审通过的 `interaction.html` 留在变更目录作为决策记录
- 例外：纯文案/颜色/图标替换可免出稿（PR 注明"结构未变"）；缺陷修复用"复现截图 + 修复后截图"代替；内部重构需说明"用户可见差异为零"

## 提交与 Pull Request 规范

- 历史提交采用短小祈使句并带类型前缀：`Add …`、`Fix …`、`Refactor …`、`Support …`（例如 `Fix saving state stuck after assign`）
- 每个提交聚焦单一改动；默认使用简洁英文
- PR 必须说明改了什么、为什么改，关联受影响的 spec/文档，并报告 `go test ./...` 结果；合入前由作者自己确认各项检查通过

## 开发注意事项

- 新业务逻辑一律经由 `api.Library`，避免桌面端与 HTTP 行为漂移；平台专属能力保留在各自分层中
- `muse-cli` 必须保持只读：只经 `api.Library` 及其只读服务取数，不直接写 SQL、不运行迁移、不启动任务 worker 或触发预览生成；新增可筛选字段或只读能力时同步 `backend/cli/fields.go` 的字段契约与 `README.md` 的命令行说明
- 局域网数据端点默认受访问口令保护（`backend/server/auth.go` 的 `withLANAuth`，默认拒绝）：新增 `/api`、串流或媒体路由会自动被保护，需要公开的豁免必须写清楚理由并在 `backend/server/auth_test.go` 补回归。设计见 `docs/spec/lan-auth.md`
- 移除收藏只把记录移入回收站（可恢复）；彻底清理也只删数据库记录与它生成的图片——绝不触碰底层视频文件
- 跨平台基元一律放 `frontend/src/ui/`，桌面 `components/` 与移动 `mobile/` 都从这里取；不要在业务文件里手搭按钮、对话框、提示条。`ui/` 只依赖 React、`lib/utils`、静态资源（图标等）与 `@astryxdesign/*`——设计系统只经 `ui/` 暴露，业务文件不得直接 import（`scripts/check-shared-ui.mjs` 会拦），layer 顺序与 token 桥接见 `docs/spec/astryx-design-system.md`
- 带框封面一律用 `frontend/src/ui/cover.tsx` 的 `CoverImage`：`portrait`（竖版，右半封面）或 `landscape`（横版，完整封面+封底），不要手写 `<img>` 自己决定裁切。按原比例展示整张图的场景（详情大图、封面查看器、编辑预览）走白名单；新增裸封面 `<img>` 会被 `scripts/check-shared-ui.mjs` 拦下
- 壳取数只经门面：`components/`、`pages/`、`App.tsx` 用 `services/desktop`，`mobile/` 用 `services/web`；`services/api.ts` 与 `services/http.ts` 只能在 `services/` 内部被引用。共享能力一律 `client.*`
- `frontend/src/mobile/` 不得 import `frontend/src/components/`：需要两平台复用的实现下沉到 `ui/`（展示）或 `views/`（取数与状态）
- `frontend/src/views/*/use*.ts` 只 import `services/client`、`types`、`utils`、`hooks`，不放 JSX；同一视图的两个平台展示拆成 `*Desktop.tsx` / `*Mobile.tsx`，新增共享视图模型必须两端都被引用
- 允许两端分叉的只有：导航与历史模型、播放器调用、safe-area 与触屏手势、Wails 原生能力、桌面快捷键与拖拽；其余业务判断必须共享
- 前端取数一律走 `useLiveQuery`（`frontend/src/hooks/useLiveQuery.ts`），不要自己写「只加载一次 + 接收 refreshToken」：写操作成功后调用一次 `invalidate()`（`frontend/src/services/live.ts`），所有已挂载视图会自行静默重读。桌面端后端事件只在 `services/events.ts` 统一订阅，视图不要 `EventsOn` 数据类事件
