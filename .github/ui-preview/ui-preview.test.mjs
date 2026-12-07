import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { selectScopesFromFiles, ALL_SCOPES } from "./select-scopes.mjs";
import {
  analyzeDiffSignals,
  buildDirectorMessages,
  buildRepairMessages,
  composeStoryboard,
  extractGoCodeContext,
  resolveLLMConfig,
  validatePlan,
  validateSteps,
} from "./director.mjs";
import {
  collectGalleryShots,
  renderFailureOrSkipBlock,
  renderPendingBlock,
  renderPlayerHTML,
  renderPrBodyBlock,
  mergePrBody,
  removePreviewBlock,
  pickPosterStill,
  MARKER_START,
  MARKER_END,
} from "./publish.mjs";

test("selectScopesFromFiles maps capture / sync / reader / command accurately", () => {
  assert.deepEqual(
    selectScopesFromFiles([
      "internal/app/capture_ext_install_dialog.go",
      "internal/extbundle/bundle.go",
    ]),
    ["capture"]
  );

  assert.deepEqual(
    selectScopesFromFiles(["internal/app/webdav_sync_ui.go"]),
    ["sync"]
  );

  assert.deepEqual(
    selectScopesFromFiles(["internal/nreader/page.go", "internal/app/capture_ext_ui.go"]),
    ["reader", "capture"]
  );

  assert.deepEqual(
    selectScopesFromFiles(["docs/README.md", "internal/store/items.go"]),
    []
  );

  assert.deepEqual(
    selectScopesFromFiles(["internal/app/app.go"]),
    ALL_SCOPES
  );
});

test("director composes bilingual, datadir, and settingsPanes storyboards without i18n false short-circuit", () => {
  const docsPlan = composeStoryboard({
    files: ["docs/README.md", "internal/store/items.go"],
  });
  assert.equal(docsPlan.ui_change, false);
  assert.equal(docsPlan.scenes.length, 0);

  const i18nPlan = composeStoryboard({
    files: [
      "internal/i18n/i18n.go",
      "internal/app/i18n.go",
      "internal/app/settings_panes.go",
      "internal/app/view_main.go",
    ],
    prTitle: "feat(i18n): add in-app language settings",
  });
  assert.ok(i18nPlan.scopes.includes("i18n"));
  assert.ok(i18nPlan.scenes.some((s) => s.id === "settings-language-switch-en"));
  assert.ok(i18nPlan.scenes.some((s) => s.id === "library-en-light"));
  assert.equal(validatePlan(i18nPlan).ok, true);
  assert.match(pickPosterStill(i18nPlan), /library-en-light\.png$/);

  const sig = analyzeDiffSignals({ files: ["internal/app/webdav_sync_ui.go"] });
  assert.equal(sig.sync, true);
  assert.equal(sig.i18n, false);
  const syncPlan = composeStoryboard({ files: ["internal/app/webdav_sync_ui.go"] });
  assert.deepEqual(syncPlan.scopes, ["sync"]);
  assert.equal(validatePlan(syncPlan).ok, true);

  // Feature PR that also adds English keys to locales/en-US.json must preview the feature, not i18n!
  const datadirPlan = composeStoryboard({
    files: [
      "internal/datadir/migrate.go",
      "internal/app/settings_datadir.go",
      "internal/app/settings_panes.go",
      "internal/app/migrate_view.go",
      "internal/i18n/locales/en-US.json",
    ],
    prTitle: "feat(datadir): storage location selection",
  });
  assert.deepEqual(datadirPlan.scopes, ["datadir"]);
  assert.ok(datadirPlan.scenes.some((s) => s.id === "settings-storage-empty-migrate"));
  assert.ok(datadirPlan.scenes.some((s) => s.id === "settings-storage-root-and-guards"));
  assert.ok(datadirPlan.scenes.some((s) => s.id === "migrate-zotero-local-target"));
  assert.ok(datadirPlan.scenes.some((s) => s.id === "migrate-zotero-target-confirm"));
  assert.ok(datadirPlan.scenes.some((s) => s.id === "migrate-zotero-online-target"));
  assert.equal(validatePlan(datadirPlan).ok, true);

  // Settings pane PR + locales/en-US.json must consume settingsPanes and NOT short-circuit to i18n!
  const panePlan = composeStoryboard({
    files: [
      "internal/app/settings_mcp.go",
      "internal/app/tags_settings.go",
      "internal/i18n/locales/en-US.json",
    ],
    prTitle: "feat(settings): improve MCP & tags settings cards",
  });
  assert.ok(!panePlan.scopes.includes("i18n"), "locales/*.json must not short-circuit settingsPanes PR");
  assert.ok(panePlan.scenes.some((s) => s.id === "settings-pane-advanced"));
  assert.ok(panePlan.scenes.some((s) => s.id === "settings-pane-tags"));
  assert.ok(panePlan.scenes[0].steps.some((st) => st.op === "shot"));
  assert.equal(validatePlan(panePlan).ok, true);
});

test("extractGoCodeContext finds 2-hop Go callers around diff in internal/app", () => {
  const tmpRepo = fs.mkdtempSync(path.join(os.tmpdir(), "gotero-ctx-test-"));
  try {
    const appDir = path.join(tmpRepo, "internal", "app");
    fs.mkdirSync(appDir, { recursive: true });
    fs.writeFileSync(
      path.join(appDir, "leaf.go"),
      [
        "package app",
        "",
        "func displayDataDirPath(dir, home string) string {",
        "  return dir",
        "}",
        "",
        "func renderStorageRow() {",
        "  _ = displayDataDirPath(\"~/Gotero\", \"/home/u\")",
        "}",
      ].join("\n"),
      "utf8"
    );
    fs.writeFileSync(
      path.join(appDir, "caller.go"),
      [
        "package app",
        "",
        "func settingsGeneralPane() {",
        "  renderStorageRow()",
        "}",
      ].join("\n"),
      "utf8"
    );

    const fakeDiff = [
      "diff --git a/internal/app/leaf.go b/internal/app/leaf.go",
      "@@ -3,3 +3,3 @@ func displayDataDirPath(dir, home string) string {",
      "+func displayDataDirPath(dir, home string) string {",
      "+  return dir",
    ].join("\n");
    const ctx = extractGoCodeContext(fakeDiff, tmpRepo);
    assert.ok(ctx.includes("displayDataDirPath"), "should include symbol definition");
    assert.ok(ctx.includes("renderStorageRow"), "should include 1-hop caller");
    assert.ok(ctx.includes("settingsGeneralPane"), "should include 2-hop caller");
    assert.ok(ctx.includes("--- internal/app/caller.go:"), "should annotate file and line number");
  } finally {
    fs.rmSync(tmpRepo, { recursive: true, force: true });
  }
});

test("resolveLLMConfig, buildDirectorMessages & buildRepairMessages", () => {
  assert.equal(resolveLLMConfig({}), null);
  const ds = resolveLLMConfig({ DEEPSEEK_API_KEY: "ds-key-test" });
  assert.equal(ds.baseUrl, "https://api.deepseek.com/v1");
  assert.equal(ds.model, "deepseek-chat");

  const custom = resolveLLMConfig({
    UI_PREVIEW_LLM_API_KEY: "custom-key",
    UI_PREVIEW_LLM_BASE_URL: "https://api.deepseek.com/v1/",
    UI_PREVIEW_LLM_MODEL: "deepseek-reasoner",
  });
  assert.equal(custom.baseUrl, "https://api.deepseek.com/v1");
  assert.equal(custom.model, "deepseek-reasoner");

  const dirMsgs = buildDirectorMessages({
    files: ["internal/app/settings_datadir.go"],
    diffText: "+ui.Text(c, \"存储位置\")",
    prTitle: "feat: storage",
    prBody: "Adds storage picker",
    outlines: { views: { "settings:general": { outline_text: 'button "更改…"' } } },
    codeContext: "--- internal/app/settings_datadir.go:1\nfunc pickDataDirPath() {}",
  });
  assert.equal(dirMsgs.length, 2);
  assert.match(dirMsgs[0].content, /Trust ONLY the PR diff/);
  assert.match(dirMsgs[1].content, /Live Accessibility Outlines/);
  assert.match(dirMsgs[1].content, /2-Hop Go UI Call Chain/);

  const repMsgs = buildRepairMessages({
    directorMessages: dirMsgs,
    plan: { scenes: [{ id: "s1", steps: [{ op: "click", target: "不存在" }] }] },
    failure: {
      scene_id: "s1",
      step_index: 0,
      step: { op: "click", target: "不存在" },
      error: 'click target "不存在" not found',
      live_outline: { outline_text: 'button "更改…"', texts: ["存储位置", "更改…"] },
    },
  });
  assert.equal(repMsgs.length, 4);
  assert.match(repMsgs[3].content, /button "更改…"/);
});

test("validatePlan & validateSteps accept new ops and ui_change:false while rejecting invalid ones", () => {
  assert.equal(validatePlan({ scenes: [] }).ok, false);
  assert.equal(validatePlan({ ui_change: false, scenes: [] }).ok, true);
  assert.equal(
    validatePlan({
      scenes: [{ id: "x", name: "X", view: "invalid", steps: [] }],
    }).ok,
    false
  );
  assert.equal(
    validatePlan({
      scenes: [{ id: "x", name: "X", view: "main", steps: [{ op: "shell_exec" }] }],
    }).ok,
    false
  );
  assert.equal(
    validateSteps([
      { op: "hover", target: "更改…" },
      { op: "scroll", dy: 200 },
      { op: "press", key: "Escape" },
      { op: "wait", ms: 400 },
      { op: "settle" },
      { op: "shot", name: "clean-shot", caption: "干净截图" },
      { op: "set_pane", pane: "bilingual" },
    ]).ok,
    true
  );
});

test("renderPlayerHTML, renderPrBodyBlock (summary/mismatch/unseen/shots/errors) & mergePrBody", () => {
  const manifest = {
    width: 1280,
    height: 800,
    fps: 30,
    total_frames: 240,
    director: "llm-director (deepseek-chat)",
    summary: "在设置常规页新增存储位置选择与迁移确认弹窗。",
    mismatch: "PR 描述称新增快捷键，但 diff 中未改动快捷键逻辑。",
    unseen: "真实 OS 原生文件夹选择弹窗在无头沙盒中通过预设目录模拟。",
    scopes: ["datadir"],
    errors: ["scene storage (step 4 click): optional retry"],
    scenes: [
      {
        id: "capture-install-wizard",
        scope: "capture",
        name: "浏览器扩展安装向导",
        description: "三步离线安装与实时 4 位确认码配对",
        start_frame: 31,
        end_frame: 240,
        still: "stills/08-capture-install-wizard.png",
        shots: [
          {
            file: "stills/01-before.png",
            name: "before",
            caption: "点击前状态",
            frame: 40,
            width: 1280,
            height: 800,
          },
          {
            file: "stills/02-after.png",
            name: "after",
            caption: "弹窗落地后干净截图",
            frame: 180,
            width: 1280,
            height: 800,
          },
        ],
      },
    ],
  };

  assert.equal(pickPosterStill(manifest), "stills/02-after.png");
  assert.equal(collectGalleryShots(manifest).length, 2);

  const html = renderPlayerHTML({
    manifest,
    prNumber: "27",
    shortSha: "abc1234",
    repo: "Gabyran/gotero",
    prUrl: "https://github.com/Gabyran/gotero/pull/27",
    videoBytes: 256000,
  });
  assert.match(html, /PR #27/);
  assert.match(html, /data-seek="1\.00"/);
  assert.match(html, /浏览器扩展安装向导/);
  assert.match(html, /描述与代码不符/);
  assert.match(html, /沙盒里看不到/);
  assert.match(html, /stills\/02-after\.png/);

  const block1 = renderPrBodyBlock({
    manifest,
    shortSha: "abc1234",
    pagesBaseUrl: "https://gabyran.github.io/gotero/pr-27/abc1234",
    videoBytes: 256000,
    runUrl: "https://github.com/Gabyran/gotero/actions/runs/1",
  });
  assert.match(block1, /\*\*改动\*\*（按代码）/);
  assert.match(block1, /\[!WARNING\]/);
  assert.match(block1, /\[!NOTE\]/);
  assert.match(block1, /⚠️ 有 1 步没能照计划执行/);
  assert.match(block1, /https:\/\/gabyran\.github\.io\/gotero\/pr-27\/abc1234\/poster\.png/);
  assert.match(block1, /llm-director \(deepseek-chat\)/);
  assert.match(block1, new RegExp(MARKER_START));
  assert.match(block1, new RegExp(MARKER_END));

  const pending = renderPendingBlock({ shortSha: "abc1234", runUrl: "https://example.com/run/1" });
  assert.match(pending, /⏳ 正在导出实时控件树并录制/);

  const leakBlock = renderFailureOrSkipBlock({
    manifest: { leak: true, errors: ["detected secret"] },
    shortSha: "abc1234",
  });
  assert.match(leakBlock, /检测到敏感信息或临时路径，已全部丢弃/);

  const authorBody = "## 改动说明\n\n新增浏览器扩展安装向导。";
  const merged1 = mergePrBody(authorBody, block1);
  assert.match(merged1, /^## 改动说明/);
  assert.ok(merged1.includes("abc1234"));

  const block2 = renderPrBodyBlock({
    manifest,
    shortSha: "def5678",
    pagesBaseUrl: "https://gabyran.github.io/gotero/pr-27/def5678",
    videoBytes: 260000,
    runUrl: "https://github.com/Gabyran/gotero/actions/runs/2",
  });
  const merged2 = mergePrBody(merged1, block2);
  assert.ok(!merged2.includes("abc1234"));
  assert.ok(merged2.includes("def5678"));
  assert.equal(merged2.split(MARKER_START).length - 1, 1);

  assert.equal(removePreviewBlock(merged2), authorBody);
});
