# Changelog

本文件记录 Gotero 的版本变更。所有记录均严格对照当前 `master` 分支已合入代码；尚未合入或处于规划阶段的后续特性不列入已发布变更中。

## [0.1.0-beta.4] - 2026-12-05（阅读模式双语对照、插件管理与性能优化）

### 阅读模式与沉浸式双语对照
- **PDF 原生重排阅读模式**：从 PDF 文本层按坐标与字号还原标题、段落、表格/图原图裁切、跨页目录与参考文献节，复用流式阅读器主题、字号与页宽设置；原生 PDF 工具栏提供「原版 / 阅读 / 双语」三格切换（关闭双语开关后仅显示「原版 / 阅读」）。
- **沉浸式段落双语对照（#47）**：译文以浅底色卡片插在原文段落正下方，原文保持不动；复用「AI 问答」模型服务与 magpie 式模型选择器，支持原语言自动检测 ⇄ 目标语言（跳过已是目标语言的段落）、1–8 并发批翻、数据目录本地缓存与断点续翻、失败段落重试、表格与目录整体翻译、跳过参考文献，以及悬停复制 / 编辑 / 重新翻译 / 删除。

### 设置窗插件整合与内置功能统一开关
- **「插件」迁入设置窗**：新增 `设置 → 插件` 分区（`工具 → 插件…` 与命令面板直达），按「已安装插件」与「内置功能」两张卡片集中管理，不再另开独立小窗。
- **13 项内置功能一键开关**：涵盖期刊分区、被引次数、划词与条目翻译、双语对照、术语库、生词本、AI 问答、文字识别（OCR）、阅读热度与进度、关系图谱、文献矩阵、笔记与批注汇总、AI 工具连接（MCP）；关闭只隐藏界面入口、不删用户数据，并在对应设置页顶部提供双向同步总开关。
- **XPI 插件详情升级**：读取 `manifest.json` 简介、作者、主页与包体积，具名展示列表列、菜单、条目面板、设置页与后台监听；支持在插件卡片内直接点击切换列表列显隐、查看具体缺失接口芯片并一键复制诊断信息。

### 同步、Word 集成与界面体验
- **云同步扩充**：WebDAV 新增 InfiniCLOUD 与主流服务商预设、Digest 认证及卡顿检测；新增 S3 兼容对象存储同步（支持 Cloudflare R2、AWS S3、Backblaze B2、腾讯云 COS 及 MinIO 等自建服务）。
- **Word 引文与交互抛光**：支持原生 Word 双向引文跳转与 DOI 链接，在引用设置页提供 Word 插件入口；动效节奏对齐 Linear，优化下拉选择动效与统一按钮样式；重构 AI 问答流式状态机（`aiRun`），修复重开文档 AI 页缓存未失效及 GUI OCR 结果写入全文索引问题。

### 性能与内存大幅优化
- **扫描版 PDF 提速**：优化扫描版 PDF 解码、下采样、缓存与绘制链路，翻页与缩放响应大幅提升。
- **全链路内存瘦身与 CI 修复**：显著压降 Goja 运行时、XPI 插件、SQLite 存储、检索与 PDF 缓存的常驻内存占用，并修复跨平台测试、竞态与打包问题。

## [0.1.0-beta.3] - 2026-12-04（高速 OCR、统一 CLI/MCP 热更新与内存减负）

### 文字识别（OCR）加速与本地模型
- **原生 OCR 全链路提速与内存预算**：macOS 改用无头多进程 + 共享内存池绕开系统 Vision 串行锁，扫描版 JPEG/JP2 裸流直出免重采样，并按物理内存自动封顶并发数与单页 12MP 上限、定时轮换 worker 防长文档内存膨胀；Windows 升级为多核 MTA 池与引擎缓存。
- **可选本地 ONNX 模型与 Linux 离线支持**：新增基于 `purego` 的纯 Go ONNX Runtime 推理后端与本地模型管理（`gotero ocr model`），支持断点续传、多镜像、SHA-256 强制校验与按校验扫描复用本机已有模型（只读外部引用，不移动不删除原文件），补齐 Linux 端离线 OCR。
- **「文字识别」设置分区与双语支持**：在设置「阅读」分组下新增极简文字识别设置页，支持切换识别引擎、默认识别语言、macOS 英文快速模式与本地模型管理，补全 OCR 界面与报错文案的英文国际化。

### 统一 CLI / MCP 与在线热更新
- **统一操作层与实时热更新**：CLI、本机 HTTP MCP 与新增的 `gotero mcp` stdio 服务统一收口到 `ops.Registry`；桌面端运行时通过数据目录隔离的控制面自动热更新界面，命令行或 AI 工具修改文库后无需重启即可立即看到变化。
- **MCP 写入开关与接入指引**：高级设置页新增 MCP 写入权限控制与 stdio 接入指引。

### 内存减负、抓取与阅读器修复
- **降低常驻内存与空闲功耗**：`.xpi` 插件包改为按需读取，启动自动清理已由内置能力替代的旧插件并告知迁移状态；OpenAlex 限流时按 `Retry-After` 退避暂停，消除空闲时的无效重画。
- **阅读器与扩展修复**：修复选区与批注连续覆盖词间空格与同行高度对齐、英文界面右栏标签和对话数跟随语言、浏览器扩展分类层级下拉展示，以及知网（CNKI）附件抓取与双上游识别规则自动同步。

## [0.1.0-beta.2] - 2026-12-04（页边设计语言）

- 全新「页边」界面：设置、文库首页、阅读器、弹窗、笔记和右键菜单都按同一套设计重画，字更清楚、按钮更好找。
- 内置单篇 AI 问答：在阅读器右栏直接问当前文献，可带上选中原文和批注；模型服务照常用自己的密钥。

### 阅读器
- 顶栏改成一行：翻页、缩放、「显示」菜单在左，批注工具在中间，颜色、查找、问答和侧栏开关在右；页内查找显示「第 N 处，共 M 处」。
- 左侧栏分目录、缩略图、批注三页，批注可以搜索和按颜色、作者筛选；选中文字后的弹出框更紧凑，能直接加到笔记、问 AI 或加入生词本。
- 新版本提示在阅读器标签页里也会弹出。

### 文库、弹窗与笔记
- 高级搜索改成左边条件、右边实时结果，可以直接存为侧栏搜索。
- 导出、生成参考文献、合并重复条目、Word 引文对话框和「关于」窗口重新排版；新版本用右下角卡片提示，不再打断操作。
- 笔记编辑器只留一行细工具栏，引用的批注显示成卡片：原文、出处、朱批各占一行。笔记中心可以按颜色、类型筛选。

### 右键菜单与设置
- 条目右键菜单分成 6 组，低频操作收进「阅读进度」「导出」「更新数据」「文字与翻译」四个二级菜单；笔记行右键只留 4 项。
- 「菜单管理」右边的预览和真实菜单一致；设置窗各分区改成卡片式，主题、强调色、行高和字号都能实时预览。
- 英文界面下，默认批注颜色名也会显示英文。

### 其他
- 合入 CAJ / KDH 文件支持：可以直接打开阅读，也能在右键菜单里「转换为 PDF」。

## [0.1.0-beta.1] - 2026-12-03（公开内测首发）

### 核心桌面架构与本地文库
- **纯 Go + `mygo` 原生界面与多语言切换**：构建三栏文献管理器主界面（文库/分类导航、条目列表、详情/笔记/附件面板）、设置中心、命令面板与关于窗口（`internal/app`、`mygo.json`），支持应用内中英文界面切换与系统语言自动检测（`internal/i18n`）。
- **严格零 WebView 红线**：根包 `redline_test.go` 在 CI 中机械扫描全部非测试 Go 源码，禁止引入 WebView、网页窗口与隐藏浏览器窗口。
- **SQLite 本地存储与全文检索**：实现条目、作者、分类、标签、笔记、批注、附件与全文索引存储（`internal/store`），并提供独立 CLI 子命令（`migrate`、`backfill`、`fulltext`、`internal/cli`）。
- **运行稳定性与诊断**：新增轮转运行日志（`logs/gotero.log`）与未捕获 panic 崩溃日志落盘、自动密钥脱敏诊断导出，以及 macOS/Linux/Windows 单实例进程锁（`internal/app/crash_log.go`、`internal/app/single_instance*.go`）。

### 迁移、导入导出与引文排版
- **Zotero 只读迁移**：支持本机 Zotero 数据目录只读迁移与 `zotero.org` 在线迁移（`internal/importer`、`internal/app/migrate_view.go`、`internal/app/migrate_online.go`）。
- **纯 Go 转换器与自动导出**：内置 BibTeX / RIS / RDF / XML 等原生导入导出器（`internal/translate/native`）、引用键生成（`internal/citekey`）、BibTeX 导出（`internal/bibtex`）与分类 `.bib` 自动同步导出（`internal/autobib`）。
- **CSL 1.0 引文引擎**：纯 Go 实现 `internal/csl` 与 `internal/cite`，内置 16 种常用 `.csl` 样式（含 GB/T 7714-2015、APA、IEEE、Nature、Chicago、MLA 等）与 63 份 CSL 本地化语言文件，支持拖拽/打开 `.csl` 安装。

### 原生多格式阅读器、OCR 与批注
- **原生文档阅读器**：内置 PDF 渲染与流式阅读器（`internal/pdf`、`internal/nreader`、`internal/epub`、`internal/flowdoc`、`internal/mdhtml`、`internal/docx`），支持 PDF、EPUB、Markdown 与 DOCX 阅读。
- **五套阅读主题与扫描件修复**：支持原始、雪色、棕褐、深色、黑色主题切换，已修复单通道灰度扫描版 PDF 在深色/棕褐主题下的竖向条纹花屏及 ImageMask 映射问题。
- **系统本地 OCR**：集成 macOS Vision（`vision_darwin.go`）与 Windows WinRT OCR（`ocr_windows.go`），支持扫描版 PDF 文字识别与全文索引回写。
- **12 色自定义批注**：支持高亮、下划线、文本、区域截图、墨迹等多种批注类型，默认 8 色且支持自定义名称与最多 12 色配置。

### 内置科研效率能力与 Word 集成
- **期刊分区与被引次数**：内置期刊分区 / 影响因子信息展示与 OpenAlex / Crossref 被引次数查询（`internal/jrank`、`internal/app/cited.go`）。
- **9 引擎翻译、术语库与生词本**：支持 Google、Edge、DeepL、百度、腾讯、有道、彩云、小牛翻译与 OpenAI 兼容接口（`internal/langtr`），配套个人术语库（`internal/termbase`）和阅读生词本（`internal/vocab`）。
- **Ethereal Style 视图组与阅读热力图**：支持自定义列表列、保存/重命名/切换视图组、阅读时长统计与页级阅读热力图（`internal/app/columns_views.go`、`internal/app/heat*.go`）。
- **知识整理与本机 MCP**：提供笔记与批注中心（`notes_hub.go`）、文献矩阵（支持 CSV/Markdown 导出，`matrix.go`）、条目关系图谱（`graph.go`）与本机 MCP 服务（`internal/mcpserver`）。
- **Microsoft Word 引文集成**：macOS 支持通过 `purego` 加载 `libZoteroWordIntegration.dylib` 配合 `Zotero.dotm`/`Zotero.scpt`；Windows 支持 COM 自动化配合 `Gotero.dotm`/`Gotero.bas`（`internal/wordint`）。

### `.xpi` 插件运行时（P0）
- **内置 `goja` 运行时与 API Shim**：引入并增强 `third_party/goja`（补齐 `async generator` 支持），通过 `internal/xpi` 与 `internal/app/xpi_*.go` 提供 XUL 控件原生映射、条目标记、`mergeItems` / 删除条目、阅读器监听器注销及 `Actions & Tags` 触发点支持。

### 去 Zotero 官方依赖（WebDAV 全量同步 + 自有抓取扩展）
- **全 App 中文术语统一**：按统一中文术语规范清扫界面文案与提示（`GLOSSARY` 9 处核心定词与历史错译/英文残留修复）。
- **纯 WebDAV 全量同步**：新增基于设备独立目录追加 oplog、HLC 时钟合并、SQLite 触发器记录、机器指纹重分配保护与 `zotero/<KEY>.zip` 附件兼容的纯 WebDAV 同步引擎与设置向导（`internal/sync`、`internal/app/webdav_sync_*.go`），支持冲突历史查看，不依赖 Zotero 官方账号。
- **自有浏览器扩展「Gotero 抓取」**：新增 `extension/`（Chrome / Edge MV3 与 Firefox WebExtension），通过本地 `127.0.0.1:23129` 端口与 4 位确认码配对鉴权；构建期静态编译打包 715 条站点/搜索识别规则且通过零 `eval` 门禁测试；桌面端新增 `/gotero/v1/*` 协议、`internal/webcapture` 通用网页抓取及设置页/配对弹窗（并移除 `zotero.org` CORS 放行）。

### 工程门禁、自动更新与 CI/Release
- **文档与防撞车门禁**：引入 `docs/adr/`、`docs/prd/` 与零外部依赖校验包 `internal/doccheck`。
- **应用内签名自动更新**：接入 `mygo.Updater` 状态机与「关于」窗口「软件更新」交互区（支持检查更新、下载进度、安装并重启及 Beta 通道开关，`internal/app/updater.go`、`about_window.go`）。
- **CI 与多平台发布流水线**：上线 `pr-gate.yml`（`doccheck` + `redline_test` + `go vet` + 扩展 `npm test`）、`ui-preview.yml`（无头 `ui.Tester` + `ffmpeg` 自动生成 PR 录屏视频并回贴预览卡片）、`nightly.yml`（三平台全量单测、全场景视频与 Nightly 安装包产出）与 `release.yml`（`v*` Tag 自动构建 macOS Universal DMG、Windows x64/ARM64 NSIS 安装包与便携版 `.zip`、Linux `.deb/.tar.gz`、浏览器扩展包，同步上传至 GitHub Release 与 `dl.gotero.org`）。
