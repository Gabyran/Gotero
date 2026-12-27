package xpi

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func z11WriteManifestXPI(t *testing.T, path string, mf map[string]any, bootstrap string) {
	t.Helper()
	raw, err := json.Marshal(mf)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create xpi: %v", err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range []struct{ name, body string }{
		{"manifest.json", string(raw)},
		{"bootstrap.js", bootstrap},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", entry.name, err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatalf("zip write %s: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

func TestZ11ManifestStrictMaxVersionAndVersionReporting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "z11.xpi")
	z11WriteManifestXPI(t, src, map[string]any{
		"name":    "Z11 Plugin",
		"version": "1.2.0",
		"applications": map[string]any{
			"zotero": map[string]any{
				"id":                 "z11-plugin@example.com",
				"version":            "1.2.0",
				"strict_min_version": "11.0",
				"strict_max_version": "11.*",
			},
		},
	}, `function startup() {}`)

	m := newTestManager(t, t.TempDir())
	info, err := m.Install(context.Background(), src)
	if err != nil {
		t.Fatalf("install z11 manifest: %v", err)
	}
	if info.State != stateRunning || info.StrictMaxVersion != "11.*" {
		t.Fatalf("info = %+v, want state=running and StrictMaxVersion=11.*", info)
	}
	p, ok := m.Plugin("z11-plugin@example.com")
	if !ok {
		t.Fatal("plugin not running")
	}

	got := evalPromiseJSON(t, p, `(async function () {
		var mod = ChromeUtils.import("resource://gre/modules/AddonManager.jsm");
		var addon = await mod.AddonManager.getAddonByID("z11-plugin@example.com");
		return {
			version: Zotero.version,
			platformMajorVersion: Zotero.platformMajorVersion,
			cmpMax: Services.vc.compare(Zotero.version, "11.*"),
			cmpOld: Services.vc.compare(Zotero.version, "10.0"),
			isCompatible: Boolean(addon && addon.isCompatible),
		};
	})()`)
	var out struct {
		Version              string `json:"version"`
		PlatformMajorVersion int    `json:"platformMajorVersion"`
		CmpMax               int    `json:"cmpMax"`
		CmpOld               int    `json:"cmpOld"`
		IsCompatible         bool   `json:"isCompatible"`
	}
	if err := json.Unmarshal([]byte(got), &out); err != nil {
		t.Fatalf("decode %s: %v", got, err)
	}
	if !strings.HasPrefix(out.Version, "11.") {
		t.Fatalf("Zotero.version = %q, want 11.*", out.Version)
	}
	if out.PlatformMajorVersion < 140 {
		t.Fatalf("Zotero.platformMajorVersion = %d, want >= 140", out.PlatformMajorVersion)
	}
	if out.CmpMax > 0 || out.CmpOld <= 0 {
		t.Fatalf("Services.vc.compare unexpected: cmpMax=%d cmpOld=%d", out.CmpMax, out.CmpOld)
	}
	if !out.IsCompatible {
		t.Fatalf("addon.isCompatible = false, want true")
	}

	if !IsVersionCompatible("11.0", "11.*", "11.0") {
		t.Fatalf("IsVersionCompatible(11.0, 11.*, 11.0) = false, want true")
	}
	if IsVersionCompatible("7.0", "10.*", "11.0") {
		t.Fatalf("IsVersionCompatible(7.0, 10.*, 11.0) = true, want false")
	}
	if IsVersionCompatible("", "10.*", "11.0") {
		t.Fatalf("IsVersionCompatible('', 10.*, 11.0) = true, want false")
	}

	oldSrc := filepath.Join(dir, "z10.xpi")
	z11WriteManifestXPI(t, oldSrc, map[string]any{
		"name":    "Z10 Plugin",
		"version": "1.0.0",
		"applications": map[string]any{
			"zotero": map[string]any{
				"id":                 "z10-plugin@example.com",
				"version":            "1.0.0",
				"strict_min_version": "7.0",
				"strict_max_version": "10.*",
			},
		},
	}, `function startup() {}`)
	oldInfo, err := m.Install(context.Background(), oldSrc)
	if err != nil {
		t.Fatalf("install z10 manifest: %v", err)
	}
	if oldInfo.StrictMaxVersion != "10.*" || oldInfo.IsCompatible {
		t.Fatalf("oldInfo = %+v, want StrictMaxVersion=10.* and IsCompatible=false", oldInfo)
	}
	oldP, ok := m.Plugin("z10-plugin@example.com")
	if !ok {
		t.Fatal("z10 plugin not running")
	}
	oldCompat := evalPromiseJSON(t, oldP, `(async function () {
		var mod = ChromeUtils.import("resource://gre/modules/AddonManager.jsm");
		var addon = await mod.AddonManager.getAddonByID("z10-plugin@example.com");
		return { isCompatible: Boolean(addon && addon.isCompatible) };
	})()`)
	if oldCompat != `{"isCompatible":false}` {
		t.Fatalf("z10 addon.isCompatible = %s, want false", oldCompat)
	}
}

func TestZ11LibraryViewLifecycleOrderAndArgs(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "hooks.xpi")
	bootstrap := `
		var hookEvents = [];
		function startup() {}
		function onMainWindowLoad(arg) {
			hookEvents.push("onMainWindowLoad:" + (arg.window === Zotero.getMainWindow()));
		}
		function onLibraryViewLoad(arg) {
			hookEvents.push("onLibraryViewLoad:" + (arg.window === Zotero.getMainWindow()) + ":" + (arg.libraryView === ZoteroPane.libraryView));
		}
		function onLibraryViewUnload(arg) {
			hookEvents.push("onLibraryViewUnload:" + (arg.window === Zotero.getMainWindow()) + ":" + (arg.libraryView === ZoteroPane.libraryView));
		}
		function onMainWindowUnload(arg) {
			hookEvents.push("onMainWindowUnload:" + (arg.window === Zotero.getMainWindow()));
		}
	`
	writeXPI(t, src, "z11-hooks@test", "Z11 Hooks", bootstrap)
	p, err := Open(src, newMemLibrary(), filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup: %v", err)
	}
	if err := p.Quit(ctx); err != nil {
		t.Fatalf("quit: %v", err)
	}

	got := evalJSON(t, p, `hookEvents`)
	want := `["onMainWindowLoad:true","onLibraryViewLoad:true:true","onLibraryViewUnload:true:true","onMainWindowUnload:true"]`
	if got != want {
		t.Fatalf("lifecycle hooks = %s\nwant %s", got, want)
	}
}

func TestZ11PaneLibraryViewAndWindowGetters(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var custom = document.createElement("box");
		custom.setAttribute("id", "z11-custom-widget");
		document.body.appendChild(custom);

		var wins = Zotero.getMainWindows();
		var panes = Zotero.getZoteroPanes();
		var lv = ZoteroPane.libraryView;
		var lvs = ZoteroPane.libraryViews;
		var treeEl = lv.getElement("zotero-items-tree");
		var customEl = lv.getElement("z11-custom-widget");

		return {
			winCount: wins.length,
			winIsMain: wins[0] === Zotero.getMainWindow(),
			paneCount: panes.length,
			paneIsActive: panes[0] === ZoteroPane,
			hasLV: Boolean(lv),
			lvsCount: Array.isArray(lvs) ? lvs.length : -1,
			lvsIncludesLV: Array.isArray(lvs) && lvs[0] === lv,
			treeID: treeEl ? treeEl.id : "",
			customSame: customEl === custom,
		};
	})()`)
	want := `{"winCount":1,"winIsMain":true,"paneCount":1,"paneIsActive":true,"hasLV":true,"lvsCount":1,"lvsIncludesLV":true,"treeID":"zotero-items-tree","customSame":true}`
	if got != want {
		t.Fatalf("libraryView / getters = %s\nwant %s", got, want)
	}
}

func TestZ11TabsPinnedAndLibraryHelpers(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var initialSelectedIsLib = Zotero_Tabs.selectedIsLibrary;
		var zoteroPaneIsLib = Zotero_Tabs.isLibraryTab("zotero-pane");

		Zotero_Tabs.add({ id: "reader-unpinned", type: "reader", title: "Reader 1", select: true });
		var afterReaderSelectedIsLib = Zotero_Tabs.selectedIsLibrary;
		var readerIsLib = Zotero_Tabs.isLibraryTab("reader-unpinned");

		Zotero_Tabs.add({ id: "pinned-lib", type: "library", title: "Pinned Lib", pinned: true, select: false });
		var orderAfterPinnedAdd = Zotero_Tabs._tabs.map(function (t) { return t.id; });

		Zotero_Tabs.setPinned("reader-unpinned", true);
		var orderAfterSetPinned = Zotero_Tabs._tabs.map(function (t) { return t.id; });

		Zotero_Tabs.setPinned("pinned-lib", false);
		var orderAfterUnpin = Zotero_Tabs._tabs.map(function (t) { return t.id; });

		return {
			initialSelectedIsLib: initialSelectedIsLib,
			zoteroPaneIsLib: zoteroPaneIsLib,
			afterReaderSelectedIsLib: afterReaderSelectedIsLib,
			readerIsLib: readerIsLib,
			orderAfterPinnedAdd: orderAfterPinnedAdd,
			orderAfterSetPinned: orderAfterSetPinned,
			orderAfterUnpin: orderAfterUnpin,
		};
	})()`)
	want := `{"initialSelectedIsLib":true,"zoteroPaneIsLib":true,"afterReaderSelectedIsLib":false,"readerIsLib":false,"orderAfterPinnedAdd":["pinned-lib","zotero-pane","reader-unpinned"],"orderAfterSetPinned":["pinned-lib","reader-unpinned","zotero-pane"],"orderAfterUnpin":["reader-unpinned","pinned-lib","zotero-pane"]}`
	if got != want {
		t.Fatalf("Zotero_Tabs = %s\nwant %s", got, want)
	}
}

func TestZ11PrefsForWindowIsolationAndObserve(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var win1 = Zotero.getMainWindow();
		var win2 = { name: "secondary-window" };

		Zotero.Prefs.set("z11.shared", "global-default");
		var fallback1 = Zotero.Prefs.getForWindow(win1, "z11.shared");
		var fallback2 = Zotero.Prefs.getForWindow(win2, "z11.shared");

		var seen1 = [];
		var seen2 = [];
		Zotero.Prefs.observeForWindow(win1, "z11.layout", function (v) { seen1.push(v); });
		Zotero.Prefs.observeForWindow(win2, "z11.layout", function (v) { seen2.push(v); });

		Zotero.Prefs.setForWindow(win1, "z11.layout", "compact");
		Zotero.Prefs.setForWindow(win2, "z11.layout", "expanded");
		Zotero.Prefs.setForWindow(win1, "z11.layout", "stacked");

		return {
			fallback1: fallback1,
			fallback2: fallback2,
			val1: Zotero.Prefs.getForWindow(win1, "z11.layout"),
			val2: Zotero.Prefs.getForWindow(win2, "z11.layout"),
			seen1: seen1,
			seen2: seen2,
		};
	})()`)
	want := `{"fallback1":"global-default","fallback2":"global-default","val1":"stacked","val2":"expanded","seen1":["compact","stacked"],"seen2":["expanded"]}`
	if got != want {
		t.Fatalf("Prefs.forWindow = %s\nwant %s", got, want)
	}
}
