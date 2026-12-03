# Gotero

**Gotero** 是一款基于 **Go + [`mygo`](https://github.com/egoist/mygo)** 原生绘制的跨平台桌面文献管理器（AGPL-3.0）。全应用界面与文档阅读器均采用原生渲染，**不内嵌 WebView、隐藏浏览器或网页 DOM 壳**，追求秒级启动、低内存占用与自包含分发。

> [!NOTE]
> 当前仓库处于 `v0.1.0` 发布准备阶段，自动化发布流水线与自动更新模块（见 `docs/prd/0002-release-readiness/`）正在收尾。若从源码构建或下载 Nightly 产物试用，请参考下文构建说明与 [文档中心](docs/README.md)。

---

## 核心能力速览

- **无损只读迁移 Zotero**：
  - 支持从本机 Zotero 数据目录（严格只读读取，不修改原目录）或 `zotero.org` 在线账号一键导入文献条目、分类、标签、笔记、批注、PDF/EPUB 等附件与全文索引。
- **原生多格式阅读器与系统本地 OCR**：
  - 原生渲染 **PDF / EPUB / Markdown / DOCX**，支持连续滚动与双页视图；
  - 内置 **原始 / 雪色 / 棕褐 / 深色 / 黑色** 五种护眼阅读主题（含灰度扫描件深色反色适配）；
  - 调用系统原生 **macOS Vision** 与 **Windows WinRT OCR** 识别扫描版 PDF 并回写可搜索文本，无需下载第三方重型模型。
- **开箱即用的科研效率能力（纯 Go 原生内置）**：
  - **期刊分区与被引次数**：内置期刊分区 / 影响因子（IF）徽标显示与 OpenAlex / Crossref 被引次数查询；
  - **9 引擎划词与条目翻译**：支持 Google、Edge、DeepL、百度、腾讯、有道、彩云、小牛翻译及 OpenAI 兼容接口，配套个人**术语库**与**生词本**；
  - **Ethereal Style 视图组与阅读热力图**：支持自定义列表列、保存/切换视图组、阅读进度统计与页级阅读热力图；
  - **引用键与 `.bib` 自动导出**：内置引用键生成与多格式转换器（BibTeX / RIS / RDF / XML 等），支持分类/文库 `.bib` 自动导出与 CSL 1.0 引文排版（内置 16 种常用样式与 63 份本地化语言包）；
  - **12 色自定义批注与知识聚合**：默认 8 色、支持自定义名称与最多 12 色批注；集成**笔记与批注中心**、**文献矩阵**（支持导出 CSV / Markdown）、**关系图谱**；
  - **本机 MCP 服务**：内置本地 Model Context Protocol 服务端（`search_items`、`get_item`、`get_item_fulltext`、`get_annotations`、`list_collections`、`get_collection_items`），方便本地 AI 工具安全检索文库。
- **`.xpi` 插件运行时兼容**：
  - 内置修改版 `goja` JS 引擎（支持 `async generator`）与 XUL / Zotero API 原生控件映射层，兼容以逻辑/菜单/列表列/原生表单为主的社区 `.xpi` 插件；
  - 严守零 WebView 红线（由根目录 `redline_test.go` 机械保障），明确不支持依赖浏览器内核或 React 网页大面板的插件，核心高频能力均优先提供纯 Go 原生实现。
- **纯 WebDAV 全量同步（不依赖 Zotero 官方账号）**：
  - 支持坚果云、Nextcloud 等标准 WebDAV 服务，采用每台设备独立目录追加变更日志（oplog）+ 混合逻辑时钟（HLC）字段级合并方案，无需远端文件锁并保留冲突历史以便找回；
  - 附件继续沿用 `zotero/<KEY>.zip` 归档格式，可直接兼容存量 WebDAV 附件目录。
- **自有跨浏览器抓取扩展「Gotero 抓取」**：
  - 支持 **Chrome / Edge（MV3）** 与 **Firefox（WebExtension）**，通过本机独立端口 `127.0.0.1:23129` 与 **4 位确认码**配对鉴权；
  - 构建期从 `web/translate/translators.zip` 静态编译打包 **715 条**站点与搜索识别规则（704 条 Web 规则 + 11 条 Search 规则），**零 `eval` / 零远程脚本执行**，支持知网、Google Scholar 列表页多选保存与无规则网页通用元数据抓取（`internal/webcapture`）。
- **macOS / Windows Microsoft Word 引文插件**：
  - macOS 通过 `purego` 调用 `libZoteroWordIntegration.dylib` 配合 `Zotero.dotm` / `Zotero.scpt`；Windows 通过 COM 自动化配合 `Gotero.dotm` / `Gotero.bas`，支持在 Word 中插入/编辑引文、刷新、切换样式与生成参考文献表。

---

## 开发与源码构建

### 环境要求

- **Go**：`1.27.3`（与 `go.mod` 一致）
- **Node.js**：`>= 20`（仅构建与测试 `extension/` 浏览器扩展时需要，零外部 npm 依赖）
- **可选工具**：`ffmpeg` 与中文字体（如 Linux 下的 `fonts-noto-cjk`，仅在本地运行 `ui-preview` 无头录屏测试时需要）

### 常用命令

```bash
# 1. 文档规范与 Swarm 防撞车门禁
go test -count=1 ./internal/doccheck

# 2. 架构红线检查（扫描非测试 Go 源码，禁止 WebView / 隐藏浏览器窗口）
go test -count=1 .

# 3. 静态检查（排除 third_party/）
go list ./... | grep -v third_party | xargs go vet

# 4. 运行核心模块测试
go test -count=1 ./internal/app ./internal/xpi ./internal/store

# 5. 运行全量包测试（排除 third_party/）
go test -count=1 $(go list ./... | grep -v third_party)

# 6. 构建并测试浏览器扩展「Gotero 抓取」（输出至 extension/dist/）
cd extension && npm test
```

### 构建桌面二进制 / 安装包

```bash
# 本地直接构建可执行文件
go build -o gotero .

# 使用 mygo 工具链打包平台安装包（输出至 build/，具体目标由当前平台与环境凭据决定）
go tool mygo build -platform darwin/universal -skip-notarize
go tool mygo build -platform windows/amd64
go tool mygo build -platform linux/amd64
```

更多扩展安装与协议说明见 [`extension/README.md`](extension/README.md)。

---

## 文档与发布指引

- [文档中心（ADR 架构仲裁表 & PRD 施工图）](docs/README.md)
- [变更日志（CHANGELOG）](CHANGELOG.md)
- [真机发版冒烟清单（Go / No-Go）](docs/release-checklist.md)
- [第三方组件与许可证归属说明（THIRD_PARTY_NOTICES）](THIRD_PARTY_NOTICES.md)

---

## 许可证

Gotero 依据 **GNU Affero General Public License v3.0（AGPL-3.0）** 发布，完整条款见 [`LICENSE`](LICENSE)。

项目包含或依赖的第三方开源组件、CSL 样式与本地化文件、转换器脚本以及 Word 集成资产的各自版权与许可证归属，请参见 [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md)。
