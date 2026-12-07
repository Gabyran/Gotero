// Dynamic PR UI Video Preview Director for Gotero (Hub-style).
// Analyzes PR diff (+ optional LLM director when configured) and emits a
// validated storyboard JSON executed by `TestUIPreviewRecording` via GOTERO_PREVIEW_PLAN.

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

export const VALID_VIEWS = new Set([
  "main",
  "settings",
  "about",
  "commands",
  "panel",
  "migrate",
  "reader_translate",
]);

export const VALID_PANES = new Set([
  "general",
  "sync",
  "capture",
  "export",
  "cite",
  "reader",
  "rank",
  "advanced",
  "keys",
  "translate",
  "cited",
  "tags",
  "terms",
  "appearance",
  "menus",
]);

export const VALID_OPS = new Set([
  "hold",
  "caption",
  "click",
  "type",
  "set_dark",
  "set_locale",
  "set_pane",
  "assert_text",
  "open_reader",
  "reader_theme",
  "reader_page",
  "close_reader",
  "open_capture_wizard",
  "trigger_capture_pairing",
  "approve_capture_pairing",
  "close_capture_wizard",
  "prepare_datadir_pick",
  "prepare_migrate_target",
]);

const PANE_FILE_RULES = [
  { pane: "sync", re: /^internal\/app\/webdav/ },
  { pane: "capture", re: /^internal\/app\/capture_ext/ },
  { pane: "export", re: /^internal\/app\/(autobib_settings|export)/ },
  { pane: "cite", re: /^internal\/app\/(style_|create_bib)/ },
  { pane: "reader", re: /^internal\/app\/(settings_reader|annotcolors_settings|reader_themes|heat_ui)/ },
  { pane: "advanced", re: /^internal\/app\/(settings_datadir|settings_base_path|settings_mcp|settings_openurl|word_settings)/ },
  { pane: "keys", re: /^internal\/app\/settings_keys/ },
  { pane: "tags", re: /^internal\/app\/tags_settings/ },
  { pane: "appearance", re: /^internal\/app\/appearance/ },
  { pane: "menus", re: /^internal\/app\/(settings_menu|item_menu_)/ },
];

export function analyzeDiffSignals({ files = [], diffText = "", prTitle = "", prBody = "" } = {}) {
  const normalized = files
    .map((f) => String(f || "").trim().replace(/^\.\//, ""))
    .filter(Boolean);

  const nonTestFiles = normalized.filter((f) => !/_test\.go$/.test(f));
  const uiPreviewTouched = normalized.some(
    (f) =>
      /^internal\/app\/ui_preview/.test(f) ||
      /^\.github\/ui-preview\//.test(f) ||
      /^\.github\/workflows\/ui-preview\.yml$/.test(f)
  );

  const i18nCodeTouched =
    nonTestFiles.some(
      (f) => /^internal\/i18n\/[^/]+\.go$/.test(f) || f === "internal/app/i18n.go"
    ) || /prefUILanguage|intl\.locale\.requested|settingsLanguage/i.test(diffText);

  const i18nLocaleOnlyTouched = nonTestFiles.some((f) =>
    /^internal\/i18n\/locales\//.test(f)
  );

  const datadirTouched = nonTestFiles.some(
    (f) =>
      /^internal\/datadir\//.test(f) ||
      /^internal\/app\/settings_datadir\.go$/.test(f) ||
      /^internal\/app\/migrate_(view|online)\.go$/.test(f)
  );

  const captureTouched = nonTestFiles.some(
    (f) =>
      /^internal\/app\/capture_ext/.test(f) ||
      /^internal\/extbundle\//.test(f) ||
      /^internal\/connector\/capture/.test(f) ||
      /^extension\//.test(f)
  );

  const syncTouched = nonTestFiles.some(
    (f) =>
      /^internal\/app\/webdav/.test(f) ||
      /^internal\/app\/sync/.test(f) ||
      /^internal\/sync\//.test(f)
  );

  const readerTouched = nonTestFiles.some(
    (f) =>
      /^internal\/app\/(reader|annot|flow_|langtr|settings_reader)/.test(f) ||
      /^internal\/(nreader|pdf|pdfapi|reader|langtr|ocr)\//.test(f)
  );

  const commandTouched = nonTestFiles.some((f) =>
    /^internal\/app\/(cmd|command|search|panel)/.test(f)
  );

  const aboutTouched = nonTestFiles.some((f) =>
    /^internal\/app\/(about_window|updater)/.test(f)
  );

  const libraryTouched = nonTestFiles.some(
    (f) =>
      /^internal\/app\/(view_|columns|library|tags_panel|item_|menu_items|file_menu|backlinks|preview|notes_hub)/.test(f) ||
      /^internal\/icons\//.test(f) ||
      /^resources\//.test(f)
  );

  const settingsGeneralTouched = nonTestFiles.some((f) =>
    /^internal\/app\/(settings\.go|settings_panes\.go|settings_prefs\.go)$/.test(f)
  );

  const hasOtherFeature =
    datadirTouched ||
    captureTouched ||
    syncTouched ||
    readerTouched ||
    commandTouched ||
    aboutTouched ||
    libraryTouched;

  const i18nTouched = i18nCodeTouched || (i18nLocaleOnlyTouched && !hasOtherFeature && !settingsGeneralTouched);

  const settingsPanes = [];
  for (const { pane, re } of PANE_FILE_RULES) {
    if (nonTestFiles.some((f) => re.test(f))) {
      settingsPanes.push(pane);
    }
  }

  const anyAppUI = nonTestFiles.some(
    (f) =>
      /^internal\/app\//.test(f) ||
      /^internal\/datadir\//.test(f) ||
      /^internal\/i18n\//.test(f) ||
      /^internal\/icons\//.test(f) ||
      /^internal\/(nreader|pdf|pdfapi|reader|langtr|ocr|sync|extbundle)\//.test(f) ||
      /^extension\//.test(f) ||
      /^resources\//.test(f)
  );

  return {
    files: normalized,
    uiChanged: anyAppUI || uiPreviewTouched,
    uiPreviewTouched,
    i18n: i18nTouched,
    datadir: datadirTouched,
    capture: captureTouched,
    sync: syncTouched,
    reader: readerTouched,
    command: commandTouched,
    about: aboutTouched,
    library: libraryTouched,
    settingsGeneral: settingsGeneralTouched,
    settingsPanes,
    prTitle: String(prTitle || "").trim(),
    prBody: String(prBody || "").trim(),
  };
}

function buildI18nScenes() {
  return [
    {
      id: "settings-language-switch-en",
      scope: "i18n",
      name: "设置 → 常规 · 实时切换软件语言为 English",
      description: "在「常规 → 语言」中点击界面语言下拉框选择 English，设置页与左侧栏即时切换为英文且无需重启",
      still: "01-settings-language-switch-en.png",
      view: "settings",
      pane: "general",
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "hold", frames: 14 },
        { op: "caption", text: "设置 → 常规：点击「语言」下拉框切换软件界面语言" },
        { op: "click", target: "界面语言", steps: 14 },
        { op: "hold", frames: 10 },
        { op: "click", target: "English", steps: 12 },
        { op: "assert_text", text: "Interface Language" },
        { op: "assert_text", text: "General" },
        { op: "caption", text: "已即时切换为 English · 无需重启" },
        { op: "hold", frames: 28 },
      ],
    },
    {
      id: "settings-en-panes-tour",
      scope: "i18n",
      name: "English Settings · Cite / Reader / Advanced / Tags / Appearance / Menus",
      description: "逐一浏览英文模式下的多个设置分区，验证路径排版、下拉默认值与零文字截断",
      still: "02-settings-en-panes.png",
      view: "settings",
      pane: "general",
      dark: false,
      steps: [
        { op: "caption", text: "Settings → Cite · Default style & installed CSL list" },
        { op: "click", target: "Cite", steps: 12 },
        { op: "assert_text", text: "Quick Copy" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "Settings → Reader · Annotation Colors & Reading Activity" },
        { op: "click", target: "Reader", steps: 10 },
        { op: "assert_text", text: "Reading Activity" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "Settings → Advanced · Full-width paths & MCP connection" },
        { op: "click", target: "Advanced", steps: 10 },
        { op: "assert_text", text: "Full-Text Index" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "Settings → Tags · Separator & Sort dropdowns" },
        { op: "click", target: "Tags", steps: 10 },
        { op: "assert_text", text: "Quick Tagging" },
        { op: "hold", frames: 16 },
        { op: "caption", text: "Settings → Appearance · Live localized preview & Quick Actions" },
        { op: "click", target: "Appearance", steps: 10 },
        { op: "assert_text", text: "Accent Color" },
        { op: "hold", frames: 20 },
      ],
    },
    {
      id: "library-en-light",
      scope: "library",
      name: "English Main Library · Light Theme & Detail Pane",
      description: "英文主文库浅色界面：左侧导航、表格列头（Title/Creator/Date/Item Type/Progress）与右侧动态 Schema 详情栏",
      still: "03-library-en-light.png",
      view: "main",
      locale: "en-US",
      dark: false,
      steps: [
        { op: "assert_text", text: "My Library" },
        { op: "assert_text", text: "Notes Hub" },
        { op: "hold", frames: 14 },
        { op: "caption", text: "English Library · Click item to inspect English Zotero schema fields" },
        { op: "click", target: "Attention Is All You Need", steps: 14 },
        { op: "assert_text", text: "Conference Paper" },
        { op: "assert_text", text: "Abstract" },
        { op: "hold", frames: 28 },
      ],
    },
    {
      id: "library-en-dark",
      scope: "library",
      name: "English Main Library · Dark Theme",
      description: "英文主文库切换深色模式并查看中文期刊条目在英文界面下的双语元数据展示",
      still: "04-library-en-dark.png",
      view: "main",
      dark: false,
      steps: [
        { op: "click", target: "医学影像残差网络综述", steps: 14 },
        { op: "hold", frames: 12 },
        { op: "caption", text: "English Library · Dark Theme" },
        { op: "set_dark", dark: true },
        { op: "assert_text", text: "Journal Article" },
        { op: "hold", frames: 28 },
      ],
    },
    {
      id: "commands-and-about-en",
      scope: "command",
      name: "English Command Palette · Instant Filter",
      description: "在英文模式下呼出全局命令面板并输入 Settings 过滤英文命令",
      still: "05-commands-en.png",
      view: "commands",
      dark: false,
      steps: [
        { op: "hold", frames: 12 },
        { op: "caption", text: "English Command Palette · Type 'Settings'" },
        { op: "type", text: "Settings" },
        { op: "assert_text", text: "Settings…" },
        { op: "hold", frames: 24 },
      ],
    },
    {
      id: "about-en",
      scope: "i18n",
      name: "English About & Software Update Dialog",
      description: "英文模式下的「关于 gotero」与软件更新窗口",
      still: "06-about-en.png",
      view: "about",
      dark: false,
      steps: [
        { op: "assert_text", text: "Software Update" },
        { op: "assert_text", text: "Check for Updates…" },
        { op: "hold", frames: 24 },
      ],
    },
    {
      id: "settings-language-follow-system-and-zh",
      scope: "i18n",
      name: "Follow System & Live Switch Back to 简体中文",
      description: "演示选择「Follow System」显示当前跟随语言，再一键切回简体中文",
      still: "07-settings-follow-system.png",
      view: "settings",
      pane: "general",
      dark: false,
      steps: [
        { op: "hold", frames: 10 },
        { op: "caption", text: "Switch Language → Follow System" },
        { op: "click", target: "Interface Language", steps: 12 },
        { op: "hold", frames: 8 },
        { op: "click", target: "Follow System", steps: 12 },
        { op: "hold", frames: 20 },
        { op: "caption", text: "实时切回简体中文 · 界面即刻恢复中文" },
        { op: "set_locale", locale: "zh-CN" },
        { op: "assert_text", text: "界面语言" },
        { op: "hold", frames: 22 },
      ],
    },
  ];
}

function buildLibraryScenes() {
  return [
    {
      id: "library-light",
      scope: "library",
      name: "主文库浅色界面 · 点击查看条目详情",
      description: "展示左侧分类与标签树、中间文献列表及右侧详情面板",
      still: "library-light.png",
      view: "main",
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "hold", frames: 12 },
        { op: "click", target: "Attention Is All You Need", steps: 14 },
        { op: "assert_text", text: "Vaswani" },
        { op: "hold", frames: 24 },
      ],
    },
    {
      id: "library-dark",
      scope: "library",
      name: "切换中文文献条目与深色主题",
      description: "点击中文期刊综述条目并将主界面切换为深色外观",
      still: "library-dark.png",
      view: "main",
      dark: false,
      steps: [
        { op: "click", target: "医学影像残差网络综述", steps: 14 },
        { op: "hold", frames: 12 },
        { op: "set_dark", dark: true },
        { op: "assert_text", text: "计算机学报" },
        { op: "hold", frames: 26 },
      ],
    },
  ];
}

function buildReaderScenes() {
  return [
    {
      id: "reader-pdf-themes",
      scope: "reader",
      name: "原生 PDF 阅读器 · 浅色 / 棕褐 / 深色与翻页",
      description: "打开原生 PDF 阅读器并依次切换浅色、护眼棕褐、深色模式与翻页渲染",
      still: "reader-pdf.png",
      view: "main",
      dark: false,
      steps: [
        { op: "open_reader" },
        { op: "caption", text: "原生 PDF 阅读器 · 浅色高清渲染" },
        { op: "hold", frames: 20 },
        { op: "caption", text: "切换至棕褐护眼纸张主题" },
        { op: "reader_theme", theme: "sepia" },
        { op: "hold", frames: 20 },
        { op: "caption", text: "切换至深色模式并翻至第 2 页" },
        { op: "reader_theme", theme: "dark" },
        { op: "hold", frames: 14 },
        { op: "reader_page", page: 1 },
        { op: "hold", frames: 22 },
        { op: "close_reader" },
      ],
    },
    {
      id: "reader-translate-annot",
      scope: "reader",
      name: "阅读器批注与原生划词翻译卡片",
      description: "在 PDF 阅读器中选中文本并弹出原生划词翻译结果卡片",
      still: "reader-translate.png",
      view: "reader_translate",
      steps: [],
    },
  ];
}

function buildSyncScenes() {
  return [
    {
      id: "settings-webdav-sync",
      scope: "sync",
      name: "纯 WebDAV 同步设置页",
      description: "配置坚果云 / Nextcloud WebDAV 地址、自动同步频率与冲突处理",
      still: "settings-sync.png",
      view: "settings",
      pane: "sync",
      dark: false,
      steps: [
        { op: "assert_text", text: "立即同步" },
        { op: "hold", frames: 28 },
      ],
    },
  ];
}

function buildCaptureScenes() {
  return [
    {
      id: "capture-install-wizard",
      scope: "capture",
      name: "浏览器扩展设置与 3 步安装配对向导",
      description: "点击「连接另一个浏览器…」弹出模态向导，切换 Edge / Firefox 并实时核对 4 位确认码完成配对",
      still: "capture-wizard.png",
      view: "settings",
      pane: "capture",
      dark: false,
      steps: [
        { op: "assert_text", text: "已连上的浏览器" },
        { op: "hold", frames: 16 },
        { op: "click", target: "连接另一个浏览器…", steps: 14 },
        { op: "open_capture_wizard" },
        { op: "hold", frames: 16 },
        { op: "caption", text: "向导 · 切换 Edge 与 Firefox 安装说明" },
        { op: "click", target: "Edge", steps: 12 },
        { op: "hold", frames: 12 },
        { op: "click", target: "Firefox", steps: 12 },
        { op: "hold", frames: 12 },
        { op: "caption", text: "向导第 3 步 · 收到扩展连接请求，核对 4 位确认码" },
        { op: "trigger_capture_pairing" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "点击「允许连接」完成浏览器扩展配对" },
        { op: "approve_capture_pairing" },
        { op: "assert_text", text: "已连接" },
        { op: "hold", frames: 24 },
        { op: "close_capture_wizard" },
      ],
    },
  ];
}

function buildDataDirScenes() {
  return [
    {
      id: "settings-storage-empty-migrate",
      scope: "datadir",
      name: "设置 → 常规 · 选择空目录并发起迁移",
      description: "在「常规 → 存储位置」中点击「更改…」选择空目录，依次展示「目录为空」迁移确认、「需要重新启动」提示及待迁移操作栏",
      still: "settings-storage-empty-migrate.png",
      view: "settings",
      pane: "general",
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "prepare_datadir_pick", target: "empty" },
        { op: "assert_text", text: "存储位置" },
        { op: "assert_text", text: "数据目录" },
        { op: "caption", text: "设置 → 常规：新增「存储位置」卡片，可直接更改数据目录" },
        { op: "hold", frames: 18 },
        { op: "click", target: "更改…", steps: 14 },
        { op: "assert_text", text: "目录为空" },
        { op: "caption", text: "选中空目录后提示复制 gotero.db 与 storage（原目录保留不删）" },
        { op: "hold", frames: 24 },
        { op: "click", target: "迁移", steps: 12 },
        { op: "assert_text", text: "需要重新启动" },
        { op: "caption", text: "确认迁移后提示重启生效，可选择「立即重启」或「稍后重启」" },
        { op: "hold", frames: 22 },
        { op: "click", target: "稍后重启", steps: 12 },
        { op: "assert_text", text: "取消迁移" },
        { op: "caption", text: "待迁移状态持续展示，支持随时「取消迁移」或「立即重启」" },
        { op: "hold", frames: 26 },
      ],
    },
    {
      id: "settings-storage-root-and-guards",
      scope: "datadir",
      name: "设置 → 常规 · 目录校验（防嵌套 / 非空警告 / 根目录引导）",
      description: "演示误选当前目录子目录时的即时拦截、误选非空普通文件夹时的警告弹窗，以及直接选磁盘根目录时的子目录引导弹窗",
      still: "settings-storage-root-and-guards.png",
      view: "settings",
      pane: "general",
      dark: false,
      steps: [
        { op: "prepare_datadir_pick", target: "nested" },
        { op: "caption", text: "误选当前目录的子文件夹：立即拦截并提示不能互相包含" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "新数据目录不能与当前数据目录互相包含。" },
        { op: "hold", frames: 22 },
        { op: "prepare_datadir_pick", target: "nonempty" },
        { op: "caption", text: "选中非空且非 Gotero 文库的目录：弹出「目录非空」确认警告" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "目录非空" },
        { op: "hold", frames: 22 },
        { op: "click", target: "取消", steps: 10 },
        { op: "prepare_datadir_pick", target: "root" },
        { op: "caption", text: "直接选中磁盘根目录：弹窗引导改用 Gotero 子文件夹" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "不能使用磁盘根目录" },
        { op: "hold", frames: 28 },
      ],
    },
    {
      id: "settings-storage-advanced-cancel",
      scope: "datadir",
      name: "设置 → 高级 · 取消待迁移并演示切换已有文库",
      description: "关闭弹窗后切到「高级 → 文件放在哪」，取消待迁移任务，并演示选中已有 Gotero 文库时直接提示重启生效",
      still: "settings-storage-advanced-cancel.png",
      view: "settings",
      pane: "general",
      dark: false,
      steps: [
        { op: "click", target: "取消", steps: 10, optional: true },
        { op: "caption", text: "切到「高级 → 文件放在哪」，待迁移状态与常规页保持同步" },
        { op: "click", target: "高级", steps: 12 },
        { op: "assert_text", text: "文件放在哪" },
        { op: "assert_text", text: "取消迁移" },
        { op: "hold", frames: 20 },
        { op: "click", target: "取消迁移", steps: 12 },
        { op: "caption", text: "已取消待迁移任务；再演示选中已有 Gotero 文库目录" },
        { op: "hold", frames: 16 },
        { op: "prepare_datadir_pick", target: "existing_library" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "需要重新启动" },
        { op: "caption", text: "识别到已有 Gotero 文库，无需复制文件，重启即可直接切换" },
        { op: "hold", frames: 22 },
        { op: "click", target: "稍后重启", steps: 10 },
        { op: "hold", frames: 18 },
      ],
    },
    {
      id: "migrate-zotero-local-target",
      scope: "datadir",
      name: "从 Zotero 迁移（本地预览）· 直选存储位置与防误选",
      description: "在本地 Zotero 迁移预览页中演示拒绝非空普通文件夹，随后选择空目录作为新存储位置并支持一键「恢复当前」",
      still: "migrate-zotero-local-target.png",
      view: "migrate",
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "assert_text", text: "Gotero 存储位置" },
        { op: "caption", text: "从 Zotero 迁移预览页：可先查看附件体积并直接更改存储位置" },
        { op: "hold", frames: 18 },
        { op: "prepare_migrate_target", target: "nonempty" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。" },
        { op: "caption", text: "拒绝非空且非 Gotero 文库的普通目录，防止误动用户文件" },
        { op: "hold", frames: 24 },
        { op: "prepare_migrate_target", target: "empty" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "恢复当前" },
        { op: "caption", text: "选定目标目录后，迁移将直接写入该位置并热切换（不经 C 盘中转）" },
        { op: "hold", frames: 26 },
      ],
    },
    {
      id: "migrate-zotero-target-confirm",
      scope: "datadir",
      name: "从 Zotero 迁移 · 目标目录已有文库时的备份确认页",
      description: "当所选存储位置已包含 Gotero 文库时，点击「开始迁移」进入确认页，明确说明替换与自动备份位置",
      still: "migrate-zotero-target-confirm.png",
      view: "migrate",
      dark: false,
      steps: [
        { op: "prepare_migrate_target", target: "existing_library" },
        { op: "caption", text: "若所选目标目录已有 Gotero 文库，点击「开始迁移」会先确认" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "hold", frames: 14 },
        { op: "click", target: "开始迁移", steps: 12 },
        { op: "assert_text", text: "确认迁移" },
        { op: "assert_text", text: "所选存储位置已有 Gotero 文库，会被整体替换，并自动切换到该位置。" },
        { op: "caption", text: "确认页清晰提示目标文库将被保留为 .before-migration 备份" },
        { op: "hold", frames: 28 },
      ],
    },
    {
      id: "migrate-zotero-online-target",
      scope: "datadir",
      name: "从 Zotero 迁移（在线拉取）· 同步支持直选存储位置",
      description: "切换到「从 zotero.org 读取」模式，验证在线拉取页面同样可直接更改 Gotero 存储位置",
      still: "migrate-zotero-online-target.png",
      view: "migrate",
      dark: false,
      steps: [
        { op: "prepare_migrate_target", target: "online" },
        { op: "assert_text", text: "同时下载附件文件" },
        { op: "assert_text", text: "Gotero 存储位置" },
        { op: "caption", text: "在线拉取 zotero.org 附件前，同样可直接指定目标磁盘目录" },
        { op: "hold", frames: 18 },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "恢复当前" },
        { op: "hold", frames: 26 },
      ],
    },
    {
      id: "settings-storage-env-dark-en",
      scope: "datadir",
      name: "环境变量锁定、深色模式与英文界面验证",
      description: "展示 GOTERO_DATA 环境变量锁定态（禁用更改按钮并提示来源），以及深色 + 英文模式下的存储位置卡片排版",
      still: "settings-storage-env-dark-en.png",
      view: "settings",
      pane: "general",
      dark: true,
      steps: [
        { op: "prepare_datadir_pick", target: "env_fixed" },
        { op: "assert_text", text: "已由 GOTERO_DATA 环境变量指定" },
        { op: "caption", text: "深色模式 · GOTERO_DATA 指定时自动锁定「更改…」并标明来源" },
        { op: "hold", frames: 24 },
        { op: "prepare_datadir_pick", target: "env_clear" },
        { op: "set_locale", locale: "en-US" },
        { op: "assert_text", text: "Storage Location" },
        { op: "assert_text", text: "Data Directory" },
        { op: "caption", text: "Dark + English · Storage Location & Data Directory" },
        { op: "hold", frames: 28 },
      ],
    },
  ];
}

function buildCommandScenes() {
  return [
    {
      id: "command-palette",
      scope: "command",
      name: "全局命令面板 · 关键词实时检索",
      description: "唤醒原生命令面板并输入关键词过滤核心操作",
      still: "command-palette.png",
      view: "commands",
      dark: false,
      steps: [
        { op: "hold", frames: 12 },
        { op: "type", text: "设置" },
        { op: "assert_text", text: "设置…" },
        { op: "hold", frames: 24 },
      ],
    },
  ];
}

export function composeStoryboard({
  files = [],
  diffText = "",
  prTitle = "",
  prBody = "",
  forcedScopes = [],
} = {}) {
  if (forcedScopes.length > 0) {
    const set = new Set(forcedScopes.map((s) => s.toLowerCase()));
    const all = set.has("all");
    const scenes = [];
    if (all || set.has("i18n")) scenes.push(...buildI18nScenes());
    if (all || set.has("datadir")) scenes.push(...buildDataDirScenes());
    if ((all || set.has("library")) && !set.has("i18n") && !all) scenes.push(...buildLibraryScenes());
    if (all || set.has("reader")) scenes.push(...buildReaderScenes());
    if (all || set.has("sync")) scenes.push(...buildSyncScenes());
    if (all || set.has("capture")) scenes.push(...buildCaptureScenes());
    if ((all || set.has("command")) && !set.has("i18n") && !all) scenes.push(...buildCommandScenes());
    return {
      title: prTitle || "Gotero UI Preview",
      director: "diff-director",
      scopes: [...new Set(scenes.map((s) => s.scope).filter(Boolean))],
      scenes,
    };
  }

  const sig = analyzeDiffSignals({ files, diffText, prTitle, prBody });
  if (!sig.uiChanged) {
    return { title: prTitle || "", director: "diff-director", scopes: [], scenes: [] };
  }

  const scenes = [];

  if (sig.i18n) {
    // PR touches i18n / language settings -> compose dedicated bilingual & English showcase!
    scenes.push(...buildI18nScenes());
  } else {
    if (sig.datadir) scenes.push(...buildDataDirScenes());
    if (sig.capture) scenes.push(...buildCaptureScenes());
    if (sig.sync) scenes.push(...buildSyncScenes());
    if (sig.reader) scenes.push(...buildReaderScenes());
    if (sig.command) scenes.push(...buildCommandScenes());
    if (sig.library || (sig.settingsGeneral && scenes.length === 0) || scenes.length === 0) {
      scenes.push(...buildLibraryScenes());
    }
    if (sig.about) {
      scenes.push({
        id: "about-dialog",
        scope: "library",
        name: "关于 gotero 与软件更新窗口",
        description: "展示版本信息、自动更新状态与许可证",
        still: "about-dialog.png",
        view: "about",
        dark: false,
        steps: [{ op: "hold", frames: 24 }],
      });
    }
  }

  // Number still filenames deterministically for clean ordering.
  const numbered = scenes.map((s, idx) => ({
    ...s,
    still: `${String(idx + 1).padStart(2, "0")}-${s.id}.png`,
  }));

  return {
    title: prTitle || "Gotero Dynamic UI Preview",
    director: "diff-director",
    scopes: [...new Set(numbered.map((s) => s.scope).filter(Boolean))],
    scenes: numbered,
  };
}

export function validatePlan(plan) {
  if (!plan || typeof plan !== "object" || !Array.isArray(plan.scenes) || plan.scenes.length === 0) {
    return { ok: false, error: "plan must contain a non-empty scenes array" };
  }
  if (plan.scenes.length > 10) {
    return { ok: false, error: "plan has too many scenes (>10)" };
  }
  for (const sc of plan.scenes) {
    if (!sc || typeof sc !== "object") return { ok: false, error: "invalid scene entry" };
    if (!sc.id || !sc.name || !VALID_VIEWS.has(sc.view)) {
      return { ok: false, error: `invalid scene view/id/name: ${sc.id}` };
    }
    if (sc.pane && !VALID_PANES.has(sc.pane)) {
      return { ok: false, error: `invalid settings pane: ${sc.pane}` };
    }
    if (!Array.isArray(sc.steps)) {
      return { ok: false, error: `scene ${sc.id} missing steps array` };
    }
    for (const st of sc.steps) {
      if (!st || !VALID_OPS.has(st.op)) {
        return { ok: false, error: `scene ${sc.id} invalid op: ${st?.op}` };
      }
    }
  }
  return { ok: true };
}

async function tryLLMDirector({ files, diffStat, diffExcerpt, prTitle, prBody, fallbackPlan }) {
  const apiKey = process.env.UI_PREVIEW_LLM_API_KEY || process.env.OPENAI_API_KEY || "";
  if (!apiKey) return null;

  const baseUrl = (process.env.UI_PREVIEW_LLM_BASE_URL || "https://api.openai.com/v1").replace(/\/$/, "");
  const model = process.env.UI_PREVIEW_LLM_MODEL || "gpt-4.1-mini";

  const prompt = [
    "You are the UI Video Preview Director for Gotero (a Go + mygo native desktop Zotero client).",
    "Given the PR title, changed files, and diff summary, return ONLY a JSON storyboard matching this schema:",
    JSON.stringify({
      title: "string",
      scopes: ["i18n|library|reader|sync|capture|command"],
      scenes: [
        {
          id: "kebab-case",
          scope: "string",
          name: "short title",
          description: "one-line description",
          still: "01-id.png",
          view: "main|settings|about|commands|panel|reader_translate",
          pane: "general|sync|capture|export|cite|reader|advanced|keys|tags|appearance|menus",
          locale: "zh-CN|en-US|auto (optional)",
          dark: false,
          steps: [
            { op: "hold", frames: 14 },
            { op: "caption", text: "..." },
            { op: "click", target: "visible label or accessibility name", steps: 12 },
            { op: "type", text: "..." },
            { op: "set_dark", dark: true },
            { op: "set_locale", locale: "en-US" },
            { op: "assert_text", text: "expected visible text" },
          ],
        },
      ],
    }),
    "Rules: 3-7 focused scenes showcasing THIS PR's actual UI changes. Never invent click targets that do not exist in Gotero.",
    `PR Title: ${prTitle}`,
    `PR Body:\n${prBody.slice(0, 1200)}`,
    `Changed Files:\n${files.slice(0, 60).join("\n")}`,
    `Diff Stat:\n${diffStat.slice(0, 1500)}`,
    `Reference valid baseline plan:\n${JSON.stringify(fallbackPlan)}`,
  ].join("\n\n");

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 20000);
  try {
    const res = await fetch(`${baseUrl}/chat/completions`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${apiKey}`,
      },
      body: JSON.stringify({
        model,
        temperature: 0.2,
        response_format: { type: "json_object" },
        messages: [
          { role: "system", content: "Return strictly valid JSON only." },
          { role: "user", content: prompt },
        ],
      }),
      signal: controller.signal,
    });
    if (!res.ok) return null;
    const data = await res.json();
    const content = data?.choices?.[0]?.message?.content;
    if (!content) return null;
    const parsed = JSON.parse(content);
    const check = validatePlan(parsed);
    if (!check.ok) return null;
    parsed.director = `llm-director (${model})`;
    return parsed;
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

async function main() {
  const args = process.argv.slice(2);
  let base = "";
  let head = "HEAD";
  let outPath = "";
  let scopesArg = "";

  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--base" && args[i + 1]) base = args[++i];
    else if (args[i] === "--head" && args[i + 1]) head = args[++i];
    else if (args[i] === "--out" && args[i + 1]) outPath = args[++i];
    else if (args[i] === "--scopes" && args[i + 1]) scopesArg = args[++i];
  }

  let files = [];
  let diffStat = "";
  let diffText = "";

  if (base) {
    files = execFileSync("git", ["diff", "--name-only", `${base}...${head}`], {
      encoding: "utf8",
    })
      .split(/\r?\n/)
      .filter(Boolean);
    diffStat = execFileSync("git", ["diff", "--stat", `${base}...${head}`], {
      encoding: "utf8",
    });
    try {
      diffText = execFileSync(
        "git",
        ["diff", "-U0", `${base}...${head}`, "--", "internal/app/i18n.go", "internal/app/settings_panes.go"],
        { encoding: "utf8", maxBuffer: 1024 * 1024 }
      );
    } catch {
      diffText = "";
    }
  }

  const forcedScopes = scopesArg
    ? scopesArg
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean)
    : [];

  const prTitle = process.env.PR_TITLE || "";
  const prBody = process.env.PR_BODY || "";

  let plan = composeStoryboard({ files, diffText, prTitle, prBody, forcedScopes });
  if (plan.scenes.length > 0 && forcedScopes.length === 0) {
    const llmPlan = await tryLLMDirector({
      files,
      diffStat,
      diffExcerpt: diffText,
      prTitle,
      prBody,
      fallbackPlan: plan,
    });
    if (llmPlan) {
      plan = llmPlan;
    }
  }

  if (outPath) {
    fs.mkdirSync(path.dirname(outPath), { recursive: true });
    fs.writeFileSync(outPath, JSON.stringify(plan, null, 2) + "\n", "utf8");
  }
  process.stdout.write(
    JSON.stringify({
      director: plan.director,
      scopes: plan.scopes,
      sceneCount: plan.scenes.length,
    })
  );
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
