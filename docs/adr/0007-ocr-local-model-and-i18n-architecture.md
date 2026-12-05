---
id: ADR-0007
title: 高速多进程原生 OCR、可配置本地模型下载（purego + ONNX Runtime）与多语言 i18n 架构
status: proposed
date: 2026-12-04
owners:
  - gabyran
---

# ADR-0007: 高速多进程原生 OCR、可配置本地模型下载（purego + ONNX Runtime）与多语言 i18n 架构

## 背景与问题

Gotero 坚持纯 Go + `mygo` 零 CGO / 零 WebView 主二进制与轻量化分发原则。但在扫描版学术 PDF 的 OCR 场景下存在四类实际瓶颈：
1. **macOS 原生 Vision 进程锁与内存压力**：`VNRecognizeTextRequest` 存在进程级全局串行锁（进程内即使使用独立 `VNSession` 并发也仅约 `1.15x` 提速），但盲目按 CPU 核心数开满子进程（如 10 进程）反而导致 ANE/GPU 争抢和 `1.4–1.7 GB` 内存飙升。
2. **Linux 端缺失离线 OCR & Windows 依赖系统语言包**：Linux 当前 `ocr.Available()` 返回 `false`；Windows 中文识别依赖用户预先安装系统「光学字符识别」语言包。
3. **可选本地模型的需求与安全边界**：希望像 Hex 管理本地 ASR 模型一样支持「可配置本地下载 + 检测本地是否已有」，同时不让主安装包膨胀、不引入重型三平台 C++ 构建矩阵，也不违背 macOS Hardened Runtime 签名与校验安全底线。
4. **OCR 多语言与界面国际化（i18n）不完整**：`internal/ocr/lang.go` 错误提示与语言名称此前硬编码中文；CLI 缺少显式 `--lang` 语种参数；未来多语种本地模型需要按「平台 × 语言」路由（如中文 PP-OCR 模型会漏英文词间空格，且无法准确识别西班牙语 `ñ/á/¿` 重音字符）。

## 决策

### 1. 原生引擎层：多进程零拷贝池 + 内存预算守卫（已落 `perf/ocr-speedup`）

- **macOS**：通过 `gotero __ocr-worker` 无头子进程池绕过 Vision 进程锁，父子进程通过已 unlink 的共享 `mmap` 文件（`ExtraFiles` fd 3）+ 紧凑二进制协议（`internal/ocr/protocol.go`）通信；扫描版 PDF 的正立无遮罩 `/DCTDecode` 与 `/JPXDecode` 直出裸流免软件解码重采样（JPEG 直出前经 `DecodeConfig` 核验真实像素上限防解压炸弹），其余单图扫描页按原生分辨率封顶。
  - **显式关闭 `usesLanguageCorrection`**：实测学术英文论文（`en.pdf` 300 DPI）关闭词典纠错后，词精准率/召回率反而从 `94.5% / 94.7%` 提升至 `95.4% / 95.2%`（不再误改 `tensor2tensor`、`arXiv:1706`、`Łukasz`），`zh.pdf` 与 `scanned.pdf` 为 `0` 行差异，单页提速 `1.5x–3.5x`。
- **Windows**：多核 MTA 线程池 + 每线程缓存 COM 工厂与 `OcrEngine` + 带质量门槛（有效字符数与字母/汉字占比校验）的文档级语言粘性（遇混合语种页面自动回退全候选评估）。
- **内存压测硬红线**：
  - 并发上限按物理内存 ~8% 预算并按实测甜点封顶（macOS Accurate 最多 4 并发、Fast 最多 6 并发）；
  - `ocrpdf` 默认单页像素上限 `MaxPixels = 12MP`（完整覆盖 300 DPI A4/Letter，拦住 600 DPI 巨图内存炸弹）；
  - `sync.Pool` 截留上限 16 MiB，`mmap > 16 MiB` 识别后立即 `MADV_FREE`，单 worker 满 100 页自动回收重建；
  - 配套永久单测 `TestMaxPixelsCapPreventsMemorySpike`、`TestMemoryPressureBoundedAndReclaimed` 与百页压测 `TestMemoryPressureLongSoak`。

### 2. 可选本地模型推理后端：延续 `mygo` 纯 Go + `purego` 路线（不造独立 helper）

- **不新建独立 C++/Rust helper 可执行文件**：复用 `gotero __ocr-worker --engine=onnx` 同一个二进制，在 worker 子进程中通过 **`purego` 加载 ONNX Runtime C API 动态库**（与 `internal/wordint/install_darwin.go` 同款工程范式），图像预处理、DBNet 后处理与 CTC 解码全部用纯 Go 实现。
- **子进程隔离与内存控制**：
  - 保留 `__ocr-worker` 子进程边界：原生推理库异常不会带走主界面，任务结束或空闲超时退出即可 100% 归还模型与运行时内存；
  - ORT `Session.Run` 本身线程安全，**单 worker 进程 + 多线程**即可吃满多核（避免多进程重复加载权重），同时关闭 CPU memory arena 或按 `rec` 宽度分桶，防止 RSS 按历史最大图只涨不落。
- **签名与平台边界**：
  - macOS 公证版在 Hardened Runtime 下加载动态库需使用 Gotero 自有 Developer ID 重签并自托管（不得直接指向微软官方 release）；
  - Windows ORT DLL 需经 Authenticode 签名；
  - Linux 明确支持 glibc 发行版（不支持 Alpine/musl）。

### 3. 本地模型下载与检测规范（借鉴 Hex 并适配多文件与可执行运行库）

- **借鉴 Hex 的三项机制**：`*.partial` 临时文件 + HTTP `Range` 断点续传；权重文件用 `*.verified.json`（`bytes` / `sha256` / `modified_ns`）做毫秒级 fast-stat 缓存；配置精简为 `model` / `device(auto)` / `recents`。
- **必须强化的四项改造**：
  1. **OS 文件锁防死锁**：使用 `flock`（Windows 用 `LockFileEx`）替代“锁文件存在”判断，进程崩溃内核自动放锁；
  2. **多文件整包原子安装**：`det + rec + dict` 全量下载至 `.staging/<id>@<ver>/`，逐文件校验通过后再整目录 `os.Rename`，半截包永不可见；
  3. **续传带 `If-Range`**：防止镜像源更新后拼接出损坏文件；
  4. **信任根隔离**：MVP 将模型 `manifest` 与权重 `sha256` 直接编入已签名公证的 Gotero 主二进制（绝不把 `sha256` 与下载文件同放一台镜像服务器）；权重文件可走 `.verified.json` 缓存，**可执行动态库（`.dylib`/`.dll`/`.so`）拒绝无哈希加载——在 CI 托管运行库清单落地前，用户本地登记运行库时按 TOFU 原则计算并锁定其 `sha256` 存入配置，每次 worker 启动均须算全量 SHA-256 校验通过后才允许加载**。
- **本机已有模型检测与用户自主权**：
  - 只按 **SHA256 哈希** 识别，不按文件名猜；扫描用户指定目录或常见位置命中后，登记为**外部只读引用**（不拷贝、不移动、不删除；同 id 不同 hash 共存不覆盖）；允许手填自备 `det/rec/dict` 并标记「未校验」；
  - 严守 owner 规则：默认不自动下载、不无脑覆盖，仅在用户主动选择后下载或启用。

### 4. 全链路 OCR 国际化（i18n）与语言路由

1. **界面与错误文案全量走 `internal/i18n`**：`internal/ocr/lang.go` 的语种名称、缺包引导（`LanguageError`）及所有 OCR 设置/进度/CLI 提示必须支持 `zh-CN`、`en-US` 及后续扩展语言包，严禁硬编码单一语言。
2. **显式语种控制**：支持 `auto`（默认自动检测）及多语种列表（如 `zh-Hans,en-US`、`es-ES`、`ja-JP`、`fr-FR`、`de-DE` 等），CLI（`--lang`）与 UI 共用同一套标准化解析。
3. **平台 × 语言引擎路由**：
   - macOS 默认走多进程 Vision（英文可选 `--fast` 达到 ~21ms/页），本地 ONNX 模型为可选项；
   - Linux 默认引导下载并启用本地 ONNX 模型包（实现 0→1 离线 OCR）；
   - Windows 默认走多核 WinRT，并在缺失系统语言包时提供本地模型包替代方案；
   - 本地 ONNX 模型按语系拆包并按语言路由（`cjk`、`latin`（覆盖英语及西/法/德等重音拉丁语）、后续按需扩充 `cyrillic`/`arabic`），禁止用中文模型硬跑纯西语/拉丁语文档。

### 5. 明确不做（Non-Goals）

- **不引入本地 HTTP 网关中间件 / 代理服务**：零端口监听、零防火墙弹窗；国内网络可用性靠 `manifest` 内多镜像 `urls[]` 解决。
- **不采用 WASM 推理**：无 GPU/ANE 加速且多线程与内存模型受限，显著慢于原生。
- **不维护独立 C++/Rust helper 工程**：坚持纯 Go + `purego`。
- **本期不承诺公式识别、古籍竖排与复杂多栏版面重建**。

### 6. 分步落地路线

- **Step 0（已完成对拍验证）**：已在 Apple M1 Pro（16GB）上用 `rapidocr 3.10.0` + `onnxruntime 1.32.0` 与 Gotero 多进程 Vision 实测同批样本：
  - `PP-OCRv5 Mobile (CPU, nocls)`：Python RapidOCR `scanned.pdf` 609ms、`zh.pdf` 1038ms、`en.pdf` 1849ms，24 页并发约 `672ms/页`、峰值 RSS `1.8–2.6 GB`；Gotero 纯 Go `purego` ONNX 实现 `scanned.pdf` 仅 `369ms`（快于 Python 版 1.6x）；
  - 对比 Gotero 原生多进程 Vision（`zh.pdf` `104.2 ms/页` @ `717 MB` RSS、`en.pdf` Fast `21.3 ms/页` @ `466 MB` RSS）：数据坐实 **macOS 保持 Vision 为默认、本地 ONNX 为可选项**，本地 ONNX 的主战场是 **Linux（0→1）** 与 **Windows（免系统语言包）**。
- **Step 1（MVP 已落基础闭环）**：已落地编译期 `manifest`、`internal/ocr/modelmgr`（`flock`/`LockFileEx`、`.staging` 整包原子安装、`*.partial` + `Range`/`If-Range`、`*.verified.json`、可执行运行库每次全量 SHA-256、按 hash 外部目录扫描与只读引用）、纯 Go + `purego` 推理包 `internal/ocr/onnx`（ORT C API + DBNet + 宽度分桶批量 CTC + 内嵌词表）、`gotero __ocr-worker --engine=onnx` 空闲退出子进程、`gotero ocr model` CLI 与全链路 `i18n`。
- **Step 2 & 3（部分已落 + 后续）**：已按确认的 R2-A 原型画板落地 `mygo/ui` 设置页「文字识别」分区（`internal/app/ocr_settings.go`，参考 Hex 模型选择器统一系统内置与本地模型卡片、新增 165 MB `ppocrv5-server-cjk` 高精度大模型、5 格速度/精度对比条、中英主导 + 语言数量简介、一键下载/切换/删除、按 SHA-256 导入本机只读引用、静默折叠高级运行库与镜像源并自动锁定 SHA-256 及 `en-US` 双语覆盖）；后续在 CI 托管签名三平台 ORT 运行库（Linux glibc / Windows Authenticode / macOS Developer ID 重签）并视需要评估 DirectML / CoreML EP。

## 备选方案与否决理由

- **独立 C++/Rust helper 可执行文件**：增加三平台交叉编译与版本对齐成本，不如 `gotero __ocr-worker --engine=onnx` + `purego` 轻量统一。
- **本地 HTTP 网关 / RapidOCR-json 常驻服务**：引入端口与防火墙弹窗、失去 `mmap` 零拷贝优势且常驻吃内存。
- **WASM（wazero）推理**：无法利用 ANE/GPU，纯 CPU 推理显著慢于原生。
- **仅在 macOS 用 `purego` 调系统 CoreML**：模型需定长转换且无法解决 Linux 与 Windows 缺口，导致维护两套本地推理栈。

## 后果与边界

- **收益**：主二进制保持零模型膨胀与纯 Go 零 CGO 构建；原生多进程 OCR 实测提速 `5x–50x` 且内存受控；Linux 补齐离线 OCR、Windows 摆脱系统语言包强绑定；OCR UI/错误/多语种识别获得完整 i18n 支持。
- **代价 / 限制**：需在发布流中托管并签名三平台 ORT 动态库与多镜像模型包；Linux 仅支持 glibc 环境；PP-OCR 对公式/古籍竖排/超小脚注存在固有上限。
- **机械门禁 / 回滚点**：`go test -count=1 ./internal/doccheck`、`TestNoWebViewOrHiddenWindow`、`TestMemoryPressureBoundedAndReclaimed`、`GOTERO_MEM_STRESS=1 TestMemoryPressureLongSoak`、以及 `internal/i18n` 与 `internal/ocr` 双语单测。
