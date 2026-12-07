#!/usr/bin/env node
// Magpie-for-Gotero Two-Phase Recorder & Self-Repair Orchestrator.
//
// Phase 1: Runs mygo/ui.Tester (GOTERO_PREVIEW_DUMP_OUTLINES=1) to dump live
//          accessibility trees (AccessAll + Texts) for all views & 19 settings panes.
// Phase 2: Feeds full PR diff + 2-hop Go UI call chain + outlines.json into
//          director.mjs (LLM plans from the diff; without one the plan only
//          locates the changed screens and says why).
// Phase 3: Executes plan.json via headless mygo/ui.Tester; on step failure,
//          feeds the live failure accessibility outline back to the LLM for
//          self-repair (up to 3 attempts). A recording with real interaction
//          becomes preview.mp4 + a poster cut from it; otherwise screenshots only.

import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";
import {
  composeStoryboard,
  directPlanWithMessages,
  extractGoCodeContext,
  readGitDiffBundle,
  repairSceneWithLLM,
  resolveLLMConfig,
  validatePlan,
} from "./director.mjs";
import { pickPosterStill } from "./publish.mjs";

const MAX_REPAIRS = 3;

function log(...args) {
  console.log("[gotero-ui-preview]", ...args);
}

function cleanFrameArtifacts(outDir) {
  if (!fs.existsSync(outDir)) return;
  for (const name of fs.readdirSync(outDir)) {
    if (/^frame-\d+\.png$/.test(name) || name === "failure.json" || name === "manifest.json" || name === "preview.mp4" || name === "poster.png") {
      fs.rmSync(path.join(outDir, name), { force: true });
    }
  }
  fs.rmSync(path.join(outDir, "stills"), { recursive: true, force: true });
}

function removeRawFrames(outDir) {
  if (!fs.existsSync(outDir)) return;
  for (const name of fs.readdirSync(outDir)) {
    if (/^frame-\d+\.png$/.test(name)) {
      fs.rmSync(path.join(outDir, name), { force: true });
    }
  }
}

// The Go test is the PR's own code. It gets neither the model key nor the
// GitHub token: it has no use for them, and what it never holds it cannot
// print, draw or send anywhere.
const WITHHELD_ENV = [
  "UI_PREVIEW_LLM_API_KEY",
  "DEEPSEEK_API_KEY",
  "OPENAI_API_KEY",
  "GITHUB_TOKEN",
  "GH_TOKEN",
  "ACTIONS_RUNTIME_TOKEN",
  "ACTIONS_ID_TOKEN_REQUEST_TOKEN",
];

export function goTestEnv(env = process.env, extraEnv = {}) {
  const out = { ...env, ...extraEnv };
  for (const k of WITHHELD_ENV) delete out[k];
  return out;
}

function runGoPreviewTest(srcDir, extraEnv) {
  const res = spawnSync(
    "go",
    ["test", "-count=1", "-v", "./internal/app", "-run", "^TestUIPreviewRecording$"],
    {
      cwd: srcDir,
      env: goTestEnv(process.env, extraEnv),
      stdio: "inherit",
    }
  );
  return res.status ?? 1;
}

function ffmpeg(args) {
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", ...args], { stdio: ["ignore", "inherit", "inherit"] });
}

function findCJKFont() {
  for (const family of ["Noto Sans CJK SC", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei"]) {
    try {
      // fc-match answers with some font for any name: keep it only when it is the family asked for
      const [file, got = ""] = execFileSync("fc-match", ["-f", "%{file}\n%{family}", family], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] }).trim().split("\n");
      if (file && got.includes(family) && fs.existsSync(file)) return file;
    } catch {
      // try the next family
    }
  }
  return "";
}

// The recorder words its failures for the director; the PR description gets
// the short version.
export function shortFailure(message) {
  const text = String(message || "")
    .replace(/nothing on screen changed after this step:[\s\S]*$/, "这一步做完画面没有变化")
    .replace(/the right-click opened no context menu here/, "右键没有弹出菜单");
  return text.length > 200 ? `${text.slice(0, 200)}…` : text;
}

// The poster is a frame from the recording itself, dimmed, with a play pill
// saying how long it runs: a still that looks like the video it opens.
export function posterFilter({ seconds, fontFile }) {
  const label = `播放录屏 · ${seconds} 秒`;
  const textW = [...label].reduce((n, ch) => n + (ch.charCodeAt(0) > 0x2e7f ? 26 : 13), 0);
  const w = 58 + textW + 30;
  const left = `(iw-${w})/2`;
  const font = fontFile.replace(/\\/g, "/").replace(/:/g, "\\:").replace(/'/g, "\\'");
  // the play triangle is drawn, not typed: not every CJK font has the glyph
  const triangle = Array.from({ length: 9 }, (_, i) => {
    const h = 22 - Math.round((22 * i) / 9);
    return `drawbox=x=${left}+28+${2 * i}:y=(ih-${h})/2:w=2:h=${h}:color=white:t=fill`;
  });
  return [
    "drawbox=x=0:y=0:w=iw:h=ih:color=black@0.28:t=fill",
    `drawbox=x=${left}:y=(ih-64)/2:w=${w}:h=64:color=black@0.72:t=fill`,
    ...triangle,
    `drawtext=fontfile='${font}':text='${label}':fontcolor=white:fontsize=26:x=(w-${w})/2+58:y=(h-text_h)/2`,
  ].join(",");
}

function writeVideoPoster(outDir, manifest) {
  const video = path.join(outDir, "preview.mp4");
  const poster = path.join(outDir, "poster.png");
  const duration = (manifest.total_frames || 0) / (manifest.fps || 30);
  const at = Math.min(duration / 3, 6).toFixed(2);
  const fontFile = findCJKFont();
  if (fontFile) {
    try {
      ffmpeg(["-ss", at, "-i", video, "-frames:v", "1", "-vf", posterFilter({ seconds: Math.max(1, Math.round(duration)), fontFile }), poster]);
      return true;
    } catch (err) {
      log(`poster overlay failed, using the plain frame: ${err.message}`);
    }
  }
  try {
    ffmpeg(["-ss", at, "-i", video, "-frames:v", "1", poster]);
    return true;
  } catch (err) {
    log(`poster frame failed: ${err.message}`);
    return false;
  }
}

function readJSONIfExists(filePath) {
  if (!filePath || !fs.existsSync(filePath)) return null;
  try {
    return JSON.parse(fs.readFileSync(filePath, "utf8"));
  } catch {
    return null;
  }
}

export async function runRecordPipeline({
  srcDir = process.cwd(),
  outDir = path.resolve("preview-out"),
  base = "",
  head = "HEAD",
  scopesArg = "",
  planFile = "",
  outlinesFile = "",
  prTitle = process.env.PR_TITLE || "",
  prBody = process.env.PR_BODY || "",
  keepFrames = false,
  skipEncode = false,
} = {}) {
  fs.mkdirSync(outDir, { recursive: true });
  const outlinesPath = outlinesFile || path.join(outDir, "outlines.json");
  const planPath = planFile || path.join(outDir, "plan.json");
  const failurePath = path.join(outDir, "failure.json");
  const manifestPath = path.join(outDir, "manifest.json");

  // Phase 1: Dump live mygo/ui.Tester outlines across all main views & 19 settings panes
  if (!outlinesFile || !fs.existsSync(outlinesPath)) {
    log("Phase 1: dumping live mygo/ui.Tester accessibility outlines...");
    const dumpCode = runGoPreviewTest(srcDir, {
      GOTERO_PREVIEW_DIR: outDir,
      GOTERO_PREVIEW_DUMP_OUTLINES: "1",
      GOTERO_PREVIEW_OUTLINES_OUT: outlinesPath,
    });
    if (dumpCode !== 0 || !fs.existsSync(outlinesPath)) {
      throw new Error(`Phase 1 outline dump failed (exit ${dumpCode})`);
    }
  }
  const outlines = readJSONIfExists(outlinesPath);
  log(`Phase 1 complete: loaded ${Object.keys(outlines?.views || {}).length} view outlines`);

  // Phase 2: Direct storyboard from full diff + 2-hop Go call chain + live outlines
  let plan = null;
  let directorMessages = [];

  if (planFile && fs.existsSync(planFile)) {
    plan = JSON.parse(fs.readFileSync(planFile, "utf8"));
    const check = validatePlan(plan);
    if (!check.ok) throw new Error(`Provided plan invalid: ${check.error}`);
  } else {
    const forcedScopes = scopesArg
      ? scopesArg
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean)
      : [];

    const { files, diffStat, diffText } = readGitDiffBundle(base, head, srcDir);
    const codeContext = diffText ? extractGoCodeContext(diffText, srcDir) : "";
    log(`Phase 2: diff=${diffText.length} chars, 2-hop Go codeContext=${codeContext.length} chars, files=${files.length}`);

    if (forcedScopes.length > 0) {
      plan = composeStoryboard({ files, diffText, prTitle, prBody, forcedScopes });
    } else {
      const res = await directPlanWithMessages({ files, diffStat, diffText, prTitle, prBody, outlines, codeContext });
      plan = res.plan;
      directorMessages = res.messages;
      if (plan.director_error) log(`No director plan: ${plan.director_error}. Recording locate shots only.`);
    }

    fs.writeFileSync(planPath, JSON.stringify(plan, null, 2) + "\n", "utf8");
  }

  log(`Phase 2 complete: director=${plan.director}, ui_change=${plan.ui_change !== false}, scenes=${plan.scenes?.length || 0}`);

  if (plan.ui_change === false || !plan.scenes?.length) {
    cleanFrameArtifacts(outDir);
    const skippedManifest = {
      title: plan.title || prTitle,
      director: plan.director || "rule-director",
      summary: plan.summary || "",
      mismatch: plan.mismatch || "",
      unseen: plan.unseen || "",
      width: 1280,
      height: 800,
      fps: 30,
      total_frames: 0,
      video: false,
      scopes: [],
      scenes: [],
      skipped: "no visible UI change found in the diff",
    };
    fs.writeFileSync(manifestPath, JSON.stringify(skippedManifest, null, 2) + "\n", "utf8");
    return skippedManifest;
  }

  // Phase 3: Record with up to MAX_REPAIRS self-repair iterations using live failure outlines
  let recordedOK = false;
  let repairs = 0;
  const repairNotes = [];
  const hasLLM = Boolean(resolveLLMConfig()) && directorMessages.length > 0;

  while (true) {
    cleanFrameArtifacts(outDir);
    log(`Phase 3: recording storyboard (attempt ${repairs + 1}, repairs=${repairs}/${MAX_REPAIRS})...`);
    const code = runGoPreviewTest(srcDir, {
      GOTERO_PREVIEW_DIR: outDir,
      GOTERO_PREVIEW_PLAN: planPath,
      GOTERO_PREVIEW_FAIL_REPORT: failurePath,
    });

    const manifestAfter = readJSONIfExists(manifestPath);
    if (manifestAfter?.leak) {
      log("ABORT: screen-sanity leak guard triggered; all frames destroyed.");
      return manifestAfter;
    }

    if (code === 0) {
      recordedOK = true;
      break;
    }

    const failure = readJSONIfExists(failurePath);
    if (!failure || !hasLLM || repairs >= MAX_REPAIRS) {
      if (failure) {
        log(`Step failed without further repair: scene=${failure.scene_id} step=${failure.step_index + 1} err=${failure.error}`);
      }
      break;
    }

    repairs++;
    log(`Self-repair ${repairs}/${MAX_REPAIRS}: scene=${failure.scene_id} step=${failure.step_index + 1} (${failure.error})`);
    try {
      const repairedSteps = await repairSceneWithLLM({
        directorMessages,
        plan,
        failure,
      });
      const targetScene = plan.scenes[failure.scene_index];
      if (!targetScene) throw new Error(`scene index ${failure.scene_index} out of range`);
      targetScene.steps = [
        ...targetScene.steps.slice(0, failure.step_index),
        ...repairedSteps,
      ];
      fs.writeFileSync(planPath, JSON.stringify(plan, null, 2) + "\n", "utf8");
      repairNotes.push(`自动修复 #${repairs}（${failure.scene_id} 第 ${failure.step_index + 1} 步：${shortFailure(failure.error)}）`);
    } catch (err) {
      log(`Self-repair ${repairs} failed: ${err.message}`);
      repairNotes.push(`自动修复 #${repairs} 失败：${err.message}`);
      break;
    }
  }

  // Graceful fallback: partial pass so completed scenes & transparent errors still publish
  if (!recordedOK) {
    cleanFrameArtifacts(outDir);
    log("Running final partial-tolerance recording pass...");
    runGoPreviewTest(srcDir, {
      GOTERO_PREVIEW_DIR: outDir,
      GOTERO_PREVIEW_PLAN: planPath,
      GOTERO_PREVIEW_ALLOW_PARTIAL: "1",
    });
  }

  const manifest = readJSONIfExists(manifestPath);
  if (!manifest) {
    throw new Error("Recorder did not produce manifest.json");
  }
  if (manifest.leak) {
    return manifest;
  }
  if (Array.isArray(manifest.errors)) manifest.errors = manifest.errors.map(shortFailure);
  if (repairNotes.length > 0) manifest.repairs = repairNotes;
  if (plan.director_error) manifest.director_error = plan.director_error;

  // Screenshots alone say everything about a page nobody touched; a video is
  // for watching something happen.
  const hasFrames = fs.existsSync(path.join(outDir, "frame-0001.png"));
  const wantVideo = hasFrames && (Boolean(scopesArg) || manifest.interactive !== false) && !skipEncode;
  manifest.video = false;
  if (wantVideo) {
    log("Encoding preview.mp4 via ffmpeg...");
    ffmpeg([
      "-framerate",
      String(manifest.fps || 30),
      "-i",
      path.join(outDir, "frame-%04d.png"),
      "-c:v",
      "libx264",
      "-pix_fmt",
      "yuv420p",
      "-movflags",
      "+faststart",
      "-crf",
      "20",
      path.join(outDir, "preview.mp4"),
    ]);
    manifest.video = "preview.mp4";
  }
  if (!keepFrames && !skipEncode) {
    removeRawFrames(outDir);
  }

  if (!(wantVideo && writeVideoPoster(outDir, manifest))) {
    const posterRel = pickPosterStill(manifest);
    const posterSrc = posterRel ? path.join(outDir, posterRel) : "";
    if (posterSrc && fs.existsSync(posterSrc)) {
      fs.copyFileSync(posterSrc, path.join(outDir, "poster.png"));
    }
  }
  fs.writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n", "utf8");

  log(
    `Done: frames=${manifest.total_frames}, video=${Boolean(manifest.video)}, scenes=${manifest.scenes?.length || 0}, shots=${(manifest.scenes || []).reduce((n, s) => n + (s.shots?.length || 0), 0)}, errors=${manifest.errors?.length || 0}`
  );
  return manifest;
}

async function main() {
  const args = process.argv.slice(2);
  const opts = {};
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "--keep-frames") opts.keepFrames = true;
    else if (args[i] === "--skip-encode") opts.skipEncode = true;
    else if (args[i].startsWith("--") && args[i + 1]) {
      const k = args[i].slice(2);
      opts[k] = args[++i];
    }
  }

  await runRecordPipeline({
    srcDir: opts.src ? path.resolve(opts.src) : process.cwd(),
    outDir: opts.out ? path.resolve(opts.out) : path.resolve("preview-out"),
    base: opts.base || "",
    head: opts.head || "HEAD",
    scopesArg: opts.scopes || "",
    planFile: opts.plan ? path.resolve(opts.plan) : "",
    outlinesFile: opts.outlines ? path.resolve(opts.outlines) : "",
    keepFrames: Boolean(opts.keepFrames),
    skipEncode: Boolean(opts.skipEncode),
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((err) => {
    console.error("[gotero-ui-preview] fatal:", err);
    process.exit(1);
  });
}
