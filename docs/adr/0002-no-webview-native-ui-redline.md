---
id: ADR-0002
title: 纯 Go 原生界面红线：禁止 WebView、网页窗口与隐藏浏览器
status: accepted
date: 2026-12-02
owners:
  - gabyran
---

# ADR-0002: 纯 Go 原生界面红线：禁止 WebView、网页窗口与隐藏浏览器

## 背景与问题

Zotero 原版基于 Firefox / Gecko 引擎，启动慢、内存占用高，且其社区插件生态大量依赖 PDF.js 内部 DOM、XUL `iframe`/`browser`、React 网页大面板以及 `HiddenBrowser`（隐藏浏览器抓取网页）。在推进 Gotero 的 `.xpi` 兼容、机构代理登录（EZProxy）、以及中文抓取插件（如 Jasminum 知网抓取）时，很容易出现“临时嵌一个 WebView 或开一个隐藏窗口绕过”的诱惑。

## 决策

确立不可妥协的架构红线：

1. **禁止任何形式的 WebView / 内嵌浏览器内核**：Gotero 的主界面、PDF/EPUB/Markdown/DOCX 阅读器、设置页、插件面板与对话框一律基于 `mygo/ui` 原生渲染。
2. **禁止隐藏窗口与网页抓取壳**：生产源码不得调用 `NewWebView`、`ui.WebView`、`LoadURL`、`LoadHTML`、`SetFrontend`，也不得构造携带 `URL`、`Hidden` 或 `Page` 的 `mygo.WindowOptions`。原生普通模态窗口（如插件对话框）不受此限。
3. **涉及网页内核能力的统一退让策略**：
   - 依赖 PDF.js 内部 DOM、`iframe`/`browser`、React 大界面的 `.xpi` 插件（如 Awesome GPT、llm-for-zotero、Better Notes 富文本编辑器），不在 `.xpi` 运行时里勉强渲染，在插件管理页通过 `H.missing` 明确告知用户「部分界面需要浏览器内核，Gotero 不支持」；
   - 依赖隐藏浏览器抓取（如 Jasminum 的 `HiddenBrowser` + `ChromeUtils.registerWindowActor`）的接口在 shim 中只打桩并记录缺失 API，对应核心场景改用纯 Go HTTP / 原生抓取；
   - 依赖网页登录态的机构代理（如需要 SSO 登录的 EZProxy）一律打开系统浏览器，经由已支持的 Browser Connector（`saveAttachment`）回存。

## 后果与边界

- **收益**：保住 Gotero 的核心产品优势——秒级启动、低内存、单二进制跨平台分发、无浏览器安全面与打包体积膨胀。
- **代价**：极少数重度依赖网页 DOM/React 的原版 `.xpi` 无法直接运行，高频能力需按 [ADR-0003](0003-zotero-plugin-dual-track-strategy.md) 做纯 Go 内置替代。
- **机械门禁**：根包 `redline_test.go`（已在 `plan-zotero-plugin-support` 分支实现，待随 PRD-0002 Wave 1 合入 `master`）扫描全部非测试 Go 源码，发现违规符号或窗口选项直接令测试失败。
