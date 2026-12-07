---
id: ADR-0010
title: MyGo 1.0 保留式 Signal UI 架构规范与单包分波次迁移策略
status: accepted
date: 2026-12-07
owners:
  - gabyran
---

# ADR-0010: MyGo 1.0 保留式 Signal UI 架构规范与单包分波次迁移策略

## 背景与问题

Gotero 当前依赖 `github.com/egoist/mygo v0.11.1` 的即刻模式（immediate-mode）原生 UI 引擎：视图函数 `func(c *ui.Context)` 在每帧重跑并重建整棵元素树，状态保存在 `*App` 普通字段或 `ui.Local` 中，交互通过 `.Clicked()` / `.Hovered()` / `.Changed()` / `.Submitted()` 轮询读取。

2026-12-07 上游发布了 MyGo 1.0（当前最新 `v1.0.0-beta.2`），将 `mygo/ui` 全面重写为**保留式（retained）+ Signal 响应式引擎**：
- 视图函数 `func()` 仅在挂载时执行一次，元素在卸载前持续存活，仅依赖变更 Signal 的属性与子树更新；
- 链式样式方法全面替换为 `s "github.com/egoist/mygo/style"` 的类型化属性（`.Style(s.Padding(16), ...)`）；
- 交互轮询全部移除，统一改为 `.OnClick` / `.OnChange` / `.OnPointer` / `.OnKey` / `ui.Shortcut` 回调与 `s.Hover` / `s.Pressed` 状态属性；
- 虚拟化容器（`ui.List` / `ui.Table` / `ui.Tree` / `ui.OutlineTable` / `ui.GridView`）、浮层（`ui.Dialog` / `ui.AlertDialog` / `ui.Popover`）、富文本（`ui.RichText` / `ui/richtext`）与测试器（`ui.Tester`）接口均发生破坏性重构；
- 原 `win.Invalidate()` 仅触发重绘、不再重建视图。

对本仓实测盘点（2026-12-07）：
1. 导入 `github.com/egoist/mygo/ui` 的文件共 **400 个 / 126,541 行**（其中 `internal/app` 内导入 `mygo*` 的源码 202 个 + 测试 216 个 = 418 个文件，含 186 个测试文件中的 **539 处 `ui.NewTester`** 调用，涉及 20 个 `mygo.NewWindow` 窗口）；`internal/app` 之外仅 7 个文件受影响（`internal/aiicons/aiicons.go`、`internal/note/` 6 个文件）。
2. 试跑官方 `mygo migrate-ui` 预检：`internal/app` 需改写 199 个文件并产生 **2,664 条需人工决策的 TODO**（另 `internal/app/flow_view.go:667` 触发工具自身改写解析报错，需手工迁移）。
3. 整个 UI 层几乎全在单一 Go 包 `package app` 内，若直接切 `go.mod` 而不设计隔离边界，在 418 个文件全部迁完之前 `go build ./internal/app` 与 `go test ./internal/app` 都无法通过，多 Agent Swarm 无法并行验证。

因此必须先确立统一的 1.0 编码约束与分波次隔离编译机制，再启动大规模迁移。

## 决策

### 1. 目标版本、红线延续与旧 Key 规则废止

1. **版本目标**：在专用集成分支 `swarm/mygo-v1` 上先锁定 `github.com/egoist/mygo v1.0.0-beta.2`（或迁移期间发布的更新 1.0 beta/RC）推进全量改造；合并回 `master` 前由 owner 决定是否等待 `v1.0.0` 正式版发布并对齐锁定。
2. **红线不变**：[ADR-0002](0002-no-webview-native-ui-redline.md) 禁 WebView / 隐藏窗口 / 网页窗口红线继续有效，`redline_test.go` 全程作为必跑门禁。
3. **废止 `AGENTS.md` §1.2 的 `c.Key(...)` 规则**：MyGo 1.0 中带状态控件为保留式实例，按挂载位置自然保持身份，不再存在 `c *ui.Context` 参数与构造前 `c.Key(...)` 调用；动态集合身份统一由 `ui.For(items, keyFn, ...)`、`ui.DynamicOn(key, ...)` 或元素方法 `.Key(k)` 表达。本迁移合入 `master` 时同步修订 `AGENTS.md` §1.2。

### 2. Signal 状态分层规范（明令禁止整窗 `ui.Dynamic` 假迁）

1. **禁止整窗重挂载假迁**：严禁在主窗口（`a.rootView` / `a.view`）或任意子窗口（设置窗、阅读器、高搜、笔记中心等）外层包裹全局版本 Signal + `ui.Dynamic` 来模拟即刻模式逐帧重建。该做法会造成每次点击销毁重建整棵树、丢失焦点/IME 组合输入/滚动位置与动效状态，违背 MyGo 1.0 设计目标与 PRD-0010 交互连续性约束。
2. **三层状态归属**：
   - **应用级共享状态（`*App` 及各子模块 `*State`）**：跨组件或跨窗口读取的可变字段统一改用 `*ui.Signal[T]`（可比较类型用 `ui.NewSignal`；切片/map/含切片结构体用 `ui.NewSignalFunc(init, eq)` 或不可变克隆），派生数据用 `*ui.Memo[T]`。
   - **组件局部状态**：原 `ui.Local`（全仓 8 处）与仅服务单组件的临时输入/开关，在组件挂载函数中以 `ui.NewSignal` 创建，资源释放以 `ui.OnCleanup` 替代 `io.Closer` / `OnUnmount`；原 `ui.Handle`（全仓 4 处）以 `ui.Element` + `.Ref(&el)` 替代。
   - **高频自绘画布（全仓 12 处 `.Draw`）**：包括 PDF 页面瓦片、Flow 重排画布、知识图谱、热力图等。`.Draw` 回调内禁止追踪 Signal，一律以 `Peek()` 读取数据，并在状态变更时经 `ui.Effect` 或处理器调用 `el.Repaint()` / `p.RepaintNext()` 驱动重绘。
3. **条件与列表控制流**：凡依赖可变状态的 `if`/`switch`/`for` 必须改写为 `ui.Show`、`ui.For`、`ui.Dynamic` / `ui.DynamicOn`；数据驱动的虚拟化集合改用 1.0 泛型版 `ui.List`、`ui.Table`、`ui.OutlineTable`、`ui.Tree`、`ui.GridView`（取代原 `ui.ListState` 10 处与 `ui.OutlineState` 2 处）。
4. **跨线程与失效通知**：后台 goroutine 严禁直接调用 `ui.Current()` 或写入 Signal；统一继续经 `a.onUI(fn)`（底层 `a.win.Update(fn)`，在 1.0 中作为内容处理器执行并自动批处理 Signal 刷新）或提前捕获主线程 `c := ui.Current()` 后调用 `c.Post(fn)`。全仓既有 `win.Invalidate()` / `c.Invalidate()` 调用必须逐一排查并替换为对应 Signal 写入。

### 3. 样式属性、Marginalia Token 与色彩安全规范

1. **统一导入与复用**：`internal/app` 及 `internal/note` 统一以 `s "github.com/egoist/mygo/style"` 导入样式包；静态样式在包级用 `s.Of(...)` 复用，状态样式用 `s.Hover(...)` / `s.Pressed(...)` / `s.Focused(...)` / `s.Disabled(...)` / `s.Checked(...)` 声明，避免无谓的 `s.Dynamic` 绑定。
2. **Marginalia Token 零绑定化**：`internal/app/tokens.go` 中的 `marginLight` / `marginDark` 18 项色彩统一提供包级 `s.LightDark(marginLight.X, marginDark.X)` 静态常量表，随系统/应用明暗主题自动在绘制期解析，消除全仓对 `margin(c.Theme())` 的响应式依赖。
3. **两条静默坑硬规则**（来自 MyGo 1.0 迁移指南）：
   - **禁 `style.Color{...}` 结构体字面量**：因含未导出 `set` 标志，结构体字面量会被样式属性静默忽略（例如 `internal/note/color.go`），构造颜色一律使用 `s.RGB` / `s.RGBA` / `s.Hex` / `s.Transparent`。
   - **禁对 `s.Palette.X` 直接 `.Mix`/`.Over`**：符号色在解析前 RGB 通道为 0，直接混合会向黑色混合；需混合色时必须用 `s.LightDark(lightA.Mix(lightB, r), darkA.Mix(darkB, r))` 或在绑定中先经 `c.Theme().Resolve(...)`。
   - **注意 `p.Stroke` → `p.Border` 参数顺序互换**：原 `p.Stroke(r, color, radius, width)` 在 1.0 为 `p.Border(r, color, width, radius)`（线宽在前、圆角在后），所有 `.Draw` 迁移必须逐处人工核对。

### 4. ADR-0008（Linear 动效）在 MyGo 1.0 的无损映射

保留 [ADR-0008](0008-motion-follows-linear.md) 全部数值与交互语义，不作废该 ADR：
1. 浮层统一 spring（刚度 2500、阻尼 100、质量 1）及出入场 `opacity: 0, scale: 0.98` 迁移至 `s.Enter(s.Opacity(0), s.Scale(motionScaleIn))`、`s.Exit(s.Opacity(0), s.Scale(motionScaleIn))` 与 `ui.Animate(&ui.Transition{Animation: motionSpring, Opacity: true, Pose: true})`；
2. 悬停「移入瞬切、移出 150ms 淡出」不对称规则保留在 `internal/app/motion.go` 统一助手中，确保 `motion_hover_test.go` 与 `motion_test.go` 断言与变异测试等价通过；
3. `marginDialog`、`marginModal`、`marginAlert`、`marginAlertWith`、`marginPopover`、`marginPopoverBase`、`marginSelect`、`marginToolbarSelect` 升级为接收 `*ui.Signal[bool]` / `*ui.Signal[int]` 与 `ui.AlertButton{Label, Destructive, OnClick}` 回调；应用层继续统一走 `margin*` 入口，不绕过直调 `ui.Dialog` / `ui.AlertDialog` / `ui.Popover`。

### 5. 单 Go 包（`internal/app`）多波次 Swarm 隔离编译策略

为使 418 个同属 `package app` 的文件能够拆分为多波次并行 Swarm WP、且每个 WP 在合并前都能独立运行 `go build` / `go test` / `mygo vet`，在长期集成分支 `swarm/mygo-v1` 上执行以下机制：

1. **Wave 1 切库 + 隔离建基线**：
   - 将 `go.mod` / `go.sum` 升级至 MyGo 1.0，完成非 `app` 包（`internal/aiicons`、`internal/note`、`redline_test.go`）与 `internal/app` 公共底座（`app.go`、`tokens.go`、`appearance.go`、`motion*.go`、`settings_kit.go`、`i18n.go`、`tray_*.go`、`update*.go` 与测试公共断言助手 `v1_tester_test.go`）。
   - 对 Wave 2–Wave 5 尚未迁移的 `internal/app` 文件临时首行加注 `//go:build mygo_v0_pending`；同时按 WP 粒度生成互不共享的极简存根文件 `internal/app/v1_stub_<wp>.go`（仅声明底座编译所需的最小类型/空方法）。
   - 自 Wave 1 合并至 `swarm/mygo-v1` 起，`go build ./...`、`go test ./internal/app`、`go tool mygo vet ./...` 始终保持 100% 绿灯。
2. **Wave 2–Wave 4 并行按模块解封**：
   - 每个 WP 仅操作自己 `allowed_paths` 内的文件：移除对应源码与测试的 `//go:build mygo_v0_pending`、删除专属存根 `internal/app/v1_stub_<wp>.go`、优先跑 `mygo migrate-ui` 处理机械改写（工具缺陷处如 `flow_view.go` 手工改写）、按本 ADR 规则完成 Signal 与 `ui.Tester` 迁移并全部绿灯。
   - 因存根文件按 WP 独立拆分，同波次 WP 之间 `allowed_paths` 零交集，满足 `doccheck` 机械门禁。
3. **Wave 5 收口清零硬门槛**：
   - 合并 `swarm/mygo-v1` → `master` 前，必须通过机械清零检查：**0 个** `mygo_v0_pending` 构建标签、**0 个** `v1_stub_*.go` 文件、**0 条** `TODO(mygo 1.0)` 残留注释。`master` 分支严禁合入任何 `mygo_v0_pending` 标签或存根文件。

### 6. 测试与静态检查新增门禁

1. **公共 `ui.Tester` 质量断言**：`internal/app/v1_tester_test.go` 提供统一收尾检查（`t.Cleanup` 自动执行），强制每个迁移后的 UI 测试满足：
   - `len(tt.Untracked()) == 0`
   - `len(tt.StaticEffects()) == 0`
   - `len(tt.OwnedWrites()) == 0`
2. **并发测试序列化**：凡调用 `t.Parallel()` 且使用 `ui.Tester` / `ui.Recorder` / Signal 的测试，首行必须调用 `ui.TakeTurn(t)`。
3. **新增静态门禁**：`go tool mygo vet ./...` 纳入提交与 CI 必跑检查项，与 `go test ./internal/doccheck`、`go test -run TestNoWebViewOrHiddenWindow .`、`go vet`、`go test` 并列。

## 备选方案与否决理由

- **方案 A（整窗 `ui.Dynamic` 壳快速迁完再重构）**：虽然能最快压低改动量，但每次交互整棵树销毁重建会导致文本输入框失焦、IME 断连、滚动跳顶、动效与 `motion_test.go` 全红，相当于用两倍工作量引入大面积退化，否决。
- **方案 B（单会话 / 单 PR 一次性改完 400 文件）**：126,541 行跨 20 个窗口和 539 处 Tester 测试，单 PR 无法人工审查，且在最后一个文件改完前完全无法编译与跑单测，失败风险与返工成本过高，否决。
- **方案 C（先把 `internal/app` 拆成 10 个 Go 子包再升级）**：`internal/app` 内各模块高度共用 `*App` 未导出字段与方法，强拆子包会引入海量导出接口重构，与 MyGo 1.0 升级正交且成本极高，否决。

## 后果与边界

- **收益**：
  - 彻底享受 MyGo 1.0 保留式 Signal 引擎的性能、低功耗与增量重绘红利；
  - `swarm/mygo-v1` 全周期维持可编译、可测试、可 `mygo vet` 的绿灯状态，支持 3–4 路 Swarm Agent 并行推进；
  - 通过 `v1_tester_test.go` 与 `mygo vet` 把「漏追踪读 Signal / 静态失效 Effect / 非处理器写 Signal」变成机械硬门禁，避免迁移引入隐蔽响应式 Bug。
- **代价 / 限制**：
  - 迁移周期需跨越 5 个波次共 13 个 WP，期间 `master` 保持在 `mygo v0.11.1` 正常发布与修 Bug，需定期将 `master` 变更合入 `swarm/mygo-v1` 并在合并前解决冲突；
  - 隔离期需维护 11 个临时 `v1_stub_<wp>.go` 存根，由 Wave 5 机械校验强制清零；
  - 若上游 `v1.0.0-beta.2` 到 `v1.0.0` GA 之间存在少量 API 微调，Wave 5 收口前需做一次最终版本对齐。
- **机械门禁 / 回滚点**：
  - 门禁：`go test -count=1 ./internal/doccheck`、`go test -count=1 -run TestNoWebViewOrHiddenWindow .`、`go tool mygo vet ./...`、`go list ./... | grep -v third_party | xargs go vet`、`go test -count=1 ./internal/app ./internal/xpi ./internal/store ./internal/note ./internal/aiicons`。
  - 回滚点：所有迁移工作隔离在 `swarm/mygo-v1` 集成分支，合入 `master` 前随时可零影响放弃或延迟发布；不涉及数据库 Schema、用户文件布局与引用键格式变更。
