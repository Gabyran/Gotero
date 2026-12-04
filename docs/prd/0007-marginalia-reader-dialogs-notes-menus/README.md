---
id: PRD-0007
title: 页边 Marginalia 设计语言：阅读器、独立弹窗、笔记编辑器与右键菜单
status: in_progress
date: 2026-12-04
adrs:
  - ADR-0001
  - ADR-0002
---

# PRD-0007: 页边 Marginalia 设计语言：阅读器、独立弹窗、笔记编辑器与右键菜单

## 1. 目标与非目标

- **目标**：把设置窗（PRD-0004）、主窗口（PRD-0005）、AI 问答（PRD-0006）之外剩下的界面照 owner 2026-12-04 确认的画板改完，然后打 v0.1.0-beta.2。画板在 ryugi `artboard/gotero-design-language` 的 reader / dialogs / notes / menus 页，截图随派单附带，不进仓库。owner 选定：阅读器 r1-a（批注工具留在顶栏）、高级搜索 r2-adv-b（左条件右结果）、导出 r2-exp-a、笔记 r3-note-a（一行细工具栏）、菜单方案 r3-menu-*、更新提示 r2-update-toast。
- **非目标**：不改偏好键、数据库、引用键、附件文件；不动 AI 问答（`reader_ai*.go`、`aichat`，PRD-0006 已合入）；不动列表单元格和主窗口外框；不引入 WebView（ADR-0002）；菜单只改顺序、分组、子菜单和危险项颜色，不改已有菜单项 ID 和中文 Label（PRD-0004 WP-4 菜单管理按 ID 存用户的显隐设置）。

## 2. 画法（色值沿用 PRD-0004 2.1 的 Theme 与 `marginColor`，标题衬线用 `settingsTitleFont`）

### 2.1 阅读器（r1-a）

- **顶栏**：左侧栏开关 ｜ 缩放组 ｜「显示 ▾」｜ 中间 7 个批注工具（高亮、下划线、便签、文字、图片区域、墨迹、橡皮擦），后面只放一个「当前颜色」圆点，点开才出 8 色；右侧查找框、「问答」文字按钮（带图标，打开右栏 AI 问答页签）、内容窗格开关。图标 TextMuted，选中工具 Accent@13% 底 + Accent 图标。
- **显示菜单**：按组排：缩放与适应 ｜ 滚动方式 ｜ 平铺（照源码三项：不平铺 / 奇数页起始（无封面）/ 偶数页起始（有封面））｜ 主题 ｜ 拆分视图 ｜ 打印。
- **页内查找（⌘F）**：查找条显示「第 2 处，共 4 处」，上一个/下一个、选项、关闭；无结果显示「没找到」。
- **深色**：纸面用中性灰（不是纯黑也不偏蓝），页面阴影减弱。
- **选中文字弹出框**：图标下带字：高亮、下划线、评论、复制、翻译、问问、⋯。「问问」把选中文字带进右栏 AI 问答页签（只负责打开页签并带上原文，问答本身是 PRD-0006 的）。
- **左侧栏**：页签带文字（缩略图 / 目录 / 批注），批注页签带数量。筛选按钮挪到搜索框旁边。批注卡片平时只显示颜色条、页码、正文、评论；点中才出操作；删除收进 ⋯ 并二次确认。

### 2.2 独立弹窗（r2）

所有独立窗口（高级搜索、导出、生成参考文献、合并重复、关于、Word 三个对话框）先套 `a.styledTheme`，现在它们是默认亮蓝。底部按钮行统一：次要按钮左、主按钮右，主按钮 Accent 实底。

- **高级搜索 r2-adv-b**：左栏放条件（匹配全部/任一、条件行、加一行、子分类/父条目选项），右栏实时显示结果和数量；底部「保存为已保存搜索」。空条件、无结果、保存命名、深色几个状态按 r2-adv-a-fresh / none / save / dark 的文案和画法，套到 B 的两栏里。
- **导出 r2-exp-a**：格式列表 + 右侧该格式的选项；附带文件、无条目、出错三种状态照 r2-exp-a-files / none / err。
- **生成参考文献**：r2-bib-a（含引文模式、空状态、深色）。
- **合并重复**：r2-merge-a（含无重复空状态、深色）。
- **Word 对话框**：插入引文 r2-cite-a（含空、深色）、文档偏好 r2-wprefs-a、编辑参考文献 r2-wbib-a。
- **关于**：r2-about-a（含检查更新出错 r2-about-a-err、开发版 r2-about-a-dev、深色）。
- **更新提示**：r2-update-toast，主窗口右下角小卡片：新版本号、一句说明、「稍后」「查看并更新」。

### 2.3 笔记（r3-note-a）

- 笔记编辑器：一行细工具栏；标题用衬线；顶部「‹ 上级条目」链接回父条目；引用块显示高亮原文、出处（页码）、朱批评论；底部状态行显示批注数 · 附件数 · 字数。编辑时右栏宽 420。
- 笔记中心（notes hub）：筛选放一行；色点 10px，不要装饰小条；日期一行放下。
- 笔记行右键菜单减到 4 项。

### 2.4 菜单（r3-menu-*）

照 Finder 分组，删除类放最底且红字：条目菜单 27 项减到 19（「更新数据 ›」「文字与翻译 ›」做成子菜单）；「删除分类和条目」单独一组红字；批注菜单 5 组并成 4 组；菜单栏「新建笔记 ›」合并笔记入口，搜索和命令面板移到「编辑」，「视图」重排。快捷键沿用现有 keymap，不新增也不改键。

## 3. 现有代码入口

阅读器 `reader_native_chrome.go`（`toolbar`、显示菜单）、`reader_sidebar.go`（本 PRD 从 `reader_native_chrome.go` 原样拆出：`sidebar`、`thumbs`、`annotList`）、`reader_popup.go`、`reader_find.go`、`reader_dark.go`、`reader_themes.go`、`reader_info.go`；弹窗 `advsearch*.go`、`savedsearch_*.go`、`export*.go`、`create_bib*.go`、`duplicates.go`、`merge_pane.go`、`about_window.go`、`updater.go`、`word_dialog*.go`；笔记 `note_*.go`、`notes_hub.go`、`reader_notes*.go`；菜单 `app.go`（菜单栏）、`menu_items.go`、`item_menu_plan.go`、`item_*_menu.go`、`library.go`（分类菜单）、`reader_annot_menu.go`、`reader_canvas_menu.go`、`reader_tabs_menu.go`、`file_menu.go`、`view_menu_options.go`。

## 4. 分包

第 1 波 8 个包并行，`allowed_paths` 互不重叠。共享测试（`i18n_test.go`、`ux_shots_test.go`、`ui_preview*_test.go`、`es_shots_test.go`）不归任何包，挂了写进报告由总装修。新增英文文案写 `internal/i18n/locales/en-US.ui-p7-<wp>.json`。需要改白名单外的文件时，不改，写进报告的 contract_gaps。

## 5. 验收

每包用 `ui.NewTester` 断言画板上的关键文案和结构，浅/深各存一张截图到已忽略的 `screenshots/`，与画板截图并排自查；`tasks.json` 的 verify_cmds 全绿。全部合入后总装跑全量门禁，再发 v0.1.0-beta.2。
