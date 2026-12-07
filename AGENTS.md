# AGENTS.md — Gotero 协作与门禁约定

Gotero 是 Zotero 7 的纯 Go + `mygo` 原生桌面重写（AGPL-3.0）。所有人类与 Agent（含多工作树 Swarm）必须遵守本文件与 `docs/adr/` 中的已裁决规则。

## 1. 不可触碰的架构红线

1. **禁止 WebView / 隐藏浏览器窗口 / 网页 DOM 界面**：所有主界面、阅读器、弹窗、插件面板一律用 `mygo/ui` 原生绘制；不得引入 `NewWebView`、`ui.WebView`、`LoadURL`/`LoadHTML`/`SetFrontend` 或带 `URL`/`Hidden`/`Page` 的 `WindowOptions`（见 [ADR-0002](docs/adr/0002-no-webview-native-ui-redline.md)）。
2. **MyGo 1.0 保留式 Signal / Key 规范**：所有界面采用 MyGo 1.0 保留式元素与 Signal 响应式模型，视图函数仅在挂载时执行一次；严禁以整窗 `ui.Dynamic` 模拟即刻模式重挂载，动态集合与分支身份统一使用 `ui.For`、`ui.DynamicOn` 或 `.Key(k)` 表达（见 [ADR-0011](docs/adr/0011-mygo-v1-retained-signal-ui-architecture.md)）。
3. **不破坏用户数据与旧引用键**：涉及迁移、附件搬运、引用键生成的改动必须可回滚或保留原文件/旧键；未确认前不删除用户本地原文件。
4. **代码仓不存宣发物料与原型产物**：小红书文案/卡片、官网宣发静态资产、大体积截图（`screenshots/`）与原型画板（`.ryugi/`）一律不提交进代码仓库；代码仓仅保留工程测试（如 `ux_shots_test.go` 默认写向已忽略的 `screenshots/`）与 ADR/PRD 工程文档。
5. **界面与产品介绍页先画板后写码**：涉及新界面、官网介绍页或视觉改版时，必须先出高保真原型画板经 owner 确认方向后再落实现代码。

## 2. 文档分工（单一事实源）

| 目录 | 定位 | 权威范围 |
| :--- | :--- | :--- |
| `docs/adr/` | **仓库仲裁表** | 回答「现在哪条架构裁决还算数」。一条决策一个文件，状态为 `proposed \| accepted \| deprecated \| superseded`。 |
| `docs/prd/` | **需求与 Swarm 施工图** | 每个 PRD 一个目录（`README.md` + `tasks.json`），定义验收标准、波次（`wave`）与各工作包（WP）的 `allowed_paths`。 |
| `internal/doccheck/` | **机械门禁** | 校验 ADR/PRD frontmatter、引用完整性、`existing_refs` 真实存在、以及同波次/跨 PRD 的 `allowed_paths` 防撞车。 |

不要把长期规则只写在 commit message、代码注释或聊天记录里；一旦成为长期约定，必须沉淀为 ADR，推翻旧规则必须用新 ADR `superseded_by` 正式作废旧 ADR。

## 3. Swarm 与分支协作契约

1. **开工前先读文档**：领取某个 WP 后，先读对应 `docs/prd/<id>/README.md`、`tasks.json` 及其引用的所有 `docs/adr/*.md`。
2. **严守 `allowed_paths` 边界**：在独立 worktree / 分支内开发，只修改该 WP 声明的 `allowed_paths`；如需越界，先更新 `tasks.json` 并过 `doccheck`。
3. **改界面先给可核查证据**：涉及交互/布局变更时，补充 `ui.NewTester` 渲染断言或截图/预览验证，不靠肉眼猜。
4. **插件开发走双轨判断**：见 [ADR-0003](docs/adr/0003-zotero-plugin-dual-track-strategy.md)；涉及文件搬运、核心导入、引用键或重型网页界面的做纯 Go 内置，长尾逻辑插件优先补通用 `internal/xpi/` 接口。

## 4. 必跑验证门禁

提交或提 PR 前按改动范围运行：

```bash
# 1. 文档与 Swarm 路径防撞车门禁（改动 docs/ 或 AGENTS.md 必跑）
go test -count=1 ./internal/doccheck

# 2. 静态检查与核心测试（排除 third_party）
for d in ./internal/aiicons ./internal/note ./internal/app; do go tool mygo vet "$d" || exit 1; done
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store
```

如涉及 PDF 渲染、阅读器或跨平台构建，额外跑：

```bash
go test -count=1 ./internal/pdf/... ./internal/nreader ./internal/wordint ./internal/ocr
```

如涉及 PR UI 自动录屏流水线（`.github/ui-preview/`、`ui_preview*_test.go`），额外跑：

```bash
node --test .github/ui-preview/ui-preview.test.mjs
go test -count=1 ./internal/app -run '^TestUIPreview(SandboxSanityAndOutlines|PlanShotAndPartialError)$'
```
