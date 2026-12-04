# Gotero 文档中心（ADR 仲裁表 & PRD 施工图）

本目录由 `go test -count=1 ./internal/doccheck` 机械守护（见 [ADR-0001](adr/0001-doc-driven-prd-adr-swarm.md)）。

## 1. ADR 架构仲裁表（`docs/adr/`）

> 一条决策 = 一个文件 = 一个生效状态。代码、注释或历史会话与此处冲突时，以 `accepted` 状态的 ADR 为准。

| 编号 | 标题 | 状态 | 日期 | 备注 |
| :--- | :--- | :--- | :--- | :--- |
| [ADR-0001](adr/0001-doc-driven-prd-adr-swarm.md) | 仓库级 ADR 仲裁表、PRD 施工图与 doccheck 机械门禁 | `accepted` | 2026-12-02 | `internal/doccheck/` 机械校验 |
| [ADR-0002](adr/0002-no-webview-native-ui-redline.md) | 纯 Go 原生界面红线：禁止 WebView、网页窗口与隐藏浏览器 | `accepted` | 2026-12-02 | 由 `redline_test.go` 机械兜底 |
| [ADR-0003](adr/0003-zotero-plugin-dual-track-strategy.md) | Zotero 社区插件双轨兼容策略（纯 Go 内置 vs XPI 运行时） | `accepted` | 2026-12-02 | 明确内置 vs XPI 边界与 P0–P3 路线 |
| [ADR-0004](adr/0004-release-packaging-signing-and-updater.md) | v0.1 私有仓分发、Nightly+视频主导 CI、签名公证与自动更新架构 | `proposed` | 2026-12-02 | 分层 CI 与自动化打包方案，待确认公证与分发位后转 `accepted` |
| [ADR-0005](adr/0005-selfhost-webdav-sync-and-browser-capture.md) | 去 Zotero 官方依赖：纯 WebDAV 全量同步、自有浏览器抓取扩展与全 App 中文术语规范 | `accepted` | 2026-12-02 | 纯 WebDAV + 方案 F 零 WebView 扩展 + 9 处定词 |
| [ADR-0006](adr/0006-unified-ops-cli-mcp-hot-reload.md) | 统一 ops 注册中心、CLI/MCP 投影与热更新控制面 | `accepted` | 2026-12-04 | 见 `PRD-0008` |
| [ADR-0007](adr/0007-ocr-local-model-and-i18n-architecture.md) | 高速多进程原生 OCR、可配置本地模型下载（purego + ONNX Runtime）与多语言 i18n 架构 | `proposed` | 2026-12-04 | 多进程 mmap 池 + 内存预算 + purego ORT 本地模型方案 + 多语言 i18n |

## 2. PRD 需求与 Swarm 施工图（`docs/prd/`）

| 编号 | 标题 | 状态 | 关联 ADR | 当前停驻点 |
| :--- | :--- | :--- | :--- | :--- |
| [PRD-0001](prd/0001-zotero-plugin-ecosystem-completion/README.md) | Zotero 社区插件生态双轨补齐（P0–P3） | `in_progress` | ADR-0001, ADR-0002, ADR-0003 | Wave 1 (P0) 已合入 `master`（PR #12）；Wave 2–4 (P1–P3) 待开工 |
| [PRD-0002](prd/0002-release-readiness/README.md) | Gotero v0.1 Release 上线闭环（Nightly+视频 CI、分发更新与小红书/介绍页） | `in_progress` | ADR-0001, ADR-0002, ADR-0004, ADR-0005 | 工程 7/8 + `ux_shots_test.go` 已合入 `master`；宣发物料已移出代码仓，产品介绍页先经原型定稿再独立交付 |
| [PRD-0003](prd/0003-selfhost-capture-webdav-sync/README.md) | 去 Zotero 官方依赖：全 App 术语统一、纯 WebDAV 全量同步与自有浏览器抓取扩展 | `done` | ADR-0001, ADR-0002, ADR-0005 | 已全部合入 `master`（PR #4–#11）：术语统一、纯 WebDAV 全量同步 + UI、自有 23129 抓取服务 + 跨浏览器扩展 + UI |

## 3. Release 就绪度与三线全景（2026-12-03 实时状态）

- **工程与发版基建（100% 就绪）**：
  - `PRD-0003`（去官方依赖：术语统一 + 纯 WebDAV 全量同步 + 自有 23129 抓取服务与 715 规则零 `eval` 跨浏览器扩展）**已全线合入 `master`**（PR #4–#11）；
  - `PRD-0001` Wave 1（P0 XPI 修复 + `redline_test.go`）**已合入 `master`**（PR #12）；
  - `PRD-0002` 工程与门禁全线合入 `master`（灰度扫描 PDF 深色花屏修复、`pr-gate`/`ui-preview`/`nightly`/`release` 四套流水线、重复迁移保护 `prefs`/`extensions/` + Zotero Profile 接力、崩溃日志落盘与脱敏导出、Unix 单实例锁、`mygo.Updater` 自动更新、`README`/`CHANGELOG`/`THIRD_PARTY_NOTICES`/`release-checklist` 与 `ux_shots_test.go`）。
- **仓外宣发与发布操作**：
  - 小红书物料与产品介绍页不进 GitHub 代码仓（产品介绍页先经原型画板定稿后再独立交付）；
  - 按需配置发布 Secrets（Apple Developer 签名公证、`mygo keygen` 更新密钥、可选独立公开分发仓 `PUBLIC_RELEASE_REPO`），推送 `v0.1.0-beta.1` / `v0.1.0` Tag 产出 Draft Release 并按 `docs/release-checklist.md` 做真机冒烟即可发版。

## 4. 新增文档步骤

1. 新增 ADR：复制 `docs/adr/0000-template.md` 为 `docs/adr/NNNN-slug.md`，更新上表；
2. 新增 PRD：复制 `docs/prd/_template/` 为 `docs/prd/NNNN-slug/`，写明 `README.md` 与 `tasks.json`；
3. 运行 `go test -count=1 ./internal/doccheck` 确认零错误。
