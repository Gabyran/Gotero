---
id: PRD-0004
title: 页边 Marginalia 设计语言：设置窗卡片行改版与文库列表单元格 v2
status: in_progress
date: 2026-12-04
adrs:
  - ADR-0001
  - ADR-0002
---

# PRD-0004: 页边 Marginalia 设计语言：设置窗卡片行改版与文库列表单元格 v2

## 1. 目标与非目标

- **目标**：按 owner 已确认的高保真画板（ryugi 画板 `artboard/gotero-design-language`，截图随派单附带，不进仓库），把设置窗 15 个分区改成「宋体页标题 + 卡片行」，侧栏改成 kero 式自绘导航，全局主题换成墨蓝纸色；文库条目列表的选中行、阅读进度、状态、评级、期刊分区、被引次数六种单元格换成 v2 画法。
- **非目标**：AI 问答分区、迁移回执与「从其他工具导入模型配置」（归插件迁移分支）；不引入任何自绘控件库或 WebView（ADR-0002）；不改偏好键名与存储格式；不删除任何用户偏好，只改它在界面上的位置和样子。

## 2. 设计语言（所有工作包共用）

### 2.1 主题色板（填进 `ui.Theme`）

| 字段 | 浅色 | 深色 |
| :--- | :--- | :--- |
| Background | `#fbfbf9` | `#16181c` |
| Surface | `#ffffff` | `#22252b` |
| SurfaceHover | `#f4f3ef` | `#2a2d34` |
| SurfacePressed | `#e8e7e1` | `#343841` |
| Border | `#dcdad3` | `#3a3e47` |
| Text | `#111318` | `#ecebe6` |
| TextMuted | `#7b8291` | `#858a95` |
| Accent（默认墨蓝） | `#1d3557` | `#9db8dc` |
| AccentText | `#ffffff` | `#0f1a2b` |
| Danger | `#a3271b` | `#f08a7b` |
| Warning | `#b06a1b` | `#e0a458` |
| Success | `#2f7a4b` | `#6dbb88` |
| Margin（页边色，不在 Theme 里，用 `.Background()` 单独铺） | `#f3f2ee` | `#1c1e23` |

主题色预设换成六支墨色：`#1d3557` 墨蓝、`#2f5d62` 黛青、`#3c6e47` 松绿、`#8a5a2b` 赭石、`#5b3a6b` 紫檀、`#3f4450` 石墨。用户已经存过的 `appearance.accent` 原样生效，只换默认值。

### 2.2 设置窗版式

- 侧栏宽 180，内边距 10，项间距 2，底色 Margin，右边 1px Border。三组：第一组不带组名（常规、外观、快捷键、菜单管理、高级），「文库」（同步、浏览器扩展、标签、引用、导出、期刊分区、被引次数），「阅读」（阅读器、翻译、术语库）。组名 12px 半粗 TextMuted。
- 侧栏项高 32、左右内边距 8、圆角 8、图标 15 与文字间距 9；图标平时 TextMuted。选中项：Surface 底 + 1px Text@9% 细圈 + 轻阴影，字重 500，图标变 Accent；侧栏有键盘焦点时细圈换成 Accent@45%。↑/↓ 在分区间移动。
- 图标：浏览器扩展 `puzzle`、翻译 `languages`、术语库 `book`、快捷键 `keyboard`，其余照旧，不再出现两个分区共用一个图标。
- 内容区内边距上 22、左右 28、下 28。页头：标题用宋体（`Font("Songti SC")`，带回退），20px 半粗；下面一句说明 12px TextMuted，间距 4。
- 分组小标题（cap）12px 半粗 TextMuted，上 20 下 6；右侧可放一个安静按钮或计数。
- 卡片：Surface 底、1px Border、圆角 10；行与行之间 1px 分隔线（Border 与 Surface 七三混）。行内边距 9/14，最小高 40，间距 12；左边标签 13px，下面可有 12px TextMuted 说明；控件靠右。标签后面不加冒号。
- 开/关类设置一律用右侧 `ui.Switch`；勾选框只留给多选清单。`ui.Segmented` 容器底色用 Margin。

### 2.3 文库列表单元格 v2

- 选中行：`ListState.SelectionColor = Accent@12%`，列表失焦时用 `Text@6%`；单元格保持各自的颜色，不再整行反白；不画左侧竖条。
- 阅读进度：照搬 Ethereal Style（owner 2026-12-04 定）：整行阅读热力图、默认朱砂、浓淡三档，已由 heatmap-design-tokens 分支并进 base，本 PRD 不再重画。进度列与标题下进度线保持现状，只把选中行上改成 AccentText 的分支去掉（选中行不再反白）；`reader.progressTitleBar` 开关照常显示。
- 状态：高 18、圆角 5 的小标签，底色为标签色 14%；没有状态的行悬停时显示「+ 状态」。
- 评级：只画实心星，墨色；悬停时补出空星，鼠标所在位置显示琥珀色预览星。
- 期刊分区：单色墨阶药丸。Q1、1 区、CCF A 实底；Q2 淡底；Q3/Q4 与国内榜单描边；预警期刊红描边加三角；查询中画骨架条。
- 被引次数：千分位、等宽数字、右对齐；「次」只写在表头（列名「被引」）；没有数据写「—」。

## 3. 现状与问题

逐页问题清单见画板 `r4-audit`，摘要：所有分区没有页标题；控件散在白底上没有分组；开关和勾选框混用；侧栏 15 项平铺且两对分区共用图标；主色亮蓝 `#2563eb` 与纸色、宋体不搭；标签带冒号、控件左对齐。现有代码入口：`internal/app/settings.go`（窗口与侧栏）、`internal/app/settings_panes.go`（常规/导出/引用/阅读热度/高级）、`internal/app/appearance.go`（主题与外观页）、`internal/app/view_main.go`（列表）、`internal/app/progress_cell.go`、`internal/app/heat_ui.go`、`internal/app/columns_es_cell.go`、`internal/app/jrank.go`、`internal/app/cited.go`。

## 4. 分波次施工计划

详见同目录 `tasks.json`。base 上先放一版最小的 `settings_kit.go`，函数签名定死，WP-1 在此基础上细化样式。第 1 波十个包同时开工：WP-1 设置窗骨架与主题、WP-2 列表单元格 v2、WP-3 到 WP-10 各改一个分区（快捷键、菜单管理、标签、同步、浏览器扩展、翻译、术语库、被引次数），互不撞文件。第 2 波是和第 1 波撞文件的三块：外观（WP-11）、常规收尾与阅读器/导出/引用/高级（WP-12）、期刊分区（WP-13）。第 3 波 WP-14 补 WP-12 范围外的阅读器下半页（批注颜色、文库里的批注、阅读热度）、引用页合并快速复制、高级页连接状态；阅读热度只在新文件里重画设置行，不动 `heat_ui.go`，避免和热力图 token 分支撞车。

共享测试文件（`i18n_test.go`、`ux_shots_test.go`、`ui_preview*_test.go`、`es_shots_test.go`）不归任何一个包；改版让这些测试里的旧文案断言失败时，在交卷报告里写明，由总装统一修。

英文文案：每个工作包把新增 `tr()` 文案写进自己的 `internal/i18n/locales/en-US.ui-<wp>.json`（加载器会合并 `en-US.*.json`），不改 `en-US.json`，避免同波次撞车；总装时再并回主文件。

## 5. 整体验收标准

- [ ] 15 个分区都有宋体页标题与一句话说明，内容全部进卡片，开关统一在右
- [ ] 侧栏三组、图标不重复、选中态照 kero 画法、↑/↓ 可切换
- [ ] 默认主题为墨蓝纸色，深色模式同样成立；用户已存的主题色不受影响
- [ ] 列表六种单元格照 2.3 画，选中行不反白
- [ ] 所有带状态控件构造前 `c.Key(...)`（mygo Key 规则）
- [ ] `go vet`、`./internal/app ./internal/xpi ./internal/store ./internal/i18n` 测试全绿，每个包补 `ui.NewTester` 断言
