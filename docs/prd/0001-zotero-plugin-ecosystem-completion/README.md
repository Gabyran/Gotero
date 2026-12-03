---
id: PRD-0001
title: Zotero 社区插件生态双轨补齐（P0–P3）
status: in_progress
date: 2026-12-02
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0003
---

# PRD-0001: Zotero 社区插件生态双轨补齐（P0–P3）

## 1. 目标与背景

Gotero 已通过「内置高频功能 + `internal/xpi/` 原版运行时」双轨路线覆盖了十余个常用社区插件核心能力与 13 个真实 `.xpi` 插件测试集。本 PRD 承接会话 `4272efdc` 与 `8260fcfa` 已确认的方案，系统性补齐剩余高价值社区插件能力与 XPI 运行时硬缺口。

## 2. 范围与双轨划分

严格遵守 [ADR-0002](../../adr/0002-no-webview-native-ui-redline.md)（禁 WebView/隐藏窗口红线）与 [ADR-0003](../../adr/0003-zotero-plugin-dual-track-strategy.md)（双轨分流标准）：

- **Wave 1（P0 — 已在 `origin/plan-zotero-plugin-support` 完成，待合入 `master`）**：
  - 修复 `xpi_viewrender_widgets.go` 在 `mygo v0.8.3` 下的 `.Key()` 现网 panic 并补真渲染测试；
  - 补齐 `mergeItems.mjs`、`SaveItem(deleted=true)` 移入回收站、`Zotero.Reader.unregisterEventListener` 真实签名；
  - 新增 `redline_test.go` 架构红线测试；
  - 补齐 `attanger`、`markdb-connect`、`pdf2zh`、`translate`、`jasminum` 5 个真实插件 E2E 回归及 Actions & Tags 触发事件（`993279d`）。
- **Wave 2（P1 — 阅读器桥接与高优内置能力）**：
  - `WP-2a`：阅读器扩展点桥接（`Zotero.Reader.registerEventListener` → `nativeReader` 右键菜单、选区弹窗、批注卡片头、工具栏，带开关可回滚）；
  - `WP-2b`：Better BibTeX 引用键公式子集解释器 + `internal/bibtex` LaTeX 特殊字符转义（严格兼容旧键）；
  - `WP-2c`：Find PDF 自定义解析源（兼容 `extensions.zotero.findPDFs.resolvers` JSON 与 IP 场景 EZProxy 改写）；
  - `WP-2d`：插件管理页展示「缺失 API / 浏览器内核受限」提示（先出原型确认再落界面）。
- **Wave 3（P2 — 外部工作流、文件归档与复杂设置控件）**：
  - `WP-3a`：Better BibTeX 本地 `/better-bibtex/json-rpc` 与原生 `/better-bibtex/cayw`（对接 Obsidian / Pandoc）；
  - `WP-3b`：附件外部归档（存储 → 外链，带子目录模板、大小+哈希校验与撤销日志）；
  - `WP-3c`：导入实时查重弹窗（与 Zoplicate `.xpi` 自动避让）；
  - `WP-3d`：XPI 复杂设置控件（`tree` 映射、`VirtualizedTable` 兼容、`openDialog` 原生模态窗口）。
- **Wave 4（P3 — 学术精读与中文论文场景）**：
  - `WP-4a`：PDF 文末参考文献自动提取、DOI 匹配与阅读器侧栏查库/入库（Zotero Reference 内置版）；
  - `WP-4b`：Jasminum 核心中文能力内置（中文人名拆合、日期/期刊规整、知网学位论文目录大纲、纯 Go 知网元数据抓取）；
  - `WP-4c`：按封面特征识别拆分 / 合并 PDF 页面（独立功能，人工确认且保留原文件）。

## 3. 与 v0.1 Release 的关系

- **v0.1 首发强依赖**：仅 Wave 1（P0，含 `.Key()` panic 修复与 `redline_test.go`），已在 `PRD-0002` Wave 1 纳入合入阻塞项；
- **v0.1 首发加分项**：Wave 2（P1）可按完成度随 v0.1.0 或 v0.1.1 增量发布；
- **v0.2 演进**：Wave 3（P2）与 Wave 4（P3）不阻塞 v0.1.0 公开发布。

## 4. 任务拆分与路径防撞车

完整工作包见同目录 `tasks.json`。同一 Wave 内的并行 WP 在 `allowed_paths` 上严格互斥，并由 `go test ./internal/doccheck` 校验。
