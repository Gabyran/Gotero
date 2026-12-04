---
id: PRD-0008
title: 统一 Ops 能力面、本机热重载控制通道与 GUI / CLI / MCP 能力拉齐
status: in_progress
date: 2026-12-04
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0006
---

# PRD-0008: 统一 Ops 能力面、本机热重载控制通道与 GUI / CLI / MCP 能力拉齐

## 1. 目标与非目标

- **目标**：
  1. 建立 `internal/ops` 作为 GUI / CLI / MCP 共享的单一事实源 Action Registry（统一名称、Schema、权限分级与 `ChangeSet`）。
  2. 建立 `internal/control` 本机热重载控制通道（按 `dataDir` 隔离、随机令牌鉴权），让 CLI 与 stdio MCP 在 GUI 运行时无缝委托给 GUI 进程执行并毫秒级热刷新界面/阅读器；GUI 关闭时自动回退本地直连，彻底消除「写操作必须关 GUI」与 `:23119` 端口误判。
  3. 覆盖核心文献管理读写闭环：条目 CRUD/查重合并/关联/附件/全文索引、分类与标签全量管理、笔记与批注读写、已保存搜索、CSL 引文格式化/引用键/`.bib`/Markdown 导出、PDF OCR 与目录编排、期刊分区/被引/文献矩阵/生词本/术语库/偏好/同步冲突管理。
  4. 升级 `internal/mcpserver` 同时支持 HTTP 与 stdio（`gotero mcp`），自动从 `ops.Registry` 导出全部工具并支持只读/读写策略控制；修补 CLI 未知命令误弹 GUI 与 `migrate/backfill/fulltext` 帮助缺失问题。
- **非目标**：
  - 不引入任何 WebView / 隐藏浏览器窗口（严守 ADR-0002）。
  - 不改变现有桌面端视觉设计布局（仅在设置页 MCP 区域新增显式写权限开关与 stdio 指引，并保持旧文案单测兼容）。

## 2. 现状与问题

- `internal/cli/cli.go` 的 `openRW()` 通过请求 `http://127.0.0.1:23119/connector/ping` 判活，导致 GUI（或 Zotero）运行时所有 CLI 写命令直接失败。
- `main.go` 在 `cli.Run()` 返回 `false` 时直接调用 `app.Run(dir)`，未知子命令或拼写错误会直接弹出桌面窗口；`migrate` / `backfill` / `fulltext` 未纳入 `gotero help`。
- `internal/mcpserver/tools.go` 仅硬编码 6 个只读工具，仅挂在 GUI 的 HTTP `/mcp`，无 stdio 入口、无写能力、与 CLI 能力割裂。

## 3. 分波次施工计划

详见同目录 `tasks.json`，由 `go test ./internal/doccheck` 机械校验路径隔离与依赖顺序：
- **Wave 0（主会话冻结契约）**：落地 ADR-0006、PRD-0008 与 `internal/ops` 核心注册表契约（`registry.go`、`helpers.go`）。
- **Wave 1（4 路并行）**：
  - `WP-1a`：`internal/control` 本机热重载 IPC 服务端/客户端；
  - `WP-1b`：`internal/ops` 检索读取、条目 CRUD、附件、关联与查重合并；
  - `WP-1c`：`internal/ops` 分类、标签、笔记、批注与已保存搜索；
  - `WP-1d`：`internal/ops` 引文/Bib/Markdown 导出、PDF OCR/目录、科研数据与偏好/冲突。
- **Wave 2（3 路并行）**：
  - `WP-2a`：`internal/mcpserver` 统一 Registry 投影（HTTP + stdio + 权限策略）；
  - `WP-2b`：`internal/cli` + `main.go` 统一 CLI、在线 IPC 路由、stdio `gotero mcp` 与契约修复；
  - `WP-2c`：`internal/app` 控制通道生命周期、按 `ChangeSet` 精细热重载与 MCP 设置开关。

## 4. 整体验收标准

- [ ] `go test -count=1 ./internal/doccheck` 全绿。
- [ ] `go test -count=1 .`（WebView 红线门禁）全绿。
- [ ] `go list ./... | grep -v third_party | xargs go vet` 无报错。
- [ ] `go test -count=1 ./internal/ops ./internal/control ./internal/cli ./internal/mcpserver ./internal/app ./internal/store ./internal/xpi` 全绿。
- [ ] CLI 与 MCP 暴露的 Action 集合及 Schema 同源一致；GUI 运行时通过 CLI/MCP 写入后界面状态实时热重载，未知 CLI 子命令返回非零退出码且不拉起 GUI。
