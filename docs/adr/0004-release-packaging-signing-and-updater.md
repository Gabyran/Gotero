---
id: ADR-0004
title: v0.1 私有仓分发、Nightly+视频主导 CI、签名公证与自动更新架构
status: proposed
date: 2026-12-02
owners:
  - gabyran
---

# ADR-0004: v0.1 私有仓分发、Nightly+视频主导 CI、签名公证与自动更新架构

## 背景与问题

当前 `Gabyran/gotero` 保持 **Private 仓库**（暂不切换 Public），对外聚焦于「轻量高性能 + 开箱即用内置能力 + Zotero 插件适配与无痛迁移」。但目前工程验证与发版基建存在三处短板：
1. `.github/workflows/` 仅有手动/分支触发的 `windows.yml`，缺少面向视觉回归的自动化录屏验证与每日全量 Nightly 兜底；
2. 采用分层 CI 策略：**日常 PR 不跑冗长的全平台重构建，而是「PR 轻量门禁 + 自动录屏视频直观验收 + Nightly 定时全量回归与打包」**；
3. `mygo.json` 尚无自动更新公钥配置、无 macOS Developer ID 签名公证与跨平台发布流水线。

## 决策

### 1. CI 架构：Nightly + UI 视频预览为主

1. **PR 轻量门禁（`.github/workflows/pr-gate.yml`）**：
   - 仅跑秒级静态/规则校验：`go test -count=1 ./internal/doccheck`、`go test -count=1 -run TestRedline .`、`go list ./... | grep -v third_party | xargs go vet`。
2. **PR UI 自动录屏流水线（`.github/workflows/ui-preview.yml`）**：
   - 当 PR 触及 `internal/app/`、`internal/pdf/`、`internal/nreader/` 等界面或渲染代码时触发；
   - 利用 `mygo` 无头画布 `ui.Tester` 逐帧渲染真实操作场景，用 `ffmpeg` 合成带场景切换与高亮标注的 `.mp4` 视频及关键帧截图（不依赖显卡或真实桌面权限）；
   - 将预览视频与关键截图发布为 artifact / 预览链接并自动回贴至 PR 描述底部，每次推送覆盖旧产物、关 PR 后清理，实现“看视频秒审 UI 变更”。
3. **Nightly 每日全量流水线（`.github/workflows/nightly.yml`，`schedule` + `workflow_dispatch`）**：
   - 每日定时在 `macos-latest`、`windows-latest`、`ubuntu-latest` 上跑全量包单测（排除 `third_party`）；
   - 产出全场景 UI 录屏视频（覆盖主库、深浅色、扫描 PDF、阅读器批注、翻译、插件设置页等）与三平台可安装 Nightly 产物（macOS `.dmg`、Windows NSIS `setup.exe`、Linux `.deb/.tar.gz`），作为每日可验证的真实安装包基线。

### 2. 打包分发、签名公证与自动更新（基于 `mygo v0.8.3` 原生栈）

1. **仓库可见性**：`Gabyran/gotero` 维持 Private，不以公开源码为 v0.1 前置条件；对外安装包可通过独立公开下载仓库 / 对象存储 / 官网静态页分发（与 `mygo.Updater` 的 `updates.s3` 或公开 release 源对齐）。
2. **三平台打包**：统一走 `go tool mygo build`：
   - **macOS**：`darwin/universal`（合并 `arm64` + `amd64`）`.app` 与 `.dmg`；配置 `macos.signingIdentity` + `macos.notarize`（并核验内嵌 universal `internal/wordint/assets/libZoteroWordIntegration.dylib` 签名）；凭据未就绪时支持 `-skip-notarize` 产出内测包。
   - **Windows**：`windows/amd64` + NSIS `gotero-setup-<version>-amd64.exe`（v0.1 公测阶段不强求 EV 代码签名，在下载页说明 SmartScreen 提示）。
   - **Linux**：`linux/amd64` `.deb` + `.tar.gz`（含 `install.sh`）+ `PKGBUILD`。
3. **自动更新（`mygo.Updater`）**：
   - 通过 `mygo keygen` 生成签名密钥对，公钥写入 `mygo.json`，私钥仅存 Actions Secrets（`MYGO_UPDATER_PRIVATE_KEY`）；
   - 应用内「关于」窗口与菜单增加「检查更新…」与温和的启动检查开关，走签名差分更新并 `mygo.App.Relaunch()`。
4. **两个分发位各放什么（2026-12-05 补充）**：
   - **R2（`dl.gotero.org`）放全量**：`update-<platform>.json`、`.delta`、各平台更新用 `.tar.gz`、`install.sh` / `install.ps1`、`PKGBUILD` 与图标、Windows portable zip 以及全部安装包。`mygo.json` 的 `updates.url`、mygo 生成下一版 delta 时读取的已发布清单与旧包、安装脚本和官网下载按钮都只认这里。
   - **GitHub Release（含公开镜像仓）只放人手动下载的 8 个文件**：`.dmg`、两个 NSIS `setup.exe`、`.deb`、Linux `.tar.gz`、Chrome / Firefox 扩展 zip，以及只覆盖这几个文件的 `SHA256SUMS.txt`。
   - R2 凭据未配置时，`release.yml` 退回给 GitHub Release 上传全量，避免更新文件无处可取。

## 后果与边界

- **收益**：PR 审核聚焦「规则门禁 + 真实录屏视频」，反馈快且视觉回归零盲区；Nightly 每天自动产出可安装真机包，把发版压力分散到日常；不把重型三平台编译阻塞在每个小 PR 上。
- **代价**：Private 仓库无法直接拿仓库自身 GitHub Releases 给公众免登录下载，需为安装包与 `update-<platform>.json` 指定独立公开分发位（公开 release 专用仓或 S3/R2 静态桶）。
- **回滚点**：Nightly 产出预发布产物；Release 默认先以 Draft 上传全部资产、同步 R2 后再自动发布并按 `sort -V` 守护 `Latest` 标记（`workflow_dispatch` 可勾选 `draft: true` 仅建草稿）。

### 5. 发版流水线提速与自动化（2026-12-06 补充）
- **并行关键路径**：拆分 `prepare`（仅 Node 打包浏览器扩展，~12s）与 `gate`（`doccheck` / redline / `go vet`，与四平台构建并行），不再让 Go 校验串行阻塞四平台编译。
- **差分包数量收敛（`mygo.json` `deltas: 1`）**：仅针对紧邻上一版生成差分包（较旧版本自动回退全量包），避免单平台串行跑 3 次 57MB bsdiff 占去 5+ 分钟构建时间。
- **零阻塞 Release Notes 与并发上传**：新增 `scripts/release-notes.sh`（优先取 `CHANGELOG.md` 对应版本，缺省时可选调用 DeepSeek 或回退按 commit 分类汇总，永不阻塞发版）；R2 不可变资产改为 6 路并发上传，更新清单 `update-*.json` 仍严格最后上传；GitHub Release、R2 与 macOS 签名/公证验证补齐瞬态错误自动重试。
