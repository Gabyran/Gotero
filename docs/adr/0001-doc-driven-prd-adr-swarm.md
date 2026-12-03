---
id: ADR-0001
title: 仓库级 ADR 仲裁表、PRD 施工图与 doccheck 机械门禁
status: accepted
date: 2026-12-02
owners:
  - gabyran
---

# ADR-0001: 仓库级 ADR 仲裁表、PRD 施工图与 doccheck 机械门禁

## 背景与问题

Gotero 已演进为包含 47 个 `internal/` 子包、470+ UI 文件与多路并行的桌面客户端。此前设计裁决散落在聊天会话、commit message、代码注释与记忆库中，出现三类典型漂移：

1. 无法一眼回答「某条架构约束现在是否依然算数」（例如阅读器桥接、WebView 红线、插件双轨边界）；
2. 多 Agent / 多 worktree 并行推进时，缺乏文件级写入边界声明，容易在共享目录（尤其是 `internal/app/`）撞车；
3. 文档引用的源码路径随重构失效，变成陈旧文档。

## 决策

在仓库内建立三层文档与机械校验体系：

1. **`docs/adr/` 作为仓库仲裁表**：一条长期架构裁决一个文件（`NNNN-slug.md`），状态为 `proposed | accepted | deprecated | superseded`。旧决策废止必须通过新 ADR 的 `superseded_by` 正式声明，禁止默默在代码里推翻。
2. **`docs/prd/` 作为需求与 Swarm 施工图**：每个产品阶段一个目录（`NNNN-slug/README.md` + `tasks.json`），将需求拆解为带 `wave`、`owner_role`、`depends_on`、`allowed_paths`、`existing_refs`、`acceptance`、`verify_cmds`、`rollback` 的可执行工作包（WP）。
3. **`internal/doccheck/` 作为机械门禁**：零外部依赖的 Go 测试包（`go test ./internal/doccheck`），强制校验：
   - ADR / PRD frontmatter 必填字段、编号唯一性及状态枚举；
   - `superseded_by` 目标存在，且 `ready`/`in_progress` PRD 不得继续引用已 `superseded` 的 ADR；
   - `tasks.json` 的 `existing_refs` 在仓库中经 `os.Stat` 真实存在；
   - 工作包依赖 DAG 无环且满足 `dep.wave <= wp.wave`；
   - 同仓库同波次活跃 WP 及跨活跃 PRD 正在执行的 WP 之间，`allowed_paths`（支持目录前缀与 `*`/`**`/`?` 通配符）不得有交集。

## 后果与边界

- **收益**：ADR 回答「规则是否有效」，PRD + `tasks.json` 回答「谁在什么波次改哪些文件、怎么验收」，`doccheck` 把防撞车和路径防漂移变成自动化单测。
- **代价**：新增或重构长期能力前需先补齐或更新对应文档，并维护精细的 `allowed_paths`（避免直接写宽泛的 `internal/app/` 阻断并行）。
- **机械门禁**：`go test -count=1 ./internal/doccheck`，后续纳入 PR/master CI 必跑项。
