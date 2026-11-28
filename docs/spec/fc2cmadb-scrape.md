# FC2CMADB 服务端刮削

## 文件名与查询号

Muse 对包含 FC2 标记的文件名优先使用 FC2 专用解析器，支持 `FC2-PPV-4970405`、`FC2PPV4970405`、`FC2-4970405` 及下划线/空格变体。内部候选号统一为 `FC2-4970405`，请求 FC2CMADB 时只取数字并访问：

```text
https://fc2cmadb.com/articles/4970405
```

命中 FC2 标记但没有合法数字时，不会回退到通用字母+数字正则，避免把 `FC2`、分辨率或编码参数误当成普通番号。FC2 结果也不会回退到 JavBus/Avmoo。

## 登录态

FC2CMADB 文章页需要已完成年龄确认的登录态。设置页接收浏览器请求中的完整 `Cookie` 请求头，例如包含 `ageVerified=true`、站点 session 以及必要的 Cloudflare 会话值。

- Windows 使用 DPAPI、macOS 使用登录钥匙串加密/托管后，在 SQLite settings 表中只保存引用；数据库不保存明文。
- 运行时只将解密后的值保存在 FC2 Provider 实例内存中。
- 前端只显示“已配置/未配置”，不会回显 Cookie。
- 清除设置会同时删除密文并清空运行中的 Provider；重新复制 Cookie 后无需重启。
- Windows 与 macOS 之外的构建没有安全存储实现，只能使用匿名访问（不保存 Cookie）。

Cookie 不写入日志、错误文本、测试 fixture 或网络测试命令行。环境变量 `MUSE_FC2_COOKIE` 仅作为启动时的临时覆盖来源，生产部署应优先使用设置页的平台安全存储。

## 站点与错误处理

Provider 使用实例级 HTTP client、限速器、超时和 Cookie。默认每次请求之间留出约 1.5 秒间隔，减少批量扫描触发 Cloudflare 429 的概率；遇到 429/5xx 交由任务服务的 retryable 退避处理。

| 情况 | 任务分类 |
| --- | --- |
| 文章不存在 | `not_found` |
| 429、5xx | `retryable` |
| 401/403、年龄确认、登录页、Cloudflare challenge | `blocked` / `provider_auth` |
| 结构改变、没有作品标题 | `parse` |

不实现 JS challenge 破解、验证码绕过、IP 轮换、代理池或账号池。登录态失效时重新录入 Cookie，再对失败任务执行重试。

## 元数据与封面

Provider 优先解析 Inertia/JSON-LD 和 OpenGraph，再回退到标题、带标签字段、标签/演员链接。保存的 Provider 名称为 `fc2cmadb`，Code 为 `FC2-数字`。封面下载由现有 JavService 负责图片解码、JPEG 转换、临时文件和原子替换。

文章页和 FC2CMADB 同站封面请求可以携带 FC2 Cookie；外部图片 CDN 不携带 Cookie。重定向逐跳检查目标，跨站跳转会拒绝或清除 Cookie，避免会话泄露。

## 数据在页面壳里，要再发一次请求

文章页是 Laravel/Inertia 应用：首次 HTML 只有约 95 KB 的应用壳与 Ziggy 路由，作品数据由 `data-page` 的 `props.article` 提供，演员等字段走 Inertia 的 `deferredProps`。Provider 因此分两步（`backend/jav/providers/fc2cmadb.go`）：

1. 解析初始 HTML 里的 `data-page="app"` JSON，取 version、CSRF/meta 与首屏 `props`；
2. 若 `deferredProps` 里有未给的字段，对同一 URL 再发一次带 `X-Inertia` / `X-Inertia-Version` / `X-Requested-With` 的请求，合并返回的 `props`。

两条容易踩错的边界，测试已锁住（`fc2cmadb_inertia_test.go`、`fc2cmadb_blocked_test.go`）：

- **不要用宽泛字符串判年龄门**。正文 JavaScript 里出现 `age verification` 是常态，只有当页面确实存在年龄确认控件/文案、Cloudflare challenge 结构，或返回 401/403 时才算 `provider_auth`；「有壳没数据」应归 `parse`。
- **文章数字 ID 只用于请求路径**。落库的 Code 仍是 `FC2-<数字>`，不要把它和 `article.id`（内部主键）混用。

## 运行与验证

默认 `go test ./...` 完全离线，Provider 测试使用 `httptest.Server`。如需真实站点验证，应显式 opt-in，使用脱敏日志和环境变量，不得把 Cookie 写入源码、fixture、命令行或 CI 输出。

历史上的「只拿到壳、没有文章数据」阻塞已在实现 Inertia deferred 解析后解除；当时使用的诊断版可执行文件与页面探针都已删除，不再维护。
