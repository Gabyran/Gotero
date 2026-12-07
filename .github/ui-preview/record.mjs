#!/usr/bin/env node
// Magpie-for-Gotero Two-Phase Recorder & Self-Repair Orchestrator.
//
// Phase 1: Runs mygo/ui.Tester (GOTERO_PREVIEW_DUMP_OUTLINES=1) to dump live
//          accessibility trees (AccessAll + Texts) for all views & 19 settings panes.
// Phase 2: Feeds full PR diff + 2-hop Go UI call chain + outlines.json into
//          director.mjs (LLM when configured, rule-director fallback otherwise).
// Phase 3: Executes plan.json via headless mygo/ui.Tester; on step failure,
//          feeds the live failure accessibility outline back to the LLM for
//          self-repair (up to 3 attempts), then encodes preview.mp4 + poster.png.

import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { pathToFileURL } from "node:url";
import {
  buildDirectorMessages,
  composeStoryboard,
  extractGoCodeContext,
  readGitDiffBundle,
  repairSceneWithLLM,
  resolveLLMConfig,
  tryLLMDirector,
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

function collectSecretsEnv(env = process.env) {
  const list = [];
  for (const k of ["UI_PREVIEW_LLM_API_KEY", "DEEPSEEK_API_KEY", "OPENAI_API_KEY", "GITHUB_TOKEN"]) {
    const v = String(env[k] || "").trim();
    if (v.length >= 8) list.push(v);
  }
  if (env.GOTERO_PREVIEW_SECRETS) {
    for (const line of String(env.GOTERO_PREVIEW_SECRETS).split(/\r?\n/)) {
      const v = line.trim();
      if (v.length >= 8) list.push(v);
    }
  }
  return [...new Set(list)].join("\n");
}

function runGoPreviewTest(srcDir, extraEnv) {
  const res = spawnSync(
    "go",
    ["test", "-count=1", "-v", "./internal/app", "-run", "^TestUIPreviewRecording$"],
    {
      cwd: srcDir,
      env: { ...process.env, ...extraEnv },
      stdio: "inherit",
    }
  );
  return res.status ?? 1;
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
  const secretsPayload = collectSecretsEnv();

  // Phase 1: Dump live mygo/ui.Tester outlines across all main views & 19 settings panes
  if (!outlinesFile || !fs.existsSync(outlinesPath)) {
    log("Phase 1: dumping live mygo/ui.Tester accessibility outlines...");
    const dumpCode = runGoPreviewTest(srcDir, {
      GOTERO_PREVIEW_DIR: outDir,
      GOTERO_PREVIEW_DUMP_OUTLINES: "1",
      GOTERO_PREVIEW_OUTLINES_OUT: outlinesPath,
      GOTERO_PREVIEW_SECRETS: secretsPayload,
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

    const fallbackPlan = composeStoryboard({ files, diffText, prTitle, prBody, forcedScopes });
    plan = fallbackPlan;

    if (fallbackPlan.scenes.length > 0 && forcedScopes.length === 0) {
      directorMessages = buildDirectorMessages({
        files,
        diffStat,
        diffText,
        prTitle,
        prBody,
        outlines,
        codeContext,
        fallbackPlan,
      });
      const llmRes = await tryLLMDirector({
        files,
        diffStat,
        diffText,
        prTitle,
        prBody,
        outlines,
        codeContext,
        fallbackPlan,
      });
      if (llmRes?.plan) {
        plan = llmRes.plan;
        directorMessages = llmRes.messages;
      }
    }

    fs.writeFileSync(planPath, JSON.stringify(plan, null, 2) + "\n", "utf8");
  }

  log(`Phase 2 complete: director=${plan.director}, ui_change=${plan.ui_change !== false}, scenes=${plan.scenes?.length || 0}`);

  if (plan.ui_change === false || !plan.scenes?.length) {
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
  const hasLLM = Boolean(resolveLLMConfig());

  while (true) {
    cleanFrameArtifacts(outDir);
    log(`Phase 3: recording storyboard (attempt ${repairs + 1}, repairs=${repairs}/${MAX_REPAIRS})...`);
    const code = runGoPreviewTest(srcDir, {
      GOTERO_PREVIEW_DIR: outDir,
      GOTERO_PREVIEW_PLAN: planPath,
      GOTERO_PREVIEW_FAIL_REPORT: failurePath,
      GOTERO_PREVIEW_SECRETS: secretsPayload,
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
      repairNotes.push(`自动修复 #${repairs}（${failure.scene_id} 第 ${failure.step_index + 1} 步：${failure.error}）`);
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
      GOTERO_PREVIEW_SECRETS: secretsPayload,
    });
  }

  const manifest = readJSONIfExists(manifestPath);
  if (!manifest) {
    throw new Error("Recorder did not produce manifest.json");
  }
  if (manifest.leak) {
    return manifest;
  }
  if (repairNotes.length > 0) {
    manifest.repairs = repairNotes;
    fs.writeFileSync(manifestPath, JSON.stringify(manifest, null, 2) + "\n", "utf8");
  }

  const hasFrames = fs.existsSync(path.join(outDir, "frame-0001.png"));
  if (!skipEncode && hasFrames) {
    log("Encoding preview.mp4 via ffmpeg...");
    execFileSync(
      "ffmpeg",
      [
        "-y",
        "-loglevel",
        "error",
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
      ],
      { stdio: "inherit" }
    );
    if (!keepFrames) {
      removeRawFrames(outDir);
    }
  }

  const posterRel = pickPosterStill(manifest);
  if (posterRel) {
    const posterSrc = path.join(outDir, posterRel);
    if (fs.existsSync(posterSrc)) {
      fs.copyFileSync(posterSrc, path.join(outDir, "poster.png"));
    }
  }

  log(
    `Done: frames=${manifest.total_frames}, scenes=${manifest.scenes?.length || 0}, shots=${(manifest.scenes || []).reduce((n, s) => n + (s.shots?.length || 0), 0)}, errors=${manifest.errors?.length || 0}`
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
