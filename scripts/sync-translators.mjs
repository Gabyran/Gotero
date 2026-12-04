#!/usr/bin/env node
// 双上游识别规则同步脚本：
// 1. 拉取 zotero/translators 作为国际站点基线
// 2. 叠加 l0o0/translators_CN 中文站点规则（覆盖 Zotero 已移除的 CNKI.js 等中文规则）
// 3. 对 CNKI.js 应用声明式 Gotero 增强（新版下载选择器顺序、学位论文重复 id 防护、CAJ 回退链接、旧版兜底）
// 4. 按零 eval / 合法语法门禁校验后生成确定性 web/translate/translators.zip，并更新 web/web.go 中的上游提交钉选

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import vm from "node:vm";
import zlib from "node:zlib";
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(__dirname, "..");

const DEFAULT_ZOTERO_REPO = "https://github.com/zotero/translators.git";
const DEFAULT_CN_REPO = "https://github.com/l0o0/translators_CN.git";
const DEFAULT_OUT_ZIP = path.join(REPO_ROOT, "web/translate/translators.zip");
const DEFAULT_OUT_WEB_GO = path.join(REPO_ROOT, "web/web.go");

// 与 extension/scripts/check_no_eval.mjs 保持一致的零 eval 门禁规则
const FORBIDDEN_CODE_CHECKS = [
  { name: "eval(", re: /\beval\s*\(/ },
  { name: "new Function", re: /\bnew\s+Function\b/ },
  { name: "Function(", re: /\bFunction\s*\(/ },
  { name: "setTimeout string", re: /\bsetTimeout\s*\(\s*['"`]/ },
  { name: "setInterval string", re: /\bsetInterval\s*\(\s*['"`]/ },
  { name: "remote <script src>", re: /<script[^>]+src\s*=\s*['"]https?:/i },
  { name: "remote importScripts", re: /\bimportScripts\s*\(\s*['"]https?:/i },
  { name: "remote dynamic import", re: /\bimport\s*\(\s*['"]https?:/i },
];

// CRC32 查表（用于纯 Node 写入标准确定性 ZIP，不依赖外部 zip 命令）
const CRC32_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC32_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

export function writeDeterministicZip(entries, outPath) {
  const sorted = [...entries].sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  const localParts = [];
  const centralParts = [];
  let offset = 0;

  // 固定 DOS 时间戳 1980-01-01 00:00:00，保证跨平台产物字节级可复现
  const dosTime = 0x0000;
  const dosDate = 0x0021;

  for (const entry of sorted) {
    const nameBuf = Buffer.from(entry.name, "utf8");
    const rawBuf = Buffer.isBuffer(entry.content) ? entry.content : Buffer.from(entry.content, "utf8");
    const compBuf = zlib.deflateRawSync(rawBuf, { level: 6 });
    const checksum = crc32(rawBuf);

    const localHdr = Buffer.alloc(30);
    localHdr.writeUInt32LE(0x04034b50, 0);
    localHdr.writeUInt16LE(20, 4); // version needed
    localHdr.writeUInt16LE(0x0800, 6); // UTF-8 filename flag
    localHdr.writeUInt16LE(8, 8); // deflate
    localHdr.writeUInt16LE(dosTime, 10);
    localHdr.writeUInt16LE(dosDate, 12);
    localHdr.writeUInt32LE(checksum, 14);
    localHdr.writeUInt32LE(compBuf.length, 18);
    localHdr.writeUInt32LE(rawBuf.length, 22);
    localHdr.writeUInt16LE(nameBuf.length, 26);
    localHdr.writeUInt16LE(0, 28);

    localParts.push(localHdr, nameBuf, compBuf);

    const centralHdr = Buffer.alloc(46);
    centralHdr.writeUInt32LE(0x02014b50, 0);
    centralHdr.writeUInt16LE(20, 4); // version made by
    centralHdr.writeUInt16LE(20, 6); // version needed
    centralHdr.writeUInt16LE(0x0800, 8); // UTF-8 flag
    centralHdr.writeUInt16LE(8, 10); // deflate
    centralHdr.writeUInt16LE(dosTime, 12);
    centralHdr.writeUInt16LE(dosDate, 14);
    centralHdr.writeUInt32LE(checksum, 16);
    centralHdr.writeUInt32LE(compBuf.length, 20);
    centralHdr.writeUInt32LE(rawBuf.length, 24);
    centralHdr.writeUInt16LE(nameBuf.length, 28);
    centralHdr.writeUInt16LE(0, 30);
    centralHdr.writeUInt16LE(0, 32);
    centralHdr.writeUInt16LE(0, 34);
    centralHdr.writeUInt16LE(0, 36);
    centralHdr.writeUInt32LE(0, 38);
    centralHdr.writeUInt32LE(offset, 42);

    centralParts.push(centralHdr, nameBuf);
    offset += localHdr.length + nameBuf.length + compBuf.length;
  }

  const centralBuf = Buffer.concat(centralParts);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(0, 4);
  eocd.writeUInt16LE(0, 6);
  eocd.writeUInt16LE(sorted.length, 8);
  eocd.writeUInt16LE(sorted.length, 10);
  eocd.writeUInt32LE(centralBuf.length, 12);
  eocd.writeUInt32LE(offset, 16);
  eocd.writeUInt16LE(0, 20);

  fs.mkdirSync(path.dirname(outPath), { recursive: true });
  const tmpPath = `${outPath}.tmp`;
  fs.writeFileSync(tmpPath, Buffer.concat([...localParts, centralBuf, eocd]));
  fs.renameSync(tmpPath, outPath);
}

export function readZipMap(zipPath) {
  const map = new Map();
  if (!fs.existsSync(zipPath)) return map;
  const buf = fs.readFileSync(zipPath);
  let eocd = -1;
  for (let i = buf.length - 22; i >= Math.max(0, buf.length - 65557); i--) {
    if (buf.readUInt32LE(i) === 0x06054b50) {
      eocd = i;
      break;
    }
  }
  if (eocd === -1) return map;
  const count = buf.readUInt16LE(eocd + 10);
  let pos = buf.readUInt32LE(eocd + 16);
  for (let i = 0; i < count; i++) {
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
    const content = method === 0 ? compData : zlib.inflateRawSync(compData);
    map.set(name, content.toString("utf8"));
  }
  return map;
}

export function splitTranslator(raw) {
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

export function validateTranslator(filename, raw) {
  if (!filename || filename !== path.basename(filename) || filename.startsWith(".") || !filename.endsWith(".js") || /[\\/]/.test(filename)) {
    return { ok: false, reason: "不安全的文件名" };
  }
  let parsed;
  try {
    parsed = splitTranslator(raw);
  } catch (err) {
    return { ok: false, reason: `头部解析失败: ${err.message}` };
  }
  const { meta, code } = parsed;
  if (!meta.translatorID || !meta.label) {
    return { ok: false, reason: "缺少 translatorID 或 label" };
  }

  const tt = meta.translatorType || 0;
  const isWebOrSearch = (tt & 4) !== 0 || (tt & 8) !== 0;
  if (isWebOrSearch) {
    for (const check of FORBIDDEN_CODE_CHECKS) {
      if (check.re.test(code)) {
        return { ok: false, reason: `触发零 eval 门禁 (${check.name})` };
      }
    }
    if (meta.target) {
      try {
        new RegExp(meta.target);
      } catch (err) {
        return { ok: false, reason: `target 正则无效: ${err.message}` };
      }
    }
    try {
      const wrapped = `(function(Zotero, ZU, Z, request, requestText, requestJSON, requestDocument, attr, text, innerText) {\n${code}\n})`;
      new vm.Script(wrapped, { filename });
    } catch (err) {
      return { ok: false, reason: `JS 语法编译失败: ${err.message}` };
    }
  }
  return { ok: true, meta };
}

function replaceExact(src, oldStr, newStr, label) {
  if (!src.includes(oldStr)) {
    throw new Error(`CNKI.js 声明式补丁锚点失配（${label}），上游结构可能已变更，请更新 scripts/sync-translators.mjs`);
  }
  return src.replace(oldStr, newStr);
}

// 声明式 Gotero CNKI 增强补丁：
// 每次同步 l0o0/translators_CN 的 CNKI.js 时自动重放，若上游改动导致锚点失配则立即报错中止。
export function patchCNKITranslator(rawSrc) {
  let src = rawSrc;

  // 1. 保持 Gotero 固定 translatorID 与高优先级，同时覆盖 *.cnki.net 与高校代理域名
  src = src
    .replace(/"translatorID":\s*"[^"]+"/, '"translatorID": "5c95b67b-41c5-4f55-b71a-48d5d7183063"')
    .replace(/"target":\s*"[^"]+"/, '"target": "^https?://([^/]+\\\\.)?cnki\\\\.net|https?://.*/(kns8?s?|kcms2?|KNavi)/"')
    .replace(/"priority":\s*\d+/, '"priority": 100');

  // 2. detectWeb / doc.location 空安全
  src = replaceExact(
    src,
    `function detectWeb(doc, _url) {
\t// For thesis and conference paper, pulication infomation is loaded dynamically
\tconst doctop = doc.querySelector('.doc-top');
\tif (doctop) {
\t\tZ.monitorDOMChanges(doctop, { childList: true, subtree: true });
\t}
\treturn getItemType(doc, getArticleParams(doc).dbcode)
\t\t|| (getSearchResults(doc, true) ? 'multiple' : false);
}`,
    `function getPageURL(doc, url) {
\treturn url || (doc && doc.location && doc.location.href) || (doc && doc.URL) || '';
}

function detectWeb(doc, url) {
\t// For thesis and conference paper, pulication infomation is loaded dynamically
\tconst doctop = doc.querySelector('.doc-top');
\tif (doctop) {
\t\tZ.monitorDOMChanges(doctop, { childList: true, subtree: true });
\t}
\tconst pageUrl = getPageURL(doc, url);
\treturn getItemType(doc, getArticleParams(doc, pageUrl).dbcode, pageUrl)
\t\t|| (getSearchResults(doc, true) ? 'multiple' : false);
}`,
    "detectWeb"
  );

  src = replaceExact(src, `if (page.path.test(doc.location.href))`, `if (page.path.test(getPageURL(doc)))`, "getSearchResults location");
  src = replaceExact(src, `async function scrape(doc, url = doc.location.href)`, `async function scrape(doc, url = getPageURL(doc))`, "scrape default url");
  src = replaceExact(src, `Referer: doc.location.href`, `Referer: getPageURL(doc)`, "getItemFromAPI referer");

  // 3. scrapeMain 支持旧版 RefWorks ShowExport 兜底
  src = replaceExact(
    src,
    `async function scrapeMain(doc, url) {
\tconst params = getArticleParams(doc);
\tconst itemType = getItemType(doc, params.dbcode);
\tif (!itemType) return;`,
    `async function scrapeMain(doc, url) {
\tconst pageUrl = getPageURL(doc, url);
\tconst params = getArticleParams(doc, pageUrl);
\tconst itemType = getItemType(doc, params.dbcode, pageUrl);
\tif (!itemType) return;
\tif (!doc.querySelector('.wx-tit > h1') && params.dbname && params.filename) {
\t\tawait scrapeLegacyRefWorks(doc, params, pageUrl);
\t\treturn;
\t}`,
    "scrapeMain entry"
  );

  // 4. 兼容非渲染 DOM 的 innerText 回退
  src = src.replace(/(\w+)\.innerText/g, "($1.innerText ?? $1.textContent ?? '')");

  // 5. 专利国家码解析兼容无 CNKI Refer 子规则环境
  src = replaceExact(
    src,
    `const translate = Z.loadTranslator('import');
\t\t\t// CNKI Refer
\t\t\ttranslate.setTranslator('7b6b135a-ed39-4d90-8e38-65516671c5bc');
\t\t\tconst { patentCountry } = await translate.getTranslatorObject();
\t\t\tnewItem.place = newItem.country = patentCountry(newItem.patentNumber || newItem.applicationNumber, newItem.language);`,
    `let country = '';
\t\t\ttry {
\t\t\t\tconst translate = Z.loadTranslator('import');
\t\t\t\t// CNKI Refer
\t\t\t\ttranslate.setTranslator('7b6b135a-ed39-4d90-8e38-65516671c5bc');
\t\t\t\tconst obj = await translate.getTranslatorObject();
\t\t\t\tif (obj && typeof obj.patentCountry === 'function') {
\t\t\t\t\tcountry = obj.patentCountry(newItem.patentNumber || newItem.applicationNumber, newItem.language);
\t\t\t\t}
\t\t\t}
\t\t\tcatch (e) {
\t\t\t\tZ.debug(e);
\t\t\t}
\t\t\tif (!country) {
\t\t\t\tconst num = newItem.patentNumber || newItem.applicationNumber || '';
\t\t\t\tconst m = /^([A-Z]{2})/.exec(num.trim());
\t\t\t\tconst codeMap = { CN: '中国', US: '美国', EP: '欧洲', JP: '日本', WO: '世界知识产权组织', GB: '英国', DE: '德国', FR: '法国', KR: '韩国' };
\t\t\t\tcountry = (m && codeMap[m[1]]) || (m ? m[1] : '');
\t\t\t}
\t\t\tnewItem.place = newItem.country = country;`,
    "patentCountry guard"
  );

  // 6. getItemFromAPI 直接使用 Gotero 原生内置的 Refer/BibIX 导入器
  src = replaceExact(
    src,
    `\t// CNKI Refer
\ttranslator.setTranslator('7b6b135a-ed39-4d90-8e38-65516671c5bc');`,
    `\t// Refer/BibIX
\ttranslator.setTranslator('881f60f2-0802-411a-9228-ce5f47b64c7d');`,
    "getItemFromAPI translatorID"
  );
  src = replaceExact(
    src,
    `newItem.ISSN = patch.ISSN;`,
    `newItem.ISSN = patch.ISSN || (patch.ISBN && /^\\d{4}-\\d{3}[\\dXx]$/.test(String(patch.ISBN).trim()) ? String(patch.ISBN).trim() : newItem.ISSN);`,
    "getItemFromAPI ISSN fallback"
  );

  // 7. getArticleParams + getItemType：兼容 URL 参数、dbname->dbcode 与 kcms2/article/abstract 兜底
  src = replaceExact(
    src,
    `function getArticleParams(doc) {
\tconst params = {};
\tfor (const [key, selector] of Object.entries(paramsMap)) {
\t\tparams[key] = attr(doc, selector, 'value');
\t}
\tparams.filename ||= attr(doc, '#param-filename', 'value');
\tif (params.dbcode && params.dbname && params.filename) return params;

\tconst noteHref = attr(doc, '.btn-note a[href*="dbcode="]', 'href');
\t// Other links in the article header can provide identifiers when the note button is absent.
\tconst href = noteHref || (doc.querySelector('.wx-tit > h1')
\t\t&& attr(doc, '.doc-top a[href*="dbcode="][href*="filename="]', 'href'));
\tif (!href) return params;

\ttry {
\t\tconst query = new URL(href, doc.location.href).searchParams;
\t\tconst filename = query.get('filename');
\t\tif (!noteHref && params.filename && filename !== params.filename) return params;
\t\tparams.dbcode ||= query.get('dbcode') || '';
\t\tparams.dbname ||= query.get('tablename') || query.get('dbname') || '';
\t\tparams.filename ||= filename || '';
\t}
\tcatch (e) {
\t\tZ.debug(e);
\t}
\treturn params;
}

function getItemType(doc, dbcode) {
\tfor (const map of Object.values(exports.typeMap)) {
\t\tif (Object.hasOwn(map, dbcode)) return map[dbcode];
\t}
\tif (doc.querySelector('.wx-tit > h1')) {
\t\tconst resource = attr(doc, '#paramresource', 'value').toUpperCase();
\t\tif (Object.hasOwn(resourceTypeMap, resource)) return resourceTypeMap[resource];
\t}
\treturn false;
}`,
    `function getArticleParams(doc, pageUrl = getPageURL(doc)) {
\tconst params = {};
\tfor (const [key, selector] of Object.entries(paramsMap)) {
\t\tparams[key] = attr(doc, selector, 'value');
\t}
\tparams.filename ||= attr(doc, '#param-filename', 'value');
\tif (pageUrl && (!params.dbcode || !params.dbname || !params.filename)) {
\t\ttry {
\t\t\tconst u = new URL(pageUrl);
\t\t\tparams.dbcode ||= u.searchParams.get('dbcode') || '';
\t\t\tparams.dbname ||= u.searchParams.get('dbname') || u.searchParams.get('tablename') || '';
\t\t\tparams.filename ||= u.searchParams.get('filename') || '';
\t\t}
\t\tcatch (e) {
\t\t\tZ.debug(e);
\t\t}
\t}
\tif (!params.dbcode || !params.dbname || !params.filename) {
\t\tconst noteHref = attr(doc, '.btn-note a[href*="dbcode="]', 'href')
\t\t\t|| attr(doc, 'li.btn-note a', 'href');
\t\t// Other links in the article header can provide identifiers when the note button is absent.
\t\tconst href = noteHref || (doc.querySelector('.wx-tit > h1')
\t\t\t&& attr(doc, '.doc-top a[href*="dbcode="][href*="filename="]', 'href'));
\t\tif (href) {
\t\t\ttry {
\t\t\t\tconst query = new URL(href, pageUrl || 'https://kns.cnki.net/').searchParams;
\t\t\t\tconst filename = query.get('filename');
\t\t\t\tif (noteHref || !params.filename || filename === params.filename) {
\t\t\t\t\tparams.dbcode ||= query.get('dbcode') || '';
\t\t\t\t\tparams.dbname ||= query.get('tablename') || query.get('dbname') || '';
\t\t\t\t\tparams.filename ||= filename || '';
\t\t\t\t}
\t\t\t}
\t\t\tcatch (e) {
\t\t\t\tZ.debug(e);
\t\t\t}
\t\t}
\t}
\tif (!params.dbcode && params.dbname && params.dbname.length >= 4) {
\t\tparams.dbcode = params.dbname.substring(0, 4).toUpperCase();
\t}
\treturn params;
}

function getItemType(doc, dbcode, pageUrl = getPageURL(doc)) {
\tconst code = (dbcode || '').toUpperCase();
\tfor (const map of Object.values(exports.typeMap)) {
\t\tif (Object.hasOwn(map, code)) return map[code];
\t}
\tif (doc.querySelector('.wx-tit > h1')) {
\t\tconst resource = attr(doc, '#paramresource', 'value').toUpperCase();
\t\tif (Object.hasOwn(resourceTypeMap, resource)) return resourceTypeMap[resource];
\t\tif (/\\/kcms2?\\/article\\/abstract/i.test(pageUrl) || getDownloadLink(doc, PDF_SELECTORS) || getDownloadLink(doc, CAJ_SELECTORS)) {
\t\t\treturn 'journalArticle';
\t\t}
\t}
\treturn false;
}`,
    "getArticleParams/getItemType"
  );

  // 8. extractTitle 避免依赖全局 Node 常量及无 style 节点报错
  src = replaceExact(
    src,
    `\tfor (let node of elm.childNodes) {
\t\tconst content = ZU.trimInternal(node.textContent);
\t\tif (node.nodeType === Node.ELEMENT_NODE) {
\t\t\tconst tag = node.tagName.toLowerCase();
\t\t\tif (node.id === 'corr-video') {
\t\t\t\tcontinue;
\t\t\t}
\t\t\tif (node.style.display === 'none') {
\t\t\t\tcontinue;
\t\t\t}
\t\t\tif (tag === 'sup' || tag === 'sub') {
\t\t\t\tparts.push(\`<\${tag}>\${content}</\${tag}>\`);
\t\t\t}
\t\t\telse {
\t\t\t\tparts.push(content);
\t\t\t}
\t\t}
\t\telse if (node.nodeType === Node.TEXT_NODE) {
\t\t\tparts.push(content);
\t\t}
\t}`,
    `\tconst nodes = elm.childNodes || elm.children || [];
\tif (!nodes.length) {
\t\treturn ZU.trimInternal(elm.textContent).replace(/(\\p{Unified_Ideograph}):(\\p{Unified_Ideograph})/u, '$1：$2');
\t}
\tfor (let node of nodes) {
\t\tconst content = ZU.trimInternal(node.textContent);
\t\tif (node.nodeType === 1) {
\t\t\tconst tag = (node.tagName || '').toLowerCase();
\t\t\tif (node.id === 'corr-video') {
\t\t\t\tcontinue;
\t\t\t}
\t\t\tif (node.style && node.style.display === 'none') {
\t\t\t\tcontinue;
\t\t\t}
\t\t\tif (tag === 'sup' || tag === 'sub') {
\t\t\t\tparts.push(\`<\${tag}>\${content}</\${tag}>\`);
\t\t\t}
\t\t\telse {
\t\t\t\tparts.push(content);
\t\t\t}
\t\t}
\t\telse if (node.nodeType === 3) {
\t\t\tparts.push(content);
\t\t}
\t}`,
    "extractTitle"
  );

  // 9. addAttachments：兼容 .btn-dlpdf/.btn-dlcaj 优先 + a#pdfDown/a[name="pdfDown"] 兜底 + 学位论文重复 id 防护 + CAJ 回退
  src = replaceExact(
    src,
    `function addAttachments(item, doc) {
\t// If you want CAJ instead of PDF, set keepPDF = false
\t// 如果你想将PDF文件替换为CAJ文件，将下面一行 keepPDF 设为 false
\tlet keepPDF = Z.getHiddenPref('CNKIPDF');
\tif (keepPDF === undefined) keepPDF = true;
\t// The legal status of patent is shown in the picture on webpage
\tif (['patent', 'report'].includes(item.itemType)) {
\t\titem.attachments.push({
\t\t\ttitle: 'Snapshot',
\t\t\tdocument: doc
\t\t});
\t\tconst cajLink = attr(doc, '.btn-qwxz > a', 'href');
\t\tZ.debug(\`get CAJ link:\\n\${cajLink}\`);
\t\tif (cajLink) {
\t\t\titem.attachments.push({
\t\t\t\ttitle: 'Full Text CAJ',
\t\t\t\tmimeType: 'application/caj',
\t\t\t\turl: cajLink
\t\t\t});
\t\t}
\t}
\tconst pdfLink = attr(doc, '.btn-dlpdf > a', 'href');
\tZ.debug(\`get PDF Link:\\n\${pdfLink}\`);
\tconst cajLink = attr(doc, '.btn-dlcaj > a', 'href');
\tZ.debug(\`get CAJ link:\\n\${cajLink}\`);
\tif (keepPDF && pdfLink) {
\t\titem.attachments.push({
\t\t\ttitle: 'Full Text PDF',
\t\t\tmimeType: 'application/pdf',
\t\t\turl: pdfLink
\t\t});
\t}
\telse if (cajLink) {
\t\titem.attachments.push({
\t\t\ttitle: 'Full Text CAJ',
\t\t\tmimeType: 'application/caj',
\t\t\turl: cajLink
\t\t});
\t}
}`,
    `const PDF_SELECTORS = [
\t'.btn-dlpdf > a',
\t'.btn-dlpdf a',
\t'a.btn-dlpdf',
\t'a#pdfDown',
\t'a[name="pdfDown"]',
\t'#DownLoadParts a'
];

const CAJ_SELECTORS = [
\t'.btn-dlcaj > a',
\t'.btn-dlcaj a',
\t'a.btn-dlcaj',
\t'a#cajDown',
\t'a[name="cajDown"]',
\t'.btn-qwxz > a',
\t'#DownLoadParts a'
];

function resolveDownloadHref(doc, node) {
\tif (!node) return '';
\tconst baseUrl = getPageURL(doc) || 'https://kns.cnki.net/';
\tconst hasGetAttr = typeof node.getAttribute === 'function';
\tconst attrHref = hasGetAttr ? String(node.getAttribute('href') || '').trim() : '';
\tconst dataHref = hasGetAttr ? String(node.getAttribute('data-href') || '').trim() : '';
\tconst rawCandidates = [];
\tif (attrHref && !attrHref.startsWith('#') && !/^javascript:/i.test(attrHref)) {
\t\trawCandidates.push(attrHref);
\t}
\telse if (!attrHref && node.href && !/^javascript:/i.test(String(node.href))) {
\t\trawCandidates.push(String(node.href));
\t}
\tif (dataHref && !dataHref.startsWith('#') && !/^javascript:/i.test(dataHref)) {
\t\trawCandidates.push(dataHref);
\t}
\tfor (const raw of rawCandidates) {
\t\ttry {
\t\t\tconst resolved = new URL(raw, baseUrl).href;
\t\t\tif (/^https?:\\/\\//i.test(resolved)) return resolved;
\t\t}
\t\tcatch {
\t\t\t// ignore malformed href
\t\t}
\t}
\treturn '';
}

function getDownloadLink(doc, selectors, kind = '') {
\tfor (const selector of selectors) {
\t\tconst nodes = doc.querySelectorAll ? doc.querySelectorAll(selector) : [];
\t\tlet fallbackResolved = '';
\t\tfor (const node of nodes) {
\t\t\tconst label = ZU.trimInternal(node.textContent || '');
\t\t\tif (selector === '#DownLoadParts a') {
\t\t\t\tif (kind === 'pdf' && !/pdf/i.test(label)) continue;
\t\t\t\tif (kind === 'caj' && !/caj|整本/i.test(label)) continue;
\t\t\t}
\t\t\tconst resolved = resolveDownloadHref(doc, node);
\t\t\tif (!resolved) continue;
\t\t\t// On some CNKI thesis pages both CAJ and PDF buttons share id/name="pdfDown".
\t\t\tif (kind === 'pdf' && /caj/i.test(label) && !/pdf/i.test(label)) {
\t\t\t\tif (!fallbackResolved) fallbackResolved = resolved;
\t\t\t\tcontinue;
\t\t\t}
\t\t\tif (kind === 'caj' && /pdf/i.test(label) && !/caj|整本/i.test(label)) {
\t\t\t\tif (!fallbackResolved) fallbackResolved = resolved;
\t\t\t\tcontinue;
\t\t\t}
\t\t\treturn resolved;
\t\t}
\t\tif (fallbackResolved) return fallbackResolved;
\t}
\tif (kind && doc.querySelectorAll) {
\t\tconst anchors = doc.querySelectorAll('a[href*="bar.cnki.net/bar/download"], a[href*="/kcms2/article/download"], a[href*="download.aspx"]');
\t\tfor (const node of anchors) {
\t\t\tconst meta = \`\${node.id || ''} \${node.className || ''} \${typeof node.getAttribute === 'function' ? (node.getAttribute('name') || '') : ''} \${node.textContent || ''}\`;
\t\t\tif (kind === 'pdf' && !/pdf/i.test(meta)) continue;
\t\t\tif (kind === 'caj' && !/caj|整本/i.test(meta)) continue;
\t\t\tconst resolved = resolveDownloadHref(doc, node);
\t\t\tif (resolved) return resolved;
\t\t}
\t}
\treturn '';
}

function addAttachments(item, doc) {
\t// If you want CAJ instead of PDF, set keepPDF = false
\t// 如果你想将PDF文件替换为CAJ文件，将下面一行 keepPDF 设为 false
\tlet keepPDF = Z.getHiddenPref('CNKIPDF');
\tif (keepPDF === undefined) keepPDF = true;
\tconst seenUrls = new Set();
\tconst pushUnique = (att) => {
\t\tif (att.url) {
\t\t\tif (seenUrls.has(att.url)) return;
\t\t\tseenUrls.add(att.url);
\t\t}
\t\titem.attachments.push(att);
\t};
\t// The legal status of patent is shown in the picture on webpage
\tif (['patent', 'report'].includes(item.itemType)) {
\t\tpushUnique({
\t\t\ttitle: 'Snapshot',
\t\t\tdocument: doc
\t\t});
\t\tconst qwxzLink = getDownloadLink(doc, ['.btn-qwxz > a']);
\t\tZ.debug(\`get CAJ link:\\n\${qwxzLink}\`);
\t\tif (qwxzLink) {
\t\t\tpushUnique({
\t\t\t\ttitle: 'Full Text CAJ',
\t\t\t\tmimeType: 'application/caj',
\t\t\t\turl: qwxzLink,
\t\t\t\tproxy: false
\t\t\t});
\t\t}
\t}
\tconst pdfLink = getDownloadLink(doc, PDF_SELECTORS, 'pdf');
\tZ.debug(\`get PDF Link:\\n\${pdfLink}\`);
\tconst cajLink = getDownloadLink(doc, CAJ_SELECTORS, 'caj');
\tZ.debug(\`get CAJ link:\\n\${cajLink}\`);
\tif (keepPDF && pdfLink) {
\t\tconst pdfAtt = {
\t\t\ttitle: 'Full Text PDF',
\t\t\tmimeType: 'application/pdf',
\t\t\turl: pdfLink,
\t\t\tproxy: false
\t\t};
\t\tif (cajLink && cajLink !== pdfLink) {
\t\t\tpdfAtt.fallbackUrl = cajLink;
\t\t\tpdfAtt.fallbackMimeType = 'application/caj';
\t\t\tpdfAtt.fallbackTitle = 'Full Text CAJ';
\t\t}
\t\tpushUnique(pdfAtt);
\t}
\telse if (cajLink) {
\t\tpushUnique({
\t\t\ttitle: 'Full Text CAJ',
\t\t\tmimeType: 'application/caj',
\t\t\turl: cajLink,
\t\t\tproxy: false
\t\t});
\t}
}

function toStdRef(reftext) {
\treturn String((reftext && reftext.body) || reftext || '')
\t\t.replace("<ul class='literature-list'><li>", "")
\t\t.replace("<br></li></ul>", "")
\t\t.replace("</li><li>", "")
\t\t.replace(/<br>|\\r/g, "\\n")
\t\t.replace(/vo (\\d+)\\n/, "VO $1\\n")
\t\t.replace(/IS (\\d+)\\nvo/, "IS $1\\nVO")
\t\t.replace(/IS 0(\\d+)\\n/g, "IS $1\\n")
\t\t.replace(/VO 0(\\d+)\\n/g, "VO $1\\n")
\t\t.replace(/\\n+/g, "\\n")
\t\t.replace(/\\n([A-Z][A-Z1-9]\\s)/g, "<br>$1")
\t\t.replace(/\\n/g, "")
\t\t.replace(/<br>/g, "\\n")
\t\t.replace(/(K1 .*[\\u4e00-\\u9fa5]) ([a-zA-Z])/g, "$1;$2")
\t\t.replace(/\\t/g, "")
\t\t.replace(/^RT\\s+Conference Proceeding/gim, "RT Conference Proceedings")
\t\t.replace(/^RT\\s+Dissertation\\/Thesis/gim, "RT Dissertation")
\t\t.replace(/^(A[1-4]|U2)\\s*([^\\r\\n]+)/gm, function (m, tag, authors) {
\t\t\tauthors = authors.split(/\\s*[;，,]\\s*/);
\t\t\tif (!authors[authors.length - 1].trim()) authors.pop();
\t\t\treturn tag + " " + authors.join("\\n" + tag + " ");
\t\t})
\t\t.replace(/LA 中文;?/g, "LA zh-CN")
\t\t.trim();
}

async function scrapeLegacyRefWorks(doc, params, pageUrl) {
\tconst { dbname, filename } = params;
\tconst postData = \`FileName=\${dbname}!\${filename}!1!0&DisplayMode=Refworks&OrderParam=0&OrderType=desc&SelectField=&PageIndex=1&PageSize=20&language=&uniplatform=NZKPT&random=0.30585230060685187\`;
\tconst refer = \`https://kns.cnki.net/dm/manage/export.html?filename=\${dbname}!\${filename}!1!0&displaymode=NEW&uniplatform=NZKPT\`;
\tconst reftext = await request(
\t\t'https://kns.cnki.net/dm/api/ShowExport',
\t\t{
\t\t\tmethod: "POST",
\t\t\tbody: postData,
\t\t\theaders: { Referer: refer }
\t\t}
\t);
\tconst translator = Z.loadTranslator('import');
\ttranslator.setTranslator('1a3506da-a303-4b0a-a1cd-f216e6138d86');
\ttranslator.setString(toStdRef(reftext));
\ttranslator.setHandler('itemDone', function (_obj, newItem) {
\t\tfor (let i = 0; i < (newItem.creators || []).length; i++) {
\t\t\tconst creator = newItem.creators[i];
\t\t\tif (creator.firstName) continue;
\t\t\tconst lastSpace = creator.lastName.lastIndexOf(' ');
\t\t\tconst lastMiddleDot = creator.lastName.lastIndexOf('·');
\t\t\tif (/[A-Za-z]/.test(creator.lastName) && lastSpace !== -1) {
\t\t\t\tcreator.firstName = creator.lastName.substring(0, lastSpace);
\t\t\t\tcreator.lastName = creator.lastName.substring(lastSpace + 1);
\t\t\t}
\t\t\telse if (lastMiddleDot !== -1) {
\t\t\t\tcreator.firstName = creator.lastName.substring(0, lastMiddleDot);
\t\t\t\tcreator.lastName = creator.lastName.substring(lastMiddleDot + 1);
\t\t\t}
\t\t\telse {
\t\t\t\tcreator.firstName = creator.lastName.substring(1);
\t\t\t\tcreator.lastName = creator.lastName.charAt(0);
\t\t\t}
\t\t}
\t\tif (newItem.abstractNote) {
\t\t\tnewItem.abstractNote = newItem.abstractNote.replace(/\\s*[\\r\\n]\\s*/g, '\\n');
\t\t}
\t\tfor (let j = 0; j < (newItem.tags || []).length; j++) {
\t\t\tif (typeof newItem.tags[j] === 'string') {
\t\t\t\tnewItem.tags[j] = newItem.tags[j].replace(/:\\d+$/, '');
\t\t\t}
\t\t}
\t\tnewItem.title = ZU.trimInternal(newItem.title);
\t\tnewItem.url = pageUrl;
\t\tif (newItem.callNumber) newItem.callNumber = "";
\t\taddAttachments(newItem, doc);
\t\tnewItem.complete();
\t});
\tawait translator.translate();
}`,
    "addAttachments"
  );

  return src;
}

function readTopLevelTranslators(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (!entry.isFile()) continue;
    const name = entry.name;
    if (name.startsWith(".") || !name.endsWith(".js")) continue;
    out.push({ name, content: fs.readFileSync(path.join(dir, name), "utf8") });
  }
  out.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
  return out;
}

function cloneRepo(repoUrl, ref, dstDir) {
  execFileSync("git", ["clone", "--depth", "1", "--branch", ref, repoUrl, dstDir], {
    stdio: ["ignore", "pipe", "pipe"],
  });
  return execFileSync("git", ["-C", dstDir, "rev-parse", "HEAD"], {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  }).trim();
}

export function updateWebGoCommits(webGoPath, { zoteroCommit, cnCommit }) {
  let content = fs.readFileSync(webGoPath, "utf8");
  if (!/const\s+TranslatorsCommit\s*=\s*"[0-9a-f]{40}"/.test(content) && !/TranslatorsCommit\s*=\s*"[0-9a-f]{40}"/.test(content)) {
    throw new Error(`未在 ${webGoPath} 中找到 TranslatorsCommit 常量`);
  }
  content = content.replace(/TranslatorsCommit\s*=\s*"[0-9a-f]{40}"/, `TranslatorsCommit = "${zoteroCommit}"`);
  if (/TranslatorsCNCommit\s*=\s*"[0-9a-f]{40}"/.test(content)) {
    content = content.replace(/TranslatorsCNCommit\s*=\s*"[0-9a-f]{40}"/, `TranslatorsCNCommit = "${cnCommit}"`);
  } else {
    content = content.replace(
      /(const\s+TranslatorsCommit\s*=\s*"[0-9a-f]{40}")/,
      `const (\n\tTranslatorsCommit   = "${zoteroCommit}"\n\tTranslatorsCNCommit = "${cnCommit}"\n)`
    );
  }
  fs.writeFileSync(webGoPath, content, "utf8");
}

export function syncTranslators({
  zoteroDir = "",
  cnDir = "",
  zoteroRepo = DEFAULT_ZOTERO_REPO,
  cnRepo = DEFAULT_CN_REPO,
  zoteroRef = process.env.ZOTERO_TRANSLATORS_REF || "master",
  cnRef = process.env.CN_TRANSLATORS_REF || "master",
  zoteroCommit = "",
  cnCommit = "",
  outZip = DEFAULT_OUT_ZIP,
  outWebGo = DEFAULT_OUT_WEB_GO,
  summaryFile = "",
} = {}) {
  let tmpRoot = "";
  try {
    let resolvedZoteroDir = zoteroDir;
    let resolvedCnDir = cnDir;
    let resolvedZoteroCommit = zoteroCommit;
    let resolvedCnCommit = cnCommit;

    if (!resolvedZoteroDir || !resolvedCnDir) {
      tmpRoot = fs.mkdtempSync(path.join(os.tmpdir(), "gotero-sync-translators-"));
    }
    if (!resolvedZoteroDir) {
      resolvedZoteroDir = path.join(tmpRoot, "zotero");
      resolvedZoteroCommit = cloneRepo(zoteroRepo, zoteroRef, resolvedZoteroDir);
    } else if (!resolvedZoteroCommit) {
      resolvedZoteroCommit = "0".repeat(40);
    }
    if (!resolvedCnDir) {
      resolvedCnDir = path.join(tmpRoot, "cn");
      resolvedCnCommit = cloneRepo(cnRepo, cnRef, resolvedCnDir);
    } else if (!resolvedCnCommit) {
      resolvedCnCommit = "0".repeat(40);
    }

    const prevMap = readZipMap(outZip);
    const mergedByName = new Map();
    const nameByLower = new Map();
    const nameById = new Map();
    const skipped = [];

    const deleteEntry = (existingName) => {
      const prev = mergedByName.get(existingName);
      if (!prev) return;
      mergedByName.delete(existingName);
      if (nameByLower.get(existingName.toLowerCase()) === existingName) {
        nameByLower.delete(existingName.toLowerCase());
      }
      if (nameById.get(prev.id) === existingName) {
        nameById.delete(prev.id);
      }
    };

    const ingest = (list, sourceLabel, { requiredNames = new Set(), patchers = {} } = {}) => {
      let accepted = 0;
      for (const item of list) {
        let content = item.content;
        if (typeof patchers[item.name] === "function") {
          content = patchers[item.name](content);
        }
        const check = validateTranslator(item.name, content);
        if (!check.ok) {
          if (requiredNames.has(item.name)) {
            throw new Error(`核心规则 ${item.name}（${sourceLabel}）校验失败: ${check.reason}`);
          }
          skipped.push({ source: sourceLabel, name: item.name, reason: check.reason });
          continue;
        }
        const id = check.meta.translatorID;
        const existingNameForId = nameById.get(id);
        if (existingNameForId) {
          deleteEntry(existingNameForId);
        }
        // 大小写不敏感去重，避免 macOS / Windows 解压 translators.zip 时触发同名冲突（如 Superlib.js vs SuperLib.js）
        const existingNameForLower = nameByLower.get(item.name.toLowerCase());
        if (existingNameForLower) {
          deleteEntry(existingNameForLower);
        }
        mergedByName.set(item.name, { name: item.name, content, id, source: sourceLabel });
        nameByLower.set(item.name.toLowerCase(), item.name);
        nameById.set(id, item.name);
        accepted++;
      }
      return accepted;
    };

    const baseList = readTopLevelTranslators(resolvedZoteroDir);
    const cnList = readTopLevelTranslators(resolvedCnDir);

    const baseCount = ingest(baseList, "zotero/translators");
    const cnCount = ingest(cnList, "l0o0/translators_CN", {
      requiredNames: new Set(["CNKI.js"]),
      patchers: {
        "CNKI.js": patchCNKITranslator,
      },
    });

    if (!mergedByName.has("CNKI.js")) {
      throw new Error("同步结果缺少 CNKI.js");
    }

    const added = [];
    const updated = [];
    const removed = [];
    for (const [name, entry] of mergedByName.entries()) {
      if (!prevMap.has(name)) added.push(name);
      else if (prevMap.get(name) !== entry.content) updated.push(name);
    }
    for (const name of prevMap.keys()) {
      if (!mergedByName.has(name)) removed.push(name);
    }
    added.sort();
    updated.sort();
    removed.sort();

    writeDeterministicZip(
      Array.from(mergedByName.values()).map(({ name, content }) => ({ name, content })),
      outZip
    );
    if (outWebGo) {
      updateWebGoCommits(outWebGo, {
        zoteroCommit: resolvedZoteroCommit,
        cnCommit: resolvedCnCommit,
      });
    }

    const report = {
      zoteroCommit: resolvedZoteroCommit,
      cnCommit: resolvedCnCommit,
      baseAccepted: baseCount,
      cnAccepted: cnCount,
      total: mergedByName.size,
      added,
      updated,
      removed,
      skipped,
    };

    if (summaryFile) {
      const lines = [
        "### 双上游识别规则同步摘要",
        "",
        `- \`zotero/translators\`: \`${resolvedZoteroCommit}\`（基线采纳 ${baseCount} 条）`,
        `- \`l0o0/translators_CN\`: \`${resolvedCnCommit}\`（中文叠加采纳 ${cnCount} 条，含 Gotero CNKI 附件增强补丁）`,
        `- 合并总计：**${mergedByName.size}** 条（新增 ${added.length} / 更新 ${updated.length} / 移除 ${removed.length} / 门禁跳过 ${skipped.length}）`,
      ];
      if (added.length > 0) {
        lines.push("", `<details><summary>新增规则（${added.length}）</summary>`, "", ...added.map((n) => `- ${n}`), "", "</details>");
      }
      if (updated.length > 0) {
        lines.push("", `<details><summary>更新规则（${updated.length}）</summary>`, "", ...updated.map((n) => `- ${n}`), "", "</details>");
      }
      if (removed.length > 0) {
        lines.push("", `<details><summary>移除规则（${removed.length}）</summary>`, "", ...removed.map((n) => `- ${n}`), "", "</details>");
      }
      if (skipped.length > 0) {
        lines.push(
          "",
          `<details><summary>门禁跳过（${skipped.length}）</summary>`,
          "",
          ...skipped.map((s) => `- \`${s.name}\`（${s.source}）：${s.reason}`),
          "",
          "</details>"
        );
      }
      fs.mkdirSync(path.dirname(summaryFile), { recursive: true });
      fs.writeFileSync(summaryFile, `${lines.join("\n")}\n`, "utf8");
    }

    return report;
  } finally {
    if (tmpRoot) {
      fs.rmSync(tmpRoot, { recursive: true, force: true });
    }
  }
}

function parseCliArgs(argv) {
  const opts = {};
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    const next = () => argv[++i];
    switch (arg) {
      case "--zotero-dir":
        opts.zoteroDir = next();
        break;
      case "--cn-dir":
        opts.cnDir = next();
        break;
      case "--zotero-ref":
        opts.zoteroRef = next();
        break;
      case "--cn-ref":
        opts.cnRef = next();
        break;
      case "--zotero-commit":
        opts.zoteroCommit = next();
        break;
      case "--cn-commit":
        opts.cnCommit = next();
        break;
      case "--out-zip":
        opts.outZip = next();
        break;
      case "--out-web-go":
        opts.outWebGo = next();
        break;
      case "--summary-file":
        opts.summaryFile = next();
        break;
      default:
        throw new Error(`未知参数: ${arg}`);
    }
  }
  return opts;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const opts = parseCliArgs(process.argv.slice(2));
  const report = syncTranslators(opts);
  console.log(
    JSON.stringify(
      {
        zoteroCommit: report.zoteroCommit,
        cnCommit: report.cnCommit,
        baseAccepted: report.baseAccepted,
        cnAccepted: report.cnAccepted,
        total: report.total,
        added: report.added.length,
        updated: report.updated.length,
        removed: report.removed.length,
        skipped: report.skipped,
      },
      null,
      2
    )
  );
}
