# JavDB 浏览器扩展：收藏角标、评分与热评

> 状态：已实现。源码在 `browser-extension/`，服务端入口在
> `backend/server/extension.go` 与 `backend/server/javdb.go`，配对与快照能力在
> `backend/api/javdb.go` 与 `backend/javdb/`。

## 1. 目标

在 JavDB 上同时完成两件事：

1. 在影片卡片上直接回答：**这个番号是否已经收藏到本机 Muse？**
2. 使用浏览器已有的 JavDB 登录态，主动抓取本机收藏的**评分、评价人数和最多 5 条
   热门短评**，让 Muse 详情页、卡片角标和排序直接可用。

用户不必切回 Muse 逐条搜索，悬停角标即可看到结果，点开还能看到命中的是哪些文件、
在哪个盘或网盘上、是否只在回收站里。

非目标：

- 不在 JavDB 上提供任何写操作（加收藏、标心想看、触发刮削）。
- 不把扩展做成 JavDB 的下载器或磁链工具。
- 不把 JavDB Cookie、账号密码或完整浏览记录发送给 Muse；扩展只回传评分、人数和
  已整理的评论候选，由 Muse 后端负责过滤与持久化。
- 不在 Muse 中保存 JavDB 登录态，也不需要用户手工复制 Cookie。
- 不支持手机浏览器（移动端浏览器不能安装扩展）。

## 2. 设计决定：番号来自页面，不在扩展里解析

**扩展不解析任何"从标题里猜番号"的规则。** JavDB 已经把它渲染成独立元素
（卡片标题里的 `<strong>`），扩展读那个元素的文本即可。

这条决定不是图省事，而是正确性要求：

| 做法 | 后果 |
|---|---|
| 从标题文本猜番号 | 猜错就把一部作品标成另一部；同一个标题字符串里往往还有分辨率、站点前缀等噪声 |
| 读页面渲染的片号字段 | 区分的是页面自己认定的作品，与站点的分类、番号列表页一致 |

扩展侧对读到的值只做**字面整理**，不改变它的含义：

- 去掉零宽空格 / BOM；
- 去掉首尾空白（含 `\u00a0` 不间断空格与 `\u3000` 全角空格）；
- 转大写。

页面没有片号字段时角标显示 `?`，**不发起查询**。

服务端 `jav.LookupKey` 执行同一套整理后再比对，两侧因此不会对"同一个番号字符串"
产生分歧。`\u00a0` 出现在番号中间时不会被吞掉（`ABP\u00a0576` 归一为 `ABP 576`），
因为那是页面自己的写法，库里的记录也按刮削到的写法存。

## 3. 整体结构

```
JavDB 页面（content script）
  │ 1. 读卡片 .video-title strong 的文本 → 字面整理
  │ 2. 悬停 / 可见卡片 → 合并成一批（200 ms 窗口）
  ▼
扩展 service worker（background.js）
  │ POST /api/extension/check      （host permission: 127.0.0.1:8899）
  ▼
Muse 局域网服务（backend/server）
  │ withExtensionCORS → handleExtensionCheck
  ▼
api.Library.MatchJavCodes(codes)  ← 只读，不写库
  └─ 已刮削：javCode 精确匹配（按番号+上下集归键）
  └─ 未刮削：jav.ExtractNameCodes(fileName) 的第一个候选
```

评分与热评走同一条扩展配对链路，但任务由持久化任务内核托管：

```
Muse 任务队列（javdb_sync）
  │ 每部收藏一条，去重键 javdb_sync:<video_id>
  ▼
扩展 service worker
  │ GET  /api/extension/javdb/jobs        （Bearer 配对令牌）
  │ 读取当前浏览器 JavDB 登录态（Cookie 只留在浏览器）
  │ 纯 fetch 搜索页/详情页/短评 AJAX → offscreen DOMParser 解析
  │ 仅 fetch/解析失败时回退一个非激活后台标签页（完成后关闭）
  │ POST /api/extension/javdb/result      （评分、人数、最多 30 条候选）
  ▼
Muse 后端 javdb.Service
  │ 规则过滤 + 可选 LLM 复核（失败回退规则）
  │ 保持有用数/站点顺序，最多保存 5 条；不翻译
  ▼
javdb_snapshots / javdb_comments + 详情页、卡片评分与排序
```

为什么由后端匹配而不是扩展自己筛：

1. 番号比较必须同时覆盖"已刮削的番号"和"未刮削收藏的文件名候选"，后者是 Muse
   既有的提取器（与查重同一套规则）。放在 Go 里只有一份实现。
2. `GET /api/videos` 会返回整库（含备注、哈希等），扩展只需要"有没有、是哪几条"。
3. 一页 40–60 张卡片合并成 1 个请求，避免 N 次整库读。

## 4. 接口契约

```
POST /api/extension/check
Content-Type: application/json
Origin: https://javdb.com

{"codes": ["ABP-576", "FC2-PPV-1234567"]}
```

```json
200 {
  "codes": [
    {
      "code": "ABP-576",
      "matches": [
        {
          "code": "ABP-576",
          "videoId": 42,
          "inTrash": false,
          "fileName": "ABP-576 1080p.mp4",
          "label": "ABP-576",
          "javCode": "ABP-576",
          "width": 1920,
          "height": 1080,
          "fileSize": 4294967296,
          "actors": ["演员名"],
          "coverPath": "covers/jav/42.jpg",
          "sourceName": "",
          "volumeOffline": false,
          "status": "available",
          "createdAt": 1763000000000
        }
      ]
    },
    { "code": "FC2-1234567", "matches": [] }
  ]
}
```

约定：

- `codes` 按请求顺序返回，请求里重复的番号合并成一个结果槽位；`code` 是归一后的值
  （所以客户端不能用原样字符串去配，应该用返回的 `code`）。
- 未命中的番号返回 `"matches": []`（数组，不是 `null`）。
- 一次最多 100 个番号，超出返回 `400`（不静默截断，客户端需要知道）。
- 请求体不是合法 JSON、或 `codes` 缺失 → `400`；空数组 → `200` + 空结果。
- 单个字符串查不到、`jav` 服务未配置（自动化测试或纯文件名书签）都不是错误：
  前者空结果，后者退回文件名匹配。

### 扩展配对接口

以下接口只用于本机浏览器扩展，不复用 `/api/extension/check` 的公开 CORS 面：

| 方法与路径 | 作用 |
|---|---|
| `GET /api/extension/javdb/jobs?limit=N` | 拉取最多 N 条等待中的同步任务，并返回 `commentsEnabled`、`backgroundSync` |
| `POST /api/extension/javdb/result` | 提交一部影片的评分、人数与评论候选；成功后唤醒等待中的任务 |
| `POST /api/extension/javdb/heartbeat` | 上报扩展在线状态、JavDB 是否已登录和版本号 |

共同约束：

- 监听地址与 `Host` 必须是 loopback，`RemoteAddr` 必须是本机回环地址。
- `Authorization: Bearer <pairing-token>` 必须匹配 Muse 设置页显示的扩展配对令牌；
  局域网访问口令不能替代它。
- 若带 `Origin`，只能是 `chrome-extension://...`；不带 `Origin` 的本机请求也可用，
  但同样需要 Bearer 令牌。
- 配对令牌可在桌面「设置 → JavDB 与评论」查看、复制和轮换；令牌只用于本机回环
  接口，不用于访问 JavDB。

`result` 的 `result` 字段取值：

| 值 | 含义 |
|---|---|
| `ok` | 页面与番号匹配，评分/人数和评论候选可交给后端过滤 |
| `auth_required` | JavDB 评论需要登录；任务进入 `login_required`，保持等待而不计失败次数 |
| `blocked` | JavDB 验证/限流拦截；任务进入退避重试（上限 2 分钟），保留上一次成功快照 |
| `not_found` | 站点没有该番号；任务失败 |
| `error` | 解析或网络错误；携带 `errorCode` 与 `message` |

扩展离线或尚未提交结果时，任务处于 `waiting`，任务中心显示「等待浏览器扩展」，
不会被普通失败重试逻辑消耗掉。收到结果后由 `Manager.Wake` 恢复执行，后端再完成
规则/LLM 过滤并写入快照。

### 匹配规则

| 来源 | 键 | 说明 |
|---|---|---|
| 已刮削收藏 | `jav.LookupKey(javCode)` | `override_mode='skip'` 的收藏不参与（与库内展示一致） |
| 未刮削收藏 | `jav.DuplicateKey(LookupKey(首个候选番号), Part)` | 只取文件名的**第一个**候选，避免 `hhd800.com@ABW-180.mp4` 这类前缀误报 |
| 请求侧 | 番号本身；若番号带上下集标记，同时映射到"番号+集数"键 | 只有带集数标记的文件会命中该键，所以请求单集不会报裸番号的作品 |

- 同一收藏被多个键命中时只报一次。
- 结果按 `createdAt` 降序、`videoId` 降序。
- 回收站与归档条目照常返回并标 `inTrash: true`——"记录还在回收站里"和"没收藏"
  是两个不同的答案，只有调用方知道该怎么展示。
- FC2：JavDB 写作 `FC2-PPV-1234567`，Muse 存 `FC2-1234567`（FC2 提供方与文件名
  提取器都用这个写法），`LookupKey` 负责折叠。

## 5. CORS 面

只有 `/api/extension/check` 带 CORS，且只在来源属于下列之一时回写
`Access-Control-Allow-Origin`：

- `javdb.com`、`www.javdb.com`（永久域名，含默认的 www 主机）
- `javdb<数字>.com`、`app.javdb<数字>.com`（官方轮换的镜像）
- `jav.app`、`*.jav.app`
- `localhost` / `127.0.0.1` / `[::1]`（开发时的本地样例页）

其余来源一律不写头（浏览器自行拦截）；来自非法来源的预检回 `403`。响应始终带
`Vary: Origin`，且**不允许凭据**（端点不收 Cookie，服务端也不为此端点建立会话）。

`/api/extension/check` 是 LAN 访问口令的**唯一数据端点豁免**：它只读、不写库，并且
还有 loopback/LAN Host 检查与上面的来源白名单。其余 `/api/*`、串流与图片都要求口令
（见 [`lan-auth.md`](lan-auth.md)）；扩展的「打开详情」会进入登录页，同一浏览器登录
一次即可。

### 域名白名单有两处，含义不同

| 位置 | 作用 | 能写什么 |
|---|---|---|
| `browser-extension/manifest.json` 的 `content_scripts[].matches` | 扩充在哪些页面注入 | 只能是**合法 match pattern** |
| `backend/server/extension.go` 的 `extensionOriginAllowed` | 服务端接受哪些 `Origin` | 任意判断逻辑 |

**match pattern 的 host 通配符只能是整个最左标签**（`*.jav.app` 合法，
`*.javdb*.com` 非法，Chrome 会直接报 `Invalid host wildcard` 并拒绝加载扩展）。
因此编号镜像 `javdb581.com` 这类域名**无法**写成 match pattern，当前不列在 manifest
里：镜像页需要手动把该域名加进 `matches`，此时服务端的编号镜像规则已经允许它。

`scripts/check-extension.mjs` 同时校验三件事（CI 与打包脚本都会跑）：
match pattern 语法合法、manifest 里每个 host 在服务端都被允许、编号镜像规则仍在。

其余 `/api/*` 保持同源行为并需要 LAN 访问口令，CORS 只在扩展端点回写（`TestAPIExtensionCORSIsScoped` 锁死 CORS 面；`backend/server/auth_test.go` 锁死口令豁免）。

`/api/extension/javdb/*` 是独立的配对接口，**不**复用上面的 JavDB 来源白名单，
也不允许网页来源调用：它们只接受 loopback + `chrome-extension://...` + 配对令牌。
它们和 `/api/extension/check` 一样不要求 LAN 访问口令，但安全边界更严格；详见
`backend/server/javdb_test.go`。

## 6. 扩展行为

| 场景 | 表现 |
|---|---|
| 卡片有番号、未查询 | 灰色 `·`，已排队，等这一批返回 |
| 查询中 | `…` |
| 命中 | 绿色 `✓`（多版本显示数量） |
| 未命中 | 灰色 `✗` |
| 仅在回收站 | 黄色 `🗑` |
| Muse 未运行 / 超时 / HTTP 错误 | 红色 `⚠`，整页最多提示一次 |
| 卡片没有番号字段 | 虚线 `?`，点击说明原因，不发请求 |

索引与节流：

- **不靠悬停**：首屏与每次 `MutationObserver` 之后，`decorate()` 给每张带番号的卡片排队；没有番号字段的直接画 `?`，不发请求。
- 200 ms 合并窗口，一批最多 `MAX_BATCH = 100` 个番号，长页面分几轮；同一批内重复番号只查一次。
- 同番号结果缓存 60 s；切换回标签页时清空并重扫。
- 悬停只是对「查询还在飞行中」那张卡片的提示，不产生新请求。
- `MutationObserver`（`childList + subtree`，120 ms 防抖）覆盖翻页与无限滚动。
- 一页 40–60 张卡片 → 通常 1–2 个请求。

安全约束：

- 默认只向 `127.0.0.1:8899` / `localhost:8899` 发请求。改端口时由设置页在用户点击里为那个 origin 申请 `optional_host_permissions`，不会静默拿到其他地址的权限。
- 只读，不修改页面 DOM 的属性与内容，只追加自己的角标 / 浮层 / toast 节点。
- 角标在卡片链接内部，点击一律 `preventDefault + stopPropagation`，不会误打开作品页。
- 跳转 Muse 详情走扩展自己的 `open.html` 跳板页，只接受 `http:` / `https:` 目标。

### 评分与热评采集

- **登录态由浏览器提供**：扩展用 `cookies` 权限检查 JavDB 域的 `_jdb_session`，并在
  service worker 的 `fetch`（`credentials: "include"`）中沿用浏览器现有会话。Cookie
  不写入 `chrome.storage`，也不发送到 Muse；Muse 只需要扩展配对令牌，不需要用户手工
  粘贴 Cookie。
- **触发时机**：后台 `alarms` 以随机间隔轮询（基于选项页的 30–60 秒设置抖动）；打开 JavDB
  `/v/` 详情页时立即继续；扩展选项页提供「立即同步」。Muse 设置页的「后台同步」
  关闭时，定时轮询跳过，但打开 JavDB 页面仍可触发一次用户可见同步。
- **全局限流（按请求）**：相邻两次 JavDB HTTP 请求随机间隔 10–30 秒，任意滚动 1 小时
  最多 200 次请求；影片开始抓取仍以任意滚动 60 秒最多 2 部为上限。搜索、详情、短评 AJAX
  与回退标签页的主文档都计入同一份额度，时间戳持久化在 `chrome.storage.local`，service
  worker 重启后不丢失；后台轮询、打开 JavDB 页面触发和手动「立即同步」共用这份额度，
  不会因为手动触发绕过限制。
- **纯 fetch 优先，不打开标签页**：service worker 直接 `fetch` 搜索页、详情页与短评
  AJAX，再把 HTML 交给 `offscreen.html` 中的 `DOMParser` 解析；正常情况下评分、人数
  和评论候选全部在后台完成，不创建任何 tab。
- **失败回退后台标签页**：仅当 fetch 被验证拦截、解析失败，或评论列表声明有内容却拿
  不到候选时，才回退到真实页面：若用户已打开同番号的 JavDB 详情页则复用它，否则创建
  一个非激活后台标签页，采集完成后自动关闭。
- **候选解析**：读 `.review-items .review-item .content`（兼容旧版
  `.review-content`），通过 `.review-tab[data-url]` 请求短评 AJAX（默认
  `/v/<id>/reviews/lastest`），携带 `X-CSRF-Token` 与 `X-Requested-With`。只读取
  页面/接口已渲染的短评，不写 JavDB。
- **最热顺序**：若候选带 `.likes`/`data-useful-count` 或“N 人觉得有用”文案，按有用数
  降序；站点没有有用数时保持页面顺序。扩展最多提交 30 条候选并记录总候选数。
- **指数退避**：验证拦截（`blocked`）或网络/解析错误触发全局退避：1 分钟 → 5 分钟 →
  15 分钟封顶，每次延迟带 ±25% 随机抖动，并尊重响应里的 `Retry-After`。连续 3 次被
  拦截则改为暂停 30 分钟。成功同步或确认 `not_found` 解除当次冷却并清零计数，但退避
  等级只有安静 10 分钟后才回落，避免「失败→成功→失败」的抖动循环反复重击。后端任务
  内核的通用重试退避以 2 分钟封顶；实际对 JavDB 的节奏由扩展侧全局退避决定。
- **后端最终过滤**：规则过滤先剔除求资源、求链接、灌水、广告、账号/站点问题等无关
  内容；开启 LLM 时用现有 OpenAI 兼容配置复核“是否评价影片内容”，失败或未配置时
  自动回退规则结果。保持候选顺序，最多保存 5 条，原文不翻译。
- **状态语义**：未登录/登录墙返回 `auth_required`，任务保持等待并显示需要登录；验证
  拦截返回 `blocked`，任务进入可重试失败并按退避自动重试，保留上一次成功快照；无评论/
  全部被过滤也会形成明确的 `empty`/`filtered_empty` 快照状态。

### 权限

| 权限 | 用途 |
|---|---|
| `storage` | 记住 Muse 地址、配对令牌与扩展选项 |
| `cookies` | 检测当前浏览器是否已有 JavDB 登录态；不导出 Cookie |
| `alarms` | 后台定时轮询 Muse 待办 |
| `offscreen` | 在隐藏文档中用 `DOMParser` 解析 fetch 到的 HTML，不打开 JavDB 标签页（Chromium 109+） |
| `host_permissions: javdb.com / jav.app` | 在扩展后台 `fetch` JavDB 搜索页、详情页与短评 |
| `host_permissions/optional_host_permissions: 127.0.0.1 / localhost` | 访问本机 Muse 配对接口；改端口时按用户点击申请 |

## 7. 站点改版兜底

卡片角标只由 `content.js` 顶部两个常量描述站点结构：

```js
const CARD_SELECTOR = "a.box[href^='/v/']";
const CODE_SELECTOR = ".video-title strong";
```

评分/热评路径的站点结构集中在 `content.js` 与 `offscreen.js` 的 `readDetailCode`、
`parseRating`、`parseUsefulCount`、`reviewContentNodes` 与 `fetchReviewCandidates`：
详情番号优先读主标题第一个 `<strong>`，再回退面板番号行；评论内容同时兼容
`.review-items .review-item .content` 和旧版 `.review-content`；接口地址优先取
`.review-tab[data-url]`，分页优先跟随返回 HTML 中的 `rel=next` / `.pagination-next`，
不跨站。两条采集路径的解析选择器必须保持同步。页面渲染出 0 张卡片时不放弃：
`MutationObserver` 继续观察，另外 10 s 后再重扫一次。

## 8. 已知限制

- 端口默认 8899，可改。`host_permissions` 只声明默认端口；换成别的端口时，设置页在用户点击里
  调 `chrome.permissions.request` 申请 `http://127.0.0.1:<port>/*`（`optional_host_permissions`
  已声明），授权即生效。「设置 → 浏览器扩展」给出同样的步骤。
- Muse 未运行时无法查询（角标显示未连接），不做离线缓存。
- 评分与热评同步需要桌面浏览器扩展与 Muse 配对；移动端只能读取桌面同步后的快照，不能
  主动触发抓取。
- JavDB 的完整短评列表受登录限制；扩展沿用浏览器现有登录态，不要求手工 Cookie。未登录、
  登录过期或评论接口返回登录桩时任务显示「需要登录 JavDB」，不会把登录墙误判为“无评论”。
- 纯 fetch 解析依赖 Chromium 109+ 的 `offscreen` API；更低版本或解析文档不可用时自动回退
  到后台标签页，不影响功能可用性。
- JavDB 页面结构与短评 AJAX 路径可能改版；当前解析以 `.review-item .content` /
  `.review-content`、`.review-tab[data-url]` 和 `rel=next` 为准，改版后需要按 §7 调整并
  同步 `content.js` / `offscreen.js`，保留明确的失败状态。
- 仅桌面 Chrome / Edge（MV3），Firefox 需要单独的 `browser_specific_settings` 适配。
- JavDB 页面若把片号渲染成图片或拆成多个文本节点，`CODE_SELECTOR` 需要调整。
- 仅注入 `javdb.com`、`www.javdb.com`、`jav.app` 及其子域；编号镜像（如 `javdb581.com`）
  仍受 manifest match pattern 限制，需要手工加入 `content_scripts[].matches`。

## 9. 验收清单

代码层面（可自动执行）：

```bash
go test ./...                          # 门面、等待态、配对鉴权、迁移与过滤器
node scripts/check-extension.mjs       # manifest/脚本/来源白名单一致性
( cd frontend && npm run lint && npm run build && npm test )
```

手工验收（需要一个能访问 JavDB 的浏览器）：

1. Muse 运行中，打开 JavDB 搜索页 → 卡片自动变成 `✓` / `✗`（不用悬停）。
2. `设置 → 浏览器扩展 → 测试查询` → 显示「查询成功」。
3. 停止局域网服务 → 角标变 `⚠`，页面只弹一次提示，不刷屏。
4. 翻页 / 向下滚动加载更多 → 新卡片照样有角标。
5. 40 条的一页，DevTools Network 中 `/api/extension/check` 请求 ≤ 3。
6. 点击命中项 → 新标签页打开 `<Muse 地址>/videos/<id>`。
7. 打开任意其他站点 → 没有任何角标（内容脚本不注入）。
8. 在 JavDB 上 `curl` 一个没有来源头的请求（或另一个站点的脚本）→ 浏览器拦截，
   服务端不返回 `Access-Control-Allow-Origin`。
9. 桌面「设置 → JavDB 与评论」复制配对令牌到扩展选项页 → 状态显示已连接；打开浏览器
   中已登录的 JavDB 详情页 → 任务从「等待浏览器扩展」变为完成，详情页显示评分与 5 条
   评论，且评论区只有影片内容评价。
10. 退出 JavDB 登录或使用无痕窗口 → 任务显示「需要登录 JavDB」；重新登录后扩展在下一轮
    轮询自动继续，不丢失任务。
11. 在任务中心暂停/继续/取消等待中的任务 → 扩展只拉取仍 active 的任务。
12. 正常情况下任务完成后，标签栏中没有新增/残留的 JavDB 标签页（纯 fetch 路径成功）。
13. 连续待办时，任意滚动 60 秒窗口内最多开始抓取 2 部影片；手动「立即同步」也受限制。
14. 模拟验证拦截后，扩展按 30 秒 → 60 秒 → 120 秒退避（封顶 2 分钟），任务自动重试而
    不立即永久失败。
15. fetch 失败时回退到一个非激活后台标签页，任务结束后该标签页自动关闭。

## 10. 相关文件

| 文件 | 作用 |
|---|---|
| `browser-extension/manifest.json` | MV3 清单、权限、内容脚本匹配（match pattern 语法受限，见 §5） |
| `browser-extension/content.js` | 读页面番号、角标、详情评分与评论候选解析 |
| `browser-extension/background.js` | 唯一联网的地方：`check` / 配对 jobs/result/heartbeat / 纯 fetch 采集与后台标签回退 |
| `browser-extension/rate-limit.js` | 全局 60 秒最多 2 部窗口与 30/60/120 秒退避（封顶 2 分钟） |
| `browser-extension/offscreen.html` / `.js` | 隐藏解析文档：把 fetch 到的详情/短评 HTML 解析为评分与候选 |
| `browser-extension/config.js` | Muse 地址、超时、配对令牌与轮询设置 |
| `browser-extension/options.html` / `.js` | 配对、连接测试、轮询偏好与安装说明 |
| `browser-extension/open.html` / `.js` | 打开 Muse 详情的跳板页 |
| `backend/server/extension.go` | 端点、CORS 包装、来源白名单（见 §5） |
| `backend/server/javdb.go` | 扩展配对 jobs/result/heartbeat 端点与 loopback 守卫 |
| `backend/javdb/` | 快照、等待队列、规则/LLM 过滤与后台任务适配 |
| `backend/tasks/` | `javdb_sync` 任务类型与 `waiting` 等待/唤醒状态 |
| `backend/api/library.go` | `MatchJavCodes`：番号匹配与结果投影 |
| `backend/jav/check.go` | `JavCodeCheck` / `JavCodeMatch` / `LookupKey` |
| `frontend/src/pages/Settings.tsx` | 「JavDB 与评论」设置页与配对令牌 |
| `frontend/src/views/javdb/` | 桌面/移动详情页评分与评论展示 |
| `scripts/check-extension.mjs` | 扩展自检（打包与 CI 都跑） |
