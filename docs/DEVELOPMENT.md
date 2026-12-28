# Muse Video 开发文档

面向贡献者与二次开发。用户安装与使用说明见 [README](../README.md)。

Muse 是一个面向 Windows / macOS 的本地视频收藏管理器，核心原则是**收藏 ≠ 文件**：数据库只保存引用，绝不复制、移动或删除源视频。

## 技术栈

Wails v2.15 · Go 1.25 · React 19 + TypeScript + Vite · SQLite（`modernc.org/sqlite`，纯 Go 免 CGO）· FFmpeg / ffprobe

## 环境要求

- Go 1.25+
- Node 22+
- Wails CLI v2.15.0
- `ffmpeg` / `ffprobe` 在 `PATH` 中，或与可执行文件同目录
- Windows 10/11 或 macOS 13+（Apple Silicon）
- 打包脚本需要 Git Bash；Windows 上优先使用 Git Bash，只有无法完成时才用 PowerShell

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0
```

确保 `$(go env GOPATH)/bin` 在 `PATH` 中。

## 常用命令

```bash
wails dev                          # 热重载开发模式，自动重新生成 frontend/wailsjs/ 绑定
wails build                        # 产出 build/bin/Muse.exe
go build -o build/bin/muse-cli.exe ./cmd/muse-cli   # 只读 CLI，与发行包同款
go run ./cmd/muse-cli list --limit 5 --json         # 直接查本地片库
go test ./...                      # 单元测试（默认不跑集成测试）
go test -tags integration ./...    # 集成测试（真实 ffmpeg + SQLite，显式指定才运行）
golangci-lint run ./...            # Go 静态检查
```

前端命令均在 `frontend/` 下执行：

```bash
npm install
npm run dev             # Vite 开发服务器（另开 /gallery.html 可双端对照）
npm run dev:design      # 真组件设计预览（用于核对本地 HTML 交互稿）
npm run build           # tsc 类型检查 + 桌面端构建
npm run build:mobile    # 构建移动端，产物写入 backend/server/webui/
npm run lint            # ESLint + 跨平台目录规则检查（必须无错误、无警告）
npm test                # Vitest（jsdom）回归测试，写 `*.test.ts(x)` 旁边
npm run gaps            # 列出移动端相对桌面端还缺哪些能力（读 src/views/manifest.json）
```

`wails build` 的 `frontend:build` 配置为 `npm run build:all`，会同时构建桌面端与移动端；`frontend/wailsjs/` 是生成产物，不要手改。

根包通过 `go:embed` 内嵌 `frontend/dist`，全新检出的仓库需要先构建前端，`go test ./...` 才能通过：

```bash
cd frontend
npm ci
npm run build:all
```

## 测试与静态检查

- 后端使用 Go `testing`，按行为编写表驱动测试；共享辅助代码放在 `testhelpers_test.go`。
- 集成测试使用真实 SQLite 与 ffmpeg，需要这些工具在 `PATH` 中。
- 修改 Go 代码必须运行 `golangci-lint run ./...`。
- 修改前端代码必须运行 `npm run lint` 与 `npm run build`，提交前处理所有问题。
- 每完成一个边界清晰且可验证的模块，立即运行针对性验证并单独提交，不要把多个模块攒成一个提交。
- 覆盖率：`go test ./... -cover`。
- 仓库目前没有 PR CI，只有打 tag 时的 Release 流水线；合并前请自行确认上述检查通过。

## 架构

桌面 App（Wails 绑定）与局域网 HTTP 服务共用同一个 `api.Library` 门面，业务逻辑（校验、编排、事务）只有一份：

```text
api.Library ──► video.Service / jav.Service / cloud.Service ──► SQLite
  ▲                    ▲
  │                    │
  ├─ app.go (Wails)    平台专属操作（打开播放器/文件管理器/剪贴板/文件选择器）
  └─ server.go (HTTP)  Web 专属能力（Range 串流/静态 SPA/图片 URL）
```

另有 `cmd/muse-cli`：只读打开 `app.db`（不迁移、不写入），复用 `api.Library` 及其只读服务（`jav`、`cloud`、`playlist`、`javdb`、不启动的 `tasks.Manager`），给脚本/agent 提供 `list`、`show`、`actors`、`tags`、`playlists`、`tasks`、`task`、`previews`、`facets`、`fields`、`stats`、`trash` 等命令和稳定 JSON 契约。

开发时遵守以下边界：

- 新业务逻辑一律经由 `api.Library`，避免桌面端与 HTTP 行为漂移。
- `muse-cli` 只读：`database.OpenReadOnly` 优先 `mode=ro`，WAL 恢复场景回退到 `_query_only=1`；schema 版本必须与 `RequiredSchemaVersion()` 一致，不跑迁移。
- 平台专属能力保留在各自分层（`backend/platform/`、`backend/server/`）。
- 跨平台基元放在 `frontend/src/ui/`，桌面 `components/` 与移动 `mobile/` 都从这里取；`ui/` 只依赖 React、`lib/utils`、静态资源（图标等）与 `@astryxdesign/*`。
- 壳取数只经门面：`components/`、`pages/`、`App.tsx` 用 `services/desktop.ts`，`mobile/` 用 `services/web.ts`；两端都有的能力走 `client.*`，平台专属能力由门面直出。
- `frontend/src/mobile/` 不得 import `frontend/src/components/`；需要复用的实现下沉到 `ui/`（展示）或 `views/`（取数与状态）。分层规则见 `AGENTS.md`。
- 移除收藏只把记录移入回收站；彻底清理只删除数据库记录与生成的图片，绝不触碰底层视频文件。
- 前端取数一律走 `useLiveQuery`（`frontend/src/hooks/useLiveQuery.ts`）；写操作成功后调用一次 `invalidate()`（`frontend/src/services/live.ts`），所有已挂载视图会自行静默重读。
- 桌面端数据类后端事件只在 `services/events.ts` 统一订阅，视图不要直接 `EventsOn`。

## 目录结构

```text
backend/
├── api/        # 单一业务门面（Library）：读写编排，桌面(Wails)与 HTTP 共用
├── cli/        # muse-cli：只读查询、筛选、排序、分页与 JSON 输出
├── database/   # SQLite 打开 + schema 迁移
├── video/      # 模型 / 仓库 / 服务 / ffprobe / 后台处理队列 / 指纹、回收站与文件重连
├── jav/        # 刮削：JavBus / Avmoo / FC2CMADB provider、任务队列、封面与头像
├── cloud/      # 只读 WebDAV 网盘来源（连接、浏览、媒体代理）
├── similar/    # 详情页「类似影片」打分
├── tasks/      # 后台任务看板的统一投影
├── llm/        # 统一 LLM 客户端：DeepSeek 预设 / 自定义 OpenAI 兼容接口，片名翻译与字幕润色
├── watch/      # 目录监控：递归导入 + fsnotify 事件
├── thumbnail/  # ffmpeg 帧提取与精彩时刻片段
├── server/     # 局域网 Web 服务：移动端 SPA + JSON API + Range 串流（webui/ 内嵌）
└── platform/   # Windows/macOS shell 集成（默认播放器 / 文件管理器 / 工具查找）

frontend/src/
├── pages/Library.tsx        # 桌面端主页面（列表/搜索/事件/拖拽）
├── pages/Settings.tsx       # 设置：局域网访问、目录监控、网盘、刮削与连通、LLM 配置、扩展、片名翻译、字幕
├── ui/                      # 跨平台基元：Button / Input / Dialog / CoverImage / TabList…；Astryx 只经这里暴露
├── components/              # 桌面专属业务组件：VideoCard / Grid / ContextMenu / 弹窗
├── views/                   # 两端共享的取数与状态（use* + manifest.json）
├── mobile/                  # 局域网移动壳：Drawer 导航 + router.ts（浏览器历史）
├── services/                # client.ts 契约、desktop.ts / web.ts 平台门面、live.ts 失效、events.ts 事件
├── hooks/ utils/ types.ts   # 共享逻辑
└── design/                  # dev-only 设计预览：真组件 + mock 传输层

app.go        # 绑定到前端的 API（ListVideos / AddVideos / OpenVideo / ...）
main.go       # 启动、日志、媒体 AssetServer Handler、拖拽配置
cmd/muse-cli/ # 命令行入口（只读，复用 api.Library）
```

## 数据目录与迁移

```text
Windows: %LOCALAPPDATA%\Muse\
macOS:   ~/Library/Application Support/Muse/

├── app.db          # SQLite 收藏库
├── thumbnails\     # 缩略图（thumbnails/<id>.jpg）
├── highlights\     # 精彩时刻（highlights/h-<影片id>-<纳秒>-<序号>.<jpg|mp4>）
├── preview\        # 待确认的精彩时刻预览（关闭弹窗或重启即清空）
├── covers\jav\     # 刮削封面（covers/jav/<id>.jpg）
├── avatars\        # 演员头像（avatars/<star_id>.jpg）
└── logs\app.log    # 运行日志（超过 10MB 启动时自动清空）
```

- 数据目录与程序目录无关；升级时覆盖程序文件夹即可，schema 迁移在启动时自动执行（`backend/database/migration.go`）。
- 数据根由 `backend/platform.ResolveDataDir` 在启动时决定，优先级：exe 旁的 `muse.config.json`（`dataDir` 字段，支持环境变量，相对路径按 exe 目录解析）→ exe 旁的 `muse.portable` 标记（`<exe>/data`）→ 平台默认目录。配置不能存在它所指向的数据库里，所以这一步必须早于 `setupLogging` 与 `database.Open`；`app.log` 里的 `data directory resolved` 会记录实际路径与来源。搬迁时整个数据根一起走（含 `app.db-wal` / `app.db-shm`）。
- 旧版本生成的 `web/` 重封装缓存已不再使用，可安全手动删除。
- 图片清理逻辑只删除孤立的生成图片，不会触碰源视频。`highlights/` 的归属由 `video_highlights.media_path` 声明，排队中/生成中的文件也因此不会被误删；`preview/` 不参与清扫（那里的文件天生没有记录），由弹窗关闭时显式删除、启动时清空残留。
- 「精彩时刻」在 `main.go` 里随启动一起开始（`videoSvc.StartHighlights()`），关闭顺序排在缩略图处理器之前；正在生成的条目会保持 `running`，下次启动自动重排。

## 移动端 Web UI

移动端是**独立的 React 应用**（`frontend/src/mobile/`），不是桌面端的响应式变体：桌面端依赖 Wails 运行时与原生能力，无法直接在手机浏览器运行。移动端通过 HTTP 调用同一 `api.Library` 门面。

```bash
cd frontend
npm run build:mobile   # 产物写入 backend/server/webui/（入库，go:embed 依赖）
```

移动端刻意不做：发起刮削、封面选帧、演员合并、添加收藏、目录监控与设置。这些依赖原生文件对话框、ffmpeg 交互或服务器文件系统。标签/演员/硬盘筛选两端都有。精彩时刻在移动端只读（可查看截图与循环视频，不能新增/重试/删除）。

播放由客户端完成：`GET /stream/video/{id}` 始终以 HTTP Range 传输原始文件，Muse 不做服务端转码或重封装；iPhone/iPad 可跳转 Infuse / VLC，其他设备复制播放地址。

信息架构、触屏交互、端点清单与能力差异见 [`mobile-web-design.md`](spec/mobile-web-design.md)。

## Web API（局域网）

读写端点均为 `api.Library` 门面的薄封装，桌面端与移动端共用同一份业务逻辑。

**会话**

- `GET /api/session`（已登录返回 `{authenticated, key}`，未登录 401）、`POST /api/session`（`{"key": "…"}` 换取 HttpOnly Cookie）、`DELETE /api/session`（清除 Cookie）

**读**

- `GET /api/videos`（支持 `?search=`）、`GET /api/videos/{id}`
- `GET /api/videos/{id}/jav`、`GET /api/videos/{id}/jav/task`（未刮削返回 `200` + `null`）
- `GET /api/jav/tasks`（刮削任务看板）、`GET /api/jav/duplicates`（查重，`?includeIgnored=1` 显示已忽略）、`GET /api/actors`、`GET /api/actors/videos?name=`
- `GET /api/duplicates/content`（内容重复，`?includeIgnored=1` 显示已忽略）
- `GET /api/videos/{id}/highlights`（精彩时刻，返回全部状态；新增/重试/删除只在桌面端，没有写端点）

**写**

- `POST /api/videos`、`DELETE /api/videos/{id}`
- `PUT /api/videos/{id}/info`（标题/备注）、`POST|DELETE /api/videos/{id}/likes`
- `POST /api/jav/duplicates/ignore`（保留重复分组全部版本）
- `POST /api/duplicates/content/ignore`、`POST /api/duplicates/content/confirm`

**媒体**

- `GET /stream/video/{id}`（Range；始终返回原始文件，由专用播放器客户端解码）
- `GET /thumbnails/{id}`、`GET /covers/jav/{id}`、`GET /avatars/{name}`
- `GET /highlights/{name}`（精彩时刻截图/循环视频；只接受 `h-<数字>-<数字>-<数字>.(jpg|mp4)`，以及 MP4 之前生成的 `.gif`）

> 🔐 `/api/*`（除 `/api/session` 与只读的 `/api/extension/check`）、`/stream/*`、`/thumbnails/*`、`/covers/*`、`/avatars/*`、`/highlights/*` 都需要访问口令：HttpOnly Cookie `muse_lan_key`、`Authorization: Bearer <key>`，或**仅限 `/stream/`** 的 `?key=`（给 Infuse / VLC 这类不能带 Cookie 的播放器）。SPA 外壳与静态资源公开，否则登录页加载不出来。
>
> 口令由 `settings.LanAccessKey()` 首次生成并持久化（16 位 base32，80 bit），桌面「设置 → 局域网访问」可查看、复制与轮换（`RotateLanAccessKey`）；轮换后旧 Cookie 与已复制的播放地址立即失效。设计见 [`docs/spec/lan-auth.md`](spec/lan-auth.md)。

## 构建 macOS 版

```bash
wails build --clean --platform darwin/arm64
open build/bin/Muse.app
```

前提：Apple Silicon Mac，通过 Homebrew 安装 `ffmpeg`、`ffprobe`。构建后可将 `Muse.app` 复制到 `/Applications`。工具查找顺序为 **`/opt/homebrew/bin` → App 资源目录 → PATH**。

## Windows 打包与发布

发给 Windows 用户的应该是**一个文件夹**（`Muse.exe` + `ffmpeg.exe` / `ffprobe.exe` + 说明），而不是单个 exe——应用只按 **exe 同目录 → PATH** 找 FFmpeg。

```bash
scripts/package-windows.sh        # → dist/Muse-<版本>-win64.zip（含 FFmpeg 与字幕 CPU 运行时，约 180 MB）
```

脚本会交叉编译 Windows x64、下载并缓存 LGPL 版 FFmpeg、写入首次运行说明、打包并打印 sha256。版本号只改 `wails.json` 的 `info.productVersion` 一处。

推一个 `v*` tag 或在 Actions 页面手动触发，都会由 GitHub Actions（[`.github/workflows/release.yml`](../.github/workflows/release.yml)）跑同一个脚本，并创建/更新对应的 Release：

- 手动触发按 `wails.json` 的 `info.productVersion` 发布 `v<版本>`；tag 不存在时自动创建在当前提交上。
- 推 tag 时会校验 tag 与 `wails.json` 版本一致，不一致直接失败。
- artifact 只保留 1 天；正式产物以 Release 附件为准。

SmartScreen、杀软误报、防火墙、`shared` / `static` 两种 FFmpeg 打包方式、可选 NSIS 安装包等细节，见 [Windows 分发文档](distribution-windows.md)。

## 设计文档

- [`spec-v1.md`](../spec-v1.md)：V1 产品契约（已冻结：代码注释仍按 §编号引用，不再新增章节）
- [`spec-v1.1.md`](../spec-v1.1.md)：Drag & Drop 批量添加增量（同上）
- [`lan-auth.md`](spec/lan-auth.md)、[`astryx-design-system.md`](spec/astryx-design-system.md)、[`javdb-browser-extension.md`](spec/javdb-browser-extension.md)：仍被代码、脚本或扩展引用的契约
- 其它历史设计、实施记录与评审：Obsidian `work/muse-app/`，按年/月/周归档，不再进仓库

UI 的改法另有一套，动手前先读 [`design/ui-change-process.md`](design/ui-change-process.md)：
新 UI 先交付 `docs/design/changes/<slug>/interaction.html` 本地 HTML 稿，评审对齐后再改代码；
token 镜像见 [`design/tokens.json`](design/tokens.json)，变更记录写 Obsidian `work/muse-app/<YYYY>/<MM>/<Www>/`。

## 提交约定

- 历史提交采用短小祈使句并带类型前缀：`Add …`、`Fix …`、`Refactor …`、`Support …`（例如 `Fix saving state stuck after assign`）。
- 每个提交聚焦单一改动；默认使用简洁英文。
- PR 需要说明改了什么、为什么改，关联受影响的 spec/文档，并报告 `go test ./...` 结果。
- 仓库未配置 PR CI；合并前请自行确认测试、lint 与构建通过。

