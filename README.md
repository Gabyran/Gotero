<p align="center">
  <img src="resources/icon.png" width="84" height="84" alt="Gotero">
</p>

<h1 align="center">Gotero</h1>

<p align="center">
  <b>不用折腾插件的原生桌面文献库 — 纯 Go 绘制，内存轻，零 WebView。</b><br>
  <sub>简体中文 · <a href="README.en.md">English</a></sub>
</p>

<p align="center">
  <a href="https://gotero.org">官网 gotero.org</a>
  ·
  <a href="https://gotero.org/docs/">使用手册</a>
  ·
  <a href="https://github.com/Gabyran/gotero/releases">下载安装包</a>
  ·
  <a href="CHANGELOG.md">变更日志</a>
  ·
  <a href="CONTRIBUTING.md">贡献指南</a>
</p>

<p align="center">
  <a href="https://github.com/Gabyran/gotero/releases"><img src="https://img.shields.io/github/v/release/Gabyran/gotero?style=flat-square&color=1d3557" alt="Release"></a>
  <img src="https://img.shields.io/badge/license-AGPL--3.0-1d3557?style=flat-square" alt="AGPL-3.0">
  <img src="https://img.shields.io/badge/Go-1.27+-1d3557?style=flat-square" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-4b5260?style=flat-square" alt="macOS | Windows | Linux">
  <img src="https://img.shields.io/badge/UI-Native%20(Zero%20WebView)-c43c2b?style=flat-square" alt="Zero WebView">
</p>

<p align="center">
  <img src="https://gotero.org/assets/01-library-light.png" alt="Gotero 主界面" width="900">
</p>

Gotero 是 Zotero 7 桌面端的纯 Go + [`mygo`](https://github.com/egoist/mygo) 原生重写（GNU AGPL-3.0）。主界面、阅读器、弹窗与插件页面全部原生绘制，**不内嵌 WebView、Electron 或隐藏浏览器壳**（由根目录 [`redline_test.go`](redline_test.go) 机械守卫）。

内置完整的**简体中文 / English 双语界面**（自动跟随系统语言，也可在设置里一键切换）。

- **单个原生可执行文件，轻量跟手。** 没有浏览器内核拖累，翻阅几百页扫描版 PDF 依然流畅；原生支持 **PDF、EPUB、Markdown、DOCX 与 CAJ/KDH** 阅读与批注。
- **双路线 PDF 双语阅读：沉浸式重排 + 开箱即用保版式 pdf2zh。**
  - **沉浸式重排双语**：阅读模式里按坐标还原多栏正文，表格与插图保留原图裁切，每段原文正下方排上译文，支持流式优先翻译当前屏与本地缓存；
  - **保版式 PDF 翻译（pdf2zh）**：纯 Go 零 Python 实现，一键下载 BabelDOC 同款 `DocLayout-YOLO` ONNX 版面与公式模型（子进程隔离运行），真正擦除旧英文内容流、嵌入中文字体子集，保留原版双栏、图表与 LaTeX 数学公式，直接导出并挂回左右并排/逐页双语对照或纯译文 PDF。
- **开箱即用免密钥翻译，支持 `magpie` 与 CC Switch。** 默认使用**必应（微软）翻译国内直连**，零配置免 API Key 装上就能翻；同时内置 DeepL、DeepLX、谷歌、百度、腾讯、有道、彩云、小牛、OpenAI 兼容接口和「**AI 模型**」服务——可直接复用 [`magpie`](https://github.com/Gabyran/magpie) 本地网关、**CC Switch**（完整支持 OpenAI Chat、Responses 与 Anthropic Messages 协议）或「AI 问答」里的模型，并配合术语库与生词本使用。
- **护眼扫描件深色模式与离线 OCR。** 内置原始 / 雪色 / 棕褐 / 深色 / 黑色五套纸色，针对灰度扫描件做深色反色；支持 **macOS Vision**、**Windows WinRT** 与本地 **ONNX** 模型（含 PP-OCRv5 Server 及 Linux 离线识字），嵌入隐藏可搜索文本层后版面不变且保留原有批注。
- **单篇 AI 问答与本机 MCP 服务。** 阅读器右栏直接针对当前文献提问，可带入选中原文与批注；插件页一键连接本机 Claude Code、Codex、Cursor、OpenCode、Claude Desktop、Gemini CLI、Windsurf 或 Zed（支持 HTTP `http://127.0.0.1:23119/mcp` 与 `gotero mcp` stdio）。
- **高频科研能力原生内置，长尾 `.xpi` 插件照常能跑。** 内置期刊分区（中科院 / JCR / CCF / CSSCI）、被引次数（OpenAlex / Crossref）、12 色批注、页级阅读热力图、文献矩阵、引用键与 `.bib` 自动导出、Microsoft Word 引文插件（16 种 CSL 样式与 63 份本地化包），以及面向长尾社区插件的 `goja` `.xpi` 运行时。
- **纯自建同步与自有浏览器抓取扩展。** 支持 **WebDAV**（坚果云 / Nextcloud / InfiniCLOUD 等）与 **S3 兼容存储**（Cloudflare R2 / AWS S3 / Backblaze B2 / MinIO）全量同步，按设备追加 oplog + HLC 字段级合并；配套「**Gotero 抓取**」浏览器扩展（Chrome / Edge MV3 与 Firefox），静态打包 715 条站点规则、零 `eval`，通过 `127.0.0.1:23129` + 4 位配对码直连本机。
- **只读无痛迁移 Zotero。** 从本机 Zotero 数据目录（严格只读复制，绝不修改或删除原目录）或线上账号一键迁入条目、分类、批注、附件与插件偏好。

## 界面一览

<table>
  <tr>
    <td width="50%">
      <img src="https://gotero.org/assets/10-reader-translate-card.png" alt="原生 PDF 阅读器与划词翻译卡片"><br>
      <sub><b>原生 PDF 阅读器与划词翻译</b> — 12 色批注、即时译文卡片、术语高亮、生词本与「问问 AI」。</sub>
    </td>
    <td width="50%">
      <img src="https://gotero.org/assets/08-reader-pdf-dark-scan.png" alt="扫描版 PDF 深色反色阅读"><br>
      <sub><b>扫描件护眼深色模式</b> — 单通道灰度扫描件自动反色，并识别无文本层扫描件提供一键识字入口。</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="https://gotero.org/assets/09-reader-ocr-dialog.png" alt="本机离线 OCR 对话框"><br>
      <sub><b>本机离线文字识别（OCR）</b> — 调用系统引擎或本地 ONNX 模型回写隐藏文本层，不改动原版面。</sub>
    </td>
    <td width="50%">
      <img src="https://gotero.org/assets/22-webdav-sync.png" alt="纯 WebDAV 同步设置"><br>
      <sub><b>纯 WebDAV 与 S3 全量同步</b> — 文献与附件同步到自己的云端空间，不绑定官方账号。</sub>
    </td>
  </tr>
</table>

## Zotero 常见插件去向

Gotero 将高频科研能力全部做成纯 Go 原生内置插件（可在 **设置 → 插件** 中单独开关与试用），长尾逻辑插件走内置 `goja` `.xpi` 运行时（边界见 [ADR-0003](docs/adr/0003-zotero-plugin-dual-track-strategy.md)）：

| 原 Zotero 插件 | 在 Gotero 中的方式 | 说明 |
| :--- | :--- | :--- |
| **GreenFrog / EasyScholar** | `已原生内置` | 期刊分区（中科院 / JCR / CCF / CSSCI）、影响因子与被引次数 |
| **Zotero PDF Translate** | `已原生内置` | 必应国内直连免密钥默认可用 + 10+ 翻译服务（含 `magpie` / CC Switch AI 模型）+ 术语库与生词本 |
| **Zotero pdf2zh / BabelDOC** | `已原生内置` | 纯 Go + ONNX `DocLayout-YOLO` 保版式双语/纯译文 PDF 导出，零 Python / 零 `uv` |
| **Awesome GPT / ARIA** | `已原生内置` | 阅读器右栏单篇 AI 问答 + 段落级双语对照，共用一套模型服务列表 |
| **Zotero OCR** | `已原生内置` | macOS Vision / Windows WinRT + 本地 ONNX 模型包（支持 macOS / Windows / Linux） |
| **Ethereal Style / Better BibTeX（核心）** | `已原生内置` | 阅读进度、页级热力图、视图组、引用键与 `.bib` 自动导出 |
| **Zotero Connector / 官方云同步** | `自有原生替代` | 「Gotero 抓取」浏览器扩展 + 纯 WebDAV / S3 全量同步 |
| **Reading List / shortDOI / Notero / ZotMoov** | `原版 .xpi 可用` | 迁移时按需勾选接力，或直接安装原版 `.xpi` 文件 |

## 安装与构建

从 [GitHub Releases](https://github.com/Gabyran/gotero/releases) 或 [gotero.org](https://gotero.org) 下载 **macOS / Windows / Linux** 安装包。应用内自带更新胶囊（支持更新日志预告与后台下载）。

### 从源码构建

环境要求：
- **Go `1.27.3`**（与 [`go.mod`](go.mod) 一致）
- **Node.js `>= 20`**（仅构建和测试 [`extension/`](extension/README.md) 浏览器扩展时需要，零外部 npm 依赖）

```sh
go build -o gotero .
```

使用 `mygo` 工具链打包各平台安装包：

```sh
go tool mygo build -platform darwin/universal -skip-notarize
go tool mygo build -platform windows/amd64
go tool mygo build -platform linux/amd64
```

## 命令行与 MCP

桌面端、CLI 与 MCP 共用同一套底层操作层——命令行或本机 AI 工具修改文库后，运行中的桌面界面会自动热更新。

```sh
gotero gui                          # 启动桌面端
gotero search "attention" --json    # 搜索本地文库条目
gotero show <key> --json            # 查看条目字段与元数据
gotero text <key>                   # 读取附件提取全文
gotero export-bib --out refs.bib    # 导出 BibTeX
gotero ocr model status             # 查看或管理本地 ONNX OCR 模型
gotero pdf2zh model download        # 一键下载 ONNX 运行库与 DocLayout-YOLO 版面模型
gotero pdf2zh translate paper.pdf   # 纯 Go 保版式双语 PDF 翻译
gotero mcp                          # 启动 stdio MCP 服务供本机 AI 工具调用
```

也可以在 **设置 → 插件 → AI 工具连接（MCP）** 里开启本机 HTTP 服务（`http://127.0.0.1:23119/mcp`）或一键写入 Claude Code、Codex、Cursor、OpenCode、Windsurf、Zed 的配置。

## 反馈与交流群

欢迎加入 **Gotero 交流反馈群**（遇到 Bug、需求许愿、使用交流都可以直接发群里或提 [GitHub Issue](https://github.com/Gabyran/gotero/issues)）：

<p align="center">
  <img src="resources/wechat-group.jpg" width="240" alt="Gotero 交流反馈群微信二维码"><br>
  <sub>微信扫码加入「Gotero 交流反馈群」（若二维码过期，欢迎在 <a href="https://github.com/Gabyran/gotero/issues">Issues</a> 留言更新）</sub>
</p>

## 开发与验证门禁

提交或提 PR 前按改动范围运行：

```sh
# 1. 文档规范与 Swarm 路径防撞车门禁
go test -count=1 ./internal/doccheck

# 2. 架构红线检查（禁止 WebView 与隐藏浏览器窗口）
go test -count=1 .

# 3. 静态检查与核心测试（排除 third_party/）
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store ./internal/pdf2zh/...

# 4. 构建并测试浏览器扩展「Gotero 抓取」（输出至 extension/dist/）
cd extension && npm test
```

## 参与贡献（Human-in-the-loop）

欢迎提交 Issue 与 Pull Request。在动手之前请先阅读 [**`CONTRIBUTING.md`**](CONTRIBUTING.md) 与 [`AGENTS.md`](AGENTS.md)：

- **欢迎借助 AI / Coding Agent 协作，但强制要求 Human-in-the-loop**：每一份 PR 与 Issue 都必须由真实的人类参与者确认问题、完整通读整个 diff，并用自己的话写清楚改动摘要与验证过程。
- **不接受无人把关的纯 Agent 自动提交**。
- **严守架构红线**：禁止引入 WebView / 隐藏浏览器窗口；单 PR 单主题；不向代码仓提交宣发物料、大体积截图（`screenshots/`）或原型画板（`.ryugi/`）。

## 文档索引与许可证

- [文档中心（ADR 架构仲裁表 & PRD 施工图）](docs/README.md)
- [贡献指南与 Human-in-the-loop 规范](CONTRIBUTING.md)
- [协作与门禁约定（AGENTS.md）](AGENTS.md)
- [变更日志（CHANGELOG.md）](CHANGELOG.md)
- [真机发版冒烟清单（Go / No-Go）](docs/release-checklist.md)
- [第三方组件与许可证归属说明](THIRD_PARTY_NOTICES.md)

Gotero 依据 **GNU Affero General Public License v3.0（AGPL-3.0）** 发布，完整条款见 [`LICENSE`](LICENSE)。
