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

  assert.ok(report.totalInBundle >= 750, `规则总数异常偏低: ${report.totalInBundle}`);
  assert.ok(report.compiledWeb >= 700, `Web 规则数异常偏低: ${report.compiledWeb}`);
  assert.ok(report.compiledSearchOnly >= 10, `Search 规则数异常偏低: ${report.compiledSearchOnly}`);
  assert.equal(report.failedCount, 0);
  assert.equal(index.length, report.compiledTotal);

  // CNKI 单篇与列表页（含新版 kcms2/article/abstract?v=... 与高校代理域名）
  const cnkiMatches = matchTranslatorsForUrl("https://kns.cnki.net/kcms2/article/abstract?dbname=CJFDLAST2023&filename=TEST01", index);
  assert.equal(cnkiMatches[0].label, "CNKI");
  const cnkiVMatches = matchTranslatorsForUrl(
    "https://kns.cnki.net/kcms2/article/abstract?v=12-QoRTU8Tdy7hWmmHDwIeOzFki_nGll1HWm3AJc9ixP0et5fKdCQBgzIeq7foUSjTyd8Pg5I_ZOMOl3CV9GA91pCX2fpZCHlYTxElIyz1hxHBHxiXnJA008kr5M_Vsg_iFfpmwHkV6qi8oAoSwsjQjIKXN6de3KJGyUPiFBn18Im7U0Q7CCnRoh08VcWHrc",
    index
  );
  assert.equal(cnkiVMatches[0].label, "CNKI");
  const cnkiProxyMatches = matchTranslatorsForUrl("https://kns-cnki-net.vpn.edu.cn/kcms2/article/abstract?v=abc", index);
  assert.equal(cnkiProxyMatches[0].label, "CNKI");

  // l0o0/translators_CN 叠加规则（海外知网、ChinaXiv）
  const overseaMatches = matchTranslatorsForUrl("https://oversea.cnki.net/KCMS/detail/detail.aspx?dbcode=CJFD&filename=TEST", index);
  assert.ok(overseaMatches.some((m) => m.label === "CNKI Oversea" || m.label === "CNKI"));
  const chinaxivMatches = matchTranslatorsForUrl("https://chinaxiv.org/abs/202601.00001", index);
  assert.equal(chinaxivMatches[0].label, "ChinaXiv");

  // Google Scholar 搜索列表页
  const gsMatches = matchTranslatorsForUrl("https://scholar.google.com/scholar?q=large+language+models", index);
  assert.equal(gsMatches[0].label, "Google Scholar");

  // arXiv 与 ACM DL
  const arxivMatches = matchTranslatorsForUrl("https://arxiv.org/abs/1706.03762", index);
  assert.equal(arxivMatches[0].label, "arXiv.org");

  const acmMatches = matchTranslatorsForUrl("https://dl.acm.org/doi/10.1145/3292500.3330919", index);
  assert.equal(acmMatches[0].label, "ACM Digital Library");

  // 普通网页包含 4 条通用兜底规则且按 priority 排序，且总候选数不超过运行上限 12
  const genericMatches = matchTranslatorsForUrl("https://example.org/posts/hello-world", index);
  assert.ok(genericMatches.length <= 12, `普通网页兜底候选过多: ${genericMatches.length}`);
  const universalLabels = genericMatches
    .map((m) => m.label)
    .filter((label) => ["unAPI", "COinS", "Embedded Metadata", "DOI"].includes(label));
  assert.deepEqual(universalLabels, ["unAPI", "COinS", "Embedded Metadata", "DOI"]);

  // 非 http/https 协议不匹配
  assert.deepEqual(matchTranslatorsForUrl("chrome://settings/", index), []);
  assert.deepEqual(matchTranslatorsForUrl("about:preferences", index), []);
});
