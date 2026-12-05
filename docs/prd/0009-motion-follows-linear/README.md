---
id: PRD-0009
title: 界面动效照 Linear：浮层出入场、悬停移出淡出、重复按钮并一
status: done
date: 2026-12-04
adrs:
  - ADR-0002
  - ADR-0008
---

# PRD-0009: 界面动效照 Linear：浮层出入场、悬停移出淡出、重复按钮并一

## 1. 目标与非目标

- **目标**：
  1. 弹窗、提示框、Popover 都有统一的出入场，数值照 Linear。
  2. 悬停改成移入瞬切、移出 150ms 淡出，全应用一致。
  3. 把各文件里各写一份的安静按钮换成标准 `ui.Button`。
- **非目标**：
  - 不改 AI 问答的流式输出与状态机（PR #46，`internal/app/reader_ai*.go`）。
  - 不改任何颜色、尺寸、圆角、字号，只加动效。
  - 不给选中态、按压、侧栏切换加动画，Linear 这几处都是瞬切。

## 2. 现状与问题

- 改动前，`internal/` 下没有任何 `Transition`、`AnimateColor` 或 `AnimatePose` 调用。浮层全靠 mygo 内置的 `ui.Modal`（22 处）、`ui.AlertDialog`（24 处）、`ui.Popover`（9 处），三者在 mygo v0.11.1 里都没有出入场。
- 158 处 `Hovered()` 读取散在 66 个文件里，悬停底色全部瞬切。像 `captureQuietButton` 这样的安静按钮（`Padding(5, 9).Radius(6)` 加 `settingsRowLabel` 字号），在多个文件里各写一份。
- 实测（`motion_test.go` 前身的探针）发现，mygo 的 DialogBase 遮罩和面板在同一帧建出来，挂在面板上的 Enter 不会播放，只有最外层遮罩的会。所以弹窗的变暗层要单独拆出去，缩放挂在遮罩上。

### 数值出处（2026-12-04 抓取 linear.app 生产包）

| 交互 | 数值 | 出处 |
| :--- | :--- | :--- |
| 悬停 | 移入 0ms，移出 150ms | `style-BmShVhr8.css`：`--speed-highlightFadeIn:0s; --speed-highlightFadeOut:.15s` |
| 菜单与弹窗 | spring 刚度 2500、阻尼 100，从 opacity 0、scale .98 进场 | `startup-root.CSyeNHsW.js`：`getContextualMenuSpringConfig=e=>({tension:e?1500:2500,friction:100,…})`，`initial:{opacity:0,scale:.98}` |
| 选中 | 瞬切 | `style-*.css` 选中态只有 background-color，没有 transition |
| 减弱动效 | spring 直接到终点 | `(prefers-reduced-motion: reduce) … immediate` |

画板对比稿见 ryugi `html/gotero-motion`（不入库，按 AGENTS.md 红线 4）。

## 3. 分波次施工计划

详见同目录 `tasks.json`，由 `go test ./internal/doccheck` 机械校验路径隔离与依赖顺序。

- WP-1（已完成，Opus）：`internal/app/motion.go` 定数值和入口，44 个文件改用 `margin*` 浮层，`captureQuietButton` 改成转发到 `quietButton`，并补 `motion_test.go`。
- WP-2（已完成，Sonnet 5.5 三组并行）：85 处只由悬停决定底色的元素接上 `hoverFade`；底色还受选中、当前项、激活、拖拽目标影响的约 40 处按 ADR-0008 保持瞬切，没加。`view_edit.go` 里自绘的条目类型下拉也补上了 `motionOverlay`。
- 安静按钮（`settingsQuietButton`、`termQuietButton`、`jrankQuietButton`、`captureQuietButton`、`quietButton`）owner 定为不另做一套：29 处调用全部换成标准 `ui.Button`，和「更改…」等 220 处标准按钮一致，5 个 helper 删除。悬停淡出断言改挂在 `settingsDisclosureRow` 上。
- WP-3（已完成，Opus）：`internal/app/motion_select.go` 用 `ui.SelectBase` 搭出 `marginSelect` 和工具栏用的 `marginToolbarSelect`，停稳后与 `ui.Select` 逐像素一致，只多了弹出层进出场和触发器的悬停淡出。
- WP-4（已完成，Sonnet 5.5）：38 处 `ui.Select` 换成 `marginSelect`，`note_editor.go` 工具栏里那处换成 `marginToolbarSelect`，纯机械替换。

## 4. 整体验收标准

- [x] 浮层出入场统一，停稳后不再要帧，减弱动态效果下不缩放。
- [x] 提示框保留原生行为：点遮罩不关，Escape 返回 `ui.AlertDismissed`，默认按钮有焦点。
- [x] 下拉选择的弹出层有同一组进出场，外观与键盘行为和 `ui.Select` 一致（WP-3）。
- [x] 全应用的下拉选择都换成 `marginSelect`（WP-4）。
- [x] 全应用悬停都是移入瞬切、移出淡出，带选中态的元素除外（WP-2）。
- [x] 安静按钮全部换成标准 `ui.Button`，不再另写一套。
