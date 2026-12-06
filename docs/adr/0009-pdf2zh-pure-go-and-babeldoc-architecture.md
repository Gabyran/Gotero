---
id: ADR-0009
title: 开箱即用的保版式 PDF 翻译（pdf2zh）：纯 Go + purego ONNX DocLayout-YOLO 架构
status: accepted
date: 2026-12-06
owners:
  - gabyran
---

# ADR-0009: 开箱即用的保版式 PDF 翻译（pdf2zh）：纯 Go + purego ONNX DocLayout-YOLO 架构

## 背景与问题

Gotero 已内置面向流畅速读的「阅读模式 + 沉浸式双语对照」（基于 `internal/pdfreflow` 抽取文本实时重排）。但面对理工科论文中密集的 LaTeX 数学公式、双栏固定版式、复杂矢量图表，以及导出打印/发给他人/在原版阅读器中批注的需求，用户仍高度依赖 `pdf2zh` / `BabelDOC` 式的**保版式 PDF 翻译**（产出 `*-mono.pdf` 与 `*-dual.pdf`）。

调研上游与技术现状（2026-12）：
1. **无 Go 版 BabelDOC**：上游 `funstory-ai/BabelDOC`（v0.8.1，AGPL-3.0）虽已将部分核心迁移至 Rust，但作者在 Issue #644 明确不提供纯 Rust / WASM 公开入口；其 Python 发行链拉取 `pymupdf`、`numpy`、`scipy`、`opencv`、`scikit-learn` 等约 500 MB 依赖。
2. **明确拒绝 `uv` / Python 环境下载**：owner 明确不接受由 Gotero 自动下载 `uv` 或搭建 Python 虚拟环境；主程序与插件必须延续 [ADR-0007](0007-ocr-local-model-and-i18n-architecture.md) 的**纯 Go + `purego` ONNX Runtime + `modelmgr` 单模型下载**轻量化路线。
3. **BabelDOC 的版面检测核心本身就是单个 ONNX 模型**：经核对 `babeldoc/docvision/doclayout.py`，其版面与公式检测器是标准 YOLOv10 ONNX 模型 `doclayout_yolo_docstructbench_imgsz1024.onnx`（`75,324,598` 字节，SHA-256 `fece9af02f618b603ff7921ccec6861d13e7e1f9830e091dfb7e8ad9311e5b21`，ModelScope / HF-Mirror / HuggingFace 均有直链），输入 `[1, 3, 1024, 1024]`、输出 `[1, N, 6]`（10 类版面与 `isolate_formula` / `formula_caption` 框），可直接复用 Gotero 现有的 `internal/ocr/onnx`（`purego` ORT C API）运行。

## 决策

建立纯 Go 统一包 `internal/pdf2zh`，坚持**零 Python、零 `uv`、纯 Go + `purego` ONNX**：

### 1. 纯 Go + `purego` ONNX `DocLayout-YOLO` 引擎（第一优先默认引擎）

- **复用现有 `internal/ocr/modelmgr` 与 `internal/ocr/onnx`**：
  - 将 `doclayout_yolo_docstructbench_imgsz1024.onnx` 编入可信清单（`PackDocLayoutYOLO`），SHA-256 硬编码进已签名的 Gotero 主二进制，支持断点续传、`If-Range`、OS 文件锁与 ModelScope → HF-Mirror → HuggingFace 多镜像下载；
  - 直接复用 OCR 模块已校验（强制 SHA-256 锁定）的 `libonnxruntime` 动态库，通过 `onnx.OpenRuntime` + `Session.RunFloat32` 在纯 Go 中完成 `1024x1024` letterbox 预处理与 10 类版面框解码；
  - **打开插件页或翻译弹窗时提示下载**：未下载模型时弹出显眼的一键下载提示卡片；即便暂不下载，内置规则版版面与数学字体分类器也可立即开箱即用。
- **公式保护与非破坏式 PDF 排版重写**：
  - 结合 `DocLayout-YOLO` 的 `isolate_formula`、`formula_caption`、`figure`、`abandon`、`table` 保护框与字符级 TeX/Unicode 数学字体识别，保护公式/图表原样不动；行内公式以 `{v0}` 占位保护；
  - 渲染低清缩略图采样段落边框底色，只覆写翻译段落边界盒，复用 Adobe CID CJK + Helvetica 字体自动换行并自适应缩字号贴合栏宽；
  - 纯 Go `internal/pdf/cos` 输出 **纯译文（`mono.pdf`）**、**左右并排双语（`dual.pdf`，Form XObject 双倍页宽共享原图资源）** 与 **逐页交替双语（`alternating`）**。

### 2. 外部本机 BabelDOC（仅纯只读可选接入，绝不下载 `uv`/Python）

- 若用户本机已自行安装 `babeldoc`（`PATH` 可见），可作为可选执行引擎调用，并通过单任务生命周期的 `127.0.0.1:0` + 32 字节随机 Bearer Token 临时 OpenAI 回环桥无缝复用 Gotero 全部 AI/翻译服务与术语库；
- Gotero **不提供也不内置**任何 `uv` 下载器、Python 解释器下载或 `pip install` 流程。

### 3. 数据安全与零重复配置

- 自动复用 Gotero 已配置的 AI 模型、翻译服务（未配密钥时默认回退免密钥微软翻译）与术语库；
- **永不修改或删除用户原版 PDF**：译文始终输出为独立文件，文库内以新子附件挂回父条目。

## 备选方案与否决理由

- **通过 `uv` 自动下载 Python 3.12 + `BabelDOC`**：依赖庞大（~500 MB Python wheels）、安装链脆弱、偏离 Gotero 纯 Go 轻量化原则，owner 明确否决。
- **将 BabelDOC Rust 核心 fork 编译为 WASM**：`parser_core` 绑 C 依赖（`freetype-rs`/`libz-sys`）、`py_bridge` 深度耦合 PyO3 且上游 Issue #644 不保内部 IR 兼容性，长期维护成本不可控。

## 后果与边界

- **收益**：彻底零 `uv` / 零 Python / 零 CGO；主程序零膨胀；打开插件即可一键下 71.8 MB 同款 `DocLayout-YOLO` ONNX 模型（免配环境），未下载也能靠纯 Go 规则引擎立即翻译。
- **代价 / 限制**：启用 ONNX 推理需要按 ADR-0007 配好 `libonnxruntime` 运行库（与 OCR 共享）；复杂行内嵌套公式的排版精细度会随纯 Go 排版器持续迭代逼近上游。
- **机械门禁 / 回滚点**：`go test -count=1 ./internal/doccheck`、`TestNoWebViewOrHiddenWindow`、`go test -count=1 ./internal/pdf2zh/... ./internal/cli ./internal/i18n ./internal/app`；`pdf2zh.on` 开关可随时关闭入口。
