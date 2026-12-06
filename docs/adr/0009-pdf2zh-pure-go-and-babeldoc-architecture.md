---
id: ADR-0009
title: 开箱即用的保版式 PDF 翻译（pdf2zh）：纯 Go 内置引擎 + 按需隔离托管 BabelDOC 双轨架构
status: proposed
date: 2026-12-06
owners:
  - gabyran
---

# ADR-0009: 开箱即用的保版式 PDF 翻译（pdf2zh）：纯 Go 内置引擎 + 按需隔离托管 BabelDOC 双轨架构

## 背景与问题

Gotero 已内置面向流畅速读的「阅读模式 + 沉浸式双语对照」（基于 `internal/pdfreflow` 抽取文本实时重排）。但面对理工科论文中密集的 LaTeX 数学公式、双栏固定版式、复杂矢量图表，以及导出打印/发给他人/在原版阅读器中批注的需求，用户仍高度依赖 `pdf2zh` / `BabelDOC` 式的**保版式 PDF 翻译**（产出 `*-mono.pdf` 与 `*-dual.pdf`）。

调研社区与上游现状（2026-12）：
1. **无 Go 版 BabelDOC**：上游 `funstory-ai/BabelDOC`（v0.8.1，AGPL-3.0）虽已将核心 IR / 解析 / 排版 / 写入迁移至 Rust，但作者在 Issue #644 中明确表态近期**不提供纯 Rust / C-FFI / WASM 编排入口**，Python CLI 与 PyPI wheel 是唯一受支持的公开生产入口，且内部 Rust IR 持续重构。
2. **为何不直接将 BabelDOC Rust 强行编进 WASM**：`parser_core` 绑定 C 依赖（`freetype-rs` + `libz-sys`），`py_bridge`（64 KB）耦合 PyO3 回调且上游不保兼容性，PyMuPDF 字体子集化仍需重写；维护 fork 成本高且每次上游发版都会断。
3. **社区通用做法**（如 `zotero-paper-translator`、`PDFMathTranslate-next`）：宿主保持零膨胀原生架构，按需用轻量独立的 `uv` 单文件拉起隔离的 Python 3.12 + `BabelDOC` 环境，无需用户手动装 Python、起 `server.py` 或重填 API Key。
4. **Gotero 的硬诉求**：主二进制必须保持 **100% 纯 Go、零 CGO、零 WebView、零强制 Python 依赖**；同时用户既希望「零下载立刻可用」，也希望在复杂公式论文上能一键用到原版 **BabelDOC**。

## 决策

建立纯 Go 统一包 `internal/pdf2zh`，采用**双引擎路由**与**统一翻译桥接**：

### 1. 纯 Go 零依赖内置引擎（`engine = "go"`，零下载立即可用）

- 基于 Gotero 自有 `internal/pdf`（`TextPage`、`render`、`cos`）实现纯 Go 保版式 PDF 翻译：
  - 按阅读顺序与双栏感知合并段落；
  - 识别并**保护公式与非正文**：识别 TeX/数学字体（`CMMI`、`CMSY`、`CMEX`、`MSAM`、`MSBM`、`STIX`、`CambriaMath`、`Symbol` 等）与数学符号块、独立公式行、页眉页脚与编号；行内数学片段以 `{v0}` 占位保护；
  - **自适应背景色遮罩 + 精确盒内排版**：通过 `internal/pdf/render` 采样段落边框像素获取局部底色，只覆写翻译段落边界盒，原版矢量图、表格线、图片与独立公式字节级原封不动；
  - 复用 `STSong-Light`（`UniGB-UTF16-H`）等标准 Adobe CID CJK 字体与 `Helvetica`，按字形宽度自动换行并在必要时缩字号贴合原栏宽，不嵌入数十 MB 字体；
  - 纯 Go `internal/pdf/cos` 输出 **纯译文（`mono`）**、**左右并排双语（`dual`，Form XObject 双倍页宽拼页）** 与 **逐页交替双语（`alternating`）**。

### 2. 官方 BabelDOC 隔离托管引擎（`engine = "babeldoc"`，复杂公式高精度还原）

- 纯 Go 编排器（`internal/pdf2zh/env.go`、`internal/pdf2zh/babeldoc.go`）统一管理 `<datadir>/pdf2zh/` 隔离目录：
  - **优先复用本机已有**：自动探测 `PATH` 与常见路径上的 `babeldoc`、`pdf2zh_next`、`pdf2zh`、`uv`；
  - **一键隔离安装**（OS 文件锁防并发冲突、`.staging` 原子替换）：自动下载独立 `uv` 单二进制（支持国内镜像 / 官方源）→ `uv venv --python 3.12` → `uv pip install BabelDOC`（支持清华/阿里云 PyPI 镜像）→ `babeldoc --warmup`（支持 `HF_ENDPOINT` 国内镜像），全部缓存收口在 `<datadir>/pdf2zh/cache`，一键卸载不污染系统环境；
  - **直接安装核心引擎 `BabelDOC`**，不拉取 `pdf2zh_next` 的 Gradio/FastAPI WebUI 膨胀依赖。

### 3. 零重复配置：全量复用 Gotero AI / 翻译服务与术语库

- OpenAI 兼容 `chat` 服务直接通过 `--openai --openai-base-url --openai-model --openai-api-key` 传给 BabelDOC；
- Anthropic/Claude、OpenAI Responses API，以及 Gotero 内置的微软翻译（免密钥国内直连）、谷歌翻译、DeepL、DeepLX、百度、腾讯、有道、彩云、小牛翻译，均通过**仅在单次任务期间存活的纯 Go 临时本地回环 OpenAI 桥**（`127.0.0.1:0` + 32 字节随机 Bearer Token，`internal/pdf2zh/bridge.go`）透明接入 BabelDOC，任务结束即刻关闭，不常驻端口；
- Gotero 术语库自动导出临时 CSV 透传给 BabelDOC `--glossary-files`（纯 Go 引擎亦注入术语提示）。

### 4. 智能默认路由与数据安全红线

- 默认 `engine = "auto"`：已检测到可用 BabelDOC 时优先走 BabelDOC；未安装时**不阻塞用户等待下载**，立即走纯 Go 引擎完成翻译，并在设置/CLI 提示可一键安装 BabelDOC 增强复杂公式。
- **永不改写或删除用户原版 PDF**：译文始终输出为独立文件（`*-mono.pdf` / `*-dual.pdf`），在 Gotero 文库中以新子附件形式挂载到父条目。

## 备选方案与否决理由

- **将 BabelDOC Rust 核心编译为 WASM（`wazero`）**：需改造 `parser_core` C 依赖（`freetype-rs` + `libz-sys`）、重写 64 KB `py_bridge` 及 PyMuPDF 字体子集化，且上游 Issue #644 明确不支持纯 Rust 公共入口、IR 持续演进，长期维护风险不可控。
- **内置打包便携 Python 或 `zotero-pdf2zh` HTTP 守护进程**：主安装包膨胀 400–600 MB，或常驻端口触发防火墙弹窗，违背 Gotero 轻量化设计。
- **仅做纯 Go、不接 BabelDOC**：无法满足理工科密集复杂行内 LaTeX 公式与极端版面的最高精度要求。

## 后果与边界

- **收益**：主程序保持纯 Go 零 CGO；用户安装即用（甚至零 API Key 走微软翻译 + 纯 Go 引擎）；需要顶级公式排版时在应用内或 CLI 一键装好隔离 BabelDOC，并无缝复用全部 Gotero 模型与术语库。
- **代价 / 限制**：纯 Go 引擎采用边界盒遮罩覆写，面对跨栏嵌图绕排与极密集行内公式时精度不如 BabelDOC；首次安装 BabelDOC 需按需下载约 400–600 MB 隔离环境（不进入主安装包）。
- **机械门禁 / 回滚点**：`go test -count=1 ./internal/doccheck`、`TestNoWebViewOrHiddenWindow`、`go test -count=1 ./internal/pdf2zh/... ./internal/cli ./internal/app`；`pdf2zh.on` 内置插件开关可随时关闭入口，卸载隔离目录即可 100% 清理外部环境。
