#!/usr/bin/env node
// Interactive UI preview HTML player & PR-description builder for Gotero.

import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";

export const MARKER_START = "<!-- gotero-ui-preview:start -->";
export const MARKER_END = "<!-- gotero-ui-preview:end -->";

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

export function pickPosterStill(manifest) {
  const scenes = manifest?.scenes || [];
  if (scenes.length === 0) return "";
  for (const preferredId of ["library-en-light", "settings-language-switch-en"]) {
    const hero = scenes.find((s) => s.id === preferredId);
    if (hero?.still) return hero.still;
  }
  // Otherwise prefer the last scene (usually the key interaction result) if present.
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

  const stillCards = scenes
    .map((s, idx) => {
      const startSec = Math.max(0, (s.start_frame - 1) / fps).toFixed(2);
      return `
        <figure class="still-card" data-seek="${startSec}" data-src="${escapeHTML(s.still)}" data-title="${escapeHTML(s.name)}">
          <img src="${escapeHTML(s.still)}" alt="${escapeHTML(s.name)}" loading="lazy" />
          <figcaption>
            <span class="still-num">${idx + 1}</span>
            <span>${escapeHTML(s.name)}</span>
          </figcaption>
        </figure>`;
    })
    .join("\n");

  const titleLabel = prNumber ? `PR #${prNumber}` : "Manual Preview";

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
      margin-bottom: 20px;
      padding-bottom: 16px;
      border-bottom: 1px solid var(--border);
    }
    .brand {
      display: flex;
      align-items: center;
      gap: 10px;
    }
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
    .meta {
      display: flex;
      flex-wrap: wrap;
      gap: 12px;
      font-size: 12.5px;
      color: var(--muted);
    }
    .meta a {
      color: #93c5fd;
      text-decoration: none;
    }
    .meta a:hover { text-decoration: underline; }
    .stage {
      display: grid;
      grid-template-columns: minmax(0, 1fr) 320px;
      gap: 18px;
      align-items: start;
    }
    @media (max-width: 960px) {
      .stage { grid-template-columns: 1fr; }
    }
    .player-card {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      overflow: hidden;
      box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45);
    }
    video {
      display: block;
      width: 100%;
      height: auto;
      background: #000;
    }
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
    .player-foot a {
      color: #93c5fd;
      text-decoration: none;
    }
    .chapters {
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 12px;
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .chapters h2 {
      font-size: 13px;
      margin: 2px 4px 4px;
      color: var(--muted);
      font-weight: 600;
      letter-spacing: 0.02em;
    }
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
    .chapter:hover {
      border-color: rgba(255, 255, 255, 0.22);
    }
    .chapter.active {
      border-color: var(--accent);
      background: var(--accent-soft);
    }
    .chapter-idx {
      width: 20px;
      height: 20px;
      border-radius: 50%;
      background: rgba(255, 255, 255, 0.10);
      font-size: 11px;
      font-weight: 700;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
      margin-top: 1px;
    }
    .chapter-meta {
      flex: 1;
      min-width: 0;
      display: flex;
      flex-direction: column;
      gap: 2px;
    }
    .chapter-title {
      font-size: 12.5px;
      font-weight: 600;
    }
    .chapter-desc {
      font-size: 11px;
      color: var(--muted);
    }
    .chapter-time {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      font-size: 11px;
      color: var(--muted);
      flex-shrink: 0;
    }
    .gallery-title {
      margin: 28px 0 12px;
      font-size: 14px;
      font-weight: 600;
      color: var(--text);
    }
    .gallery {
      display: grid;
      grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
      gap: 14px;
    }
    .still-card {
      margin: 0;
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 10px;
      overflow: hidden;
      cursor: zoom-in;
      transition: transform 140ms ease, border-color 140ms ease;
    }
    .still-card:hover {
      transform: translateY(-2px);
      border-color: rgba(255, 255, 255, 0.25);
    }
    .still-card img {
      display: block;
      width: 100%;
      height: auto;
    }
    .still-card figcaption {
      padding: 8px 10px;
      font-size: 12px;
      color: var(--muted);
      display: flex;
      align-items: center;
      gap: 7px;
    }
    .still-num {
      padding: 1px 6px;
      border-radius: 4px;
      background: rgba(255, 255, 255, 0.08);
      color: var(--text);
      font-size: 11px;
      font-weight: 600;
    }
    .lightbox {
      position: fixed;
      inset: 0;
      background: rgba(0, 0, 0, 0.86);
      display: none;
      align-items: center;
      justify-content: center;
      padding: 24px;
      z-index: 100;
      cursor: zoom-out;
    }
    .lightbox.open { display: flex; }
    .lightbox img {
      max-width: 96vw;
      max-height: 92vh;
      border-radius: 8px;
      box-shadow: 0 24px 64px rgba(0, 0, 0, 0.65);
    }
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
        <span>${manifest.width}×${manifest.height} @ ${fps}fps · ${totalSec}s</span>
        <span>范围：${escapeHTML(scopes)}</span>
        ${prUrl ? `<a href="${escapeHTML(prUrl)}" target="_blank" rel="noopener">返回 ${escapeHTML(repo || "GitHub")} ${escapeHTML(titleLabel)} ↗</a>` : ""}
      </div>
    </header>

    <section class="stage">
      <div class="player-card">
        <video id="vid" controls autoplay muted loop playsinline poster="poster.png">
          <source src="preview.mp4" type="video/mp4" />
        </video>
        <div class="player-foot">
          <span>原生无头渲染（含平滑光标轨迹、点击反馈与实时字幕）· ${fmtBytes(videoBytes)}</span>
          <a href="preview.mp4" download="gotero-ui-preview-${escapeHTML(shortSha)}.mp4">下载 MP4</a>
        </div>
      </div>

      <aside class="chapters">
        <h2>章节跳转（${scenes.length}）</h2>
        ${chapterButtons}
      </aside>
    </section>

    <h2 class="gallery-title">关键帧截图（点击放大）</h2>
    <section class="gallery">
      ${stillCards}
    </section>
  </div>

  <div class="lightbox" id="lightbox"><img id="lightbox-img" alt="" /></div>

  <script>
    const vid = document.getElementById("vid");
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

export function renderPrBodyBlock({
  manifest,
  shortSha,
  pagesBaseUrl,
  videoBytes,
  runUrl,
}) {
  const fps = manifest.fps || 30;
  const durationSec = ((manifest.total_frames || 0) / fps).toFixed(1);
  const scopes = (manifest.scopes || []).join(", ") || "all";
  const directorTag = manifest.director ? ` · 编导 \`${manifest.director}\`` : "";
  const base = String(pagesBaseUrl || "").replace(/\/+$/, "");
  const playerUrl = `${base}/`;
  const posterUrl = `${base}/poster.png`;
  const videoUrl = `${base}/preview.mp4`;
  const scenes = manifest.scenes || [];

  const rows = scenes
    .map(
      (s, idx) =>
        `| ${idx + 1} | **${s.name}** | \`${fmtTime(s.start_frame, fps)}\` | ${s.description} |`
    )
    .join("\n");

  const stillGallery = scenes
    .map(
      (s, idx) =>
        `**${idx + 1}. ${s.name}**\n\n![${s.name}](${base}/${s.still})`
    )
    .join("\n\n");

  return [
    MARKER_START,
    "---",
    "### UI 自动录屏预览（Gotero）",
    "",
    `[![Gotero UI 录屏预览](${posterUrl})](${playerUrl})`,
    "",
    `▶ **[打开在线交互播放器（含章节跳转与大图）](${playerUrl})** · [下载 MP4（${fmtBytes(videoBytes)}）](${videoUrl}) · Commit \`${shortSha}\` · 范围 \`${scopes}\`${directorTag} · ${manifest.width}×${manifest.height} @ ${fps}fps（${durationSec}s）${runUrl ? ` · [运行日志](${runUrl})` : ""}`,
    "",
    "| # | 场景 | 时间点 | 说明 |",
    "| :---: | :--- | :---: | :--- |",
    rows,
    "",
    "<details>",
    `<summary>展开全部关键帧截图（${scenes.length} 张）</summary>`,
    "",
    stillGallery,
    "",
    "</details>",
    MARKER_END,
  ].join("\n");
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

function main() {
  const args = process.argv.slice(2);
  const opts = {};
  for (let i = 0; i < args.length; i += 2) {
    const key = args[i].replace(/^--/, "");
    opts[key] = args[i + 1];
  }

  const previewDir = opts["preview-dir"];
  const siteDir = opts["site-dir"];
  const bodyOut = opts["body-out"];
  if (!previewDir || !siteDir) {
    throw new Error("usage: publish.mjs --preview-dir DIR --site-dir DIR --pages-base-url URL [--pr N] [--sha SHA] [--repo OWNER/REPO] [--run-url URL] [--body-out FILE]");
  }

  const manifestPath = path.join(previewDir, "manifest.json");
  const manifest = JSON.parse(fs.readFileSync(manifestPath, "utf8"));
  const videoPath = path.join(previewDir, "preview.mp4");
  const videoBytes = fs.statSync(videoPath).size;

  fs.mkdirSync(path.join(siteDir, "stills"), { recursive: true });
  fs.copyFileSync(videoPath, path.join(siteDir, "preview.mp4"));
  fs.copyFileSync(manifestPath, path.join(siteDir, "manifest.json"));

  const stillsDir = path.join(previewDir, "stills");
  if (fs.existsSync(stillsDir)) {
    for (const file of fs.readdirSync(stillsDir)) {
      fs.copyFileSync(path.join(stillsDir, file), path.join(siteDir, "stills", file));
    }
  }

  const posterRel = pickPosterStill(manifest);
  const posterSrc = posterRel ? path.join(previewDir, posterRel) : "";
  if (posterSrc && fs.existsSync(posterSrc)) {
    fs.copyFileSync(posterSrc, path.join(siteDir, "poster.png"));
  }

  const shortSha = (opts.sha || "local").slice(0, 7);
  const prNumber = opts.pr || "";
  const repo = opts.repo || "";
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

  if (bodyOut) {
    const block = renderPrBodyBlock({
      manifest,
      shortSha,
      pagesBaseUrl: opts["pages-base-url"] || "",
      videoBytes,
      runUrl: opts["run-url"] || "",
    });
    fs.writeFileSync(bodyOut, block, "utf8");
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main();
}
