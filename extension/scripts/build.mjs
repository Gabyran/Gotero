// 构建脚本：静态编译 752 条 Zotero 识别规则（零 eval / 方案 F）并打包 Chrome/Edge 与 Firefox 扩展产物

import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import zlib from "node:zlib";
import { fileURLToPath } from "node:url";
import { decodePngRgba, resizeRgba, encodePngRgba } from "./png.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const EXT_ROOT = path.resolve(__dirname, "..");
const REPO_ROOT = path.resolve(EXT_ROOT, "..");
const TRANSLATORS_ZIP = path.join(REPO_ROOT, "web/translate/translators.zip");
const ICON_SRC = path.join(REPO_ROOT, "resources/icon.png");
const DIST_ROOT = path.join(EXT_ROOT, "dist");

const FORBIDDEN_BUILD_PATTERNS = [
  { name: "eval(", re: /\beval\s*\(/ },
  { name: "new Function", re: /\bnew\s+Function\b/ },
  { name: "Function(", re: /\bFunction\s*\(/ },
  { name: "remote_script", re: /<script[^>]+src\s*=\s*['"]https?:|importScripts\s*\(\s*['"]https?:/i },
];

function readZipEntries(zipPath) {
  const buf = fs.readFileSync(zipPath);
  let eocd = -1;
  for (let i = buf.length - 22; i >= Math.max(0, buf.length - 65557); i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd === -1) {
    throw new Error(`无法解析 ZIP 中央目录: ${zipPath}`);
  }
  const count = buf.readUInt16LE(eocd + 10);
  let pos = buf.readUInt32LE(eocd + 16);
  const entries = [];

  for (let i = 0; i < count; i++) {
    if (buf.readUInt32LE(pos) !== 0x02014b50) {
      throw new Error("ZIP 中央目录条目损坏");
    }
    const method = buf.readUInt16LE(pos + 10);
    const compSize = buf.readUInt32LE(pos + 20);
    const nameLen = buf.readUInt16LE(pos + 28);
    const extraLen = buf.readUInt16LE(pos + 30);
    const commentLen = buf.readUInt16LE(pos + 32);
    const localOff = buf.readUInt32LE(pos + 42);
    const name = buf.subarray(pos + 46, pos + 46 + nameLen).toString("utf8");
    pos += 46 + nameLen + extraLen + commentLen;

    const lNameLen = buf.readUInt16LE(localOff + 26);
    const lExtraLen = buf.readUInt16LE(localOff + 28);
    const dataStart = localOff + 30 + lNameLen + lExtraLen;
    const compData = buf.subarray(dataStart, dataStart + compSize);
    const content =
      method === 0
        ? compData
        : method === 8
          ? zlib.inflateRawSync(compData)
          : (() => {
              throw new Error(`不支持的 ZIP 压缩方式 ${method}: ${name}`);
            })();

    entries.push({ name, content });
  }
  return entries;
}

function splitTranslatorHeaderAndCode(raw) {
  const idx = raw.indexOf("{");
  if (idx === -1) throw new Error("缺少 JSON 元数据头");
  let depth = 0;
  let inStr = false;
  let esc = false;
  let endIdx = -1;
  for (let i = idx; i < raw.length; i++) {
    const c = raw[i];
    if (inStr) {
      if (esc) esc = false;
      else if (c === "\\") esc = true;
      else if (c === '"') inStr = false;
    } else {
      if (c === '"') inStr = true;
      else if (c === "{") depth++;
      else if (c === "}") {
        depth--;
        if (depth === 0) {
          endIdx = i + 1;
          break;
        }
      }
    }
  }
  if (endIdx === -1) throw new Error("JSON 元数据头未闭合");
  const meta = JSON.parse(raw.slice(idx, endIdx));
  const code = raw.slice(endIdx).split(/\/\*\*\s*BEGIN TEST CASES\s*\*\*\//)[0].trim();
  return { meta, code };
}

function compileTranslatorModule(filename, meta, code) {
  for (const check of FORBIDDEN_BUILD_PATTERNS) {
    if (check.re.test(code)) {
      throw new Error(`包含禁止模式 ${check.name}`);
    }
  }
  if (meta.target) {
    new RegExp(meta.target);
  }

  const safeMeta = {
    translatorID: meta.translatorID,
    label: meta.label,
    target: meta.target || "",
    targetAll: Boolean(meta.targetAll),
    priority: typeof meta.priority === "number" ? meta.priority : 100,
    translatorType: meta.translatorType || 0,
    lastUpdated: meta.lastUpdated || "",
  };

  const moduleSource =
    `// Compiled statically from ${filename}\n` +
    `(function (registry) {\n` +
    `  registry[${JSON.stringify(meta.translatorID)}] = function (Zotero, ZU, Z, request, requestText, requestJSON, requestDocument, attr, text, innerText) {\n` +
    `${code}\n` +
    `    return {\n` +
    `      meta: ${JSON.stringify(safeMeta)},\n` +
    `      detectWeb: typeof detectWeb !== "undefined" ? detectWeb : undefined,\n` +
    `      doWeb: typeof doWeb !== "undefined" ? doWeb : undefined,\n` +
    `      detectSearch: typeof detectSearch !== "undefined" ? detectSearch : undefined,\n` +
    `      doSearch: typeof doSearch !== "undefined" ? doSearch : undefined\n` +
    `    };\n` +
    `  };\n` +
    `})(globalThis.__GOTERO_TRANSLATORS__ = globalThis.__GOTERO_TRANSLATORS__ || {});\n`;

  new vm.Script(moduleSource, { filename });
  return { safeMeta, moduleSource };
}

function copyDirRecursive(srcDir, dstDir) {
  fs.mkdirSync(dstDir, { recursive: true });
  for (const entry of fs.readdirSync(srcDir, { withFileTypes: true })) {
    const srcPath = path.join(srcDir, entry.name);
    const dstPath = path.join(dstDir, entry.name);
    if (entry.isDirectory()) {
      copyDirRecursive(srcPath, dstPath);
    } else {
      fs.copyFileSync(srcPath, dstPath);
    }
  }
}

export function buildAll() {
  if (!fs.existsSync(TRANSLATORS_ZIP)) {
    throw new Error(`未找到规则包: ${TRANSLATORS_ZIP}`);
  }
  if (!fs.existsSync(ICON_SRC)) {
    throw new Error(`未找到图标源文件: ${ICON_SRC}`);
  }

  fs.rmSync(DIST_ROOT, { recursive: true, force: true });

  const entries = readZipEntries(TRANSLATORS_ZIP).filter((e) => e.name.endsWith(".js"));
  const compiledModules = [];
  const indexEntries = [];
  const failedRules = [];
  const delegatedRules = [];
  let webCount = 0;
  let searchOnlyCount = 0;

  for (const entry of entries) {
    const raw = entry.content.toString("utf8");
    const { meta, code } = splitTranslatorHeaderAndCode(raw);
    const tt = meta.translatorType || 0;
    const isWeb = (tt & 4) !== 0;
    const isSearch = (tt & 8) !== 0;

    if (!isWeb && !isSearch) {
      delegatedRules.push({
        id: meta.translatorID,
        label: meta.label,
        file: entry.name,
        translatorType: tt,
      });
      continue;
    }

    try {
      const { safeMeta, moduleSource } = compileTranslatorModule(entry.name, meta, code);
      const outFile = `${safeMeta.translatorID}.js`;
      compiledModules.push({ outFile, moduleSource });
      indexEntries.push({
        id: safeMeta.translatorID,
        label: safeMeta.label,
        target: safeMeta.target,
        targetAll: safeMeta.targetAll,
        priority: safeMeta.priority,
        translatorType: safeMeta.translatorType,
        isFallback: isWeb && !safeMeta.target,
        file: outFile,
      });
      if (isWeb) webCount++;
      else searchOnlyCount++;
    } catch (err) {
      failedRules.push({
        id: meta.translatorID,
        label: meta.label,
        file: entry.name,
        reason: err.message,
      });
    }
  }

  indexEntries.sort((a, b) => {
    if (a.priority !== b.priority) return a.priority - b.priority;
    return a.label.localeCompare(b.label);
  });

  const report = {
    sourceBundle: "web/translate/translators.zip",
    totalInBundle: entries.length,
    compiledTotal: compiledModules.length,
    compiledWeb: webCount,
    compiledSearchOnly: searchOnlyCount,
    delegatedImportOrExport: delegatedRules.length,
    failedCount: failedRules.length,
    failedRules,
  };

  // 从最新 resources/icon.png 派生多尺寸 PNG 图标
  const srcPng = decodePngRgba(fs.readFileSync(ICON_SRC));
  const iconSizes = [16, 32, 48, 128];
  const generatedIcons = new Map();
  for (const size of iconSizes) {
    generatedIcons.set(`icon-${size}.png`, encodePngRgba(resizeRgba(srcPng, size, size)));
  }

  const targets = [
    { name: "chrome", manifest: "manifest/manifest.chrome.json" },
    { name: "firefox", manifest: "manifest/manifest.firefox.json" },
  ];

  for (const target of targets) {
    const outDir = path.join(DIST_ROOT, target.name);
    copyDirRecursive(path.join(EXT_ROOT, "src"), outDir);
    fs.copyFileSync(path.join(EXT_ROOT, target.manifest), path.join(outDir, "manifest.json"));

    const iconDir = path.join(outDir, "icons");
    fs.mkdirSync(iconDir, { recursive: true });
    for (const [iconName, iconBuf] of generatedIcons.entries()) {
      fs.writeFileSync(path.join(iconDir, iconName), iconBuf);
    }

    const trDir = path.join(outDir, "translators");
    fs.mkdirSync(trDir, { recursive: true });
    for (const mod of compiledModules) {
      fs.writeFileSync(path.join(trDir, mod.outFile), mod.moduleSource, "utf8");
    }
    fs.writeFileSync(path.join(trDir, "index.json"), JSON.stringify(indexEntries), "utf8");
    fs.writeFileSync(path.join(trDir, "report.json"), JSON.stringify(report, null, 2), "utf8");
  }

  return report;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const report = buildAll();
  console.log("Gotero 抓取扩展构建完成:");
  console.log(JSON.stringify(report, null, 2));
}
