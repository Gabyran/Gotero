---
id: ADR-0006
title: 统一 Ops 注册表、本机控制通道热重载与人机同面（GUI / CLI / MCP）
status: accepted
date: 2026-12-04
owners:
  - gabyran
---

# ADR-0006: 统一 Ops 注册表、本机控制通道热重载与人机同面（GUI / CLI / MCP）

## 背景与问题

截至 `v0.1.0-beta.2`，Gotero 存在四套割裂的能力暴露面：

1. **GUI（`internal/app/`）**：完整文献管理、批注、笔记、引文、PDF 处理、科研辅助与同步能力；
2. **CLI（`internal/cli/` + `main.go`）**：仅覆盖约 15%–20% 能力，且 `openRW()` 通过探测 `:23119` 端口强行禁止在 GUI 运行时执行写命令（开着 Zotero 也会误杀），未知子命令直接落入 `app.Run()` 弹起桌面窗口；
3. **MCP（`internal/mcpserver/`）**：仅暴露 6 个硬编码只读工具，且强制依赖 GUI 运行在 `:23119/mcp`；
4. **Local API（`internal/connector/`）**：`/api/*` 写接口明确 501。

结果是人（GUI）与 Agent（CLI / MCP）看到的暴露面严重不对称，CLI 写操作与 GUI 互斥，且三端各自维护逻辑与 Schema 必然漂移。

## 决策

1. **单一事实源 `internal/ops`**：
   - 将跨端业务动作统一沉淀为 `ops.Action` 注册表（含强类型输入 Schema、描述、`Access` 分级 `read | write | destructive` 与结构化 `ChangeSet`）。
   - GUI 命令、CLI 命令、MCP Tool（HTTP 与 stdio）均从同一份 `ops.Registry` 投影，新增或变更 Action 自动在三端同步生效，消除人机暴露面差异。
2. **在线 IPC 热执行 + 离线进程内直连（`internal/control`）**：
   - GUI 启动时在当前 `dataDir`（遵循 `GOTERO_DATA` 隔离）下创建本机受限控制通道（Unix 平台 `0600` Unix Domain Socket + `control.json` 随机令牌；Windows 平台 `127.0.0.1` 临时端口 + `0600` `control.json` 随机令牌），不再通过探测 `:23119` 判断 Gotero 是否在运行。
   - CLI 与 stdio MCP 执行动作时先探测 `dataDir/control.json`：若 GUI 在线，直接通过 IPC 委托给 GUI 进程内的 `ops.Registry` 执行；执行完成后由 GUI 按 `ChangeSet` 在 UI 线程（`a.onUI`）精确热重载受影响的列表、详情、阅读器批注/PDF 文档与自动导出，保证单写者、WebDAV oplog/HLC 一致性与毫秒级可见性。
   - 若 GUI 未启动，CLI 与 stdio MCP 自动在本地进程内通过 `store.Open` / `store.OpenRO` 执行完全同一套 `ops.Registry`。
3. **安全与契约红线**：
   - 破坏性操作（永久删除 `item.erase`、清空回收站 `trash.empty`、含条目删分类、删标签等）标记为 `AccessDestructive`，必须显式传 `confirm: true` 才可执行，默认绝不静默删数据。
   - HTTP MCP 保持向后兼容：`mcp.enabled`（默认关闭）控制启用，`mcp.writeEnabled`（默认关闭）单独控制是否放行写/破坏性工具；stdio MCP（`gotero mcp`）支持 `--mode read|readwrite`（默认 `readwrite` 或按调用方策略配置）。
   - CLI 与 GUI 严格分离：仅无参数或 `gotero gui` 启动桌面界面；任何未知子命令或错误参数一律非零退出并输出错误（`--json` 时输出合法 JSON），禁止意外弹出桌面窗口。

## 备选方案与否决理由

- **方案 A：CLI 直接并发写 SQLite，GUI 定时轮询 `ChangeCounter` 刷新**：否决。`store.Open()` 会执行 `initWebDAVSync()` 重置 `metaOplogSuppress` 且各进程独立维护内存 HLC 时钟、`prefVals` 缓存与搜索索引；同时直接覆写 PDF 在 Windows 会遇文件锁且会与已打开阅读器冲突。
- **方案 B：仅扩充 HTTP `/mcp`，不改 CLI**：否决。人类终端用户与不走 MCP 的 Agent（如直接调用 Shell 工具的 Coding Agent）仍面临 CLI 写互斥与能力缺口，无法实现人机同面。

## 后果与边界

- **收益**：人（GUI / CLI）与 Agent（CLI / HTTP MCP / stdio MCP）共享同一份动作契约与能力集；GUI 开着时 CLI 与 Agent 写操作实时热重载、零端口误判、零 SQLite 写冲突；隔离 `GOTERO_DATA` 下可多实例并行测试。
- **代价 / 限制**：跨平台控制通道需分别测试 Unix Socket 与 loopback 传输；高危动作需严格维护 `Access` 级别与确认参数。
- **机械门禁 / 回滚点**：`go test -count=1 ./internal/doccheck ./internal/ops ./internal/control ./internal/cli ./internal/mcpserver ./internal/app` 与根目录 `redline_test.go`；HTTP MCP 写能力挂在 `mcp.writeEnabled` 开关后，默认关闭可即时回退为纯只读。
