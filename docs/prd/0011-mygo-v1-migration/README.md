---
id: PRD-0011
title: MyGo 1.0（保留式 Signal UI 引擎）全仓分波次迁移
status: in_progress
date: 2026-12-07
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0008
  - ADR-0010
---

# PRD-0011: MyGo 1.0（保留式 Signal UI 引擎）全仓分波次迁移

## 1. 目标与非目标

- **目标**：将 Gotero 依赖的 `github.com/egoist/mygo` 从 `v0.11.1`（即刻模式 UI）完整升级至 MyGo 1.0（保留式 + Signal 响应式 UI，集成分支先锁定 `v1.0.0-beta.2` 或更新 beta/RC，合入 `master` 前按 owner 裁决是否对齐 `v1.0.0` GA）。全仓所有 20 个窗口、400 个 `mygo/ui` 相关文件与 539 处 `ui.NewTester` 测试完成真正信号化重构，并通过 `mygo vet`、`tt.Untracked() == 0`、`ADR-0008` 动效对照与独立 CUA 视觉验收。
- **非目标**：
  - 不改视觉外观与交互语义（延续 Marginalia 设计语言 PRD-0004/0005/0007 与 Linear 动效 ADR-0008，无需新画板）；
  - 不改 SQLite 数据库 Schema、用户本地附件路径、引用键格式与偏好键语义；
  - 不借机拆分子包或引入新产品功能；
  - 不接受用「整窗 `ui.Dynamic` + 全局版本计数器」做假迁移（ADR-0010 §2 明令禁止）。

## 2. 现状盘点（2026-12-07 实测核对）

1. **全仓影响范围**：
   - 导入 `github.com/egoist/mygo/ui` 的文件共 **400 个 / 126,541 行**（非测试 189 个 / 73,354 行；测试 211 个 / 53,187 行，含 186 个测试文件中的 **539 处 `ui.NewTester`** 调用）；
   - `internal/app` 共 573 个 Go 文件，其中导入 `mygo*` 共 **418 个**（202 源码 + 216 测试），涉及 **20 个 `mygo.NewWindow`** 窗口；
   - `internal/app` 之外仅 7 个文件受影响：`internal/aiicons/aiicons.go`（0 TODO）与 `internal/note/` 6 个文件（1 TODO，即 `color.go:127` 的 `style.Color{...}` 字面量坑）；`internal/store`、`internal/xpi`、`internal/importer`、`internal/icons`、`bench` 无 UI 迁移项。
2. **关键 API 替换量级（`internal/app` 非测试源码实测）**：
   - 官方 `mygo migrate-ui` 预检：`internal/app` 机械改写 199 个文件并产生 **2,664 条 TODO**（主要为条件 `if` 375 条、`.Background` 243 条、`Hovered()` 175 条、`.TextColor` 250+ 条、`Changed()` 148 条、循环 `for` 71 条、`Clicked()` 48 条、`marginSelect` 43 条、`w.Invalidate()` 18 条、`Submitted()` 16 条、`.Focus()` 16 条、`ui.Switch` 11 条、`c.After` 10 条等）；
   - `internal/app/flow_view.go:667` 会触发 `mygo migrate-ui` 自身改写解析报错，需在 WP-3c 手工处理；
   - 底层旧原语数量清晰可控：`ui.Local` 8 处、`ui.Handle` 4 处、`ui.ListState` 10 处、`ui.OutlineState` 2 处、`.Draw(` 12 处、`ui.ScrollState` 5 处、`ui.Popover` 5 处、`ui.AlertDialog`/`ui.Modal` 均为 0 处（已全部收敛在 `motion.go` 的 `margin*` 封装内）。

## 3. 共享契约（所有 WP 必须遵守）

1. **分支与隔离机制**：
   - 基线集成分支为 `swarm/mygo-v1`（由 `master` 切出）。每个 WP 切 `mygo-v1/wp<ID>-<slug>`，向 `swarm/mygo-v1` 提 PR，严禁直接推 `master`。
   - 遵循 [ADR-0010](../../adr/0010-mygo-v1-retained-signal-ui-architecture.md) §5：WP-1 切 `go.mod`、迁完底座后，给 Wave 2–5 尚未迁移文件统一加 `//go:build mygo_v0_pending` 并建 12 个独立存根 `internal/app/v1_stub_<wp>.go`（`wp2a`..`wp5`）；每个后续 WP 只删自己模块文件的 `mygo_v0_pending` 标签与专属 `v1_stub_<wp>.go`，保证每一步合并后 `swarm/mygo-v1` 均可编译、可单测、可 `mygo vet`。
2. **`App` 顶层共享 Signal 契约（由 WP-1 在 `internal/app/app.go` 一次定型，Wave 2–4 不碰 `app.go`）**：
   - 顶层共享可变状态统一升级为 `*ui.Signal[T]`（如 `itemsSig`、`collsSig`、`tagsSig`、`curSig`、`selIDSig`、`detailSig`、`statusSig`、`sideWSig`、`detailWSig`、`querySig`、`cmdQuerySig`、`navSig`、`langRevSig` 等）；
   - 各模块专有状态一律放回各自 `<module>State` 结构体（该字段已在 `App` 上定义，结构定义位于模块自有文件内），避免多路 WP 争抢 `app.go`；
   - 后台回主线程统一走 `a.onUI(fn)`（`a.win.Update(fn)`）或捕获 `c := ui.Current()` 后 `c.Post(fn)`；严禁保留靠 `w.Invalidate()` 触发视图重建的旧逻辑。
3. **样式与色彩规范**：
   - 统一 `s "github.com/egoist/mygo/style"`；Marginalia 18 项 Token 直接读 `tokens.go` 导出的 `s.LightDark` 静态表；
   - 严禁 `style.Color{...}` 字面量；严禁对 `s.Palette.X` 直接 `.Mix`/`.Over`；所有 `.Draw` 核对 `p.Stroke(r, c, radius, width)` → `p.Border(r, c, width, radius)` 参数互换；
   - 弹窗/提示框/Popover/下拉选择继续统一经 `motion.go` 的 `margin*` 1.0 入口，保持 ADR-0008 数值与语义不变。
4. **测试与静态检查硬门槛**：
   - 迁移后的 UI 测试统一调用 `v1_tester_test.go` 的收尾校验助手，强制断言 `len(tt.Untracked()) == 0`、`len(tt.StaticEffects()) == 0`、`len(tt.OwnedWrites()) == 0`；
   - 并行测试首行加 `ui.TakeTurn(t)`；
   - 每个 WP 交卷必须附新鲜命令输出：`go test -count=1 ./internal/app`（含本模块测试）、`go tool mygo vet ./...`、`go test -count=1 -run TestNoWebViewOrHiddenWindow .`。

## 4. 分波次施工计划（5 波次 · 13 个 WP · 覆盖全仓 573/573 `internal/app` 文件）

| 波次 | WP | 范围与规模 | 依赖 | 可并行度 |
| :--- | :--- | :--- | :--- | :--- |
| Wave 1 | `WP-1` | `go.mod` 升级 + 非 `app` 包（`aiicons`/`note`/`redline_test.go`）+ `app` 底座（`app.go`/`tokens.go`/`motion*.go`/`settings_kit.go`/`tray`/`updater`）+ 分模块 `mygo_v0_pending` 隔离与 12 份 `v1_stub_*.go` + `v1_tester_test.go`（49 文件，~9.7k 行） | 无 | 1（原子建基线） |
| Wave 2 | `WP-2a` | 主窗口骨架、文库表格/列表/列渲染、工具栏、搜索栏、主菜单栏、重复项合并（61 文件，~12.8k 行） | `WP-1` | 4 路并行 |
| Wave 2 | `WP-2b` | 右侧详情栏、条目编辑/自动补全、附件/标签/反链/预览/速查与快捷操作（75 文件，~13.7k 行） | `WP-1` | 4 路并行 |
| Wave 2 | `WP-2c` | 核心设置窗、通用/外观/阅读器/快捷键/数据目录/MCP/样式与插件管理页（41 文件，~9.3k 行） | `WP-1` | 4 路并行 |
| Wave 2 | `WP-2d` | AI / OCR / PDF2ZH / 期刊分区 / 引文 / 热力图 / 批注色板 / AutoBib / WebDAV 设置页（40 文件，~16.6k 行） | `WP-1` | 4 路并行 |
| Wave 3 | `WP-3a` | 原生 PDF 阅读器核心（画布/瓦片/分页/缩放/深色/主题/分屏/查找/历史/快捷键/大纲/侧栏，56 文件，~13.8k 行） | `WP-2a`, `WP-2b` | 4 路并行 |
| Wave 3 | `WP-3b` | 原生 PDF 批注/墨迹/橡皮擦/便签/图片缩放、阅读标签页组管理与 AI 侧栏（55 文件，~15.3k 行） | `WP-2a`, `WP-2b` | 4 路并行 |
| Wave 3 | `WP-3c` | 重排阅读器 Flow Reader 全套（含手工修复 `flow_view.go:667`，22 文件，~10.5k 行） | `WP-2a` | 4 路并行 |
| Wave 3 | `WP-3d` | 双语对照阅读器、划词翻译、生词本与术语库（22 文件，~8.9k 行） | `WP-2a`, `WP-2d` | 4 路并行 |
| Wave 4 | `WP-4a` | 富文本笔记编辑器（`ui/richtext`）、笔记中心、知识图谱、矩阵对比与 XPI 插件视图渲染（45 文件，~13.5k 行） | `WP-2a`, `WP-2b`, `WP-2c` | 3 路并行 |
| Wave 4 | `WP-4b` | 导入/导出/附件管理/迁移/打印/RTF/高搜/书目/关于与调试窗口（74 文件，~15.0k 行） | `WP-2a`, `WP-2b`, `WP-2c` | 3 路并行 |
| Wave 4 | `WP-4c` | Word 集成弹窗集群与浏览器抓取扩展弹窗/服务（25 文件，~5.4k 行） | `WP-2a`, `WP-2c` | 3 路并行 |
| Wave 5 | `WP-5` | 截图/预览/压测测试迁移、`mygo_v0_pending`/`v1_stub_*.go`/`TODO(mygo 1.0)` 全仓清零、`AGENTS.md` 与 `THIRD_PARTY_NOTICES.md` 更新、全仓门禁与独立 CUA 视觉验收（8 文件 + 文档，~4.7k 行） | Wave 2–4 全部 | 1（收口门禁） |

详细文件级 `allowed_paths`、`existing_refs`、`acceptance`、`verify_cmds`、`rollback` 见同目录 `tasks.json`，由 `go test -count=1 ./internal/doccheck` 机械校验路径零冲突。

## 5. 整体验收标准

- [x] `go.mod` 升级至目标 MyGo 1.0 版本（开发期 `v1.0.0-beta.2+`，合并 `master` 前按 owner 裁决对齐 GA）。
- [x] 全仓 **0 个** `//go:build mygo_v0_pending`、**0 个** `internal/app/v1_stub_*.go`、**0 条** `TODO(mygo 1.0)` 残留。
- [x] `go test -count=1 ./internal/doccheck` 与 `go test -count=1 -run TestNoWebViewOrHiddenWindow .` 全绿。
- [x] `go tool mygo vet ./...` 零告警；`go list ./... | grep -v third_party | xargs go vet` 全绿。
- [x] 全仓 539 处 `ui.NewTester` 测试在 1.0 下全绿，且 `Untracked()` / `StaticEffects()` / `OwnedWrites()` 均为 0；`motion_test.go` 与 `motion_select_test.go`（含逐像素与变异测试）全绿。
- [x] 全包单测 `go test -count=1 ./internal/app ./internal/xpi ./internal/store ./internal/note ./internal/aiicons ./internal/pdf/... ./internal/nreader ./internal/wordint ./internal/ocr` 与关键并发包 `-race` 全绿。
- [ ] 独立 CUA 真机验收覆盖：主窗口、设置窗、PDF 原生阅读器、Flow 重排与双语阅读器、笔记编辑器、高级检索与弹窗动效，无白屏、无失焦/吞输入、无明显帧率回退。
- [x] `AGENTS.md`（修订 §1.2 旧 Key 规则并增加 `mygo vet` 门禁）与 `THIRD_PARTY_NOTICES.md` 同步更新，ADR-0010 状态升级为 `accepted`。
