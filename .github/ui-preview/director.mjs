#!/usr/bin/env node
// Magpie-for-Gotero UI Preview Director.
// Phase 2 of the two-phase pipeline:
//   - Consumes live mygo/ui.Tester accessibility outlines (outlines.json),
//     full PR diff, and 2-hop Go UI call-chain source context.
//   - An LLM (any OpenAI-compatible API) plans what to record from the diff.
//     Without one, or when it fails, the plan only locates the changed screens
//     (one clean screenshot each) and says why: a stock tour would look like a
//     preview of the change without being one.
//   - The rule director's stock storyboards remain for manually chosen scopes.
//   - Also supports step-failure self-repair using live accessibility outlines.

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

export const VALID_VIEWS = new Set([
  "main",
  "reader",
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
  "plugins",
  "ai",
  "ocr",
  "bilingual",
]);

export const VALID_OPS = new Set([
  "hold",
  "wait",
  "settle",
  "caption",
  "shot",
  "click",
  "hover",
  "drag",
  "menu",
  "type",
  "press",
  "scroll",
  "reader_select",
  "reader_click_text",
  "reader_annotate",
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

const PANE_DISPLAY_NAMES = {
  general: { zh: "常规", en: "General" },
  sync: { zh: "同步", en: "Sync" },
  capture: { zh: "浏览器扩展", en: "Browser Extension" },
  export: { zh: "导出", en: "Export" },
  cite: { zh: "引用", en: "Cite" },
  reader: { zh: "阅读器", en: "Reader" },
  rank: { zh: "期刊分区", en: "Journal Rank" },
  advanced: { zh: "高级", en: "Advanced" },
  keys: { zh: "快捷键", en: "Shortcuts" },
  translate: { zh: "翻译", en: "Translate" },
  cited: { zh: "被引次数", en: "Citations" },
  tags: { zh: "标签", en: "Tags" },
  terms: { zh: "术语库", en: "Termbase" },
  appearance: { zh: "外观", en: "Appearance" },
  menus: { zh: "菜单管理", en: "Menus" },
  plugins: { zh: "插件", en: "Plugins" },
  ai: { zh: "AI 问答", en: "AI Q&A" },
  ocr: { zh: "文字识别", en: "OCR" },
  bilingual: { zh: "双语对照", en: "Bilingual" },
};

const PANE_FILE_RULES = [
  { pane: "sync", re: /^internal\/app\/(webdav|sync)/ },
  { pane: "capture", re: /^internal\/app\/capture_ext/ },
  { pane: "export", re: /^internal\/app\/(autobib_settings|export)/ },
  { pane: "cite", re: /^internal\/app\/(style_|create_bib|cite_)/ },
  { pane: "reader", re: /^internal\/app\/(settings_reader|annotcolors_settings|reader_themes|heat_ui)/ },
  { pane: "rank", re: /^internal\/app\/(jrank|rank)/ },
  { pane: "advanced", re: /^internal\/app\/(settings_datadir|settings_base_path|settings_mcp|settings_openurl|word_settings)/ },
  { pane: "keys", re: /^internal\/app\/settings_keys/ },
  { pane: "translate", re: /^internal\/app\/(translate|langtr)_?settings|^internal\/app\/settings_translate/ },
  { pane: "cited", re: /^internal\/app\/cited/ },
  { pane: "tags", re: /^internal\/app\/tags_settings/ },
  { pane: "terms", re: /^internal\/app\/term/ },
  { pane: "appearance", re: /^internal\/app\/appearance/ },
  { pane: "menus", re: /^internal\/app\/(settings_menu|item_menu_)/ },
  { pane: "plugins", re: /^internal\/app\/(builtin_plugins|plugin_pages|plugins_)/ },
  { pane: "ai", re: /^internal\/app\/(ai_|settings_ai)/ },
  { pane: "ocr", re: /^internal\/app\/(ocr_|settings_ocr)/ },
  { pane: "bilingual", re: /^internal\/app\/(bilingual|pdf2zh)/ },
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
      /^internal\/(nreader|pdf|pdfapi|reader|langtr|ocr|pdf2zh)\//.test(f)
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

  const settingsPanes = [];
  for (const { pane, re } of PANE_FILE_RULES) {
    if (nonTestFiles.some((f) => re.test(f))) {
      settingsPanes.push(pane);
    }
  }

  // Never let modifying locales/*.json alongside any real feature or settings pane
  // short-circuit the storyboard into a generic i18n language-switch showcase.
  const hasOtherFeature =
    datadirTouched ||
    captureTouched ||
    syncTouched ||
    readerTouched ||
    commandTouched ||
    aboutTouched ||
    libraryTouched ||
    settingsPanes.length > 0;

  const i18nTouched =
    i18nCodeTouched || (i18nLocaleOnlyTouched && !hasOtherFeature && !settingsGeneralTouched);

  const anyAppUI = nonTestFiles.some(
    (f) =>
      /^internal\/app\//.test(f) ||
      /^internal\/datadir\//.test(f) ||
      /^internal\/i18n\//.test(f) ||
      /^internal\/icons\//.test(f) ||
      /^internal\/(nreader|pdf|pdfapi|pdf2zh|reader|langtr|ocr|sync|extbundle)\//.test(f) ||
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
        { op: "hold", frames: 12 },
        { op: "shot", name: "settings-general-zh", caption: "切换前：简体中文「常规 → 界面语言」" },
        { op: "caption", text: "设置 → 常规：点击「语言」下拉框切换软件界面语言" },
        { op: "click", target: "界面语言", steps: 14 },
        { op: "hold", frames: 10 },
        { op: "click", target: "English", steps: 12 },
        { op: "assert_text", text: "Interface Language" },
        { op: "assert_text", text: "General" },
        { op: "shot", name: "settings-general-en", caption: "切换后：实时生效的 English 设置界面" },
        { op: "caption", text: "已即时切换为 English · 无需重启" },
        { op: "hold", frames: 24 },
      ],
    },
    {
      id: "settings-en-panes-tour",
      scope: "i18n",
      name: "English Settings · Cite / Reader / Advanced / Tags / Appearance",
      description: "逐一浏览英文模式下的多个设置分区，验证路径排版、下拉默认值与零文字截断",
      still: "02-settings-en-panes.png",
      view: "settings",
      pane: "general",
      dark: false,
      steps: [
        { op: "caption", text: "Settings → Cite · Default style & installed CSL list" },
        { op: "click", target: "Cite", steps: 12 },
        { op: "assert_text", text: "Quick Copy" },
        { op: "hold", frames: 14 },
        { op: "caption", text: "Settings → Reader · Annotation Colors & Reading Activity" },
        { op: "click", target: "Reader", steps: 10 },
        { op: "assert_text", text: "Reading Activity" },
        { op: "hold", frames: 14 },
        { op: "caption", text: "Settings → Advanced · Full-width paths & MCP connection" },
        { op: "click", target: "Advanced", steps: 10 },
        { op: "assert_text", text: "Full-Text Index" },
        { op: "shot", name: "settings-advanced-en", caption: "English Settings → Advanced" },
        { op: "hold", frames: 14 },
        { op: "caption", text: "Settings → Appearance · Live localized preview & Quick Actions" },
        { op: "click", target: "Appearance", steps: 10 },
        { op: "assert_text", text: "Accent Color" },
        { op: "shot", name: "settings-appearance-en", caption: "English Settings → Appearance" },
        { op: "hold", frames: 18 },
      ],
    },
    {
      id: "library-en-light",
      scope: "library",
      name: "English Main Library · Light Theme & Detail Pane",
      description: "英文主文库浅色界面：左侧导航、表格列头与右侧动态 Schema 详情栏",
      still: "03-library-en-light.png",
      view: "main",
      locale: "en-US",
      dark: false,
      steps: [
        { op: "assert_text", text: "My Library" },
        { op: "assert_text", text: "Notes Hub" },
        { op: "hold", frames: 12 },
        { op: "caption", text: "English Library · Click item to inspect English Zotero schema fields" },
        { op: "click", target: "Attention Is All You Need", steps: 14 },
        { op: "assert_text", text: "Conference Paper" },
        { op: "assert_text", text: "Abstract" },
        { op: "shot", name: "library-en-light", caption: "英文主文库浅色界面与条目详情" },
        { op: "hold", frames: 24 },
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
        { op: "hold", frames: 10 },
        { op: "caption", text: "English Library · Dark Theme" },
        { op: "set_dark", dark: true },
        { op: "assert_text", text: "Journal Article" },
        { op: "shot", name: "library-en-dark", caption: "英文主文库深色模式与中文期刊详情" },
        { op: "hold", frames: 24 },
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
        { op: "hold", frames: 10 },
        { op: "caption", text: "English Command Palette · Type 'Settings'" },
        { op: "type", text: "Settings" },
        { op: "assert_text", text: "Settings…" },
        { op: "shot", name: "commands-en", caption: "英文全局命令面板检索结果" },
        { op: "hold", frames: 20 },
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
        { op: "shot", name: "about-en", caption: "English About & Software Update 窗口" },
        { op: "hold", frames: 20 },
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
        { op: "shot", name: "settings-follow-system", caption: "选择 Follow System 后的状态" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "实时切回简体中文 · 界面即刻恢复中文" },
        { op: "set_locale", locale: "zh-CN" },
        { op: "assert_text", text: "界面语言" },
        { op: "hold", frames: 18 },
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
        { op: "shot", name: "library-light", caption: "主文库浅色界面与条目详情" },
        { op: "hold", frames: 20 },
      ],
    },
    {
      id: "library-dark-en",
      scope: "library",
      name: "中文条目详情、深色主题与英文界面抽检",
      description: "点击中文期刊综述条目，切换深色外观并抽检英文界面排版",
      still: "library-dark-en.png",
      view: "main",
      dark: false,
      steps: [
        { op: "click", target: "医学影像残差网络综述", steps: 14 },
        { op: "hold", frames: 10 },
        { op: "set_dark", dark: true },
        { op: "assert_text", text: "计算机学报" },
        { op: "shot", name: "library-dark-zh", caption: "深色主题下的中文期刊条目详情" },
        { op: "hold", frames: 14 },
        { op: "set_locale", locale: "en-US" },
        { op: "assert_text", text: "Journal Article" },
        { op: "shot", name: "library-dark-en", caption: "深色 + English 界面排版抽检" },
        { op: "hold", frames: 18 },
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
        { op: "shot", name: "reader-light", caption: "原生 PDF 阅读器浅色渲染" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "切换至棕褐护眼纸张主题" },
        { op: "reader_theme", theme: "sepia" },
        { op: "shot", name: "reader-sepia", caption: "棕褐护眼纸张主题" },
        { op: "hold", frames: 18 },
        { op: "caption", text: "切换至深色模式并翻至第 2 页" },
        { op: "reader_theme", theme: "dark" },
        { op: "hold", frames: 12 },
        { op: "reader_page", page: 1 },
        { op: "shot", name: "reader-dark-p2", caption: "深色模式与第 2 页渲染" },
        { op: "hold", frames: 18 },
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
      name: "纯 WebDAV 同步设置页（浅色 / 深色 + 英文）",
      description: "配置坚果云 / Nextcloud WebDAV 地址、自动同步频率与深色英文排版验证",
      still: "settings-sync.png",
      view: "settings",
      pane: "sync",
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "assert_text", text: "立即同步" },
        { op: "shot", name: "settings-sync-light", caption: "纯 WebDAV 同步设置页（浅色中文）" },
        { op: "hold", frames: 20 },
        { op: "set_dark", dark: true },
        { op: "set_locale", locale: "en-US" },
        { op: "shot", name: "settings-sync-dark-en", caption: "WebDAV Sync 设置页（深色英文）" },
        { op: "hold", frames: 20 },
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
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "assert_text", text: "已连上的浏览器" },
        { op: "shot", name: "capture-pane", caption: "设置 → 浏览器扩展主页面" },
        { op: "hold", frames: 14 },
        { op: "click", target: "连接另一个浏览器…", steps: 14 },
        { op: "open_capture_wizard" },
        { op: "shot", name: "capture-wizard-open", caption: "弹出 3 步离线安装向导" },
        { op: "hold", frames: 14 },
        { op: "caption", text: "向导 · 切换 Edge 与 Firefox 安装说明" },
        { op: "click", target: "Edge", steps: 12 },
        { op: "hold", frames: 10 },
        { op: "click", target: "Firefox", steps: 12 },
        { op: "hold", frames: 10 },
        { op: "caption", text: "向导第 3 步 · 收到扩展连接请求，核对 4 位确认码" },
        { op: "trigger_capture_pairing" },
        { op: "shot", name: "capture-pairing-code", caption: "实时收到 4 位配对确认码" },
        { op: "hold", frames: 16 },
        { op: "caption", text: "点击「允许连接」完成浏览器扩展配对" },
        { op: "approve_capture_pairing" },
        { op: "assert_text", text: "已连接" },
        { op: "shot", name: "capture-paired", caption: "配对成功后的已连接状态" },
        { op: "hold", frames: 20 },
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
        { op: "shot", name: "storage-card-initial", caption: "设置 → 常规：存储位置卡片初始状态" },
        { op: "caption", text: "设置 → 常规：新增「存储位置」卡片，可直接更改数据目录" },
        { op: "hold", frames: 16 },
        { op: "click", target: "更改…", steps: 14 },
        { op: "assert_text", text: "目录为空" },
        { op: "shot", name: "storage-empty-confirm", caption: "选中空目录后的迁移确认弹窗" },
        { op: "caption", text: "选中空目录后提示复制 gotero.db 与 storage（原目录保留不删）" },
        { op: "hold", frames: 20 },
        { op: "click", target: "迁移", steps: 12 },
        { op: "assert_text", text: "需要重新启动" },
        { op: "shot", name: "storage-restart-prompt", caption: "迁移确认后的重启生效提示弹窗" },
        { op: "caption", text: "确认迁移后提示重启生效，可选择「立即重启」或「稍后重启」" },
        { op: "hold", frames: 18 },
        { op: "click", target: "稍后重启", steps: 12 },
        { op: "assert_text", text: "取消迁移" },
        { op: "shot", name: "storage-pending-bar", caption: "待迁移操作栏（支持取消迁移或立即重启）" },
        { op: "caption", text: "待迁移状态持续展示，支持随时「取消迁移」或「立即重启」" },
        { op: "hold", frames: 22 },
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
        { op: "shot", name: "storage-guard-nested", caption: "嵌套子目录即时拦截提示" },
        { op: "hold", frames: 18 },
        { op: "prepare_datadir_pick", target: "nonempty" },
        { op: "caption", text: "选中非空且非 Gotero 文库的目录：弹出「目录非空」确认警告" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "目录非空" },
        { op: "shot", name: "storage-guard-nonempty", caption: "目录非空确认警告弹窗" },
        { op: "hold", frames: 18 },
        { op: "click", target: "取消", steps: 10 },
        { op: "prepare_datadir_pick", target: "root" },
        { op: "caption", text: "直接选中磁盘根目录：弹窗引导改用 Gotero 子文件夹" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "不能使用磁盘根目录" },
        { op: "shot", name: "storage-guard-root", caption: "磁盘根目录子文件夹引导弹窗" },
        { op: "hold", frames: 22 },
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
        { op: "shot", name: "storage-advanced-sync", caption: "高级设置页同步展示待迁移状态" },
        { op: "hold", frames: 16 },
        { op: "click", target: "取消迁移", steps: 12 },
        { op: "caption", text: "已取消待迁移任务；再演示选中已有 Gotero 文库目录" },
        { op: "hold", frames: 14 },
        { op: "prepare_datadir_pick", target: "existing_library" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "需要重新启动" },
        { op: "shot", name: "storage-existing-lib", caption: "识别已有 Gotero 文库后直接提示重启切换" },
        { op: "caption", text: "识别到已有 Gotero 文库，无需复制文件，重启即可直接切换" },
        { op: "hold", frames: 18 },
        { op: "click", target: "稍后重启", steps: 10 },
        { op: "hold", frames: 14 },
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
        { op: "hold", frames: 16 },
        { op: "prepare_migrate_target", target: "nonempty" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "所选文件夹非空且不是 Gotero 数据目录，请选择空文件夹或新建子文件夹。" },
        { op: "shot", name: "migrate-reject-nonempty", caption: "迁移向导拒绝非空普通文件夹" },
        { op: "caption", text: "拒绝非空且非 Gotero 文库的普通目录，防止误动用户文件" },
        { op: "hold", frames: 20 },
        { op: "prepare_migrate_target", target: "empty" },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "恢复当前" },
        { op: "shot", name: "migrate-selected-empty", caption: "选定自定义目标存储位置并显示「恢复当前」" },
        { op: "caption", text: "选定目标目录后，迁移将直接写入该位置并热切换（不经 C 盘中转）" },
        { op: "hold", frames: 20 },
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
        { op: "hold", frames: 12 },
        { op: "click", target: "开始迁移", steps: 12 },
        { op: "assert_text", text: "确认迁移" },
        { op: "assert_text", text: "所选存储位置已有 Gotero 文库，会被整体替换，并自动切换到该位置。" },
        { op: "shot", name: "migrate-backup-confirm", caption: "已有文库替换与 .before-migration 备份确认页" },
        { op: "caption", text: "确认页清晰提示目标文库将被保留为 .before-migration 备份" },
        { op: "hold", frames: 22 },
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
        { op: "hold", frames: 16 },
        { op: "click", target: "更改…", steps: 12 },
        { op: "assert_text", text: "恢复当前" },
        { op: "shot", name: "migrate-online-target", caption: "在线拉取模式直选 Gotero 存储位置" },
        { op: "hold", frames: 20 },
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
        { op: "shot", name: "storage-env-locked-dark", caption: "深色模式：GOTERO_DATA 环境变量锁定态" },
        { op: "caption", text: "深色模式 · GOTERO_DATA 指定时自动锁定「更改…」并标明来源" },
        { op: "hold", frames: 20 },
        { op: "prepare_datadir_pick", target: "env_clear" },
        { op: "set_locale", locale: "en-US" },
        { op: "assert_text", text: "Storage Location" },
        { op: "assert_text", text: "Data Directory" },
        { op: "shot", name: "storage-dark-en", caption: "Dark + English：Storage Location & Data Directory" },
        { op: "caption", text: "Dark + English · Storage Location & Data Directory" },
        { op: "hold", frames: 22 },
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
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "hold", frames: 10 },
        { op: "type", text: "设置" },
        { op: "assert_text", text: "设置…" },
        { op: "shot", name: "command-palette-zh", caption: "全局命令面板实时检索结果" },
        { op: "hold", frames: 20 },
      ],
    },
  ];
}

function buildSettingsPaneScenes(panes) {
  const scenes = [];
  const picked = panes.slice(0, 4);
  for (const pane of picked) {
    const label = PANE_DISPLAY_NAMES[pane] || { zh: pane, en: pane };
    scenes.push({
      id: `settings-pane-${pane}`,
      scope: `settings:${pane}`,
      name: `设置 → ${label.zh}（浅色中文 / 深色英文）`,
      description: `展示本次 PR 改动的「设置 → ${label.zh}」分区界面，并验证深色模式与英文翻译排版`,
      still: `settings-pane-${pane}.png`,
      view: "settings",
      pane,
      locale: "zh-CN",
      dark: false,
      steps: [
        { op: "settle" },
        { op: "caption", text: `设置 → ${label.zh}（浅色 · 简体中文）` },
        { op: "shot", name: `settings-${pane}-light-zh`, caption: `设置 → ${label.zh}（浅色中文）` },
        { op: "hold", frames: 18 },
        { op: "set_dark", dark: true },
        { op: "set_locale", locale: "en-US" },
        { op: "caption", text: `Settings → ${label.en}（Dark · English）` },
        { op: "shot", name: `settings-${pane}-dark-en`, caption: `Settings → ${label.en}（深色英文）` },
        { op: "hold", frames: 18 },
      ],
    });
  }
  return scenes;
}

function summarizeRulePlan(sig, scopes) {
  if (!sig.uiChanged) return "本次改动未涉及用户可见界面。";
  const parts = [];
  if (sig.i18n) parts.push("界面多语言 / 实时切换语言");
  if (sig.datadir) parts.push("数据目录存储位置选择与 Zotero 迁移目标设置");
  if (sig.capture) parts.push("浏览器扩展设置与离线安装配对向导");
  if (sig.sync) parts.push("WebDAV 同步设置");
  if (sig.reader) parts.push("原生 PDF 阅读器与划词翻译");
  if (sig.command) parts.push("全局命令面板");
  if (sig.settingsPanes.length > 0) {
    const names = sig.settingsPanes.map((p) => PANE_DISPLAY_NAMES[p]?.zh || p);
    parts.push(`设置分区（${names.join("、")}）`);
  }
  if (sig.about) parts.push("关于与软件更新窗口");
  if (sig.library && parts.length === 0) parts.push("主文库界面与详情面板");
  if (parts.length === 0) parts.push(scopes.join(" / ") || "主界面");
  return `规则编导按 diff 定位到：${parts.join("；")}。`;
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
    for (const s of set) {
      if (s.startsWith("settings:")) {
        const pane = s.slice("settings:".length);
        if (VALID_PANES.has(pane)) scenes.push(...buildSettingsPaneScenes([pane]));
      }
    }
    const numbered = scenes.map((s, idx) => ({
      ...s,
      still: `${String(idx + 1).padStart(2, "0")}-${s.id}.png`,
    }));
    return {
      ui_change: numbered.length > 0,
      title: prTitle || "Gotero UI Preview",
      director: "rule-director",
      summary: `按手动指定范围录制：${[...set].join(", ")}。`,
      mismatch: "",
      unseen: "",
      scopes: [...new Set(numbered.map((s) => s.scope).filter(Boolean))],
      scenes: numbered,
    };
  }

  const sig = analyzeDiffSignals({ files, diffText, prTitle, prBody });
  if (!sig.uiChanged) {
    return {
      ui_change: false,
      title: prTitle || "",
      director: "rule-director",
      summary: "本次 PR 未触及用户可见的原生 UI 文件。",
      mismatch: "",
      unseen: "",
      scopes: [],
      scenes: [],
    };
  }

  const scenes = [];

  if (sig.i18n) {
    scenes.push(...buildI18nScenes());
  } else {
    if (sig.datadir) scenes.push(...buildDataDirScenes());
    if (sig.capture) scenes.push(...buildCaptureScenes());
    if (sig.sync) scenes.push(...buildSyncScenes());
    if (sig.reader) scenes.push(...buildReaderScenes());
    if (sig.command) scenes.push(...buildCommandScenes());

    // Consume settingsPanes signal for any changed settings panes not already
    // covered by dedicated builders (datadir covers general/advanced, sync/capture have their own).
    const coveredPanes = new Set();
    if (sig.sync) coveredPanes.add("sync");
    if (sig.capture) coveredPanes.add("capture");
    if (sig.datadir) {
      coveredPanes.add("general");
      coveredPanes.add("advanced");
    }
    const extraPanes = sig.settingsPanes.filter((p) => !coveredPanes.has(p));
    if (extraPanes.length > 0) {
      scenes.push(...buildSettingsPaneScenes(extraPanes));
    }

    if (sig.about) {
      scenes.push({
        id: "about-dialog",
        scope: "about",
        name: "关于 gotero 与软件更新窗口",
        description: "展示版本信息、自动更新状态与许可证",
        still: "about-dialog.png",
        view: "about",
        locale: "zh-CN",
        dark: false,
        steps: [
          { op: "settle" },
          { op: "shot", name: "about-dialog", caption: "关于 gotero 与软件更新窗口" },
          { op: "hold", frames: 20 },
        ],
      });
    }

    if (sig.library || scenes.length === 0) {
      scenes.push(...buildLibraryScenes());
    }
  }

  const limited = scenes.slice(0, 10);
  const numbered = limited.map((s, idx) => ({
    ...s,
    still: `${String(idx + 1).padStart(2, "0")}-${s.id}.png`,
  }));
  const scopes = [...new Set(numbered.map((s) => s.scope).filter(Boolean))];

  return {
    ui_change: numbered.length > 0,
    title: prTitle || "Gotero Dynamic UI Preview",
    director: "rule-director",
    summary: summarizeRulePlan(sig, scopes),
    mismatch: "",
    unseen: "",
    scopes,
    scenes: numbered,
  };
}

function hasPoint(st, prefix = "") {
  const target = prefix ? st.to_target : st.target;
  if (typeof target === "string" && target.trim()) return true;
  const x = Number(st[`${prefix}x`]);
  const y = Number(st[`${prefix}y`]);
  return Number.isFinite(x) && Number.isFinite(y) && (x > 0 || y > 0);
}

function hasText(v) {
  return typeof v === "string" && v.trim().length > 0;
}

const STEP_NEEDS = {
  click: (st) => hasPoint(st) || "needs target or x,y",
  hover: (st) => hasPoint(st) || "needs target or x,y",
  drag: (st) => (hasPoint(st) && hasPoint(st, "to_")) || "needs both ends (target|x,y and to_target|to_x,to_y)",
  menu: (st) => (Array.isArray(st.path) && st.path.length > 0 && st.path.every(hasText)) || hasText(st.target) || "needs path",
  type: (st) => typeof st.text === "string" || "needs text",
  press: (st) => hasText(st.key) || st.key === " " || "needs key",
  reader_select: (st) => hasText(st.text) || "needs text",
  reader_click_text: (st) => hasText(st.text) || "needs text",
  reader_annotate: (st) =>
    !hasText(st.text)
      ? "needs text"
      : !st.kind || st.kind === "highlight" || st.kind === "underline" || "kind must be highlight or underline",
};

export function validateSteps(steps, sceneId = "scene") {
  if (!Array.isArray(steps)) {
    return { ok: false, error: `scene ${sceneId} missing steps array` };
  }
  if (steps.length > 35) {
    return { ok: false, error: `scene ${sceneId} has too many steps (>35)` };
  }
  for (const [i, st] of steps.entries()) {
    if (!st || typeof st !== "object" || !VALID_OPS.has(st.op)) {
      return { ok: false, error: `scene ${sceneId} invalid op: ${st?.op}` };
    }
    if (st.op === "set_pane" && st.pane && !VALID_PANES.has(st.pane)) {
      return { ok: false, error: `scene ${sceneId} invalid set_pane: ${st.pane}` };
    }
    const need = STEP_NEEDS[st.op]?.(st);
    if (typeof need === "string") {
      return { ok: false, error: `scene ${sceneId} step ${i + 1} (${st.op}) ${need}` };
    }
  }
  return { ok: true };
}

export function validatePlan(plan) {
  if (!plan || typeof plan !== "object") {
    return { ok: false, error: "plan must be an object" };
  }
  if (plan.ui_change === false && (!Array.isArray(plan.scenes) || plan.scenes.length === 0)) {
    return { ok: true };
  }
  if (!Array.isArray(plan.scenes) || plan.scenes.length === 0) {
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
    const stepCheck = validateSteps(sc.steps, sc.id);
    if (!stepCheck.ok) return stepCheck;
  }
  return { ok: true };
}

const GO_COMMON_SKIP = new Set([
  "if", "for", "func", "return", "switch", "case", "var", "const", "type", "struct",
  "nil", "true", "false", "err", "error", "string", "bool", "int", "make", "len",
  "append", "range", "defer", "go", "select", "break", "continue", "default",
  "Column", "Row", "Box", "Text", "Button", "Overlay", "Key", "Children", "Padding",
  "Background", "Border", "Radius", "Size", "Gap", "AlignItems", "Justify", "Theme",
  "tr", "trf", "Sprintf", "Printf", "TrimSpace", "HasPrefix", "Contains",
]);

// Extracts 2 hops of Go UI callers around the diff from internal/app/*.go,
// modeled after yetone/magpie's codeContext(), so the LLM knows how to reach
// dialogs, popovers, and settings cards that are initially closed in outlines.json.
export function extractGoCodeContext(diffText, srcDir, { maxChars = 24000 } = {}) {
  if (!diffText || !srcDir) return "";
  const appDir = path.join(srcDir, "internal", "app");
  if (!fs.existsSync(appDir)) return "";

  const files = {};
  for (const name of fs.readdirSync(appDir)) {
    if (!name.endsWith(".go") || name.endsWith("_test.go")) continue;
    files[name] = fs.readFileSync(path.join(appDir, name), "utf8").split(/\r?\n/);
  }
  if (Object.keys(files).length === 0) return "";

  const fns = new Set();
  const tokens = new Set();

  for (const line of String(diffText).split(/\r?\n/)) {
    const hunk = /^@@.*@@\s*func\s+(?:\([^)]*\)\s*)?(\w+)/.exec(line);
    if (hunk && !GO_COMMON_SKIP.has(hunk[1])) fns.add(hunk[1]);

    if (/^[+-][^+-]/.test(line)) {
      for (const m of line.matchAll(/\bfunc\s+(?:\([^)]*\)\s*)?(\w+)\s*\(/g)) {
        if (!GO_COMMON_SKIP.has(m[1])) fns.add(m[1]);
      }
      for (const m of line.matchAll(/\.([A-Za-z_]\w{3,})\s*\(/g)) {
        if (!GO_COMMON_SKIP.has(m[1])) fns.add(m[1]);
      }
      for (const m of line.matchAll(/\bc\.Key\(\s*"([^"]{3,})"\s*\)/g)) {
        tokens.add(m[1]);
      }
      for (const m of line.matchAll(/\b(pane[A-Z]\w+|pref[A-Z]\w+)\b/g)) {
        tokens.add(m[1]);
      }
    }
  }

  const enclosingGoFunc = (lines, idx) => {
    for (let j = idx; j >= 0; j--) {
      const m = /^func\s+(?:\([^)]*\)\s*)?(\w+)\s*\(/.exec(lines[j]);
      if (m) return m[1];
    }
    return "";
  };

  const hits = {};
  const mark = (file, idx) => {
    if (!hits[file]) hits[file] = new Set();
    hits[file].add(idx);
  };
  const esc = (s) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

  // Seed hits from explicit UI keys / pane / pref tokens
  if (tokens.size > 0) {
    const tokenRes = [...tokens].slice(0, 40).map((t) => new RegExp(`(^|[^\\w-])${esc(t)}([^\\w-]|$)`));
    for (const [f, lines] of Object.entries(files)) {
      for (let i = 0; i < lines.length; i++) {
        if (tokenRes.some((re) => re.test(lines[i]))) {
          mark(f, i);
          const enc = enclosingGoFunc(lines, i);
          if (enc && !GO_COMMON_SKIP.has(enc)) fns.add(enc);
        }
      }
    }
  }

  // 2 hops of callers across internal/app/*.go
  const seen = new Set();
  for (let hop = 0; hop < 2; hop++) {
    const next = new Set();
    for (const fn of [...fns].slice(0, 50)) {
      if (seen.has(fn) || fn.length < 4) continue;
      seen.add(fn);
      const callRe = new RegExp(`\\b${esc(fn)}\\s*\\(`);
      const defRe = new RegExp(`^func\\s+(?:\\([^)]*\\)\\s*)?${esc(fn)}\\s*\\(`);
      for (const [f, lines] of Object.entries(files)) {
        for (let i = 0; i < lines.length; i++) {
          const l = lines[i];
          if (defRe.test(l)) {
            mark(f, i);
          } else if (callRe.test(l)) {
            mark(f, i);
            const enc = enclosingGoFunc(lines, i);
            if (enc && !GO_COMMON_SKIP.has(enc)) next.add(enc);
          }
        }
      }
    }
    for (const n of next) fns.add(n);
  }

  let out = "";
  for (const f of Object.keys(hits).sort()) {
    const lines = files[f];
    const spans = [];
    for (const i of [...hits[f]].sort((a, b) => a - b)) {
      const a = Math.max(0, i - 8);
      const b = Math.min(lines.length, i + 9);
      if (spans.length && a <= spans[spans.length - 1][1]) {
        spans[spans.length - 1][1] = Math.max(spans[spans.length - 1][1], b);
      } else {
        spans.push([a, b]);
      }
    }
    for (const [a, b] of spans) {
      const chunk = `--- internal/app/${f}:${a + 1}\n${lines
        .slice(a, b)
        .map((l) => l.slice(0, 200))
        .join("\n")}\n`;
      if (out.length + chunk.length > maxChars) {
        return out + "… (cut)\n";
      }
      out += chunk;
    }
  }
  return out;
}

// The outline keys a diff points at, most relevant first: these go into the
// prompt whole, before the rest competes for what room is left.
export function relevantOutlineKeys(sig, outlines) {
  const all = Object.keys(outlines?.views || {});
  const picked = [];
  const add = (test) => {
    for (const k of all) {
      if (!picked.includes(k) && (typeof test === "string" ? k === test : test(k))) picked.push(k);
    }
  };
  if (!sig) return picked;
  if (sig.reader) add((k) => k === "reader" || k.startsWith("reader:"));
  for (const pane of sig.settingsPanes || []) add(`settings:${pane}`);
  if (sig.datadir) {
    add("settings:general");
    add("settings:advanced");
    add((k) => k === "migrate" || k.startsWith("migrate:"));
  }
  if (sig.capture) add((k) => k.startsWith("settings:capture"));
  if (sig.sync) add("settings:sync");
  if (sig.command) {
    add("commands");
    add("panel");
  }
  if (sig.about) add("about");
  if (sig.i18n || sig.settingsGeneral) add("settings:general");
  if (sig.library || picked.length === 0) add("main");
  return picked;
}

export function formatOutlinesForPrompt(outlines, { maxChars = 42000, prefer = [] } = {}) {
  if (!outlines || typeof outlines !== "object" || !outlines.views) return "";
  const keys = Object.keys(outlines.views);
  const first = prefer.filter((k) => keys.includes(k));
  const order = [...first, ...keys.filter((k) => !first.includes(k))];
  let out = "";
  const cut = [];
  for (const key of order) {
    const v = outlines.views[key];
    const text = v?.outline_text || (Array.isArray(v?.texts) ? v.texts.join(" | ") : "");
    const chunk = `=== outline: ${key} ===\n${text}\n\n`;
    if (out.length + chunk.length > maxChars) {
      cut.push(key);
      continue;
    }
    out += chunk;
  }
  if (cut.length > 0) out += `… (outlines left out for length: ${cut.join(", ")})\n`;
  return out;
}

const DIRECTOR_SYSTEM_PROMPT = `You plan a short screen recording that shows a reviewer what THIS pull request changes in the interface of Gotero, a native desktop reference manager (pure Go + mygo/ui, a rewrite of Zotero). CI builds the PR's own code and runs it headlessly at 1280x800. It replays your plan with a visible mouse: the cursor glides to each target, a ring marks every click, text is typed key by key, the wheel scrolls in notches. The recorder paces all of that itself.

### What to show
- Show exactly what this PR changes and nothing else. Usually 1-3 scenes, each under 15 steps.
- A reviewer must see the changed behaviour happen: bring the app to the state the change needs, do what a user would do, then take a "shot" of the result.
- For a bug fix: set up the situation the bug needed, do the action, shot the now-correct result.
- Do not tour unrelated screens. Do not add dark-mode or English passes unless the diff is about theming or translations.
- If nothing in the diff is visible to a user (refactor, tests, docs, CI), reply {"ui_change": false, "summary": "...", "mismatch": "", "unseen": "", "scenes": []}.
- If the change cannot be reached in the sandbox, show the closest screen that exists and say what is missing in "unseen".

### Truthfulness
1. Trust only the diff. The PR title and description may be out of date. If they claim an interface change the diff does not make, say so in "mismatch".
2. Use only targets that exist: labels from the live outlines below, or elements the diff / Go context shows appearing after an interaction. Never invent a label.
3. A caption says what is being done ("拖选摘要里的一句"), never what the result is. The reviewer judges the result from the picture.
4. Never type anything that looks like a key, token or password.

### The sandbox
- A clean HOME: ~/Gotero (active library), ~/Zotero (mock Zotero source: 128 items, 64 attachments, 2.4 GB), ~/Documents/Gotero (empty), ~/Documents/Gotero-Archive (an existing Gotero library), ~/Documents/Gotero-Online, ~/Downloads (non-empty).
- The library has 5 papers ("Attention Is All You Need", "医学影像残差网络综述", "Retrieval-Augmented Generation for Knowledge-Intensive NLP Tasks", "Large Language Models as Zero-Shot Reasoners", "中文学术文献自动翻译与术语对齐综述"), 1 note, bundled CSL styles, a WebDAV fixture and a local browser-extension pairing server.
- One PDF: "Attention Is All You Need", 15 pages. It has no annotations until a step makes one.
- Not available: OS file pickers (use prepare_datadir_pick / prepare_migrate_target), the network (zotero.org, real WebDAV, real model or translation endpoints, updater downloads), relaunching the app. System context menus are not drawn in the picture either: after a right-click, pick the item with "menu" and name it in the caption. List what could not be shown in "unseen".

### Scenes
view is one of: main, reader, settings (with "pane"), about, commands, panel, migrate.
- "reader" starts with the PDF already open, the sidebar closed and nothing selected. Annotations and scroll position carry over to the next reader scene. Any other view closes the reader.
- An outline shows one moment. "reader:selection" was taken after a reader_select; "reader:annotation" after a reader_annotate, a click on 侧栏 and a click on the 批注 tab. Your scene has to make those steps itself before it can use what such an outline shows.
- Settings panes: general, sync, capture, export, cite, reader, rank, advanced, keys, translate, cited, tags, terms, appearance, menus, plugins, ai, ocr, bilingual.
Each scene's "name" is a short Chinese title of what it demonstrates; it becomes a heading in the PR description.

### Steps
Pointing steps take "target" (a label exactly as the outline prints it) or "x","y" (the @x,y the outline prints after an element).
- When a label appears more than once on screen, add "within": the label of the group or toolbar it sits in. Example: 高亮 is both a tool in "批注工具" and a button in the "选区工具" popup.
- x,y from an outline hold only while the layout is as it was when the outline was taken; once a sidebar or popup has moved things, use labels.
- Every click, drag, type, press and menu step must visibly do something. The recorder compares the screen before and after and fails a step that changed nothing (a click on an empty spot, a key pressed with nothing selected). Add "optional": true only to an action that is not supposed to show (copying, say).
- click {target|x,y, within?, button?: "right", double?: true}
- hover {target|x,y, within?}
- drag {target|x,y, to_target|to_x,to_y}
- type {text, target?}: clicks the target first when given
- press {key}: "Escape", "Enter", "Backspace", "Delete", "Tab", "Space", arrows ("Up"...), "PageDown", "Home", a letter or digit, or a chord such as "Mod+Z", "Mod+Shift+Z", "Mod+F" (Mod is the app's command key)
- scroll {dy, dx?, target|x,y}: positive dy scrolls down
- menu {path: ["item"]}: picks from the context menu the last right-click opened
PDF reader. The page canvas has no accessible children, so the outline lists "Text lines on screen" and "Annotations in this document" instead:
- reader_select {text}: drags the mouse over that text (scrolling to it first if needed). A selection opens the popup shown in outline "reader:selection".
- reader_click_text {text, button?, double?}: clicks on that text, for instance on an annotation that covers it
- reader_annotate {kind: "highlight"|"underline", text, color?, comment?}: makes an annotation off camera, as starting state. Use it when the PR is about annotations that already exist, not about creating them. Outline "reader:annotation" shows the sidebar with one.
- reader_theme {theme: "light"|"sepia"|"dark"}, reader_page {page} (0-based)
Results:
- shot {name, caption}: a clean screenshot (no cursor, no caption bar) for the PR description. Take one wherever a reviewer needs to judge a state, and end every scene with one.
- assert_text {text, optional?}: fails the step when the text is not on screen. Use it sparingly, to confirm the app is where you think.
- "caption" on any step: one short Chinese line shown at the bottom of the video while that step runs.
- wait {ms}: only when the app itself needs time (at most 3000).
Instant state changes (no mouse): set_dark {dark}, set_locale {locale: "zh-CN"|"en-US"}, set_pane {pane}, open_capture_wizard, trigger_capture_pairing, approve_capture_pairing, close_capture_wizard, prepare_datadir_pick {target: "empty"|"nested"|"root"|"nonempty"|"existing_library"|"env_fixed"|"env_clear"}, prepare_migrate_target {target: "empty"|"nonempty"|"existing_library"|"online"}.
Add "optional": true to a step the plan can go on without.

Reply with STRICT JSON ONLY:
{
  "ui_change": true,
  "summary": "一到两句中文，只按代码 diff 说这次 PR 改了界面的什么",
  "mismatch": "中文或空字符串：PR 描述里说了、diff 里却没有的界面改动",
  "unseen": "中文或空字符串：这次改动里沙盒演示不了的部分和原因",
  "scenes": [
    {
      "id": "kebab-case-id",
      "scope": "reader|library|settings|...",
      "name": "简短中文标题",
      "description": "一行中文说明",
      "view": "main|reader|settings|about|commands|panel|migrate",
      "pane": "settings 才需要",
      "steps": [ { "op": "...", "caption": "..." } ]
    }
  ]
}`;

export function buildDirectorMessages({
  files = [],
  diffStat = "",
  diffText = "",
  prTitle = "",
  prBody = "",
  outlines = null,
  codeContext = "",
} = {}) {
  const MAX_DIFF = 120000;
  const trimmedDiff = String(diffText || "");
  const sig = analyzeDiffSignals({ files, diffText, prTitle, prBody });
  const outlineText = formatOutlinesForPrompt(outlines, { prefer: relevantOutlineKeys(sig, outlines) });

  const userParts = [
    `PR Title: ${prTitle || "(none)"}`,
    `PR Description:\n${String(prBody || "").slice(0, 5000)}`,
    `Changed Files (${files.length}):\n${files.slice(0, 80).join("\n")}`,
  ];
  if (diffStat) userParts.push(`Diff Stat:\n${String(diffStat).slice(0, 2000)}`);
  if (trimmedDiff) {
    userParts.push(
      `PR Diff${trimmedDiff.length > MAX_DIFF ? " (truncated)" : ""}:\n${trimmedDiff.slice(0, MAX_DIFF)}`
    );
  }
  if (outlineText) {
    userParts.push(
      `=== Live Accessibility Outlines (mygo/ui.Tester), the screens this diff most likely touches first ===\n${outlineText}`
    );
  }
  if (codeContext) {
    userParts.push(`=== 2-Hop Go UI Call Chain Around the Diff ===\n${codeContext}`);
  }

  return [
    { role: "system", content: DIRECTOR_SYSTEM_PROMPT },
    { role: "user", content: userParts.join("\n\n") },
  ];
}

// With no director to plan from the diff, record nothing made up: one clean
// screenshot of each screen the diff points at, labelled as only that.
export function composeLocatePlan({ files = [], diffText = "", prTitle = "", prBody = "", outlines = null, reason = "" } = {}) {
  const sig = analyzeDiffSignals({ files, diffText, prTitle, prBody });
  if (!sig.uiChanged) {
    return {
      ui_change: false,
      title: prTitle || "",
      director: "locate",
      summary: "本次 PR 未触及用户可见的原生 UI 文件。",
      mismatch: "",
      unseen: "",
      scopes: [],
      scenes: [],
    };
  }
  const keys = outlines?.views
    ? relevantOutlineKeys(sig, outlines)
    : [
        ...(sig.reader ? ["reader"] : []),
        ...(sig.settingsPanes || []).map((p) => `settings:${p}`),
        ...(sig.library || (!sig.reader && (sig.settingsPanes || []).length === 0) ? ["main"] : []),
      ];
  const seen = new Set();
  const scenes = [];
  for (const key of keys) {
    const [view, pane = ""] = key.split(":");
    if (!VALID_VIEWS.has(view)) continue;
    const isPane = view === "settings" && VALID_PANES.has(pane);
    const id = isPane ? `settings-${pane}` : view;
    if (seen.has(id)) continue;
    seen.add(id);
    const label = isPane
      ? `设置 · ${PANE_DISPLAY_NAMES[pane]?.zh || pane}`
      : { main: "主文库", reader: "PDF 阅读器", about: "关于窗口", commands: "命令面板", panel: "搜索面板", migrate: "迁移向导", settings: "设置" }[view] || view;
    scenes.push({
      id: `locate-${id}`,
      scope: isPane ? "settings" : view,
      name: `${label}（现状）`,
      description: "改动落在这个页面，这是它现在的样子",
      view,
      ...(isPane ? { pane } : {}),
      locale: "zh-CN",
      dark: false,
      steps: [{ op: "shot", name: `locate-${id}`, caption: `${label}现在的样子` }],
    });
    if (scenes.length >= 3) break;
  }
  const numbered = scenes.map((sc, idx) => ({ ...sc, still: `${String(idx + 1).padStart(2, "0")}-${sc.id}.png` }));
  return {
    ui_change: numbered.length > 0,
    title: prTitle || "Gotero UI Preview",
    director: "locate",
    director_error: reason,
    summary: "",
    mismatch: "",
    unseen: "",
    scopes: [...new Set(numbered.map((sc) => sc.scope))],
    scenes: numbered,
  };
}

export function buildRepairMessages({ directorMessages = [], plan, failure }) {
  const liveText =
    failure?.live_outline?.outline_text ||
    (failure?.live_outline?.texts || []).join(" | ");
  return [
    ...directorMessages,
    { role: "assistant", content: JSON.stringify(plan) },
    {
      role: "user",
      content: [
        `Step ${(failure?.step_index ?? 0) + 1} of scene "${failure?.scene_id || failure?.scene_title}" failed:`,
        `Failed step: ${JSON.stringify(failure?.step || {})}`,
        `Error: ${failure?.error || "unknown error"}`,
        "",
        "Live accessibility outline & texts of the screen at the exact moment of failure:",
        liveText || "(empty)",
        "",
        `Visible texts: ${JSON.stringify((failure?.live_outline?.texts || []).slice(0, 80))}`,
        "",
        'Reply with STRICT JSON ONLY: {"steps": [...]} containing replacement steps for that failed step and the remaining steps of this scene, using ONLY real targets visible in the live outline above.',
      ].join("\n"),
    },
  ];
}

export function resolveLLMConfig(env = process.env) {
  const apiKey =
    env.UI_PREVIEW_LLM_API_KEY ||
    env.DEEPSEEK_API_KEY ||
    env.OPENAI_API_KEY ||
    "";
  if (!apiKey) return null;

  const isDeepSeek =
    Boolean(env.DEEPSEEK_API_KEY && !env.UI_PREVIEW_LLM_API_KEY) ||
    /deepseek/i.test(env.UI_PREVIEW_LLM_BASE_URL || "");

  const baseUrl = (
    env.UI_PREVIEW_LLM_BASE_URL ||
    (isDeepSeek ? "https://api.deepseek.com/v1" : "https://api.openai.com/v1")
  ).replace(/\/$/, "");

  const model =
    env.UI_PREVIEW_LLM_MODEL ||
    env.PLAN_MODEL ||
    (isDeepSeek ? "deepseek-chat" : "gpt-4.1-mini");

  return { apiKey, baseUrl, model };
}

async function callLLMJSON(messages, cfg, { timeoutMs = 180000 } = {}) {
  let lastErr;
  for (let attempt = 0; attempt < 2; attempt++) {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), timeoutMs);
    try {
      const res = await fetch(`${cfg.baseUrl}/chat/completions`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${cfg.apiKey}`,
        },
        body: JSON.stringify({
          model: cfg.model,
          temperature: 0.2,
          response_format: { type: "json_object" },
          messages,
        }),
        signal: controller.signal,
      });
      if (!res.ok) {
        const errBody = await res.text().catch(() => "");
        throw new Error(`LLM HTTP ${res.status}: ${errBody.slice(0, 240)}`);
      }
      const data = await res.json();
      const raw = data?.choices?.[0]?.message?.content || "";
      const cleaned = raw.replace(/^```(?:json)?\s*|\s*```$/g, "").trim();
      return JSON.parse(cleaned);
    } catch (err) {
      lastErr = err;
    } finally {
      clearTimeout(timer);
    }
  }
  throw lastErr;
}

// Returns { plan, messages } or { error, messages }: error is a short Chinese
// reason fit for the PR description; details go to the log only.
export async function tryLLMDirector({
  files = [],
  diffStat = "",
  diffText = "",
  prTitle = "",
  prBody = "",
  outlines = null,
  codeContext = "",
} = {}) {
  const cfg = resolveLLMConfig();
  if (!cfg) return { error: "仓库没配编导用的模型密钥（UI_PREVIEW_LLM_API_KEY）", messages: [] };

  const messages = buildDirectorMessages({
    files,
    diffStat,
    diffText,
    prTitle,
    prBody,
    outlines,
    codeContext,
  });

  let parsed;
  try {
    parsed = await callLLMJSON(messages, cfg);
  } catch (err) {
    console.error(`[director] LLM call failed: ${err.message}`);
    const status = /LLM HTTP (\d+)/.exec(String(err.message))?.[1];
    return { error: status ? `编导模型调用失败（HTTP ${status}）` : "编导模型调用失败（超时或回复不是 JSON）", messages };
  }
  const check = validatePlan(parsed);
  if (!check.ok) {
    console.error(`[director] LLM plan rejected by validator: ${check.error}`);
    return { error: "编导模型给的计划不合规", messages };
  }
  parsed.director = `llm-director (${cfg.model})`;
  if (Array.isArray(parsed.scenes)) {
    parsed.scenes = parsed.scenes.map((s, idx) => ({
      ...s,
      still: s.still || `${String(idx + 1).padStart(2, "0")}-${s.id}.png`,
    }));
    if (!Array.isArray(parsed.scopes) || parsed.scopes.length === 0) {
      parsed.scopes = [...new Set(parsed.scenes.map((s) => s.scope).filter(Boolean))];
    }
  }
  return { plan: parsed, messages };
}

export async function repairSceneWithLLM({ directorMessages, plan, failure }) {
  const cfg = resolveLLMConfig();
  if (!cfg) return null;
  const messages = buildRepairMessages({ directorMessages, plan, failure });
  const parsed = await callLLMJSON(messages, cfg, { timeoutMs: 90000 });
  const check = validateSteps(parsed?.steps, failure?.scene_id || "repaired");
  if (!check.ok) {
    throw new Error(`repaired steps rejected: ${check.error}`);
  }
  return parsed.steps;
}

// The preview block a previous run wrote into the PR description is not the
// author's words: left in, the director reads it as claims to check.
export function stripPreviewBlock(body) {
  return String(body || "")
    .replace(/<!-- gotero-ui-preview:start -->[\s\S]*?<!-- gotero-ui-preview:end -->/g, "")
    .trim();
}

// Manually chosen scopes get the stock storyboards; a PR gets the LLM's plan
// from its diff, or a locate plan carrying the reason there is none.
export async function directPlan({
  files = [],
  diffStat = "",
  diffText = "",
  prTitle = "",
  prBody = "",
  outlines = null,
  codeContext = "",
  forcedScopes = [],
} = {}) {
  if (forcedScopes.length > 0) {
    return composeStoryboard({ files, diffText, prTitle, prBody, forcedScopes });
  }
  return (await directPlanWithMessages({ files, diffStat, diffText, prTitle, prBody, outlines, codeContext })).plan;
}

export async function directPlanWithMessages({
  files = [],
  diffStat = "",
  diffText = "",
  prTitle = "",
  prBody = "",
  outlines = null,
  codeContext = "",
} = {}) {
  prBody = stripPreviewBlock(prBody);
  const sig = analyzeDiffSignals({ files, diffText, prTitle, prBody });
  if (!sig.uiChanged) {
    return { plan: composeLocatePlan({ files, diffText, prTitle, prBody, outlines }), messages: [] };
  }
  const res = await tryLLMDirector({ files, diffStat, diffText, prTitle, prBody, outlines, codeContext });
  if (res.plan) {
    res.plan.title = res.plan.title || prTitle || "Gotero UI Preview";
    return { plan: res.plan, messages: res.messages };
  }
  return {
    plan: composeLocatePlan({ files, diffText, prTitle, prBody, outlines, reason: res.error }),
    messages: res.messages || [],
  };
}

export function readGitDiffBundle(base, head = "HEAD", cwd = process.cwd()) {
  if (!base) return { files: [], diffStat: "", diffText: "" };
  const files = execFileSync("git", ["diff", "--name-only", `${base}...${head}`], {
    cwd,
    encoding: "utf8",
  })
    .split(/\r?\n/)
    .filter(Boolean);
  const diffStat = execFileSync("git", ["diff", "--stat", `${base}...${head}`], {
    cwd,
    encoding: "utf8",
  });
  let diffText = "";
  try {
    diffText = execFileSync(
      "git",
      [
        "diff",
        `${base}...${head}`,
        "--",
        ".",
        ":!go.sum",
        ":!third_party",
        ":!**/testdata/**",
        ":!*.png",
        ":!*.jpg",
        ":!*.pdf",
        ":!*.zip",
      ],
      { cwd, encoding: "utf8", maxBuffer: 16 * 1024 * 1024 }
    );
  } catch {
    diffText = "";
  }
  return { files, diffStat, diffText };
}

async function main() {
  const args = process.argv.slice(2);
  let base = "";
  let head = "HEAD";
  let outPath = "";
  let scopesArg = "";
  let outlinesPath = "";
  let srcDir = process.cwd();

  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--base" && args[i + 1]) base = args[++i];
    else if (args[i] === "--head" && args[i + 1]) head = args[++i];
    else if (args[i] === "--out" && args[i + 1]) outPath = args[++i];
    else if (args[i] === "--scopes" && args[i + 1]) scopesArg = args[++i];
    else if (args[i] === "--outlines" && args[i + 1]) outlinesPath = args[++i];
    else if (args[i] === "--src" && args[i + 1]) srcDir = args[++i];
  }

  const { files, diffStat, diffText } = readGitDiffBundle(base, head, srcDir);
  const outlines =
    outlinesPath && fs.existsSync(outlinesPath)
      ? JSON.parse(fs.readFileSync(outlinesPath, "utf8"))
      : null;
  const codeContext = diffText ? extractGoCodeContext(diffText, srcDir) : "";

  const forcedScopes = scopesArg
    ? scopesArg
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean)
    : [];

  const prTitle = process.env.PR_TITLE || "";
  const prBody = process.env.PR_BODY || "";

  const plan = await directPlan({ files, diffStat, diffText, prTitle, prBody, outlines, codeContext, forcedScopes });

  if (outPath) {
    fs.mkdirSync(path.dirname(outPath), { recursive: true });
    fs.writeFileSync(outPath, JSON.stringify(plan, null, 2) + "\n", "utf8");
  }
  process.stdout.write(
    JSON.stringify({
      director: plan.director,
      ui_change: plan.ui_change !== false,
      scopes: plan.scopes,
      sceneCount: plan.scenes.length,
    })
  );
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
