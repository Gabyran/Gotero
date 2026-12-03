# Contributing to Gotero / 参与贡献

感谢你关注 Gotero。我们欢迎真实的 Bug 反馈、功能讨论与代码贡献，也欢迎你借助 AI / Coding Agent 提高开发效率——但**所有提交必须强制遵守 Human-in-the-loop（人必须在环）原则**。

本指南的 Human-in-the-loop 规则与 PR/Issue 模板参考了 [`artideck`](https://github.com/Innei/artideck) 的实践。在打开 Issue 或 Pull Request 之前，请通读全文。

---

## 1. 核心原则：强制 Human-in-the-loop

我们默认很多贡献会借助 Coding Agent 完成，这完全没问题；真正消耗维护者精力的，是**没有人真正看懂和验收就丢过来的纯 Agent 产出**。

### 必须满足的四条底线

1. **真实的人类在场（Human Accountability）**
   - 无论代码是否由 Agent 辅助编写，提交前必须有一名真实的人类贡献者**完整通读整个 diff**，能够解释每一处改动为什么存在、边界在哪里。
   - **Human-authored summary 必须由人亲手写**（200 字以内）：用你自己的话写清为什么提这个 PR/Issue，以及提交前你亲手验证了什么。不要让 Agent 代写这一段。
2. **如实披露 AI / Agent 参与情况**
   - 填写 PR / Issue 模板中的 `Who is submitting this?` 表格：如实写明使用的模型与版本、工具/Harness、复核 diff 的人类贡献者，以及你最初给 Agent 的原始需求。
   - 如果完全由人工手写、未使用 Agent，直接注明「纯人工编写」即可。
3. **禁止无人请求的「替别人修 Issue」Agent PR**
   - **本仓库不接受未经维护者邀请、由 Agent 自动认领他人 Issue 跑出来的 PR**（哪怕你也碰到了类似问题）。
   - 如果你在 Issue 列表里看到别人报的 bug，请先在对应 Issue 下补充你的复现信息或方案讨论；未经确认直接丢一个 Agent PR 过来会被直接关闭，避免浪费双方的 token 与时间。
4. **问题必须来自真实使用，而非读文档空想**
   - 「优化代码结构」「顺手重构」「改进注释」不是有效的问题陈述。请先说清具体坏在哪里、怎么复现、为什么现有实现不行。

### 以下 PR / Issue 将不经审查直接关闭

- 没有任何人类参与或复核证据（或未勾选 `Human review`）；
- 必填栏目留空、使用占位词敷衍，或把整段模板交给 Agent 自动填满；
- 未经维护者邀请、由 Agent 擅自替他人 Issue 生成的 PR；
- 一个 PR 打包了多个互不相关的改动（请拆分为独立 PR）；
- 触碰 Gotero 架构红线（如引入 WebView / 隐藏浏览器窗口）或未跑通必跑验证门禁；
- 向代码仓提交宣发物料、大体积截图或原型画板文件。

---

## 2. 提交前先看架构红线

Gotero 的长期架构裁决记录在 [`docs/adr/`](docs/README.md) 与 [`AGENTS.md`](AGENTS.md)，任何贡献都不能突破以下底线：

1. **禁止 WebView / 隐藏浏览器窗口 / 网页 DOM 界面（[ADR-0002](docs/adr/0002-no-webview-native-ui-redline.md)）**
   - 所有主界面、阅读器、弹窗与插件面板一律用 `mygo/ui` 原生绘制；不得引入 `NewWebView`、`ui.WebView`、`LoadURL`/`LoadHTML`/`SetFrontend` 或带 `URL`/`Hidden`/`Page` 的 `WindowOptions`。
   - 本规则由根目录 [`redline_test.go`](redline_test.go) 机械校验。
2. **`mygo v0.11.1` 控件 Key 规则**
   - 带状态控件（`Checkbox`、`Radio`、`Select`、`TextInput`、`TextArea`、`Button` 等）必须在构造前通过 `c.Key(...)` 传 Key，禁止构造后链式调用 `.Key(...)`。
3. **不破坏用户数据与旧引用键**
   - 涉及 Zotero 迁移、附件搬运、同步或引用键生成的改动必须严格只读或可回滚，绝不删除/篡改用户原有 Zotero 目录。
4. **插件开发遵循双轨策略（[ADR-0003](docs/adr/0003-zotero-plugin-dual-track-strategy.md)）**
   - 涉及文件搬运、核心导入、引用键或重型网页界面的功能做纯 Go 内置；长尾逻辑插件优先补齐通用 `internal/xpi/` 接口。
5. **代码仓卫生**
   - 不提交宣发文案/卡片、大体积截图（`screenshots/` 已忽略）或原型画板（`.ryugi/`）。

---

## 3. 开发与提交流程

1. **先查重**：提交 Issue 或 PR 前，先搜索 Open 与 Closed 的 Issues / PRs，确认没有重复或已有进行中的方案。
2. **大改动先开 Issue 讨论**：新功能、界面改版或涉及架构/数据格式调整的改动，请先开 Feature Request 说明问题与备选方案，达成一致后再写代码；界面改版需附带可核查的渲染测试断言或原型/截图对比。
3. **一个 PR 只做一件事**：从最新 `master` 切出描述性分支，保持 diff 聚焦且可独立回滚。
4. **跑通必跑验证门禁**：

```bash
# 1. 文档与路径防撞车门禁（改动 docs/、AGENTS.md 或根目录文档必跑）
go test -count=1 ./internal/doccheck

# 2. 零 WebView 架构红线检查
go test -count=1 .

# 3. 静态检查与核心测试（排除 third_party/）
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store
```

按改动范围补充运行：

```bash
# 涉及 PDF 渲染、阅读器、Word 集成或 OCR
go test -count=1 ./internal/pdf/... ./internal/nreader ./internal/wordint ./internal/ocr

# 涉及浏览器扩展「Gotero 抓取」
cd extension && npm test
```

5. **按模板如实填写 PR**：完整填写 [`.github/PULL_REQUEST_TEMPLATE.md`](.github/PULL_REQUEST_TEMPLATE.md)，包括真实命令输出与人类亲手撰写的摘要，确认通读完整 diff 后再提交。

---

## 4. 许可证声明

向 Gotero 提交代码即表示你同意你的贡献依据仓库当前的 **GNU Affero General Public License v3.0（AGPL-3.0）** 许可发布（详见 [`LICENSE`](LICENSE)）。
