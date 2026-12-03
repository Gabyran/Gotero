---
id: ADR-0005
title: 去 Zotero 官方依赖：纯 WebDAV 全量同步、自有浏览器抓取扩展与全 App 中文术语规范
status: accepted
date: 2026-12-02
owners:
  - gabyran
---

# ADR-0005: 去 Zotero 官方依赖：纯 WebDAV 全量同步、自有浏览器抓取扩展与全 App 中文术语规范

## 背景与问题

在 Gotero 对外发布准备中核查出两项关键现实，同时确立了核心产品独立性诉求：
1. `internal/sync/` 中的 Zotero API 同步引擎与 `FileSyncer` 从未接入 `internal/app/`（仅「从 zotero.org 迁移」用过 `sync.Client`）；
2. 产品希望**不再依赖 Zotero 官方账号、官方云同步（`api.zotero.org`）与官方 Zotero Connector 浏览器插件**，仅保留通用开放协议 **WebDAV**（如坚果云、Nextcloud）作为跨设备同步后端；
3. 全 App 界面中文词汇存在不统一、个别英文残留与内部包名泄漏问题，需要在同步页和扩展页大规模落 UI 前先统一术语表。

## 决策

### 1. 跨设备同步：纯 WebDAV 全量文库同步（不接 `api.zotero.org` 同步 UI）

- **不实现** Zotero 官方账号云同步设置页，保留现有一次性「从 zotero.org 迁移」入口不变。
- **全量纯 WebDAV 同步设计**：
  - 不在 WebDAV 上模拟 Zotero 服务端版本号（坚果云等 WebDAV 锁与条件写入不可靠）；改为**每台设备只在远端 `gotero-sync/<device-id>/` 下追加日志，对他机目录只读不写**，实现无远端锁同步；
  - 本机通过 SQLite 触发器记录变更（注意：`internal/store` 按分号拆分执行 `schema.sql`，触发器不得直接混写进按分号切分的 `schema.sql` 块中）；
  - 字段级冲突合并复用现有 `sync.Reconcile`，真冲突按混合逻辑时钟（HLC）决定胜出，输掉的值完整写入冲突记录可供用户找回，同步期不弹窗打断；
  - 附件继续沿用 `zotero/<KEY>.zip` 格式，兼容用户坚果云中已有附件免重复上传；无变更时单轮同步仅发 1 个探测请求；
  - 同步功能挂在开关 `sync.webdav.enabled` 之后，三台模拟设备收敛测试通过前默认关闭，首次连接前自动备份 `gotero.db`。

### 2. 浏览器抓取：自有扩展「Gotero 抓取」（零 WebView，方案 F）

- **保留 `23119` 端口不动**：Word 插件（`Gotero.bas` 写死该端口）、Local API 与 MCP 均挂载于 `23119`；旧 `/connector/*` 路由挂在 `connector.zoteroCompat` 开关（v1 默认开），直接移除对 `zotero.org` 的 CORS 放行。
- **自有扩展协议（独立端口 `23129`）**：
  - 兼容 Chrome/Edge MV3 与 Firefox WebExtension；
  - 首次连接采用**两边核对 4 位配对确认码**发放 token（不依赖固定 Origin 白名单，兼容 Firefox 每次重装变化扩展 ID）；
  - 严守 [ADR-0002](0002-no-webview-native-ui-redline.md) 零 WebView 红线（明确否决在 Gotero 内开隐藏 WKWebView/WebView2 跑翻译器）：采用**方案 F**——构建扩展时将内置 752 条站点识别规则静态打包进扩展，**禁止任何 `eval` / `new Function`**（构建测试机械检查）；扩展在用户当前已打开的真实网页中直接运行匹配规则，用浏览器自身登录态代发二次请求与 PDF 下载，快照使用同为 AGPL 许可的 `single-file-core`；
  - 规则返回的 BibTeX/RIS/RefWorks 等二次导入数据交给 Gotero 新增的 `POST /gotero/v1/import`（走纯 Go `internal/translate/native`）；无匹配规则的网页由 Gotero 新增 `internal/webcapture` 读取页面元数据并走 DOI/arXiv/ISBN 补全；知网、Google Scholar 等列表页支持扩展弹层多选勾选保存。

### 3. 全 App 中文术语规范（以 Zotero `zh-CN` 语言包为基准）

- 凡 Zotero 官方简体中文语言包已有定词的概念，默认与 Zotero 保持一致；
- 以下由 owner（2026-11-23）明确裁决的 9 项定词作为硬标准：
  - **采用 Gotero 新词（6 项）**：`批注`、`识别规则`、`链接附件 / 文库内附件`、`删除自动标签`、`添加网页链接`、`图书馆定位`；
  - **严格跟回 Zotero 原词（3 项）**：`上级条目`、`网页快照`、`已保存搜索`；
- 同步页/扩展页等新界面实施前，须先完成高保真原型画板确认与全 App 术语清扫。

## 后果与边界

- **收益**：彻底摆脱对 `zotero.org` 账号、官方云同步和官方 Connector 扩展的绑定，同时保住 752 条站点识别规则（含知网/Scholar 登录态与列表多选）和零 WebView 红线。
- **代价**：扩展包体积增加约 12MB 且识别规则随扩展发版更新；坚果云免费版首次全量上传附件可能触发限流需退避重试；直接复制数据目录到另一台机器会复制设备号，需在打开库时做机器指纹重分配保护；`internal/findpdf` 当前仍会查询 `services.zotero.org`（独立于本次范围，可由 `PRD-0001 WP-2c` 自定义源替代）。
- **机械门禁与回滚点**：扩展构建检查出现 `eval` 直接失败；`redline_test.go` 守住 Gotero 零 WebView；`sync.webdav.enabled` 开关与首连前自动备份兜底。
