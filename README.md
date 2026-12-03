<p align="center">
  <img src="resources/icon.png" width="88" height="88" alt="Gotero">
</p>

<h1 align="center">Gotero</h1>

<p align="center">
  <b>不用折腾插件的原生桌面文献库</b><br>
  <sub>A native desktop reference manager written in Go — fast, light on memory, no embedded browser shell.</sub>
</p>

<p align="center">
  <a href="https://gotero.org">官网 gotero.org</a>
  ·
  <a href="https://gotero.org/docs/">使用手册</a>
  ·
  <a href="https://github.com/Gabyran/Gotero/releases">下载安装包</a>
  ·
  <a href="CONTRIBUTING.md">贡献指南</a>
  ·
  <a href="docs/README.md">文档中心</a>
  ·
  <a href="CHANGELOG.md">变更日志</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/license-AGPL--3.0-1d3557?style=flat-square" alt="AGPL-3.0">
  <img src="https://img.shields.io/badge/Go-1.27+-1d3557?style=flat-square" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-4b5260?style=flat-square" alt="macOS | Windows | Linux">
  <img src="https://img.shields.io/badge/UI-Native%20(Zero%20WebView)-c43c2b?style=flat-square" alt="Zero WebView">
</p>

---

Gotero 是 Zotero 7 桌面端的纯 Go + [`mygo`](https://github.com/egoist/mygo) 原生重写（GNU AGPL-3.0）。主界面、阅读器、弹窗与插件面板全部原生绘制，**不内嵌 WebView、隐藏浏览器或网页 DOM 壳**（由根目录 [`redline_test.go`](redline_test.go) 机械守卫）。

目标很简单：保留熟悉的文献管理方式，少一点卡顿，也少一点折腾。

> [!NOTE]
> 当前处于 `v0.1.0` 公测准备阶段，安装包与自动更新流水线（见 [`docs/prd/0002-release-readiness/`](docs/prd/0002-release-readiness/README.md)）已就位。从源码构建或参与开发请参考下文与 [`CONTRIBUTING.md`](CONTRIBUTING.md)。

## 为什么做 Gotero

| 模块 | 能力说明 |
| :--- | :--- |
| **轻快原生界面** | 零浏览器内核，后台常驻内存占用轻，同时翻阅几百页扫描版 PDF 依然跟手；支持 **PDF / EPUB / Markdown / DOCX** 阅读与批注。 |
| **护眼扫描阅读与本机离线 OCR** | 内置原始 / 雪色 / 棕褐 / 深色 / 黑色五套纸色，针对单通道灰度扫描件做了深色反色处理；直接调用 **macOS Vision** / **Windows WinRT** 离线识字，自动判断语言、支持自选页码范围、跳过已有文字页，回写隐藏可搜索文字层后版面不变且保留原有批注。 |
| **高频科研功能原生内置** | 期刊分区（中科院 / JCR / CCF / CSSCI）与被引次数（OpenAlex / Crossref）；**9 家划词翻译**（微软翻译免密钥直连，支持 **DeepSeek**、DeepL、有道、百度、腾讯、彩云、小牛及 OpenAI 兼容接口）+ 术语库 + 生词本；12 色批注、页级阅读热力图、笔记汇总中心、文献矩阵与关系图谱。 |
| **写作与 AI 接口** | macOS / Windows 版 **Microsoft Word 引文插件**（内置国标 GB/T 7714 等 16 种 CSL 样式与 63 份本地化包）、引用键生成与 `.bib` 自动导出；内置本机只读 **MCP 服务**供本地 AI 工具安全检索书库。 |
| **同步与抓取不绑官方账号** | **纯 WebDAV 全量同步**（坚果云 / Nextcloud 等）：按设备目录追加 oplog + HLC 字段级合并，免远端锁、首连自动备份、冲突历史可找回，附件沿用 `zotero/<KEY>.zip` 兼容存量目录。<br>**「Gotero 抓取」浏览器扩展**（Chrome / Edge MV3 与 Firefox）：本机端口 `127.0.0.1:23129` + 4 位配对码鉴权，构建期静态打包 715 条站点规则、零 `eval`，支持知网 / Google Scholar 列表多选保存与无规则网页抓取。 |
| **只读无痛迁移与插件分流** | 从本机 Zotero 数据目录（严格只读复制，不改不删原目录）或线上账号一键迁入文献、分类、批注、附件与密钥；重复导入自动保留 Gotero 新设置与插件。高频能力走纯 Go 内置，长尾 `.xpi` 插件通过修改版 `goja` 运行时继续运行。 |

## Zotero 常见插件去向

| 原 Zotero 插件 | 在 Gotero 中的方式 | 说明 |
| :--- | :--- | :--- |
| **GreenFrog / EasyScholar** | `已原生内置` | 期刊分区、影响因子与被引次数，迁移时可自动带走旧密钥 |
| **Zotero PDF Translate** | `已原生内置` | 9 家划词翻译（含微软免密钥、DeepSeek、DeepL）+ 术语库与生词本 |
| **Zotero OCR** | `已原生内置` | macOS / Windows 系统原生离线识字，免装 Tesseract，保留原版面与批注 |
| **Ethereal Style / Better BibTeX（核心）** | `已原生内置` | 进度评级、页级热力图、视图组、基础引用键与 `.bib` 自动导出 |
| **Zotero Connector / 官方云同步** | `自有原生替代` | 「Gotero 抓取」跨浏览器扩展 + 坚果云 / Nextcloud 纯 WebDAV 全量同步 |
| **Reading List / shortDOI / Notero / ZotMoov** | `原版 .xpi 可用` | 迁移向导按需勾选接力，或直接拖入原版 `.xpi` 安装运行 |

> 少数依赖在 PDF 阅读器内嵌网页按钮或复杂 PDF.js DOM 弹窗的小众插件暂不支持，这类能力建议直接使用内置实现（双轨边界见 [ADR-0003](docs/adr/0003-zotero-plugin-dual-track-strategy.md)）。

## 开发与源码构建

### 环境要求

- **Go**：`1.27.3`（与 [`go.mod`](go.mod) 一致）
- **Node.js**：`>= 20`（仅构建与测试 [`extension/`](extension/README.md) 浏览器扩展时需要，零外部 npm 依赖）
- **可选**：`ffmpeg` 与中文字体（仅本地运行 `ui-preview` 无头录屏时需要）

### 本地构建与验证门禁

```bash
# 本地构建可执行文件
go build -o gotero .

# 1. 文档规范与 Swarm 路径防撞车门禁
go test -count=1 ./internal/doccheck

# 2. 架构红线检查（禁止 WebView 与隐藏浏览器窗口）
go test -count=1 .

# 3. 静态检查与核心测试（排除 third_party/）
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store

# 4. 构建并测试浏览器扩展「Gotero 抓取」（输出至 extension/dist/）
cd extension && npm test
```

<details>
<summary>使用 mygo 工具链打包各平台安装包</summary>

```bash
go tool mygo build -platform darwin/universal -skip-notarize
go tool mygo build -platform windows/amd64
go tool mygo build -platform linux/amd64
```

更多扩展打包与本地配对协议说明见 [`extension/README.md`](extension/README.md)。

</details>

## 参与贡献（Human-in-the-loop）

欢迎提交 Issue 与 Pull Request。在动手之前请先阅读 [**`CONTRIBUTING.md`**](CONTRIBUTING.md) 与 [`AGENTS.md`](AGENTS.md)：

- **欢迎借助 AI / Coding Agent 协作，但强制要求 Human-in-the-loop**：每一份 PR 与 Issue 都必须由真实的人类参与者确认问题、完整通读整个 diff，并用自己的话写清楚改动摘要与验证过程。
- **不接受无人把关的纯 Agent 自动提交**，也不接受未经维护者邀请、由 Agent 替他人 Issue 顺手跑出来的 PR。
- **严守架构红线**：禁止引入 WebView / 隐藏浏览器窗口；单 PR 单主题；不向代码仓提交宣发物料、大体积截图或原型画板。

## 文档索引与许可证

- [文档中心（ADR 架构仲裁表 & PRD 施工图）](docs/README.md)
- [贡献指南与 Human-in-the-loop 规范](CONTRIBUTING.md)
- [协作与门禁约定（AGENTS.md）](AGENTS.md)
- [变更日志（CHANGELOG.md）](CHANGELOG.md)
- [真机发版冒烟清单（Go / No-Go）](docs/release-checklist.md)
- [第三方组件与许可证归属说明](THIRD_PARTY_NOTICES.md)

Gotero 依据 **GNU Affero General Public License v3.0（AGPL-3.0）** 发布，完整条款见 [`LICENSE`](LICENSE)。
