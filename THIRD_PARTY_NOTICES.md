# 第三方组件与许可证归属说明（Third-Party Notices）

Gotero 本体依据 **GNU Affero General Public License v3.0（AGPL-3.0）** 发布，见根目录 [`LICENSE`](LICENSE)。

本文件基于当前仓库真实源码、构建配置与内置资产逐项核查整理，列出 Gotero 使用的第三方开源软件、样式与本地化数据、转换器脚本及集成资产的来源、路径与许可证信息。

---

## 1. Go 模块直接依赖（`go.mod`）

| 模块 | 版本 | 仓库路径 / 说明 | 许可证 | 核查来源 |
| :--- | :--- | :--- | :--- | :--- |
| `github.com/egoist/mygo` | `v1.0.0-beta.15` | 原生桌面窗口与 `ui` 绘制框架 | MIT License | `go.mod` / Go 模块缓存 `LICENSE`（Copyright © 2026 MyGo contributors） |
| `github.com/dop251/goja`（本地修改版） | `v0.0.0-20261108153707-d8dfb4d8b999` | 通过 `replace => ./third_party/goja` 引入，内置 JS 引擎并补充 `async generator` 支持 | MIT License | [`third_party/goja/LICENSE`](third_party/goja/LICENSE)（Copyright © 2016 Dmitry Panov; Copyright © 2012 Robert Krimen） |
| `github.com/kubai087/kubai-icons/packages/mygo`（本地裁剪适配版） | `0.28.0` + MyGo v1.0 PR #255 | 通过 `replace => ./third_party/kubai-icons-mygo` 引入，仅保留 Gotero 使用的 Line / Layered 图标子集并补充 `flat.Options.ColorFunc` 与静止帧 SVG 缓存 | MIT License（含 Go Fonts 轮廓字形许可） | [`third_party/kubai-icons-mygo/LICENSE`](third_party/kubai-icons-mygo/LICENSE)（Copyright © 2026 yldm-tech & Kubai087）、`licenses/kubai-icons.txt`、`licenses/go-fonts.txt` |
| `github.com/ebitengine/purego` | `v0.11.1` | 无 CGo 调用系统/外部动态库（macOS Word dylib 等） | Apache License 2.0 | `go.mod` / Go 模块缓存 `LICENSE` |
| `github.com/BurntSushi/toml` | `v1.6.0` | TOML 解析库 | MIT License | `go.mod` / Go 模块缓存 `COPYING`（Copyright © 2013 TOML authors） |
| `github.com/mozillazg/go-pinyin` | `v0.21.0` | 中文汉字转拼音词表数据（`internal/pinyin/table.bin` 来源） | MIT License | MIT（Copyright © 2016 mozillazg） |
| `golang.org/x/net` | `v0.59.0` | Go 官方扩展网络库 | BSD-3-Clause License | `go.mod` / Go 模块缓存 `LICENSE`（Copyright 2009 The Go Authors） |
| `golang.org/x/text` | `v0.43.0` | Go 官方扩展文本编码与国际化库 | BSD-3-Clause License | `go.mod` / Go 模块缓存 `LICENSE`（Copyright 2009 The Go Authors） |

---

## 2. 间接依赖与 `third_party/goja` 依赖（`go list -m all`）

### 2.1 已核实本地缓存许可证文件

| 模块 | 版本 | 许可证 | 核查来源 |
| :--- | :--- | :--- | :--- |
| `github.com/dlclark/regexp2/v2` | `v2.11.0` | MIT License | Go 模块缓存 `LICENSE` |
| `github.com/go-sourcemap/sourcemap` | `v2.1.3+incompatible` | BSD-style License | Go 模块缓存 `LICENSE`（Copyright © 2016 Contributors） |
| `github.com/go-text/typesetting` | `v0.3.5` | Unlicense OR BSD-3-Clause | Go 模块缓存 `LICENSE` |
| `github.com/google/pprof` | `v0.0.0-20230207041349-798e818bf904` | Apache License 2.0 | Go 模块缓存 `LICENSE` |
| `golang.org/x/image` | `v0.46.0` | BSD-3-Clause License | Go 模块缓存 `LICENSE` |

### 2.2 其他构建图传递依赖（本地缓存未包含 LICENSE 原文，发版打包前需逐一归档核验）

以下模块出现在 `go list -m all` 或 `third_party/goja/go.mod` 中，因当前离线环境本地模块缓存未存有对应 `LICENSE` 文本，在对外发布二进制分发包生成完整法务附件前，应联网拉取并核验其上游许可文件：

- `github.com/Masterminds/semver/v3` (`v3.5.0`)
- `github.com/chzyer/readline` (`v1.5.0`)
- `github.com/dop251/goja_nodejs` (`v0.0.0-20211022123610-8dd9abb0616d`)
- `github.com/go-text/typesetting-utils` (`v0.0.0-20260419141703-4ffe8874dabc`)
- `github.com/goccy/go-yaml` (`v1.19.2`)
- `github.com/hajimehoshi/go-mp3` (`v0.3.4`)
- `github.com/ianlancetaylor/demangle` (`v0.0.0-20220319035150-800ac71e25c2`)
- `github.com/jfreymuth/oggvorbis` (`v1.0.5`)
- `github.com/jfreymuth/vorbis` (`v1.0.2`)
- `golang.org/x/crypto` (`v0.57.0`)、`golang.org/x/mod` (`v0.41.0`)、`golang.org/x/sync` (`v0.24.0`)、`golang.org/x/sys` (`v0.48.0`)、`golang.org/x/term` (`v0.46.0`)、`golang.org/x/tools` (`v0.51.0`)

---

## 3. 内置引文样式与本地化文件（CSL）

| 资产 | 仓库路径 | 数量与内容 | 许可证 | 核查说明 |
| :--- | :--- | :--- | :--- | :--- |
| CSL 引文样式文件 | `web/cite/styles/*.csl` | 共 **16** 个内置 `.csl` 样式（含 `apa.csl`、`ieee.csl`、`nature.csl`、`china-national-standard-gb-t-7714-2015-numeric.csl`、`chicago-*`、`harvard-cite-them-right.csl` 等） | **CC-BY-SA 3.0**（Creative Commons Attribution-ShareAlike 3.0） | 逐文件核查 `<rights license="http://creativecommons.org/licenses/by-sa/3.0/">` 均声明为 CC-BY-SA 3.0；来源于 Citation Style Language (CSL) / Zotero 样式库 |
| CSL 本地化语言文件 | `internal/cite/data/locales/locales-*.xml` | 共 **63** 个地区/语言 `.xml` 文件（含 `locales-zh-CN.xml`、`locales-en-US.xml` 等） | **CC-BY-SA 3.0**（Creative Commons Attribution-ShareAlike 3.0） | 逐文件核查全部 63 个文件 `<rights>` 标签均为 CC-BY-SA 3.0；来源于 Citation Style Language `locales` 项目 |

---

## 4. 转换器与站点识别规则包（`web/translate/translators.zip`）

- **路径**：`web/translate/translators.zip`
- **双上游来源与锁定提交**：
  - 国际站点基线：`zotero/translators`（AGPL-3.0），提交哈希钉选于 `web/web.go` 的 `TranslatorsCommit`；
  - 中文站点叠加：`l0o0/translators_CN`（AGPL-3.0，覆盖已从 Zotero 主仓移交的 `CNKI.js` 等中文站点规则），提交哈希钉选于 `web/web.go` 的 `TranslatorsCNCommit`；
  - 同步与合并脚本：`scripts/sync-translators.mjs`（由 `.github/workflows/sync-translators.yml` 每周自动检查更新并提 PR，经零 `eval` 门禁与扩展/Go 测试验证后合并）。
- **许可说明**：全部规则保留各上游文件原有的版权头与许可证注释块（绝大多数为 **AGPL-3.0+**，少量为 GPL / MIT，未单列文件头的规则适用其所属上游仓库默认 **AGPL-3.0** 许可）。

---

## 5. Microsoft Word 集成资产（`internal/wordint/assets/`）

| 文件 | 仓库路径 | 性质与来源核查 | 许可证 / 归属说明 |
| :--- | :--- | :--- | :--- |
| `libZoteroWordIntegration.dylib` | `internal/wordint/assets/libZoteroWordIntegration.dylib` | macOS Mach-O 通用动态库（`x86_64` + `arm64`）。经二进制内嵌路径字符串核查，源自上游 `zotero-word-for-mac-integration`（`src/install.m`、`application.m`、`document.m`、`field.m`、`utilities.m` 编译产物） | 源自 Zotero（**AGPL-3.0**）。注意：该资产目前以预编译二进制形式随库嵌入，公开发布前需确保遵守 AGPL-3.0 第 6 条提供对应源码指针或一并开源构建脚本 |
| `Zotero.dotm` | `internal/wordint/assets/Zotero.dotm` | Microsoft Word 2007+ 宏模板（`.dotm`）。经 `docProps/core.xml` 核查，`dc:creator` 为 `Adomas Venčkauskas`，源自 Zotero Word Integration | 源自 Zotero（**AGPL-3.0**），与上游 Word 集成模板一致 |
| `Zotero.scpt` | `internal/wordint/assets/Zotero.scpt` | 已编译 AppleScript 脚本（`FasdUAS`），经字符串核查包含 `callZotero`、`getPath` 及 Zotero Word 通讯提示 | 源自 Zotero Word for Mac Integration（**AGPL-3.0**） |
| `Gotero.bas`、`customUI.xml` | `internal/wordint/assets/wordwin/` | Windows Word VBA 宏源码与 Office Ribbon XML 配置，直接调用本机 `http://127.0.0.1:23119/integration/macWordCommand` | Gotero 原创源码（**AGPL-3.0**） |

---

## 6. 浏览器扩展（`extension/`）

- `extension/package.json` 声明 `"license": "AGPL-3.0-or-later"`，且明确**零外部 npm 运行时依赖**。
- `extension/src/runtime/snapshot.js` 预留了 `single-file-core`（**AGPL-3.0**）的优先调用适配槽位，但当前仓库**并未内嵌** `single-file-core` 文件，运行时使用自研纯 DOM + 同源样式 + Canvas 静态序列化降级实现。

---

## 7. 界面图标

| 目录 | 来源 | 许可证 / 归属说明 |
| :--- | :--- | :--- |
| `internal/icons/svg/` | [Kubai Icons](https://icons.kubai.design)（`kubai-icons` v0.28.0，Line 风格 1.75 描边） | **MIT**，Copyright (c) 2026 Kubai087 and the Kubai Icons contributors |
| `internal/aiicons/svg/`（除 `magpie.svg`、`yylx.svg`） | 模型供应商标志取自 [LobeHub Icons](https://github.com/lobehub/lobe-icons)，经 magpie 项目整理 | **MIT**，Copyright (c) LobeHub；各标志的商标权归对应厂商，仅用于标出模型来源 |
| `internal/aiicons/svg/magpie.svg`、`yylx.svg` | magpie 项目 | 随 magpie 授权使用；`yylx.svg` 商标权归对应服务商 |

---

## 8. AGPL-3.0 合规注意项

1. **Corresponding Source（对应完整源代码）义务（AGPL-3.0 第 5、6 条）**：
   - 任何对外分发 Gotero 二进制安装包（`.dmg`、`setup.exe`、`.deb`、`.tar.gz`）或浏览器扩展分发包的行为，必须同时提供或书面承诺提供同一版本的完整对应源码，涵盖主程序、本地修改的 [`third_party/goja/`](third_party/goja/)、`extension/` 源码与构建脚本。
   - 针对 `internal/wordint/assets/libZoteroWordIntegration.dylib`、`Zotero.dotm` 与 `Zotero.scpt` 预编译/二进制资产，公开对外发布时务必在源码包或 `THIRD_PARTY_NOTICES.md` 中明确给出上游 `zotero/zotero-word-for-mac-integration` 对应版本源码获取方式；若后续对 `.dylib`/`.dotm`/`.scpt` 进行二次编译修改，需将修改后的 Objective-C / VBA / AppleScript 源码纳入仓库或随源码包一并发布。
2. **保留上游版权与许可声明**：
   - 分发源码或打包产物时，须保留 `third_party/goja/LICENSE`、Go 依赖许可证、`web/cite/styles/*.csl` 与 `internal/cite/data/locales/*.xml` 中的 CC-BY-SA 3.0 `<rights>` 及作者/译者信息，以及 `web/translate/translators.zip` 内各转换器原有的版权头与许可证注释。
3. **浏览器扩展静态打包规则的许可延续**：
   - 扩展 `dist/*/translators/` 中的规则文件由 `web/translate/translators.zip` 静态提取编译而来，其原有的 AGPL-3.0 / GPL / MIT 文件头注释在静态生成与打包过程中应保持可追溯，扩展整体继续以 `AGPL-3.0-or-later` 分发。
4. **独立公开分发与仓库可见性**：
   - 若暂时以私有主仓形式面向有限内测用户分发测试包（发版与门禁约定见 [`AGENTS.md`](AGENTS.md) 与 [`docs/release-checklist.md`](docs/release-checklist.md)），应注意一旦向公众广泛分发 AGPL-3.0 二进制产物，需同步开放对应版本源码仓库或提供源码下载包以满足 AGPL-3.0 条款。
