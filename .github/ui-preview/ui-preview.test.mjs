import test from "node:test";
import assert from "node:assert/strict";
import { selectScopesFromFiles, ALL_SCOPES } from "./select-scopes.mjs";
import {
  analyzeDiffSignals,
  composeStoryboard,
  validatePlan,
} from "./director.mjs";
import {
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

test("director composes bilingual & English storyboard for i18n PRs and skips docs-only PRs", () => {
  const docsPlan = composeStoryboard({
    files: ["docs/README.md", "internal/store/items.go"],
  });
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

  // Poster prefers English hero still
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
});

test("validatePlan rejects invalid views or ops", () => {
  assert.equal(validatePlan({ scenes: [] }).ok, false);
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
});

test("renderPlayerHTML & mergePrBody preserve author text and update idempotently", () => {
  const manifest = {
    width: 1280,
    height: 800,
    fps: 30,
    total_frames: 240,
    director: "diff-director",
    scopes: ["capture"],
    scenes: [
      {
        id: "capture-install-wizard",
        scope: "capture",
        name: "浏览器扩展安装向导",
        description: "三步离线安装与实时 4 位确认码配对",
        start_frame: 31,
        end_frame: 240,
        still: "stills/08-capture-install-wizard.png",
      },
    ],
  };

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

  const block1 = renderPrBodyBlock({
    manifest,
    shortSha: "abc1234",
    pagesBaseUrl: "https://gabyran.github.io/gotero/pr-27/abc1234",
    videoBytes: 256000,
    runUrl: "https://github.com/Gabyran/gotero/actions/runs/1",
  });
  assert.match(block1, /https:\/\/gabyran\.github\.io\/gotero\/pr-27\/abc1234\/poster\.png/);
  assert.match(block1, /diff-director/);
  assert.match(block1, new RegExp(MARKER_START));
  assert.match(block1, new RegExp(MARKER_END));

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
