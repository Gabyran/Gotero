---
id: PRD-0003
title: 去 Zotero 官方依赖：全 App 术语统一、纯 WebDAV 全量同步与自有浏览器抓取扩展
status: done
date: 2026-12-02
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0005
---

# PRD-0003: 去 Zotero 官方依赖：全 App 术语统一、纯 WebDAV 全量同步与自有浏览器抓取扩展

## 1. 交付状态（已完成）

全部 7 个工作包已通过独立分支 PR 并合入 `master`：
- `WP-1`（PR #8）：全 App 中文术语统一与四类硬伤修复；
- `WP-2a`（PR #4）：HLC 混合逻辑时钟、设备指纹防复制、独立 SQLite 触发器与本机 oplog 存储；
- `WP-2b`（PR #7）：纯 WebDAV 全量同步引擎（无远端锁、空闲 1 请求、429 退避、3 台真实 SQLite 设备并发收敛测试）；
- `WP-2c`（PR #10）：纯 WebDAV 同步设置页、首次连接向导、冲突查看与二次确认防误点；
- `WP-3a`（PR #5）：本地 `23129` 抓取服务、4 位确认码配对、`/gotero/v1/import`、`internal/webcapture` 与移除 `zotero.org` CORS；
- `WP-3b`（PR #6）：跨浏览器扩展「Gotero 抓取」（Chrome/Edge MV3 + Firefox，静态打包 715 条规则，零 `eval` 门禁 1454 文件全检）；
- `WP-3c`（PR #9 + 总装）：`23129` 服务自动启停、持久化令牌哈希、原生 4 位配对弹窗与设置页「浏览器扩展」标签页。

## 2. 三大交付模块

严格遵守 [ADR-0002](../../adr/0002-no-webview-native-ui-redline.md)（零 WebView/隐藏窗口）与 [ADR-0005](../../adr/0005-selfhost-webdav-sync-and-browser-capture.md)：

- **Wave 1（`WP-1` 全 App 术语统一，先合入防撞车）**：
  - 按 `GLOSSARY.md`（Zotero 官方 `zh-CN` 语言包 + owner 拍板 9 处定词）统一全 App 文案，同步修掉已查出的英文残留（快速搜索框占位字、剪贴板导入提示）、内部包名泄漏（`translate`）、反译（「自动删除标签」→「删除自动标签」）及 Windows Word 报错里的开发备忘。
- **Wave 2（`WP-2a` / `WP-2b` / `WP-2c` 纯 WebDAV 全量文库同步）**：
  - 不接 `api.zotero.org` 云同步 UI；每台设备只往 `gotero-sync/<device-id>/` 追加日志、无远端锁；SQLite 触发器记录本机变更；字段级合并复用 `sync.Reconcile` + 冲突记录保留；附件沿用 `zotero/<KEY>.zip` 兼容坚果云存量；三台设备模拟收敛测试通过前挂在 `sync.webdav.enabled` 开关（默认关）后，首次连接前自动备份库。
- **Wave 3（`WP-3a` / `WP-3b` / `WP-3c` 自有浏览器扩展「Gotero 抓取」，零 WebView 方案 F）**：
  - 独立端口 `23129` + 4 位配对码发 token；保留 `23119` 给 Word 插件/Local API/MCP，旧 `/connector/*` 挂在 `connector.zoteroCompat` 开关，删除对 `zotero.org` 的 CORS 放行；
  - 扩展构建期静态打包 752 条站点识别规则（零 `eval`/`new Function`，构建单测强制门禁），支持浏览器登录态代发请求、知网/Scholar 列表页多选勾选与 `single-file-core`（AGPL）快照；
  - Gotero 新增 `POST /gotero/v1/import`（走纯 Go `internal/translate/native`）与 `internal/webcapture`（通用网页元数据 + DOI/arXiv/ISBN 补全）。

## 3. 与 `PRD-0002`（v0.1 Release）的关系

- 不阻塞 `v0.1.0-beta.1`（内测体验版）；
- 是 **`v0.1.0` 正式独立版**的核心里程碑，画板点头后可由 Swarm 并行推进。
