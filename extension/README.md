# Gotero 抓取（跨浏览器文献抓取扩展）

本目录实现 Gotero 自有浏览器抓取扩展「Gotero 抓取」（`PRD-0003 WP-3b`，严格遵循 `ADR-0002` 与 `ADR-0005` 方案 F）：

- **跨浏览器兼容**：构建输出同时生成 Chrome / Edge（Manifest V3，`dist/chrome/`）与 Firefox（WebExtension MV3，`dist/firefox/`），图标由仓库 `resources/icon.png` 自动派生 `16 / 32 / 48 / 128` 尺寸 PNG。
- **零 `eval` 静态编译 752 条站点识别规则**：
  - 构建脚本读取仓库 `web/translate/translators.zip`（共 752 条内置规则）：
    - **704 条 Web 识别规则**（`translatorType & 4`，含 700 条站点规则 + `unAPI` / `COinS` / `Embedded Metadata` / `DOI` 4 条通用兜底规则）与 **11 条 Search 规则**（`translatorType & 8`）全部静态编译为独立 JS 模块 + `translators/index.json` 路由索引（**715 条，0 条失败**）。
    - **37 条纯导入/导出规则**（`translatorType & 1` / `& 2`）由 Gotero 桌面端 `POST /gotero/v1/import`（纯 Go `internal/translate/native`）统一接管。
  - 运行时仅向当前网页按 URL 路由注入命中的静态规则文件，读取真实渲染 DOM，并用扩展后台登录态代发二次请求与附件下载。
- **4 位配对码鉴权与三态弹层**：
  - 本地独立端口 `http://127.0.0.1:23129`，通过 4 位确认码配对发放凭据（兼容 Firefox 每次重装变化扩展 ID）；
  - 弹层支持未运行/未配对引导态、单条文献保存态、多条文献列表态（全选/反选/勾选批量保存），全程使用 `ADR-0005` 统一中文术语。
- **网页快照**：`src/runtime/snapshot.js` 预留 `single-file-core`（AGPL-3.0）优先适配槽位，未加载外部库时使用纯 DOM + 同源样式 + Canvas 静态序列化降级实现。

---

## 一键构建与测试

需要 Node.js（>= 20，零外部 npm 依赖，无需 `npm install`）：

```bash
cd extension

# 1. 构建 Chrome/Edge 与 Firefox 扩展产物（输出到 extension/dist/，已加入 .gitignore）
npm run build

# 2. 运行零 eval / 远程脚本机械门禁扫描
npm run check:no-eval

# 3. 运行全量构建 + 门禁 + 自动化单元测试
npm test
```

---

## 浏览器加载步骤

### Chrome / Microsoft Edge

1. 先运行 `cd extension && npm run build`；
2. 打开 `chrome://extensions`（Edge 打开 `edge://extensions`）；
3. 开启右上角「开发者模式」；
4. 点击「加载已解压的扩展程序」，选择 `extension/dist/chrome/` 目录；
5. 确保 Gotero 桌面端已启动，点击工具栏「Gotero 抓取」图标并核对 4 位配对码即可使用。

### Firefox

1. 先运行 `cd extension && npm run build`；
2. 打开 `about:debugging#/runtime/this-firefox`；
3. 点击「临时载入附加组件…」；
4. 选择 `extension/dist/firefox/manifest.json`；
5. 点击扩展图标完成 4 位配对码确认。

---

## 本地协议（`http://127.0.0.1:23129`）

| 路由 | 方法 | 说明 |
| :--- | :--- | :--- |
| `/gotero/v1/pair/start` | `POST` | 发起配对，返回 `{ pairID, code }`（4 位确认码） |
| `/gotero/v1/pair/status?id=...` | `GET` | 轮询确认状态，返回 `{ pairID, status, token? }` |
| `/gotero/v1/ping` | `GET` | 校验配对凭据与 Gotero 在线状态（未配对返回 `401`） |
| `/gotero/v1/targets` | `GET` | 获取文库与分类列表及当前选中目标 |
| `/gotero/v1/import` | `POST` | 解析 BibTeX / RIS / RefWorks / MARC 等二次格式数据（`dryRun: true` 返回结构化条目） |
| `/gotero/v1/save` | `POST` | 保存识别规则抓取的结构化条目、附件与可选网页快照 |
| `/gotero/v1/capture` | `POST` | 无匹配规则时上传页面 HTML + URL（及可选网页快照）交由 `internal/webcapture` 识别保存 |
