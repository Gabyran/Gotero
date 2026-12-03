import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { scanDistForEval } from "../scripts/check_no_eval.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const SRC_ROOT = path.resolve(__dirname, "../src");

test("零 eval 机械门禁：构建产物中不得出现 eval / new Function / 远程脚本", () => {
  const res = scanDistForEval();
  assert.equal(res.violations.length, 0, JSON.stringify(res.violations));
  assert.equal(res.reportSummary.failedCount, 0);
  assert.ok(res.scannedFiles > 1400);
});

test("界面术语检查：Popup 文案遵循 ADR-0005 且不含技术黑话", () => {
  const html = fs.readFileSync(path.join(SRC_ROOT, "popup/popup.html"), "utf8");
  const i18n = fs.readFileSync(path.join(SRC_ROOT, "common/i18n.js"), "utf8");
  const combined = `${html}\n${i18n}`;

  for (const requiredTerm of ["识别规则", "网页快照", "文库", "分类", "配对码"]) {
    assert.ok(combined.includes(requiredTerm), `缺少 ADR-0005 术语: ${requiredTerm}`);
  }
  for (const forbiddenTerm of ["翻译器", "Token", "WebView", "CORS", "MV3", "Payload"]) {
    assert.ok(!combined.includes(forbiddenTerm), `界面文案出现禁止技术黑话或旧词: ${forbiddenTerm}`);
  }
});
