---
id: PRD-0005
title: 页边 Marginalia 设计语言：首页主窗口外框、左栏与右侧详情栏
status: in_progress
date: 2026-12-04
adrs:
  - ADR-0001
  - ADR-0002
---

# PRD-0005: 页边 Marginalia 设计语言：首页主窗口外框、左栏与右侧详情栏

## 1. 目标与非目标

- **目标**：把文库主窗口照 owner 已确认的画板（ryugi `artboard/gotero-design-language`，`main` 页「A · 标题用衬线」与 `cells` 页「整窗套上新单元格」，截图随派单附带，不进仓库）改完。PRD-0004 只改了设置窗和六种列表单元格，主窗口的标签条、工具栏、左栏、表头、右侧详情栏、状态栏还是旧样子，owner 评价「首页差的有点远」。
- **非目标**：不动列表单元格（PRD-0004 WP-2 已做）；不动阅读进度/热力图画法（owner 定照搬 Ethereal Style）；不动期刊分区药丸和 `jrank.go`（PRD-0004 WP-13 在改）；不改偏好键、数据和业务逻辑；不引入 WebView（ADR-0002）。

## 2. 画法（照画板，色值沿用 PRD-0004 2.1 的 Theme 与 `marginColor`）

页边色（Margin）铺在标签条、左栏、状态栏、详情栏右侧的竖排导航上；工具栏、列表、详情栏正文用 Background 纸色。分隔线用 Text@9%（或 Border），不要用实色粗线。

- **标签条**：高 34，Margin 底；当前标签 Background 底、上圆角 7、1px 细边，左图标 + 12px 字；其余标签 TextMuted。
- **工具栏**：高 46，Background 底，下 1px 分隔线。最左是当前范围名，衬线（`settingsTitleFont`）15px 半粗，后跟「6 个条目」12px TextMuted；删掉现在的「gotero」字样。工具按钮 30×28、圆角 6，图标 16、平时 TextMuted、悬停 Fill 底 + Text；带下拉的按钮在图标后跟 11px 小箭头；三组之间用 1×16 竖线隔开（新建分类 / 新建条目▾ / 标识符 / 附件▾ ｜ 定位▾ / 视图组 / 标签 / 生词本 ｜ 新建笔记▾ /「笔记与批注」）。「笔记与批注」是 Fill 底无边框的小药丸。图标统一 TextMuted，不出现彩色（现在的绿色 ⊕ 去掉）。搜索框靠右宽 248、高 30、圆角 6、Surface 底 1px 细边，右端放「⌘F」小键帽。
- **左栏**：宽 212，Margin 底，右 1px 分隔线。顶部 11px 半粗 TextMuted 小标题「文库」。行高 28、圆角 6、左右内边距 8，图标 15 TextMuted，数量靠右 12px TextMuted。「我的文库」顶格，分类缩进 30；「重复条目 / 未分类条目 / 回收站」回到顶格、文字 TextMuted。选中行：Accent@13% 底、Accent 文字和图标、字重 600。不再显示树的展开箭头（分类有子分类时才显示）。
- **标签区**：在左栏底部，上 1px 分隔线；小标题「标签」11px 半粗 TextMuted，右侧 + 和 … 两个 13px 图标。行高 24、12px 字 TextMuted，子标签缩进 34；有颜色的标签 Text 色半粗带 7px 色点。底部「筛选标签」输入框高 28、Surface 底细边。
- **列表表头**：高 32，11px 半粗 TextMuted，排序列用 Text 色加 ↑；下 1px 分隔线。附件列表头用回形针图标，不写「附件」。行之间 1px 分隔线。附件单元格图标改成 TextMuted 的文档图标，不用红色 PDF 图标。
- **状态栏**：高 26，Margin 底，上 1px 分隔线，11px TextMuted。左「6 个条目」，右「2 条笔记 · 3 条批注 · 2 个附件」（批注数用朱砂色，跟热力图同一个色），再右「⌘K 命令　⌘⇧F 快速搜索」，键位用 TextSecondary。右侧不再重复条目数。
- **右侧详情栏**：Background 底，左 1px 分隔线。顶部「信息 / 预览」分段控件（Fill 底、选中 Surface 白底轻阴影），右上地球图标。下面是条目头：先一行 11px TextMuted「期刊文章 · 2023」带 12px 类型图标；再衬线 19px 半粗标题（可编辑行为保持）；再 12px TextSecondary「作者 · *出版物*」（出版物斜体）；再一排 28×26 的 TextMuted 图标按钮（快捷操作）；头部下 1px 分隔线。字段区：小标题「⌄ 信息」11px TextMuted；字段两列，标签列宽 72 右对齐 12px TextMuted，值 12px Text，行高 26；空字段的标签用更淡的色（TextMuted 与 Background 五五混）；DOI 值用 Accent 色单行。去掉作者行前的拖动把手常显（悬停才显示）和日期后的「y m d」常显（悬停或聚焦才显示）。
- **详情栏竖排导航**：宽 34，Margin 底，左 1px 分隔线，按钮 26×26、图标 14 TextMuted；当前分区 Accent@13% 底 + Accent 图标。

## 3. 现有代码入口

`internal/app/view_main.go`（`view` 工具栏行、`sidebar`、`table` 表头、`statusbar`）、`internal/app/library.go`（`libToolbar`、`navLabel`）、`internal/app/search.go`（`quickSearchBar`）、`internal/app/note_editor.go`（`noteButton`）、`internal/app/notes_hub.go`（`notesHubButton`）、`internal/app/reader_tabs_groups.go`（`tabChrome`）、`internal/app/tags_panel.go`（`tagSelector`）；详情栏 `internal/app/view_detail.go`（`detailPane`、`section`）、`internal/app/view_edit.go`（`headerTitle`、`infoEdit`）、`internal/app/item_quick_actions.go`、`internal/app/preview.go`（`paneModeTabs`）、`internal/app/pane_nav.go`（`sectionNav`）。

## 4. 分包

第 1 波两个包并行，互不撞文件，也不撞 PRD-0004 第 2 波：WP-1 外框与左栏（标签条、工具栏、左栏、标签区、表头、状态栏），WP-2 右侧详情栏。共享测试文件（`i18n_test.go`、`ux_shots_test.go`、`ui_preview*_test.go`、`es_shots_test.go`）不归任何包，挂了写进报告由总装修。新增英文文案写 `internal/i18n/locales/en-US.ui-p5-<wp>.json`。

## 5. 验收

- [ ] 1400×800 浅色、深色各一张整窗截图，和画板逐块对得上
- [ ] 标签条、左栏、状态栏、详情栏竖排导航用页边色，工具栏/列表/详情正文用纸色
- [ ] 工具栏范围名和详情标题用衬线；工具栏图标无彩色、分三组
- [ ] 所有带状态控件构造前 `c.Key(...)`
- [ ] `go vet`、`./internal/app ./internal/xpi ./internal/store ./internal/i18n` 测试全绿，每包补 `ui.NewTester` 断言
