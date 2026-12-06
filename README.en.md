<p align="center">
  <img src="resources/icon.png" width="84" height="84" alt="Gotero">
</p>

<h1 align="center">Gotero</h1>

<p align="center">
  <b>A native desktop reference manager written in Go — fast, light on memory, zero WebView.</b><br>
  <sub><a href="README.md">简体中文</a> · English</sub>
</p>

<p align="center">
  <a href="https://gotero.org">Website</a>
  ·
  <a href="https://gotero.org/docs/">Docs</a>
  ·
  <a href="https://github.com/Gabyran/gotero/releases">Releases</a>
  ·
  <a href="CHANGELOG.md">Changelog</a>
  ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <a href="https://github.com/Gabyran/gotero/releases"><img src="https://img.shields.io/github/v/release/Gabyran/gotero?style=flat-square&color=1d3557" alt="Release"></a>
  <img src="https://img.shields.io/badge/license-AGPL--3.0-1d3557?style=flat-square" alt="AGPL-3.0">
  <img src="https://img.shields.io/badge/Go-1.27+-1d3557?style=flat-square" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-4b5260?style=flat-square" alt="macOS | Windows | Linux">
  <img src="https://img.shields.io/badge/UI-Native%20(Zero%20WebView)-c43c2b?style=flat-square" alt="Zero WebView">
</p>

<p align="center">
  <img src="https://gotero.org/assets/en/01-library-light.png" alt="Gotero library view" width="900">
</p>

Gotero is a ground-up native desktop rewrite of Zotero 7 in Go + [`mygo`](https://github.com/egoist/mygo) (GNU AGPL-3.0). Every window, reader pane, dialog, and plugin page is natively rendered — no embedded browser, no Electron shell, no hidden WebView (enforced mechanically by [`redline_test.go`](redline_test.go)).

It ships with full **Simplified Chinese and English** UI switching (auto-detected from your system locale or toggled in Settings).

- **One native binary, light on memory.** Smooth scrolling through multi-hundred-page scanned PDFs without an embedded browser engine. Reads and annotates **PDF, EPUB, Markdown, DOCX, and CAJ/KDH**.
- **Two-track bilingual PDF reading: immersive reflow + built-in pdf2zh.**
  - **Immersive bilingual view**: reflows multi-column PDFs into readable prose while keeping tables and figures cropped as original images, placing paragraph translations directly below the source.
  - **Layout-preserving PDF translation (`pdf2zh`)**: pure Go with zero Python / zero `uv`; one-click download for BabelDOC's `DocLayout-YOLO` ONNX layout & formula model (isolated in a worker subprocess), true PDF content-stream text erasure, embedded TrueType CJK font subsetting, and side-by-side / alternating dual or mono PDF export.
- **Out-of-the-box translation with `magpie` & CC Switch support.** Free keyless Microsoft Bing Translator (direct access worldwide including Mainland China) out of the box, plus DeepL, DeepLX, Google, Baidu, Tencent, Youdao, Caiyun, Niutrans, OpenAI-compatible endpoints, and an **AI Model** provider reusing [`magpie`](https://github.com/Gabyran/magpie) and **CC Switch** — paired with a domain glossary and spaced-repetition vocabulary book.
- **Scanned PDF dark mode & offline OCR.** Five paper themes (Original, Snow, Sepia, Dark, Black) with grayscale scan inversion. Offline OCR runs natively via **macOS Vision**, **Windows WinRT**, or local **ONNX** models (including PP-OCRv5 Server and Linux support), embedding a searchable text layer without altering the page appearance or existing annotations.
- **In-reader AI Q&A & local MCP server.** Ask questions about the current paper with selected quotes and annotations in the right sidebar. Connect Claude Code, Codex, Cursor, OpenCode, Claude Desktop, Gemini CLI, Windsurf, or Zed to your library in one click via HTTP (`http://127.0.0.1:23119/mcp`) or `gotero mcp` over stdio.
- **Research essentials built in, `.xpi` plugins still welcome.** Journal rankings (CAS / JCR / CCF / CSSCI), citation counts (OpenAlex / Crossref), 12-color annotations, page-level reading heatmaps, literature matrix, citation keys & `.bib` auto-export, Microsoft Word citation plugin (16 CSL styles + 63 locales), and a `goja` runtime for long-tail Zotero `.xpi` plugins.
- **Self-hosted sync & browser capture.** Full-library sync over **WebDAV** (Nutstore, Nextcloud, InfiniCLOUD, etc.) or **S3-compatible** storage (Cloudflare R2, AWS S3, Backblaze B2, MinIO) using append-only oplogs and HLC field-level merges. Includes the **Gotero Capture** browser extension (Chrome / Edge MV3 & Firefox) with 715 statically bundled site translators, zero `eval`, and 4-digit loopback pairing on `127.0.0.1:23129`.
- **Read-only Zotero migration.** Import from a local Zotero data directory (strictly read-only — source files are never modified or deleted) or Zotero online account in one step, carrying over items, collections, annotations, attachments, and plugin settings.

## Screenshots

<table>
  <tr>
    <td width="50%">
      <img src="https://gotero.org/assets/en/10-reader-translate-card.png" alt="PDF reader selection popup and inline translation card"><br>
      <sub><b>Native PDF reader & selection translation</b> — 12-color highlights, inline translation card, glossary hits, vocabulary book, and Ask AI.</sub>
    </td>
    <td width="50%">
      <img src="https://gotero.org/assets/en/08-reader-pdf-dark-scan.png" alt="Dark mode scanned PDF reader"><br>
      <sub><b>Scanned PDF dark mode</b> — grayscale inversion for comfortable night reading and one-click scan detection.</sub>
    </td>
  </tr>
  <tr>
    <td width="50%">
      <img src="https://gotero.org/assets/en/09-reader-ocr-dialog.png" alt="Offline OCR dialog"><br>
      <sub><b>Offline OCR</b> — macOS Vision, Windows WinRT, and local ONNX models embed a searchable text layer without altering the layout.</sub>
    </td>
    <td width="50%">
      <img src="https://gotero.org/assets/en/22-webdav-sync.png" alt="Pure WebDAV sync settings"><br>
      <sub><b>Pure WebDAV & S3 sync</b> — sync metadata and attachments directly to your own server with no third-party account lock-in.</sub>
    </td>
  </tr>
</table>

## Zotero Plugin Parity

Gotero handles high-frequency research workflows natively in Go (all toggleable under **Settings → Plugins**) and runs long-tail logic plugins via its embedded `goja` `.xpi` runtime (see [ADR-0003](docs/adr/0003-zotero-plugin-dual-track-strategy.md)):

| Zotero plugin | In Gotero | Notes |
| :--- | :--- | :--- |
| **GreenFrog / EasyScholar** | `Built-in` | Journal rankings (CAS / JCR / CCF / CSSCI), impact factors, and citation counts |
| **Zotero PDF Translate** | `Built-in` | Free keyless Microsoft Bing Translator out of the box + 10+ services (incl. `magpie` / CC Switch AI models) + glossary & vocabulary book |
| **Zotero pdf2zh / BabelDOC** | `Built-in` | Pure Go + ONNX `DocLayout-YOLO` layout-preserving bilingual/mono PDF translation, zero Python / zero `uv` |
| **Awesome GPT / ARIA** | `Built-in` | Per-paper AI Q&A sidebar + bilingual paragraph translation sharing one model catalog |
| **Zotero OCR** | `Built-in` | Native macOS Vision / Windows WinRT + local ONNX packs (macOS / Windows / Linux) |
| **Ethereal Style / Better BibTeX (core)** | `Built-in` | Reading progress & heatmaps, view groups, citation keys, and `.bib` auto-export |
| **Zotero Connector / Official Cloud Sync** | `Native replacement` | Gotero Capture browser extension + pure WebDAV / S3 full-library sync |
| **Reading List / shortDOI / Notero / ZotMoov** | `.xpi` runtime | Picked during Zotero migration or installed directly from `.xpi` files |

## Install

Download signed/packaged builds for **macOS**, **Windows**, and **Linux** from [GitHub Releases](https://github.com/Gabyran/gotero/releases) or [gotero.org](https://gotero.org).

Gotero includes an in-app updater (top-bar pill with release notes preview and background download) so you stay current without manual reinstalls.

### Build from source

Requirements:
- **Go `1.27.3`** (matching [`go.mod`](go.mod))
- **Node.js `>= 20`** (only needed to build/test the [`extension/`](extension/README.md) browser extension; zero npm dependencies)

```sh
go build -o gotero .
```

Package platform installers with the `mygo` toolchain:

```sh
go tool mygo build -platform darwin/universal -skip-notarize
go tool mygo build -platform windows/amd64
go tool mygo build -platform linux/amd64
```

## CLI & MCP

Gotero exposes the same library operations to the desktop app, CLI, and MCP server — changes made from the terminal or an AI agent hot-reload the running desktop UI automatically.

```sh
gotero gui                          # launch desktop app
gotero search "attention" --json    # search items in the local library
gotero show <key> --json            # inspect item metadata & fields
gotero text <key>                   # read extracted full text
gotero export-bib --out refs.bib    # export BibTeX
gotero ocr model status             # inspect / manage local ONNX OCR models
gotero pdf2zh model download        # download ONNX Runtime & DocLayout-YOLO model
gotero pdf2zh translate paper.pdf   # layout-preserving bilingual PDF translation
gotero mcp                          # run stdio MCP server for local AI agents
```

You can also enable the local HTTP MCP endpoint (`http://127.0.0.1:23119/mcp`) or auto-configure Claude Code, Codex, Cursor, OpenCode, Windsurf, and Zed from **Settings → Plugins → AI Tool Connection (MCP)**.

## Community & Feedback

Questions, bug reports, and feature requests are welcome via [GitHub Issues](https://github.com/Gabyran/gotero/issues) or our WeChat feedback group:

<p align="center">
  <img src="resources/wechat-group.jpg" width="240" alt="Gotero WeChat Feedback Group QR Code"><br>
  <sub>Scan with WeChat to join the Gotero feedback group (if the QR code has expired, please ping us in <a href="https://github.com/Gabyran/gotero/issues">Issues</a>)</sub>
</p>

## Developing & Verification

Before opening a pull request, run the verification gates:

```sh
# 1. Docs & Swarm path guardrails
go test -count=1 ./internal/doccheck

# 2. Zero-WebView architecture redline check
go test -count=1 .

# 3. Vet & core test suites (excluding third_party/)
go list ./... | grep -v third_party | xargs go vet
go test -count=1 ./internal/app ./internal/xpi ./internal/store ./internal/pdf2zh/...

# 4. Browser extension tests & bundle (outputs to extension/dist/)
cd extension && npm test
```

## Contributing (Human-in-the-loop)

Issues and pull requests are welcome. Please read [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`AGENTS.md`](AGENTS.md) first:

- **Human-in-the-loop required**: AI-assisted development is welcome, but every PR and Issue must be verified, read in full, and summarized in your own words by a human contributor.
- **No unsupervised agent-only PRs**.
- **Respect the redlines**: zero WebView / hidden browser windows; single-topic PRs; do not commit marketing assets, large screenshots (`screenshots/`), or prototype artboards (`.ryugi/`).

## Documentation & License

- [Documentation Hub (ADRs & PRDs)](docs/README.md)
- [Contributing Guide](CONTRIBUTING.md)
- [Collaboration & Guardrails (`AGENTS.md`)](AGENTS.md)
- [Changelog](CHANGELOG.md)
- [Release Smoke Checklist](docs/release-checklist.md)
- [Third-Party Notices](THIRD_PARTY_NOTICES.md)

Gotero is licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See [`LICENSE`](LICENSE).
