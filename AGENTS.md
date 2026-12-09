# AGENTS.md — Gotero 协作、架构红线与 TDD 门禁

Gotero 是 Zotero 7 的纯 Go + `mygo` 原生桌面重写（AGPL-3.0）。本仓已退役独立的 ADR / PRD 文档目录与文档门禁包；长期行为契约与架构边界一律由**自动化测试（[`redline_test.go`](redline_test.go) 及各包测试）与 PR / commit 历史**代表。

## 1. 核心架构红线

1. **禁止 WebView / 隐藏浏览器窗口 / 网页 DOM 界面**：所有主界面、阅读器、弹窗与插件面板一律用 `mygo/ui` 原生绘制；不得引入 `NewWebView`、`ui.WebView`、`LoadURL`/`LoadHTML`/`SetFrontend` 或带 `URL`/`Hidden`/`Page` 的 `WindowOptions`（由 [`redline_test.go`](redline_test.go) 守卫）。
2. **MyGo 1.0 保留式 Signal / Key 规范**：所有界面采用 MyGo 1.0 保留式元素与 Signal 响应式模型，视图函数仅在挂载时执行一次；严禁以整窗 `ui.Dynamic` 模拟即刻模式重挂载，动态集合与分支身份统一使用 `ui.For`、`ui.DynamicOn` 或 `.Key(k)` 表达。
3. **不破坏用户数据与旧引用键**：涉及迁移、附件搬运、同步或引用键生成的改动必须只读或可回滚，未确认前绝不删除或篡改用户本地原文件与旧键。
4. **代码仓不存宣发物料与原型产物**：小红书文案/卡片、官网静态资产、大体积截图（`screenshots/`）与原型画板（`.ryugi/`）一律不入仓；新界面或视觉改版先经画板确认方向后再写码。
5. **插件双轨原则**：涉及文件搬运、核心导入、引用键或重型网页界面的能力做纯 Go 原生内置；长尾逻辑插件优先补齐通用 `internal/xpi/` 接口。
6. **禁止编写代码注释**：清除且不再编写任何代码注释（仅允许保留 `//go:build`、`//go:embed`、`//go:uintptrescapes`、`//go:generate` 等 `//go:*` 编译器/工具指令与 `#!` shebang），一律以清晰命名、短函数与测试/PR 表达意图。

## 2. TDD 驱动开发与审查契约

1. **严格先红后绿（两步提交）**：改行为、修 Bug 或加护栏一律先在公开边界写失败测试并亲眼确认变红，提交第 1 个测试 commit；再写最小实现转绿并提交第 2 个实现 commit，**严禁在实现提交中修改或放宽测试预期**。
2. **独立答案来源与公开边界**：测试期望值必须来自契约规格手算字面量、真实样本/旧基准或修前复现故障，禁止复用被测逻辑算期望值，不锁私有实现细节。
3. **UI 可核查证据**：涉及界面交互或布局变更时，补充 `ui.NewTester` 渲染断言或截图/预览验证，不靠肉眼猜。
4. **独立审查**：每个 PR 保持单主题（独立 worktree/分支），合入前须经独立 Reviewer（Opus）抽验红测有效性与完整 diff。

## 3. 必跑验证门禁

提交或提 PR 前必须当轮实跑并确认全绿：

```bash
# 1. 仓库红线与守卫测试 + 静态检查 + 核心测试（排除 third_party）
go test -count=1 .
for d in ./internal/aiicons ./internal/note ./internal/app; do go tool mygo vet "$d" || exit 1; done
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store

# 2. 按改动范围补跑（PDF/阅读器/Word/OCR、浏览器扩展、UI 自动录屏）
go test -count=1 ./internal/pdf/... ./internal/nreader ./internal/wordint ./internal/ocr
(cd extension && npm test)
node --test .github/ui-preview/ui-preview.test.mjs
go test -count=1 ./internal/app -run '^TestUIPreview(SandboxSanityAndOutlines|PlanShotAndPartialError)$'
```
