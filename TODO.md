# Muse 后续迭代 TODO

> 只留**未完成**的项。做完的条目直接删掉——交付物在 git 历史与 `docs/` 里，不在这里重复一遍。
> 已完成的能力看 `README.md`（用户视角）与 `docs/spec/`（设计视角）。

## macOS 适配

> 目标：自用 macOS App，从 `/Applications` 启动；macOS 13+ / Apple Silicon（`darwin/arm64`）。
> 已确认范围：Windows 与 macOS 各自独立数据目录，不做数据迁移；不做 DMG/PKG、安装器、自动更新、
> 签名、公证、Universal Binary；不启用 App Sandbox。

- [ ] 验收：从 `/Applications` 启动时，FFmpeg 不依赖当前工作目录
- [ ] 回归：多文件选择器、目录选择器、Finder 拖拽、窗口最小尺寸与 Retina 缩放
- [ ] 回归：播放、缩略图、元数据、目录监控、剪贴板、Finder 定位、LAN 访问
- [ ] 回归：文件权限被拒绝时的错误提示；不启用 App Sandbox
- [ ] 维持降级原则：外部工具（ffmpeg）不可用时，媒体库核心功能继续可用
- [ ] 更新 `spec-v1.md` 里 Windows-only 的表述（README 已更新，spec 仍是 Windows 基线）
- [ ] 最小 smoke check：构建 → 启动 → 导入一个视频 → 生成缩略图 → 打开 → 退出

## 数据与文件

- [ ] `<dataDir>/ai/` 与 `<dataDir>/faces/` 的一次性迁移：已删除的人脸识别功能留下的文件
      （本机 866 MB + 58 MB），相关表已在 schema v17 `DROP`、无代码引用；它们不在图片清扫范围内，
      需要一次显式、告知用户的迁移。
- [ ] 运行中的缺失检测：现在只在启动、盘插回与手动「检测文件」
      （`POST /api/maintenance/files/scan`）时整卷对账，运行中删除/移动要等下一次对账才可见。
- [ ] Explorer 右键菜单「Add to Favorites」（spec §40 V1.4；直接调 `AddVideos(paths)` 即可）。

## 收藏库

- [ ] 撤销多选（2026-11-28 评审决定，未落地）：卡片勾选框、`Ctrl/Cmd+A`、「已选 N 个」工具条、
      `frontend/src/views/manifest.json` 的「批量移入回收站」条目一起清掉。取舍见
      `docs/design/changes/task-view-proposal/README.md`「多选整个移除」。
- [ ] 搜索按相关度加权：现在是纯 `LIKE %kw%` + `ORDER BY created_at DESC`
      （`backend/video/repository.go`）；文件名命中 > 路径命中、前缀命中 > 包含命中即可，
      万级数据不需要 FTS5。
- [ ] 元数据 / 缩略图最终失败要可见：`processor.go` 已有三次退避重试，但最终失败仍只写日志；
      建议在卡片上暴露「缺元数据 / 缺缩略图」并可手动重试。
- [ ] 键盘：空格打开（现在空格是编辑信息）；spec §40 其余全局快捷键。
- [ ] 按时长排序。
- [ ] 评分（标签与备注已上线）。
- [ ] 高级搜索（spec §40 V2）。

## 局域网与播放

- [ ] HTTPS：当前全程明文 HTTP，口令与视频内容可能被同一网络里的主动嗅探者看到，界面已有提示。
- [ ] `ServerBar` 每 5 秒轮询 `serverStatus()` 改成事件或启动时单次拉取
      （`frontend/src/components/ServerBar.tsx`）。
- [ ] 网易爆米花直跳：官方只提供添加 WebDAV/Emby 数据源的 Universal Link，没有单视频播放协议。

## 工程

- [ ] 设置页提供「打开日志 / 数据目录」入口。
- [ ] 设置页内选择数据目录并自动迁移（需停 DB 与后台 worker、搬运含 WAL 的整个数据根、
      写引导文件后重启）。
- [ ] 写操作后的失效范围收窄：`useLiveQuery` + `invalidate()` 目前会让所有已挂载视图各自重读一遍。
