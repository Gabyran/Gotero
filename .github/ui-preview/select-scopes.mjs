#!/usr/bin/env node
// Diff-driven UI preview scope selector for Gotero.
// Maps changed file paths to GOTERO_PREVIEW_SCOPES so PR videos focus on what actually changed.

import { execFileSync } from "node:child_process";
import { pathToFileURL } from "node:url";

export const ALL_SCOPES = ["library", "reader", "sync", "capture", "command"];

const RULES = [
  {
    scope: "capture",
    match: (f) =>
      /^internal\/app\/capture_ext/.test(f) ||
      /^internal\/extbundle\//.test(f) ||
      /^internal\/connector\/capture/.test(f) ||
      /^extension\//.test(f),
  },
  {
    scope: "sync",
    match: (f) =>
      /^internal\/app\/webdav/.test(f) ||
      /^internal\/app\/sync/.test(f) ||
      /^internal\/sync\//.test(f),
  },
  {
    scope: "reader",
    match: (f) =>
      /^internal\/app\/(reader|annot|flow_|langtr|settings_reader)/.test(f) ||
      /^internal\/(nreader|pdf|pdfapi|reader|langtr|ocr)\//.test(f),
  },
  {
    scope: "command",
    match: (f) =>
      /^internal\/app\/(cmd|command|search|panel)/.test(f),
  },
  {
    scope: "library",
    match: (f) =>
      /^internal\/app\//.test(f) ||
      /^internal\/icons\//.test(f) ||
      /^resources\//.test(f),
  },
];

const CORE_ALL_PATTERNS = [
  /^internal\/app\/ui_preview/,
  /^internal\/app\/app\.go$/,
  /^internal\/app\/settings\.go$/,
  /^internal\/app\/settings_panes\.go$/,
  /^\.github\/ui-preview\//,
  /^\.github\/workflows\/ui-preview\.yml$/,
];

export function selectScopesFromFiles(files) {
  const normalized = (files || [])
    .map((f) => String(f || "").trim().replace(/^\.\//, ""))
    .filter(Boolean);

  if (normalized.length === 0) {
    return [];
  }

  for (const f of normalized) {
    if (CORE_ALL_PATTERNS.some((re) => re.test(f))) {
      return [...ALL_SCOPES];
    }
  }

  const picked = new Set();
  for (const f of normalized) {
    // Skip non-UI pure unit tests unless it's ui_preview_test.go (handled above).
    if (/_test\.go$/.test(f)) {
      continue;
    }
    let matchedSpecific = false;
    for (const rule of RULES) {
      if (rule.scope === "library") continue;
      if (rule.match(f)) {
        picked.add(rule.scope);
        matchedSpecific = true;
      }
    }
    if (!matchedSpecific) {
      const libRule = RULES.find((r) => r.scope === "library");
      if (libRule.match(f)) {
        picked.add("library");
      }
    }
  }

  return ALL_SCOPES.filter((s) => picked.has(s));
}

function main() {
  const args = process.argv.slice(2);
  let base = "";
  let head = "HEAD";
  const files = [];

  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--base" && args[i + 1]) {
      base = args[++i];
    } else if (args[i] === "--head" && args[i + 1]) {
      head = args[++i];
    } else {
      files.push(args[i]);
    }
  }

  let list = files;
  if (list.length === 0 && base) {
    const out = execFileSync("git", ["diff", "--name-only", `${base}...${head}`], {
      encoding: "utf8",
    });
    list = out.split(/\r?\n/).filter(Boolean);
  }

  const scopes = selectScopesFromFiles(list);
  process.stdout.write(scopes.join(","));
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
