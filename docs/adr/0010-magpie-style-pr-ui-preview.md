---
id: ADR-0010
title: Magpie-for-Gotero：Diff 与实时控件树驱动的 PR UI 自动录屏与验收规范
status: superseded
superseded_by: ADR-0012
date: 2026-12-07
owners:
  - gabyran
---

# ADR-0010: Magpie-for-Gotero：Diff 与实时控件树驱动的 PR UI 自动录屏与验收规范

## 背景与问题

Gotero 是纯 Go + `mygo/ui` 原生桌面应用（见 [ADR-0002](0002-no-webview-native-ui-redline.md)），无法像 Web/Wails 应用那样通过 Playwright 驱动 DOM。此前第一版 PR UI 录屏流水线在 Go 编译之前仅凭改动文件名和 `diff --stat` 做静态匹配，存在四类痛点：

1. **编导盲区**：编导拿不到完整 PR diff、Go UI 调用链与运行时真实控件树，难以自动编排新功能交互，只能依赖少量硬编码场景兜底；`settingsPanes` 信号也未被规则编导消费。
2. **误判短路**：功能 PR 若顺手在 `internal/i18n/locales/*.json` 补充英文翻译键，容易被误判为 i18n PR 而短路成通用的「语言切换」录屏。
3. **关键帧遮挡与失败黑盒**：此前只在场景末尾复用带光标与字幕条的帧作为截图，且步骤失败时直接中断，缺少透明的 `summary` / `mismatch` / `unseen` 报告与自修复闭环。
4. **沙盒路径泄露风险与分支历史膨胀**：测试临时目录（如 `/tmp/Test...`）一旦未折叠为 `~/` 就会出现在录屏画面中；`ui-previews` 分支普通追加提交会随历史视频不断膨胀。

借鉴 `yetone/magpie` 的 `.github/ui-preview/` 机制，同时结合 Gotero 原生 `mygo/ui.Tester` 确定性无头渲染与虚拟时钟优势，正式确立 **Magpie-for-Gotero** 两阶段自动录屏与验收架构。

## 决策

### 1. 两阶段执行：实时控件树 + 完整 Diff + 2 跳调用链

1. **Phase 1 — 导出实时无障碍控件树（`GOTERO_PREVIEW_DUMP_OUTLINES=1`）**：
   - 运行 `TestUIPreviewRecording`（在统一洁净沙盒内），遍历主文库、关于、命令面板、悬浮面板、Zotero 本地/在线迁移向导、浏览器扩展安装向导与全部 19 个设置分区（`paneKeys`）。
   - 每个视图均通过 `tt.Advance(uiPreviewFrameStep)` 推进虚拟时钟至 `!tt.FramePending()` 落定动画后，采集 `tt.AccessAll()`（角色、名称、值、占位符、状态、边界）与 `tt.Texts()`，生成 `outlines.json`。
2. **Phase 2 — 编导生成剧本（`.github/ui-preview/director.mjs`）**：
   - 输入：**完整 PR diff** + **`internal/app/*.go` 2 跳调用链源码上下文（`extractGoCodeContext`）** + **实时 `outlines.json`**。
   - 配置 `UI_PREVIEW_LLM_API_KEY` / `DEEPSEEK_API_KEY` 时调用 LLM 编导，遵循 Magpie 真实性纪律：**只信 diff，不盲信 PR 标题/描述**，仅使用 `outlines.json` 或 diff/2 跳调用链中真实存在的控件目标。
   - 无 API Key 或调用失败时自动回退规则编导（`rule-director`）：必须消费 `settingsPanes` 信号为改动的设置分区生成专属场景；凡同时改动其他功能或设置分区时，严禁因改动 `internal/i18n/locales/*.json` 短路成通用 i18n 录屏。

### 2. 5 类必覆盖场景矩阵（UI 改动 PR 验收标准）

涉及界面改动的 PR 录屏剧本（无论 LLM 编导还是规则编导）应覆盖对应改动范围内的 5 类验证：

1. **主路径完整交互**：真实光标缓动移动 + 点击涟漪 + 状态变化 + `assert_text` 断言，不靠静态首屏充数。
2. **关键弹窗与动画完整落地**：确认/警告/向导弹窗必须通过 `tt.Advance` 推进虚拟时钟直至过渡与弹簧动画落定后再抓关键帧。
3. **边界与异常保护**：错误提示、非法输入拦截、禁用/锁定态（如 `GOTERO_DATA` 环境变量锁定）至少演示代表性路径。
4. **多入口与联动状态**：同一功能跨页面/向导出现时（如设置常规、高级与迁移向导），演示状态同步。
5. **外观与多语言抽检**：至少 1 个场景或步骤覆盖 **深色模式 + `en-US` 英文界面**，验证翻译完整性与零文字截断。

### 3. 独立 `shot`、三段透明报告与步骤失败自修复

1. **独立干净 `shot` 步骤**：支持 `{ "op": "shot", "name": "...", "caption": "..." }`，在交互前后、弹窗落地、报错态、深色+英文等关键节点随时抓取干净大图；截图瞬间自动落定动画并隐藏矢量光标、点击涟漪与底部字幕条，同步写入 `manifest.json` 的 `scenes[].shots[]`。
2. **PR 描述三段透明报告**：PR 描述底部固定预览块（`<!-- gotero-ui-preview:start/end -->`）与在线播放器顶部统一展示：
   - **`summary`**：`**改动**（按代码）`——仅据 diff 概括本次可见界面改动；
   - **`mismatch`**：`> [!WARNING]`——PR 描述声称但 diff 中未实现的界面改动；
   - **`unseen`**：`> [!NOTE]`——沙盒无法真实展示的部分及原因（如 OS 原生文件选择框、外网请求、真实进程重启）。
3. **步骤失败自修复闭环（最多 3 次）**：`record.mjs` 驱动录屏时启用 `GOTERO_PREVIEW_FAIL_REPORT`；任意步骤失败时 Go 端立即导出失败瞬间的实时 `AccessAll + Texts` 为 `failure.json`，回传编导重写该场景剩余步骤并重录（最多 3 次，保证最终 MP4 帧序连续无残帧）。耗尽后回退至 `GOTERO_PREVIEW_ALLOW_PARTIAL=1` 优雅降级，在折叠区透明列出 `⚠️ 有 N 步没能照计划执行`。

### 4. 统一洁净沙盒、防泄露硬断言与发布分支卫生

1. **统一高质量沙盒 Fixture（`newPreviewSandbox`）**：在初始化 `store` 与 `App` 前即锁定隔离 `$HOME`，提供规范路径 `~/Gotero`、`~/Zotero`、`~/Documents/Gotero`、`~/Documents/Gotero-Archive`、`~/Documents/Gotero-Online`、`~/Downloads` 与双语 5 篇代表论文、WebDAV、浏览器扩展配对夹具。
2. **运行时防泄露硬断言（`checkPreviewScreenSanity`）**：在每次 `shot`、关键交互与场景结束时扫描 `tt.Texts()` 与 `tt.AccessAll()`，硬性拦截 `/tmp/Test`、`/var/folders/.../Test*`、未折叠的原始沙盒 `$HOME`、`GOTERO_PREVIEW_SECRETS` 与 `sk-*`/`ghp_*`/`github_pat_*` 令牌；一旦命中立即销毁所有帧与截图，将 `manifest.leak = true` 写入清单并拒绝发布。
3. **发布阶段卫生（`.github/ui-preview/publish.mjs` + `.github/workflows/ui-preview.yml`）**：
   - `detect` 阶段命中 UI 改动（或含 `ui-preview` 标签）时，立即在 PR 描述底部挂上 `⏳ 正在导出实时控件树并录制这次提交的界面改动…` 占位；
   - `publish` 与 `cleanup` 阶段统一以 **orphan 单提交 + `--force-with-lease`** 推送 `ui-previews` 分支，每次推送自动清理所有已关闭 PR 的预览目录，确保分支永不堆积历史视频体积；
   - 更新 PR 描述前轮询 GitHub Pages `poster.png` 与 `preview.mp4` 返回 HTTP 200，消除发布竞态 404。

## 备选方案与否决理由

- **继续为每个新功能手工维护固定录屏脚本**：随设置分区（已达 19 个）与功能增长维护成本线性膨胀，且无法发现 PR 描述与代码不一致（`mismatch`）或自动适配文案微调。
- **使用 Playwright / 真机屏幕录制替代 `mygo/ui.Tester`**：Gotero 无 WebView/DOM（ADR-0002），真机桌面录屏依赖宿主机解锁屏幕且动画时序受机器负载抖动影响；`mygo/ui.Tester` 虚拟时钟无头渲染在 Linux CI 上稳定、高速且 100% 确定性。
- **在 `ui-previews` 分支持续追加普通 commit**：每次 PR 推送都会把 MP4 与 PNG 永久留在 git 历史里，长期拖慢 clone 与 Pages 构建；改为 orphan 单提交 + `--force-with-lease` 可始终保持单提交最小体积。

## 后果与边界

- **收益**：任意 UI PR 在配置 LLM Key 时都能自动基于真实控件树与完整 diff 精准编导、抓取无遮挡干净大图并在失败时自修复；无 Key 时规则编导也能覆盖全部设置分区与核心工作流；防泄露与路径洁净由机械断言兜底。
- **限制 / 边界**：无头沙盒不执行真实联网同步、真实系统文件选择器弹窗或进程重启，需通过 `unseen` 字段如实告知评审者。
- **机械门禁 / 回滚点**：
  - `node --test .github/ui-preview/ui-preview.test.mjs`
  - `go test -count=1 ./internal/app -run '^TestUIPreview(SandboxSanityAndOutlines|PlanShotAndPartialError)$'`
  - `go test -count=1 ./internal/doccheck`
  - 回滚方式：不配置 `UI_PREVIEW_LLM_API_KEY` / `DEEPSEEK_API_KEY` 即自动退回确定性 `rule-director`，或通过 `workflow_dispatch` 手动指定 `scopes` 录制。
