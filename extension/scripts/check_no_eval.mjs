// 机械门禁测试：扫描整个构建产物 dist/，禁止任何 eval( / new Function / Function( / 远程脚本 URL / unsafe-eval

import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_ROOT = path.resolve(__dirname, "../dist");

const FORBIDDEN_CODE_CHECKS = [
  { name: "eval(", re: /\beval\s*\(/g },
  { name: "new Function", re: /\bnew\s+Function\b/g },
  { name: "Function(", re: /\bFunction\s*\(/g },
  { name: "setTimeout string", re: /\bsetTimeout\s*\(\s*['"`]/g },
  { name: "setInterval string", re: /\bsetInterval\s*\(\s*['"`]/g },
  { name: "remote <script src>", re: /<script[^>]+src\s*=\s*['"]https?:/gi },
  { name: "remote importScripts", re: /\bimportScripts\s*\(\s*['"]https?:/gi },
  { name: "remote dynamic import", re: /\bimport\s*\(\s*['"]https?:/gi },
];

function walkFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      out.push(...walkFiles(full));
    } else {
      out.push(full);
    }
  }
  return out;
}

export function scanDistForEval() {
  if (!fs.existsSync(DIST_ROOT)) {
    throw new Error(`构建产物目录不存在: ${DIST_ROOT}，请先运行 npm run build`);
  }

  const violations = [];
  const targets = ["chrome", "firefox"];
  let scannedFiles = 0;
  let reportSummary = null;

  for (const target of targets) {
    const targetDir = path.join(DIST_ROOT, target);
    if (!fs.existsSync(targetDir)) {
      throw new Error(`缺少目标产物目录: ${targetDir}`);
    }

    const manifestPath = path.join(targetDir, "manifest.json");
    const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
    const cspStr = JSON.stringify(manifest.content_security_policy || {});
    if (/unsafe-eval/i.test(cspStr)) {
      violations.push({ file: manifestPath, check: "unsafe-eval in CSP", snippet: cspStr });
    }

    const reportPath = path.join(targetDir, "translators/report.json");
    if (fs.existsSync(reportPath) && !reportSummary) {
      reportSummary = JSON.parse(fs.readFileSync(reportPath, "utf8"));
    }

    for (const file of walkFiles(targetDir)) {
      if (!/\.(js|mjs|html|json)$/i.test(file)) continue;
      if (file.endsWith("report.json")) continue;
      scannedFiles++;
      const text = fs.readFileSync(file, "utf8");
      for (const check of FORBIDDEN_CODE_CHECKS) {
        check.re.lastIndex = 0;
        const m = check.re.exec(text);
        if (m) {
          violations.push({
            file: path.relative(DIST_ROOT, file),
            check: check.name,
            snippet: text.slice(Math.max(0, m.index - 20), m.index + 50).replace(/\n/g, " "),
          });
        }
      }
    }
  }

  return { scannedFiles, violations, reportSummary };
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const result = scanDistForEval();
  console.log(`零 eval 门禁扫描完成: 共检查 ${result.scannedFiles} 个产物文件`);
  if (result.reportSummary) {
    console.log(
      `静态规则统计: 规则包总计 ${result.reportSummary.totalInBundle} 条 | ` +
        `已静态编译 Web ${result.reportSummary.compiledWeb} 条 + Search ${result.reportSummary.compiledSearchOnly} 条 ` +
        `（共 ${result.reportSummary.compiledTotal} 条） | ` +
        `交由 Gotero /gotero/v1/import 处理的导入/导出规则 ${result.reportSummary.delegatedImportOrExport} 条 | ` +
        `无法静态化 ${result.reportSummary.failedCount} 条`
    );
    if (result.reportSummary.failedCount > 0) {
      console.log("无法静态化清单:", result.reportSummary.failedRules);
    }
  }
  if (result.violations.length > 0) {
    console.error("发现违规动态代码或远程脚本:");
    for (const v of result.violations) {
      console.error(`  - [${v.check}] ${v.file}: ${v.snippet}`);
    }
    process.exit(1);
  }
  console.log("PASS: 未发现任何 eval / new Function / Function( / 远程脚本 URL");
}
