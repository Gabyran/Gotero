import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { matchTranslatorsForUrl } from "../src/common/matcher.js";
import { decodePngRgba } from "../scripts/png.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_ROOT = path.resolve(__dirname, "../dist");

test("Chrome/Edge 与 Firefox 构建产物、Manifest 与多尺寸图标校验", () => {
  const chromeManifest = JSON.parse(fs.readFileSync(path.join(DIST_ROOT, "chrome/manifest.json"), "utf8"));
  const firefoxManifest = JSON.parse(fs.readFileSync(path.join(DIST_ROOT, "firefox/manifest.json"), "utf8"));

  assert.equal(chromeManifest.manifest_version, 3);
  assert.equal(chromeManifest.background.service_worker, "background/background.js");
  assert.equal(chromeManifest.name, "Gotero 抓取");

  assert.equal(firefoxManifest.manifest_version, 3);
  assert.deepEqual(firefoxManifest.background.scripts, ["background/background.js"]);
  assert.ok(firefoxManifest.browser_specific_settings?.gecko?.id);

  for (const target of ["chrome", "firefox"]) {
    for (const size of [16, 32, 48, 128]) {
      const iconPath = path.join(DIST_ROOT, target, "icons", `icon-${size}.png`);
      assert.ok(fs.existsSync(iconPath), `缺少图标 ${iconPath}`);
      const decoded = decodePngRgba(fs.readFileSync(iconPath));
      assert.equal(decoded.width, size);
      assert.equal(decoded.height, size);
    }
  }
});

test("静态编译规则数量与路由索引匹配", () => {
  const index = JSON.parse(fs.readFileSync(path.join(DIST_ROOT, "chrome/translators/index.json"), "utf8"));
  const report = JSON.parse(fs.readFileSync(path.join(DIST_ROOT, "chrome/translators/report.json"), "utf8"));

  assert.equal(report.totalInBundle, 752);
  assert.equal(report.compiledWeb, 704);
  assert.equal(report.compiledSearchOnly, 11);
  assert.equal(report.failedCount, 0);
  assert.equal(index.length, 715);

  // CNKI 单篇与列表页
  const cnkiMatches = matchTranslatorsForUrl("https://kns.cnki.net/kcms2/article/abstract?dbname=CJFDLAST2023&filename=TEST01", index);
  assert.equal(cnkiMatches[0].label, "CNKI");

  // Google Scholar 搜索列表页
  const gsMatches = matchTranslatorsForUrl("https://scholar.google.com/scholar?q=large+language+models", index);
  assert.equal(gsMatches[0].label, "Google Scholar");

  // arXiv 与 ACM DL
  const arxivMatches = matchTranslatorsForUrl("https://arxiv.org/abs/1706.03762", index);
  assert.equal(arxivMatches[0].label, "arXiv.org");

  const acmMatches = matchTranslatorsForUrl("https://dl.acm.org/doi/10.1145/3292500.3330919", index);
  assert.equal(acmMatches[0].label, "ACM Digital Library");

  // 普通网页仅命中 4 条通用兜底规则且按 priority 排序
  const genericMatches = matchTranslatorsForUrl("https://example.org/posts/hello-world", index);
  assert.deepEqual(
    genericMatches.map((m) => m.label),
    ["unAPI", "COinS", "Embedded Metadata", "DOI"]
  );

  // 非 http/https 协议不匹配
  assert.deepEqual(matchTranslatorsForUrl("chrome://settings/", index), []);
  assert.deepEqual(matchTranslatorsForUrl("about:preferences", index), []);
});
