---
id: ADR-0003
title: Zotero 社区插件双轨兼容策略（纯 Go 内置 vs XPI 运行时）
status: accepted
date: 2026-12-02
owners:
  - gabyran
---

# ADR-0003: Zotero 社区插件双轨兼容策略（纯 Go 内置 vs XPI 运行时）

## 背景与问题

Zotero 用户迁移成本最高的部分是社区插件生态。Gotero 既已内置了十余个高频插件的核心功能（期刊分区、被引次数、划词翻译/术语库/生词本、Ethereal Style 视图/热力图、基础引用键与 `.bib` 自动导出、OCR、12 色批注、MCP 等），也具备基于 `goja` 的 `.xpi` 插件运行时（`internal/xpi/`）。后续继续补齐社区插件生态时，必须有清晰的分流标准，避免一边重造轮子、一边为单个 `.xpi` 写脆弱特例。

## 决策

### 1. 双轨分流三条硬标准

满足以下任一条的能力，做**纯 Go 内置**：
- 界面依赖浏览器内核 / PDF.js 内部对象才能绘制；
- 会批量搬运附件文件、改写引用键、介入导入流程等「出错难恢复」的数据操作；
- 原版插件体量过重且自带私有数据库/HTTP 服务（如 Better BibTeX 29MB `.xpi`）。

以逻辑为主、界面仅为菜单/列表列/信息行/表单设置页、且依赖上游随网站改版维护的长尾插件，走**补强 `internal/xpi/` 通用运行时**，优先补「一处能救活一批插件」的公共接口。

### 2. 具体插件/能力裁决清单

| 插件 / 能力 | 路线 | 核心架构要点 |
| :--- | :--- | :--- |
| **Better BibTeX 进阶** | 纯 Go 内置 | `internal/citekey` 增加 BBT 公式子集解释器（默认公式与现行 `Base()` 严格一致，旧键不动）；`internal/bibtex` 补 LaTeX 特殊字符转义；`internal/connector` 挂 `/better-bibtex/json-rpc` 与原生快速选引文框 `/better-bibtex/cayw`。 |
| **Find PDF 自定义源** | 纯 Go 内置 | 兼容 Zotero 原生 `extensions.zotero.findPDFs.resolvers` JSON 格式；EZProxy 仅做 IP 场景 URL 改写，需登录走系统浏览器 + Connector。 |
| **外部归档（存储 → 外链）** | 纯 Go 内置 | 复用 `internal/attachname` 增子目录模板；严格「先复制 → 校验大小与哈希 → 更新库为相对路径 → 删除源文件」四步事务并落撤销日志；原版 ZotMoov `.xpi` 仍保留兼容。 |
| **导入实时查重弹窗** | 纯 Go 内置 | 在原生导入与 Connector `saveItems` 路径复用 `duplicates.go` 与 `MergeItems`；若用户已启用 Zoplicate `.xpi` 则内置弹窗自动让位。 |
| **PDF 参考文献解析（Zotero Reference）** | 纯 Go 内置 | 基于自有 PDF 文本层提取 References/参考文献段，调用 Crossref/OpenAlex 匹配 DOI 并查本地库，在阅读器侧栏新增原生标签页。 |
| **Jasminum（茉莉花）** | 拆分双轨 | 中文人名拆合、日期/期刊清理、知网学位论文目录大纲（扩展 `outline_detect.go`）做纯 Go 内置；因原版知网抓取依赖 `HiddenBrowser` 触碰 [ADR-0002](0002-no-webview-native-ui-redline.md)，知网元数据抓取同样改为纯 Go 内置。 |
| **按封面识别拆分 / 合并 PDF** | 纯 Go 内置（独立能力） | 按页面视觉特征（高图占比、少字、尺寸突变）给出候选封面，人工确认后拆分或合并，强制保留原文件。 |
| **Actions & Tags** | 保留原版 XPI | 不重造脚本规则引擎；补齐 Gotero 侧缺失的 Notifier / 阅读器事件触发源，并通过补齐 `tree` / `VirtualizedTable` / `Dialog` 改善设置页渲染。 |
| **阅读器插件扩展点** | 补强 XPI 运行时 | `Zotero.Reader.registerEventListener` 按「右键菜单 → 选区弹窗/批注卡片头 → 工具栏」桥接到 `nativeReader`；通过 `readerExt` 接口解耦，严禁 UI 线程同步阻塞等 JS（沿用快照超时与 generation 丢弃策略）；无监听器时零开销；保留假 doc 防止只挂监听器的插件崩溃。 |

## 后果与边界

- **收益**：既能保证 BBT、文件归档、中文文献、阅读器体验的原生流畅与数据安全，又能持续兼容 Reading List、ShortDOI、Notero、Zoplicate、ZotMoov、Actions & Tags、MarkDB-Connect、PDF2zh 等社区 `.xpi`。
- **代价**：阅读器插件选区弹窗结果可能晚于原生工具条 1–2 秒到达；重度网页型插件明确不支持。
- **回滚点**：阅读器桥接挂在偏好开关之后；BBT 公式默认不改已有旧键；外部归档初期仅手动触发并保留撤销日志。
