package xpi

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const workerTestWait = 5 * time.Second

func workerPlugin(t *testing.T, files map[string]string) *Plugin {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "w.xpi")
	writeXPIFiles(t, path, "worker@test", "Worker", `function install(){} function startup(d){ globalThis.__root = d.rootURI; } function shutdown(){} function uninstall(){}`, files)
	p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := context.WithTimeout(context.Background(), workerTestWait)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	return p
}

func workerCall(script string) string {
	return `new Promise(function (resolve, reject) {
		var w = new Worker(globalThis.__root + "` + script + `");
		w.onmessage = function (e) { w.terminate(); resolve(e.data.reply); };
		w.onerror = function (e) { e.preventDefault(); reject(new Error(e.message)); };
		w.postMessage({ n: 41 });
	})`
}

func TestWorkerRoundTrip(t *testing.T) {
	p := workerPlugin(t, map[string]string{
		"w.js": `self.onmessage = async function (e) { self.postMessage({ reply: e.data.n + 1 }); };`,
	})
	dbExpect(t, p, workerCall("w.js"), "42")
}

func TestWorkerImportScriptsAndListener(t *testing.T) {
	p := workerPlugin(t, map[string]string{
		"lib.js": `self.plus = function (n) { return n + 1; };`,
		"w.js": `importScripts(location.href.replace("w.js", "lib.js"));
			addEventListener("message", function (e) { postMessage({ reply: self.plus(e.data.n) }); });`,
	})
	dbExpect(t, p, workerCall("w.js"), "42")
}

func TestWorkerLoadFailureReportsError(t *testing.T) {
	p := workerPlugin(t, map[string]string{"w.js": `importScripts("resource://zotero/nope.js");`})
	r := dbTry(t, p, workerCall("w.js"))
	if r.ok || r.err == "" {
		t.Fatalf("应走 onerror，得到 ok=%v err=%q", r.ok, r.err)
	}
}

func TestWorkerAsyncHandlerRejectionReportsError(t *testing.T) {
	p := workerPlugin(t, map[string]string{"w.js": `self.onmessage = async function () { throw new Error("boom"); };`})
	r := dbTry(t, p, workerCall("w.js"))
	if r.ok || !strings.Contains(r.err, "boom") {
		t.Fatalf("ok=%v err=%q", r.ok, r.err)
	}
}

func TestRegisterChromeMapsURLsToArchive(t *testing.T) {
	src := `function install(){} function startup(d){
		Components.classes["@mozilla.org/addons/addon-manager-startup;1"].getService(Components.interfaces.amIAddonManagerStartup)
			.registerChrome(Services.io.newURI(d.rootURI + "manifest.json"), [["content", "demo", d.rootURI + "chrome/content/"]]);
	} function shutdown(){} function uninstall(){}`
	dir := t.TempDir()
	path := filepath.Join(dir, "c.xpi")
	writeXPIFiles(t, path, "chrome@test", "Chrome", src, map[string]string{
		"chrome/content/scripts/w.js": `self.onmessage = function (e) { postMessage({ reply: e.data.n + 1 }); };`,
	})
	p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := context.WithTimeout(context.Background(), workerTestWait)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	dbExpect(t, p, `new Promise(function (resolve, reject) {
		var w = new Worker("chrome://demo/content/scripts/w.js");
		w.onmessage = function (e) { resolve(e.data.reply); };
		w.onerror = function (e) { reject(new Error(e.message)); };
		w.postMessage({ n: 41 });
	})`, "42")
}
