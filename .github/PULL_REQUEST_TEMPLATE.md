<!--
提交前请逐字阅读本模板（同时见根目录 CONTRIBUTING.md）。
任何必填项留空、夹带多个无关改动、或没有真实人类参与证据的 PR 将不经审查直接关闭。

**本仓库不接受未经维护者邀请、由 Agent 擅自替他人 Issue 跑出来的 PR**（哪怕你的
人类协作者也遇到了同样问题）。请先在对应 Issue 下补充复现或讨论，不要直接丢 PR。

BEFORE SUBMITTING: Read every word of this template and CONTRIBUTING.md.
PRs that leave required sections blank, bundle unrelated changes, or show no
evidence of human involvement will be closed without review. Unsolicited
agent-written PRs for someone else's issue will be closed.
-->

## Who is submitting this PR? / 提交者与 AI 披露（必填）

<!-- 必填，留空直接关闭。我们默认很多 PR 借助了 Agent，请如实填写；纯人工编写请在
     模型/工具栏填「无（纯手写）」。 -->

| Field / 项目 | Value / 填写内容 |
| :--- | :--- |
| Model + version / 模型与版本 | |
| Agent harness / 工具与版本（如 Claude Code、Codex、Cursor） | |
| Human reviewer who inspected this diff / 复核并审批该 diff 的人类 | |

人类最初提出的需求原文 / What the human asked for (verbatim, or note "handwritten"):
<!-- 尽量贴近原话；如果是人工手写未使用 Agent，直接说明即可。 -->

## Human-authored summary / 人类亲手撰写的摘要（必填，200 字以内）

<!-- 必须由真实的人类用自己的话写清：为什么需要这个 PR，以及提交前你亲手验证了什么。
     如果是 Agent 代提，这一段必须由你的人类协作者本人撰写，严禁由 Agent 代写。 -->

## What problem does this solve? / 解决什么问题？

<!-- 描述你真实遇到的具体问题：你在做什么、哪里出错了、实际现象与期望行为是什么。
     「优化一下」「重构代码」不是有效的问题陈述。 -->

## What does this PR change? / 改了什么？

<!-- 1–3 句话说明具体改动内容（what，不要重复上面的 why）。 -->

## Alternatives considered / 考虑过哪些替代方案？

<!-- 在定下当前方案前评估过哪些做法、为什么没选它们？如果没评估过请如实说明。 -->

## Single-purpose check / 是否只做了一件事？

<!-- 如果夹带了多个无关改动，请立刻拆成多个 PR。打包无关改动的 PR 将直接关闭。 -->
- [ ] 本 PR 只包含一个明确主题，没有夹带无关重构或顺手改动

## Existing PRs / 查重

- [ ] 我已检索 Open 与 Closed PRs，确认没有重复提交
- Related Issues / PRs: <!-- #number，或填写 none found -->

## Verification / 实测与门禁证据（必填）

<!-- 粘贴你实际跑过的命令及结果摘要，不能只写「测过了 / It works」。
     涉及界面交互或布局变动时，请补充 ui.NewTester 渲染断言或截图说明。 -->

- [ ] （涉及行为变更 / Bug 修复 / 守卫规则）已按 TDD 先红后绿两步提交（附 Red / Green commit SHA），未在实现提交中放宽测试预期
- [ ] `go test -count=1 .`（零 WebView 红线与仓库 TDD 守卫检查）
- [ ] `go list ./... | grep -v third_party | xargs go vet`
- [ ] `go test -count=1 ./internal/app ./internal/xpi ./internal/store`
- [ ] （如改动 PDF / 阅读器 / Word / OCR）`go test -count=1 ./internal/pdf/... ./internal/nreader ./internal/wordint ./internal/ocr`
- [ ] （如改动 `extension/`）`cd extension && npm test`

测试平台与实际验证记录（OS / Go 版本 / 手动验证步骤）：

```
粘贴关键命令输出或手动验证结果
```

## Redlines & Human review / 红线与人工最终确认（必填）

- [ ] 遵守零 WebView 红线（`redline_test.go`），未引入 WebView 或隐藏浏览器窗口
- [ ] 遵守 MyGo 1.0 保留式 Signal / Key 规范（禁止整窗 `ui.Dynamic` 重挂载，动态集合与分支统一使用 `ui.For`、`ui.DynamicOn` 或 `.Key(k)`）
- [ ] 禁止编写代码注释（仅保留 `//go:*` 编译器/工具指令与 `#!` shebang），以清晰命名、短函数与测试/PR 表达意图
- [ ] 未向代码仓提交宣发物料、大体积截图或原型画板
- [ ] **一名真实的人类已完整通读本次提交的全部 diff，并对内容负责**

<!--
STOP：如果上面最后一项「人类已完整通读全部 diff」没有真实完成，请不要提交此 PR。
-->
