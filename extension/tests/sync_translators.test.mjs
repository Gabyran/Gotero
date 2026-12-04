import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {
  patchCNKITranslator,
  readZipMap,
  syncTranslators,
  validateTranslator,
} from "../../scripts/sync-translators.mjs";

function makeMinimalUpstreamCNKI() {
  return `{
\t"translatorID": "9b2409a0-34b1-480c-a9e0-1bda74eadcd7",
\t"label": "CNKI",
\t"target": "https?://.*?(cnki\\\\.net)?/(kns8?s?|kcms2?|KNavi)/",
\t"priority": 150,
\t"inRepository": true,
\t"translatorType": 4,
\t"lastUpdated": "2026-12-03 06:51:16"
}

function detectWeb(doc, _url) {
\t// For thesis and conference paper, pulication infomation is loaded dynamically
\tconst doctop = doc.querySelector('.doc-top');
\tif (doctop) {
\t\tZ.monitorDOMChanges(doctop, { childList: true, subtree: true });
\t}
\treturn getItemType(doc, getArticleParams(doc).dbcode)
\t\t|| (getSearchResults(doc, true) ? 'multiple' : false);
}

function getSearchResults(doc, checkOnly) {
\tconst page = { path: /search/ };
\tif (page.path.test(doc.location.href)) return false;
\treturn false;
}

async function scrape(doc, url = doc.location.href) {
\tawait scrapeMain(doc, url);
}

async function scrapeMain(doc, url) {
\tconst params = getArticleParams(doc);
\tconst itemType = getItemType(doc, params.dbcode);
\tif (!itemType) return;
\tconst newItem = new Z.Item(itemType);
\tconst patch = await getItemFromAPI(doc);
\tif (patch) {
\t\tnewItem.ISSN = patch.ISSN;
\t}
\tif (itemType === 'patent') {
\t\t\tconst translate = Z.loadTranslator('import');
\t\t\t// CNKI Refer
\t\t\ttranslate.setTranslator('7b6b135a-ed39-4d90-8e38-65516671c5bc');
\t\t\tconst { patentCountry } = await translate.getTranslatorObject();
\t\t\tnewItem.place = newItem.country = patentCountry(newItem.patentNumber || newItem.applicationNumber, newItem.language);
\t}
\taddAttachments(newItem, doc);
\tnewItem.complete();
}

async function getItemFromAPI(doc) {
\tconst req = { headers: { Referer: doc.location.href } };
\tvoid req;
\tconst translator = Z.loadTranslator('import');
\t// CNKI Refer
\ttranslator.setTranslator('7b6b135a-ed39-4d90-8e38-65516671c5bc');
\treturn {};
}

const paramsMap = { filename: '#paramfilename', dbcode: '#paramdbcode', dbname: '#paramdbname' };
const resourceTypeMap = { JOURNAL: 'journalArticle' };

function getArticleParams(doc) {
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
}

function extractTitle(elm) {
\tconst parts = [];
\tfor (let node of elm.childNodes) {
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
\t}
\treturn parts.join('');
}

function addAttachments(item, doc) {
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
}

var exports = { typeMap: { zh: { CJFD: 'journalArticle' } } };
`;
}

test("sync-translators：双上游合并、translatorID 去重、零 eval 过滤、CNKI 补丁与确定性 ZIP", () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "gotero-sync-test-"));
  try {
    const zoteroDir = path.join(tmp, "zotero");
    const cnDir = path.join(tmp, "cn");
    fs.mkdirSync(zoteroDir, { recursive: true });
    fs.mkdirSync(cnDir, { recursive: true });

    // zotero 基线规则
    fs.writeFileSync(
      path.join(zoteroDir, "OldName.js"),
      `{"translatorID":"11111111-1111-1111-1111-111111111111","label":"Demo","target":"^https://demo\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return "journalArticle"; }\n`
    );
    fs.writeFileSync(
      path.join(zoteroDir, "KeepBase.js"),
      `{"translatorID":"22222222-2222-2222-2222-222222222222","label":"KeepBase","target":"^https://keep\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return "book"; }\n`
    );
    fs.writeFileSync(
      path.join(zoteroDir, "Superlib.js"),
      `{"translatorID":"44444444-4444-4444-4444-444444444444","label":"Superlib","target":"^https://superlib\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return "book"; }\n`
    );

    // translators_CN 叠加规则：同 ID 改名覆盖 + 仅大小写不同同名覆盖 + CNKI.js + 含 eval 的违规规则
    fs.writeFileSync(
      path.join(cnDir, "NewName.js"),
      `{"translatorID":"11111111-1111-1111-1111-111111111111","label":"Demo CN","target":"^https://demo\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return "journalArticle"; }\n`
    );
    fs.writeFileSync(
      path.join(cnDir, "SuperLib.js"),
      `{"translatorID":"55555555-5555-5555-5555-555555555555","label":"SuperLib","target":"^https://superlib\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return "book"; }\n`
    );
    fs.writeFileSync(path.join(cnDir, "CNKI.js"), makeMinimalUpstreamCNKI());
    fs.writeFileSync(
      path.join(cnDir, "BadEval.js"),
      `{"translatorID":"33333333-3333-3333-3333-333333333333","label":"BadEval","target":"^https://bad\\\\.example/","priority":100,"translatorType":4}\nfunction detectWeb() { return eval("1"); }\n`
    );

    const outZip = path.join(tmp, "translators.zip");
    const outWebGo = path.join(tmp, "web.go");
    const summaryFile = path.join(tmp, "summary.md");
    fs.writeFileSync(
      outWebGo,
      `package web\n\nconst TranslatorsCommit = "${"a".repeat(40)}"\n`
    );

    const zSha = "1".repeat(40);
    const cnSha = "2".repeat(40);
    const report = syncTranslators({
      zoteroDir,
      cnDir,
      zoteroCommit: zSha,
      cnCommit: cnSha,
      outZip,
      outWebGo,
      summaryFile,
    });

    assert.equal(report.total, 4); // KeepBase + NewName + SuperLib + CNKI (OldName replaced by ID, Superlib replaced case-insensitively, BadEval skipped)
    assert.equal(report.skipped.length, 1);
    assert.equal(report.skipped[0].name, "BadEval.js");

    const entries = readZipMap(outZip);
    assert.equal(entries.has("OldName.js"), false);
    assert.equal(entries.has("NewName.js"), true);
    assert.equal(entries.has("Superlib.js"), false);
    assert.equal(entries.has("SuperLib.js"), true);
    assert.equal(entries.has("KeepBase.js"), true);
    assert.equal(entries.has("BadEval.js"), false);
    assert.ok(entries.get("CNKI.js").includes('"translatorID": "5c95b67b-41c5-4f55-b71a-48d5d7183063"'));
    assert.ok(entries.get("CNKI.js").includes("fallbackUrl"));

    const webGo = fs.readFileSync(outWebGo, "utf8");
    assert.ok(webGo.includes(`TranslatorsCommit   = "${zSha}"`));
    assert.ok(webGo.includes(`TranslatorsCNCommit = "${cnSha}"`));

    // 确定性验证：同样输入再打一遍字节完全一致
    const zipBytes1 = fs.readFileSync(outZip);
    syncTranslators({ zoteroDir, cnDir, zoteroCommit: zSha, cnCommit: cnSha, outZip, outWebGo });
    const zipBytes2 = fs.readFileSync(outZip);
    assert.deepEqual(zipBytes1, zipBytes2);

    assert.ok(fs.readFileSync(summaryFile, "utf8").includes("双上游识别规则同步摘要"));
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});

test("patchCNKITranslator 上游锚点失配时立即报错而非静默降级", () => {
  assert.throws(
    () => patchCNKITranslator(`{"translatorID":"x","label":"CNKI","translatorType":4}\nfunction detectWeb() {}`),
    /锚点失配/
  );
  const bad = validateTranslator("x.js", `{"translatorID":"x","label":"X","translatorType":4}\nfunction detectWeb(){ eval("x"); }`);
  assert.equal(bad.ok, false);
});
