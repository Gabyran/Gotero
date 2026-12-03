---
id: PRD-0002
title: Gotero v0.1 Release 上线闭环（Nightly+视频 CI、分发更新与小红书/介绍页）
status: in_progress
date: 2026-12-02
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0004
  - ADR-0005
---

# PRD-0002: Gotero v0.1 Release 上线闭环（Nightly+视频 CI、分发更新与小红书/介绍页）

## 1. 上线节奏与两档里程碑（仓库保持 Private）

结合 `Gabyran/gotero` 暂保持 Private、先聚焦「轻量高性能 + 开箱内置 + Zotero 插件适配与无痛迁移 + 小红书冷启动」的定位，将 Release 明确拆成两档，避免互相绑架：

### 里程碑 A：`v0.1.0-beta.1`（内测体验版 — 距离可发仅 3–5 天）
- **定位**：承接小红书首发与种子用户试用（本地文献库 + 一键无损迁移 Zotero + 原生阅读器/OCR/翻译/分区 + Word 引文 + 内置能力与 `.xpi` 插件运行时）；对外文案如实标注「纯 WebDAV 全量同步与自有抓取扩展正在接入」。
- **只需清完本 PRD 的 Wave 1 + Wave 2 + Wave 3 + Wave 4**：
  1. **Wave 1**：合入在途两个修复分支（`plan-zotero-plugin-support` P0 + `gotero-selfhost` 深色扫描修复）+ 落地 **分层 CI（PR 轻量门禁 + PR UI 自动录屏视频回贴 + Nightly 每日全量测试/录屏/三平台打包）**；
  2. **Wave 2**：迁移保护本地 `prefs`/`extensions/` 不被 `swapLibrary` 冲掉 + Profile 接力导入 + 崩溃日志落盘与 macOS 单实例保护；
  3. **Wave 3**：`mygo.Updater` 签名自动更新 + Tag 发布流水线（macOS universal DMG 签名公证 / Windows NSIS / Linux + 独立公开下载分发位）；
  4. **Wave 4**：小红书首发文案与 52 张真实 UX 截图假动画介绍页最终口径对齐 + 内部 `README.md` / `CHANGELOG.md` / `THIRD_PARTY_NOTICES.md` + 真机冒烟。

### 里程碑 B：`v0.1.0`（完整独立版 — 预计 +2 周）
- 在 `v0.1.0-beta.1` 基础上合入：
  - **`PRD-0003`（去官方依赖）**：全 App 中文术语统一 + 纯 WebDAV 全量文库同步 + 自有浏览器扩展「Gotero 抓取」（零 WebView 方案 F）；
  - **`PRD-0001` Wave 2（P1 插件补齐）**：阅读器扩展点桥接、BBT 引用键公式/LaTeX 转义、Find PDF resolvers、插件管理页缺失 API 提示。

## 2. CI 体系设计

不把重型三平台测试塞进每个 PR 拖慢开发节奏，改成三层分工：
1. **`pr-gate.yml`（秒级门禁）**：`doccheck` + `redline_test` + `go vet`；
2. **`ui-preview.yml`（PR 自动录屏视频）**：改到 `internal/app/`、`internal/pdf/`、`internal/nreader/` 时，用 `mygo` 无头 `ui.Tester` 逐帧录屏并用 `ffmpeg` 合成 `.mp4` + 关键帧截图，自动贴回 PR 描述底部（覆盖旧提交、关 PR 自动清理）；
3. **`nightly.yml`（每日定时全量回归 + 视频 + 安装包）**：每天定时在 `macos-latest` / `windows-latest` / `ubuntu-latest` 上跑全量包单测、全场景录屏视频、并产出三平台真实安装包 artifact，让每天都有可装可测的 Nightly 包。

## 3. Go / No-Go 发版验收清单（`v0.1.0-beta.1`）

- [ ] `plan-zotero-plugin-support`（P0）与 `fix-dark-theme-render` 已合入 `master`；
- [ ] `nightly.yml` 在三平台全绿，且产出带场景视频与可下载三平台安装包；
- [ ] `ui-preview.yml` 在真实 PR 上跑通录屏视频并自动回贴 PR 描述；
- [ ] 从本机 Zotero 重复迁移不再冲掉已有 `prefs` 与 `extensions/`；
- [ ] macOS `.dmg` 与 Windows `gotero-setup-*.exe` 在干净机器上完成安装、迁移、打开扫描 PDF、Word 引文、检查更新冒烟；
- [ ] 小红书图文与官网假动画演示页文案与实际已上线能力 100% 一致（无夸大未接线同步能力）。
