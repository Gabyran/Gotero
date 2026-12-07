#!/usr/bin/env node
// Magpie-for-Gotero UI Preview Publisher & Interactive HTML Player Builder.
//
// Subcommands (GitHub Actions):
//   node publish.mjs detect   — inspect PR files (via analyzeDiffSignals + ui-preview label),
//                               emit GITHUB_OUTPUT (ui, sha, base_sha, number), and attach
//                               "⏳ 正在录制这次提交的界面改动…" placeholder to open PRs.
//   node publish.mjs publish  — build player HTML, push to ui-previews via orphan single-commit
//                               + --force-with-lease (auto-pruning closed PRs), wait for
//                               GitHub Pages 200, and update PR description bottom with
//                               summary / mismatch / unseen transparent report.
//   node publish.mjs cleanup  — prune closed PR preview directories from ui-previews via
//                               orphan single-commit + --force-with-lease.
//
// Legacy / local flag mode:
//   node publish.mjs --preview-dir DIR --site-dir DIR --pages-base-url URL [...]

import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { analyzeDiffSignals } from "./director.mjs";

export const MARKER_START = "<!-- gotero-ui-preview:start -->";
export const MARKER_END = "<!-- gotero-ui-preview:end -->";
const PREVIEW_BRANCH = "ui-previews";

function escapeHTML(str) {
  return String(str ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

export function fmtTime(frame, fps) {
  const sec = Math.max(0, (Number(frame || 1) - 1) / (Number(fps) || 30));
  return `${sec.toFixed(1)}s`;
}

export function fmtBytes(bytes) {
  const n = Number(bytes) || 0;
  if (n >= 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(2)} MB`;
  return `${(n / 1024).toFixed(1)} KB`;
}

export function collectGalleryShots(manifest) {
  const scenes = manifest?.scenes || [];
  const items = [];
  for (const s of scenes) {
    if (Array.isArray(s.shots) && s.shots.length > 0) {
      for (const sh of s.shots) {
        if (!sh?.file) continue;
        items.push({
          file: sh.file,
          title: sh.caption || sh.name || s.name,
          sceneName: s.name,
          frame: sh.frame || s.start_frame || 1,
          width: sh.width,
        });
      }
    } else if (s.still) {
      items.push({
        file: s.still,
        title: s.name,
        sceneName: s.name,
        frame: s.start_frame || 1,
      });
    }
  }
  return items;
}

export function pickPosterStill(manifest) {
  const scenes = manifest?.scenes || [];
  if (scenes.length === 0) return "";
  for (const preferredId of ["library-en-light", "settings-language-switch-en"]) {
    const hero = scenes.find((s) => s.id === preferredId);
    if (hero?.shots?.length) return hero.shots[hero.shots.length - 1].file;
    if (hero?.still) return hero.still;
  }
  for (let i = scenes.length - 1; i >= 0; i--) {
    const s = scenes[i];
    if (Array.isArray(s.shots) && s.shots.length > 0) {
      const lastShot = s.shots[s.shots.length - 1];
      if (lastShot?.file) return lastShot.file;
    }
  }
  return scenes[scenes.length - 1].still || scenes[0].still || "";
}

export function renderPlayerHTML({
  manifest,
  prNumber,
  shortSha,
  repo,
  prUrl,
  videoBytes,
}) {
  const fps = manifest.fps || 30;
  const totalSec = ((manifest.total_frames || 0) / fps).toFixed(1);
  const scopes = (manifest.scopes || []).join(", ") || "all";
  const scenes = manifest.scenes || [];
  const galleryItems = collectGalleryShots(manifest);
  const hasVideo = manifestHasVideo(manifest) && videoBytes !== 0;

  const chapterButtons = scenes
    .map((s, idx) => {
      const startSec = Math.max(0, (s.start_frame - 1) / fps).toFixed(2);
      return `
        <button class="chapter" data-seek="${startSec}" data-idx="${idx}">
          <span class="chapter-idx">${idx + 1}</span>
          <span class="chapter-meta">
            <span class="chapter-title">${escapeHTML(s.name)}</span>
            <span class="chapter-desc">${escapeHTML(s.description)}</span>
          </span>
          <span class="chapter-time">${fmtTime(s.start_frame, fps)}</span>
        </button>`;
    })
    .join("\n");

  const stillCards = galleryItems
    .map((item, idx) => {
      const startSec = Math.max(0, (item.frame - 1) / fps).toFixed(2);
      const label =
        item.title && item.title !== item.sceneName
          ? `${item.sceneName} · ${item.title}`
          : item.title || item.sceneName;
      return `
        <figure class="still-card" data-seek="${startSec}" data-src="${escapeHTML(item.file)}" data-title="${escapeHTML(label)}">
          <img src="${escapeHTML(item.file)}" alt="${escapeHTML(label)}" loading="lazy" />
          <figcaption>
            <span class="still-num">${idx + 1}</span>
            <span>${escapeHTML(label)}</span>
          </figcaption>
        </figure>`;
    })
    .join("\n");

  const titleLabel = prNumber ? `PR #${prNumber}` : "Manual Preview";
  const reportBlocks = [];
  if (manifest.director_error) {
    reportBlocks.push(
      `<div class="note note-info"><strong>这次没按改动编排：</strong>${escapeHTML(manifest.director_error)}。下面只是改动所在页面现在的样子，不代表改动本身。</div>`
    );
  }
  if (manifest.summary) {
    reportBlocks.push(
      `<div class="note note-summary"><strong>改动（按代码）：</strong>${escapeHTML(manifest.summary)}</div>`
    );
  }
  if (manifest.mismatch) {
    reportBlocks.push(
      `<div class="note note-warn"><strong>描述与代码不符：</strong>${escapeHTML(manifest.mismatch)}</div>`
    );
  }
  if (manifest.unseen) {
    reportBlocks.push(
      `<div class="note note-info"><strong>沙盒里看不到：</strong>${escapeHTML(manifest.unseen)}</div>`
    );
  }

  return `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Gotero UI Preview · ${escapeHTML(titleLabel)} (${escapeHTML(shortSha)})</title>
  <style>
    :root {
      color-scheme: dark;
      --bg: #0c0d10;
      --surface: #15171c;
      --surface-2: #1c1f26;
      --border: rgba(255, 255, 255, 0.10);
      --text: #f4f4f5;
      --muted: #9ca3af;
      --accent: #3b82f6;
      --accent-soft: rgba(59, 130, 246, 0.16);
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      background: var(--bg);
      color: var(--text);
      font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", system-ui, sans-serif;
      line-height: 1.5;
    }
    .wrap {
      max-width: 1200px;
      margin: 0 auto;
      padding: 24px 20px 56px;
    }
    header {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      margin-bottom: 16px;
      padding-bottom: 16px;
      border-bottom: 1px solid var(--border);
    }
    .brand { display: flex; align-items: center; gap: 10px; }
    .pill {
      display: inline-flex;
      align-items: center;
      padding: 2px 9px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 500;
      background: var(--accent-soft);
      color: #93c5fd;
    }
    .meta { display: flex; flex-wrap: wrap; gap: 12px; font-size: 12.5px; color: var(--muted); }
    .meta a { color: #93c5fd; text-decoration: none; }
    .meta a:hover { text-decoration: underline; }
    .notes { display: flex; flex-direction: column; gap: 8px; margin-bottom: 18px; }
    .note {
      padding: 10px 14px;
      border-radius: 10px;
      font-size: 13px;
      border: 1px solid var(--border);
      background: var(--surface);
    }
    .note-warn { border-color: rgba(245, 158, 11, 0.45); background: rgba(245, 158, 11, 0.10); color: #fde68a; }
    .note-info { border-color: rgba(59, 130, 246, 0.38); background: rgba(59, 130, 246, 0.10); color: #bfdbfe; }
    .stage {
      display: grid;
      grid-template-columns: minmax(0, 1fr) 320px;
      gap: 18px;
      align-items: start;
    }
    @media (max-width: 960px) { .stage { grid-template-columns: 1fr; } }
    .player-card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      overflow: hidden;
      box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45);
    }
    video { display: block; width: 100%; height: auto; background: #000; }
    .player-foot {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 10px;
      padding: 10px 14px;
      font-size: 12px;
      color: var(--muted);
      border-top: 1px solid var(--border);
    }
    .player-foot a { color: #93c5fd; text-decoration: none; }
    .chapters {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 12px;
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .chapters h2 { font-size: 13px; margin: 2px 4px 4px; color: var(--muted); font-weight: 600; }
    .chapter {
      appearance: none;
      width: 100%;
      text-align: left;
      background: var(--surface-2);
      border: 1px solid transparent;
      border-radius: 8px;
      padding: 9px 10px;
      color: var(--text);
      cursor: pointer;
      display: flex;
      align-items: flex-start;
      gap: 9px;
      transition: border-color 120ms ease, background 120ms ease;
    }
    .chapter:hover { border-color: rgba(255, 255, 255, 0.22); }
    .chapter.active { border-color: var(--accent); background: var(--accent-soft); }
    .chapter-idx {
      width: 20px; height: 20px; border-radius: 50%;
      background: rgba(255, 255, 255, 0.10);
      font-size: 11px; font-weight: 700;
      display: inline-flex; align-items: center; justify-content: center;
      flex-shrink: 0; margin-top: 1px;
    }
    .chapter-meta { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; }
    .chapter-title { font-size: 12.5px; font-weight: 600; }
    .chapter-desc { font-size: 11px; color: var(--muted); }
    .chapter-time { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 11px; color: var(--muted); flex-shrink: 0; }
    .gallery-title { margin: 28px 0 12px; font-size: 14px; font-weight: 600; color: var(--text); }
    .gallery { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 14px; }
    .still-card {
      margin: 0; background: var(--surface); border: 1px solid var(--border);
      border-radius: 10px; overflow: hidden; cursor: zoom-in;
      transition: transform 140ms ease, border-color 140ms ease;
    }
    .still-card:hover { transform: translateY(-2px); border-color: rgba(255, 255, 255, 0.25); }
    .still-card img { display: block; width: 100%; height: auto; }
    .still-card figcaption { padding: 8px 10px; font-size: 12px; color: var(--muted); display: flex; align-items: center; gap: 7px; }
    .still-num { padding: 1px 6px; border-radius: 4px; background: rgba(255, 255, 255, 0.08); color: var(--text); font-size: 11px; font-weight: 600; }
    .lightbox {
      position: fixed; inset: 0; background: rgba(0, 0, 0, 0.86);
      display: none; align-items: center; justify-content: center;
      padding: 24px; z-index: 100; cursor: zoom-out;
    }
    .lightbox.open { display: flex; }
    .lightbox img { max-width: 96vw; max-height: 92vh; border-radius: 8px; box-shadow: 0 24px 64px rgba(0, 0, 0, 0.65); }
  </style>
</head>
<body>
  <div class="wrap">
    <header>
      <div class="brand">
        <strong style="font-size:16px;">Gotero UI Preview</strong>
        <span class="pill">${escapeHTML(titleLabel)}</span>
        <code style="font-size:12px;color:var(--muted);">${escapeHTML(shortSha)}</code>
      </div>
      <div class="meta">
        <span>${manifest.width}×${manifest.height}${hasVideo ? ` @ ${fps}fps · ${totalSec}s` : ""}</span>
        <span>范围：${escapeHTML(scopes)}</span>
        ${manifest.director ? `<span>编导：${escapeHTML(manifest.director)}</span>` : ""}
        ${prUrl ? `<a href="${escapeHTML(prUrl)}" target="_blank" rel="noopener">返回 ${escapeHTML(repo || "GitHub")} ${escapeHTML(titleLabel)} ↗</a>` : ""}
      </div>
    </header>

    ${reportBlocks.length ? `<section class="notes">${reportBlocks.join("\n")}</section>` : ""}

    ${hasVideo ? `<section class="stage">
      <div class="player-card">
        <video id="vid" controls autoplay muted loop playsinline poster="poster.png">
          <source src="preview.mp4" type="video/mp4" />
        </video>
        <div class="player-foot">
          <span>原生无头渲染（含平滑光标轨迹、点击反馈与实时字幕；关键帧截图已隐藏指针与字幕条）· ${fmtBytes(videoBytes)}</span>
          <a href="preview.mp4" download="gotero-ui-preview-${escapeHTML(shortSha)}.mp4">下载 MP4</a>
        </div>
      </div>

      <aside class="chapters">
        <h2>章节跳转（${scenes.length}）</h2>
        ${chapterButtons}
      </aside>
    </section>
    <p class="muted" style="margin:10px 2px 0;font-size:12.5px;color:var(--muted);">红线是鼠标走过的轨迹，红色圆环是一次点击；底部文字是这一步在做什么。</p>` : ""}

    <h2 class="gallery-title">干净关键帧截图（${galleryItems.length} 张 · 点击放大）</h2>
    <section class="gallery">
      ${stillCards}
    </section>
  </div>

  <div class="lightbox" id="lightbox"><img id="lightbox-img" alt="" /></div>

  <script>
    const vid = document.getElementById("vid");
    if (vid) {
    const chapters = Array.from(document.querySelectorAll(".chapter"));
    const starts = chapters.map((el) => Number(el.dataset.seek || 0));

    chapters.forEach((btn) => {
      btn.addEventListener("click", () => {
        vid.currentTime = Number(btn.dataset.seek || 0);
        vid.play().catch(() => {});
      });
    });

    function syncActive() {
      const t = vid.currentTime || 0;
      let active = 0;
      for (let i = 0; i < starts.length; i++) {
        if (t + 0.05 >= starts[i]) active = i;
      }
      chapters.forEach((el, idx) => el.classList.toggle("active", idx === active));
    }
    vid.addEventListener("timeupdate", syncActive);
    syncActive();
    }

    const lb = document.getElementById("lightbox");
    const lbImg = document.getElementById("lightbox-img");
    document.querySelectorAll(".still-card").forEach((card) => {
      card.addEventListener("click", () => {
        lbImg.src = card.dataset.src;
        lbImg.alt = card.dataset.title || "";
        lb.classList.add("open");
      });
    });
    lb.addEventListener("click", () => lb.classList.remove("open"));
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") lb.classList.remove("open");
    });
  </script>
</body>
</html>
`;
}

function manifestHasVideo(manifest) {
  if (!manifest) return false;
  if (manifest.video === null || manifest.video === false) return false;
  return Number(manifest.total_frames) > 0;
}

function blockHeader({ shortSha, runUrl, director }) {
  const parts = [
    "CI 用这个 PR 的代码在无头沙盒里真实运行 Gotero，按改动自动操作、截图和录屏",
    `<code>${shortSha}</code>`,
  ];
  if (director) parts.push(`编导 <code>${director}</code>`);
  if (runUrl) parts.push(`[运行记录](${runUrl})`);
  return ["---", "### 🎬 界面预览", "", `<sub>${parts.join(" · ")}</sub>`, ""];
}

function reportLines(manifest) {
  const lines = [];
  if (manifest?.director_error) {
    lines.push(
      "> [!NOTE]",
      `> **这次没按改动编排**：${manifest.director_error}。下面只是改动所在页面现在的样子，不代表改动本身。`,
      ""
    );
  }
  if (manifest?.summary) {
    lines.push(`**改动**（按代码）：${manifest.summary}`, "");
  }
  if (manifest?.mismatch) {
    lines.push("> [!WARNING]", `> **描述与代码不符**：${manifest.mismatch}`, "");
  }
  if (manifest?.unseen) {
    lines.push("> [!NOTE]", `> **沙盒里看不到**：${manifest.unseen}`, "");
  }
  return lines;
}

function foldedList(summary, items) {
  return ["", "<details>", `<summary>${summary}</summary>`, "", ...items.map((e) => `- ${e}`), "", "</details>"];
}

export function renderPendingBlock({ shortSha, runUrl }) {
  return [
    MARKER_START,
    ...blockHeader({ shortSha, runUrl }),
    "⏳ 正在录制这次提交的界面改动…",
    MARKER_END,
  ].join("\n");
}

export function renderFailureOrSkipBlock({ manifest, shortSha, recordResult = "failure", runUrl = "" }) {
  const lines = [
    MARKER_START,
    ...blockHeader({ shortSha, runUrl, director: manifest?.director }),
  ];
  const director_error = manifest?.director_error;
  if (director_error) {
    lines.push(
      "> [!NOTE]",
      `> **这次没按改动编排**：${director_error}。下面只是改动所在页面现在的样子，不代表改动本身。`,
      ""
    );
  }
  if (manifest?.summary) {
    lines.push(`**改动**（按代码）：${manifest.summary}`, "");
  }
  if (manifest?.mismatch) {
    lines.push("> [!WARNING]", `> **描述与代码不符**：${manifest.mismatch}`, "");
  }
  const why = manifest?.leak
    ? "录制时屏幕上出现了密钥或临时路径，已全部丢弃，没有发布任何截图。"
    : manifest?.skipped
    ? "看了改动，没有找到用户能看到的界面变化，所以没有录制。"
    : `这次没录成（${recordResult}）。${runUrl ? `详见[运行记录](${runUrl})。` : ""}`;
  lines.push(why);

  if (!manifest?.leak && !manifest?.skipped && manifest?.errors?.length) {
    lines.push(...foldedList(`⚠️ 有 ${manifest.errors.length} 步没能照计划执行`, manifest.errors));
  }
  lines.push(MARKER_END);
  return lines.join("\n");
}

export function renderPrBodyBlock({
  manifest,
  shortSha,
  pagesBaseUrl,
  videoBytes,
  runUrl,
}) {
  const fps = manifest.fps || 30;
  const base = String(pagesBaseUrl || "").replace(/\/+$/, "");
  const playerUrl = `${base}/`;
  const posterUrl = `${base}/poster.png`;
  const videoUrl = `${base}/preview.mp4`;
  const hasVideo = manifestHasVideo(manifest) && Boolean(videoBytes);
  const durationSec = Math.max(1, Math.round((manifest.total_frames || 0) / fps));

  const lines = [
    MARKER_START,
    ...blockHeader({ shortSha, runUrl, director: manifest.director }),
    ...reportLines(manifest),
  ];

  if (hasVideo) {
    lines.push(
      `[![播放录屏](${posterUrl})](${playerUrl})`,
      "",
      `<sub>▶️ 点图打开录屏（可暂停、拖动、按场景跳转）· [直接下载 mp4](${videoUrl})（${fmtBytes(videoBytes)}）· ${durationSec} 秒 · 红线是鼠标轨迹，红色圆环是点击</sub>`,
      ""
    );
  }

  const groups = new Map();
  for (const item of collectGalleryShots(manifest)) {
    if (!groups.has(item.sceneName)) groups.set(item.sceneName, []);
    groups.get(item.sceneName).push(item);
  }
  for (const [sceneName, items] of groups) {
    lines.push(`#### ${sceneName}`, "");
    for (const item of items) {
      const caption = item.title || sceneName;
      const width = Math.min(760, item.width || 1280);
      lines.push(`<img src="${base}/${item.file}" width="${width}" alt="${escapeHTML(caption)}">`, "", caption, "");
    }
  }

  if (manifest.errors?.length) {
    lines.push(...foldedList(`⚠️ 有 ${manifest.errors.length} 步没能照计划执行`, manifest.errors));
  }
  if (manifest.repairs?.length) {
    lines.push(...foldedList(`🔧 自动修复了 ${manifest.repairs.length} 处`, manifest.repairs));
  }

  lines.push(MARKER_END);
  return lines.join("\n");
}

export function mergePrBody(existingBody, previewBlock) {
  const body = String(existingBody || "");
  const startIdx = body.indexOf(MARKER_START);
  const endIdx = body.indexOf(MARKER_END);

  if (startIdx !== -1 && endIdx !== -1 && endIdx > startIdx) {
    const before = body.slice(0, startIdx).trimEnd();
    const after = body.slice(endIdx + MARKER_END.length).trimStart();
    return [before, previewBlock, after].filter(Boolean).join("\n\n");
  }

  const trimmed = body.trimEnd();
  return trimmed ? `${trimmed}\n\n${previewBlock}` : previewBlock;
}

export function removePreviewBlock(existingBody) {
  const body = String(existingBody || "");
  const startIdx = body.indexOf(MARKER_START);
  const endIdx = body.indexOf(MARKER_END);
  if (startIdx === -1 || endIdx === -1 || endIdx <= startIdx) {
    return body;
  }
  const before = body.slice(0, startIdx).trimEnd();
  const after = body.slice(endIdx + MARKER_END.length).trimStart();
  return [before, after].filter(Boolean).join("\n\n");
}

async function ghApi(token, apiPath, init = {}) {
  const res = await fetch(`https://api.github.com${apiPath}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: "application/vnd.github+json",
      "X-GitHub-Api-Version": "2022-11-28",
      ...init.headers,
    },
  });
  if (!res.ok) {
    const txt = await res.text().catch(() => "");
    throw new Error(`${init.method || "GET"} ${apiPath}: ${res.status} ${txt.slice(0, 300)}`);
  }
  return res.status === 204 ? null : res.json();
}

async function fetchPrFiles(token, repo, prNumber) {
  const out = [];
  for (let page = 1; page <= 20; page++) {
    const batch = await ghApi(token, `/repos/${repo}/pulls/${prNumber}/files?per_page=100&page=${page}`);
    out.push(...batch.map((f) => f.filename));
    if (batch.length < 100) break;
  }
  return out;
}

async function fetchOpenPrNumbers(token, repo) {
  const open = new Set();
  for (let page = 1; page <= 5; page++) {
    const batch = await ghApi(token, `/repos/${repo}/pulls?state=open&per_page=100&page=${page}`);
    for (const p of batch) open.add(Number(p.number));
    if (batch.length < 100) break;
  }
  return open;
}

async function resolvePagesBase(token, repo) {
  try {
    const data = await ghApi(token, `/repos/${repo}/pages`);
    if (data?.html_url) return data.html_url.replace(/\/+$/, "");
  } catch {
    // Fallback to standard GitHub Pages URL
  }
  const [owner, name] = String(repo || "").split("/");
  return `https://${String(owner || "").toLowerCase()}.github.io/${name || ""}`;
}

async function patchPrBlock(token, repo, prNumber, block) {
  const pr = await ghApi(token, `/repos/${repo}/pulls/${prNumber}`);
  const nextBody = mergePrBody(pr.body || "", block);
  if (nextBody !== (pr.body || "")) {
    await ghApi(token, `/repos/${repo}/pulls/${prNumber}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ body: nextBody }),
    });
  }
}

function gitRun(args, cwd) {
  return execFileSync("git", args, {
    cwd,
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
  }).trim();
}

function copyDirRecursive(src, dst) {
  fs.mkdirSync(dst, { recursive: true });
  for (const entry of fs.readdirSync(src, { withFileTypes: true })) {
    const from = path.join(src, entry.name);
    const to = path.join(dst, entry.name);
    if (entry.isDirectory()) copyDirRecursive(from, to);
    else fs.copyFileSync(from, to);
  }
}

// Orphan single-commit + --force-with-lease publish to ui-previews branch
// (modeled after yetone/magpie) so old videos never bloat git history and
// closed PR directories are automatically pruned on every push.
export async function pushMediaOrphan({
  token,
  repo,
  prNumber = "",
  shortSha = "local",
  previewPrefix = "",
  siteSubpath = "",
  siteDir = "",
  openPrNumbers = null,
  cleanupOnly = false,
}) {
  const work = fs.mkdtempSync(path.join(os.tmpdir(), "gotero-ui-previews-"));
  const remote = `https://x-access-token:${token}@github.com/${repo}.git`;
  gitRun(["init", "-q"], work);
  gitRun(["config", "user.name", "github-actions[bot]"], work);
  gitRun(["config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com"], work);

  const openSet = openPrNumbers || (await fetchOpenPrNumbers(token, repo));
  const prNum = prNumber ? Number(prNumber) : 0;

  try {
    for (let attempt = 0; attempt < 6; attempt++) {
      let base = "";
      // Clean working tree before re-fetching on retry
      for (const entry of fs.readdirSync(work)) {
        if (entry === ".git") continue;
        fs.rmSync(path.join(work, entry), { recursive: true, force: true });
      }
      try {
        gitRun(["fetch", "-q", "--depth=1", remote, PREVIEW_BRANCH], work);
        base = gitRun(["rev-parse", "FETCH_HEAD"], work);
        gitRun(["checkout", "-q", "-f", "--detach", "FETCH_HEAD"], work);
      } catch {
        // Branch does not exist yet
      }

      // Prune closed PRs and this PR's previous commits
      for (const entry of fs.readdirSync(work)) {
        const m = /^pr-(\d+)$/.exec(entry);
        if (!m) continue;
        const n = Number(m[1]);
        if ((prNum && n === prNum) || !openSet.has(n)) {
          fs.rmSync(path.join(work, entry), { recursive: true, force: true });
        }
      }

      if (!cleanupOnly && siteDir && siteSubpath) {
        if (previewPrefix) {
          fs.rmSync(path.join(work, previewPrefix), { recursive: true, force: true });
        }
        copyDirRecursive(siteDir, path.join(work, siteSubpath));
      }

      fs.writeFileSync(path.join(work, ".nojekyll"), "", "utf8");
      fs.writeFileSync(
        path.join(work, "index.html"),
        `<!doctype html><meta charset="utf-8"><title>Gotero UI Previews</title><p>Automated native UI recordings for <a href="https://github.com/${escapeHTML(repo)}/pulls">${escapeHTML(repo)}</a> pull requests.</p>\n`,
        "utf8"
      );

      gitRun(["checkout", "-q", "--orphan", `tmp-${attempt}`], work);
      gitRun(["add", "-A"], work);
      const msg = cleanupOnly
        ? `ui-preview: cleanup pr-${prNum || "closed"}`
        : `ui-preview: ${previewPrefix || `pr-${prNum}`} (${shortSha})`;
      gitRun(["commit", "-q", "-m", msg], work);

      try {
        gitRun(
          [
            "push",
            "-q",
            `--force-with-lease=${PREVIEW_BRANCH}:${base}`,
            remote,
            `HEAD:refs/heads/${PREVIEW_BRANCH}`,
          ],
          work
        );
        return;
      } catch (err) {
        console.log(`push race on attempt ${attempt + 1}: ${String(err.message || err).split("\n")[0]}`);
        await new Promise((r) => setTimeout(r, 2000 + Math.random() * 3000));
      }
    }
    throw new Error("failed to push ui-previews after 6 attempts");
  } finally {
    fs.rmSync(work, { recursive: true, force: true });
  }
}

async function waitForPagesReady(pagesBaseUrl, { hasVideo = true, hasPoster = true, maxAttempts = 30 } = {}) {
  const base = String(pagesBaseUrl || "").replace(/\/+$/, "");
  const urls = [];
  if (hasPoster) urls.push(`${base}/poster.png`);
  if (hasVideo) urls.push(`${base}/preview.mp4`);
  if (urls.length === 0) return true;

  for (let i = 1; i <= maxAttempts; i++) {
    const checks = await Promise.all(
      urls.map(async (u) => {
        try {
          const res = await fetch(u, { method: "HEAD", signal: AbortSignal.timeout(8000) });
          return res.ok;
        } catch {
          return false;
        }
      })
    );
    if (checks.every(Boolean)) {
      console.log(`[publish] GitHub Pages ready at ${base}/ (attempt ${i})`);
      return true;
    }
    await new Promise((r) => setTimeout(r, 3000));
  }
  console.log(`[publish] Timed out waiting for GitHub Pages at ${base}/; proceeding to update PR.`);
  return false;
}

export function buildLocalSite({
  previewDir,
  siteDir,
  pagesBaseUrl = "",
  prNumber = "",
  shortSha = "local",
  repo = "",
  runUrl = "",
  bodyOut = "",
}) {
  const manifestPath = path.join(previewDir, "manifest.json");
  const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  const videoPath = path.join(previewDir, "preview.mp4");
  const hasVideo = fs.existsSync(videoPath);
  const videoBytes = hasVideo ? fs.statSync(videoPath).size : 0;

  fs.mkdirSync(path.join(siteDir, "stills"), { recursive: true });
  if (hasVideo) {
    fs.copyFileSync(videoPath, path.join(siteDir, "preview.mp4"));
  }
  fs.copyFileSync(manifestPath, path.join(siteDir, "manifest.json"));

  const stillsDir = path.join(previewDir, "stills");
  if (fs.existsSync(stillsDir)) {
    for (const file of fs.readdirSync(stillsDir)) {
      fs.copyFileSync(path.join(stillsDir, file), path.join(siteDir, "stills", file));
    }
  }

  const existingPoster = path.join(previewDir, "poster.png");
  const posterRel = pickPosterStill(manifest);
  const posterSrc = fs.existsSync(existingPoster)
    ? existingPoster
    : posterRel
    ? path.join(previewDir, posterRel)
    : "";
  const hasPoster = Boolean(posterSrc && fs.existsSync(posterSrc));
  if (hasPoster) {
    fs.copyFileSync(posterSrc, path.join(siteDir, "poster.png"));
  }

  const prUrl = prNumber && repo ? `https://github.com/${repo}/pull/${prNumber}` : "";
  const html = renderPlayerHTML({
    manifest,
    prNumber,
    shortSha,
    repo,
    prUrl,
    videoBytes,
  });
  fs.writeFileSync(path.join(siteDir, "index.html"), html, "utf8");

  const block = renderPrBodyBlock({
    manifest,
    shortSha,
    pagesBaseUrl,
    videoBytes,
    runUrl,
  });
  if (bodyOut) {
    fs.writeFileSync(bodyOut, block, "utf8");
  }
  return { manifest, hasVideo, hasPoster, videoBytes, block };
}

async function cmdDetect() {
  const token = process.env.GITHUB_TOKEN || "";
  const repo = process.env.GITHUB_REPOSITORY || "";
  const prNumber = process.env.PR || "";
  const runUrl = process.env.RUN_URL || "";
  const eventName = process.env.EVENT_NAME || "";
  const outputPath = process.env.GITHUB_OUTPUT || "";

  if (eventName === "workflow_dispatch" && !prNumber) {
    const sha = process.env.GITHUB_SHA || "";
    const lines = ["ui=true", `sha=${sha}`, "base_sha=", "number="];
    if (outputPath) fs.appendFileSync(outputPath, lines.join("\n") + "\n");
    console.log("[detect] workflow_dispatch without PR -> ui=true");
    return;
  }

  const pr = await ghApi(token, `/repos/${repo}/pulls/${prNumber}`);
  const files = await fetchPrFiles(token, repo, prNumber);
  const forcedLabel = (pr.labels || []).some((l) => l.name === "ui-preview");
  const sig = analyzeDiffSignals({ files, prTitle: pr.title, prBody: pr.body });
  const ui = forcedLabel || sig.uiChanged;

  const lines = [
    `ui=${ui}`,
    `sha=${pr.head.sha}`,
    `base_sha=${pr.base.sha}`,
    `number=${prNumber}`,
  ];
  if (outputPath) fs.appendFileSync(outputPath, lines.join("\n") + "\n");
  console.log(`[detect] PR #${prNumber} ui=${ui} forced=${forcedLabel} files=${files.length}`);

  if (ui && pr.state === "open") {
    const pending = renderPendingBlock({
      shortSha: pr.head.sha.slice(0, 7),
      runUrl,
    });
    await patchPrBlock(token, repo, prNumber, pending);
  }
}

async function cmdPublish() {
  const token = process.env.GITHUB_TOKEN || "";
  const repo = process.env.GITHUB_REPOSITORY || "";
  const prNumber = process.env.PR || "";
  const sha = process.env.SHA || process.env.GITHUB_SHA || "local";
  const shortSha = sha.slice(0, 7);
  const previewDir = process.env.OUT_DIR || "preview-out";
  const recordResult = process.env.RECORD_RESULT || "success";
  const runUrl = process.env.RUN_URL || "";

  const manifestPath = path.join(previewDir, "manifest.json");
  let manifest = null;
  if (fs.existsSync(manifestPath)) {
    try {
      manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
    } catch {
      manifest = null;
    }
  }

  if (recordResult === "cancelled" && !manifest) {
    console.log("[publish] run was superseded/cancelled; leaving PR untouched.");
    return;
  }

  const hasContent =
    manifest &&
    !manifest.leak &&
    !manifest.skipped &&
    (manifest.scenes || []).length > 0 &&
    (fs.existsSync(path.join(previewDir, "preview.mp4")) || collectGalleryShots(manifest).length > 0);

  if (!hasContent) {
    if (prNumber && token && repo) {
      const block = renderFailureOrSkipBlock({ manifest, shortSha, recordResult, runUrl });
      await patchPrBlock(token, repo, prNumber, block);
    }
    console.log("[publish] no publishable preview media; updated PR with transparent notice.");
    return;
  }

  const previewPrefix = prNumber ? `pr-${prNumber}` : "manual";
  const siteSubpath = `${previewPrefix}/${shortSha}`;
  const siteDir = path.resolve("preview-site", siteSubpath);
  const pagesRoot = await resolvePagesBase(token, repo);
  const pagesBaseUrl = `${pagesRoot}/${siteSubpath}`;

  const { hasVideo, hasPoster, block } = buildLocalSite({
    previewDir,
    siteDir,
    pagesBaseUrl,
    prNumber,
    shortSha,
    repo,
    runUrl,
    bodyOut: path.join(previewDir, "pr-body.md"),
  });

  await pushMediaOrphan({
    token,
    repo,
    prNumber,
    shortSha,
    previewPrefix,
    siteSubpath,
    siteDir,
  });

  if (prNumber) {
    await waitForPagesReady(pagesBaseUrl, { hasVideo, hasPoster });
    await patchPrBlock(token, repo, prNumber, block);
  }
}

async function cmdCleanup() {
  const token = process.env.GITHUB_TOKEN || "";
  const repo = process.env.GITHUB_REPOSITORY || "";
  const prNumber = process.env.PR || "";
  await pushMediaOrphan({
    token,
    repo,
    prNumber,
    cleanupOnly: true,
  });
  console.log(`[cleanup] pruned closed PR preview directories (including pr-${prNumber}).`);
}

async function main() {
  const sub = process.argv[2];
  if (sub === "detect") return cmdDetect();
  if (sub === "publish") return cmdPublish();
  if (sub === "cleanup") return cmdCleanup();

  // Legacy / local flag mode
  const args = process.argv.slice(2);
  const opts = {};
  for (let i = 0; i < args.length; i += 2) {
    const key = args[i].replace(/^--/, "");
    opts[key] = args[i + 1];
  }
  if (!opts["preview-dir"] || !opts["site-dir"]) {
    throw new Error(
      "usage: publish.mjs <detect|publish|cleanup> OR --preview-dir DIR --site-dir DIR --pages-base-url URL [--pr N] [--sha SHA] [--repo OWNER/REPO] [--run-url URL] [--body-out FILE]"
    );
  }
  buildLocalSite({
    previewDir: opts["preview-dir"],
    siteDir: opts["site-dir"],
    pagesBaseUrl: opts["pages-base-url"] || "",
    prNumber: opts.pr || "",
    shortSha: (opts.sha || "local").slice(0, 7),
    repo: opts.repo || "",
    runUrl: opts["run-url"] || "",
    bodyOut: opts["body-out"] || "",
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((err) => {
    console.error("[publish] error:", err);
    process.exit(1);
  });
}
