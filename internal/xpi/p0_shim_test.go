package xpi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/reader"
)

func TestShimFileReader(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalPromiseJSON(t, p, `(function () {
		function read(method, blob) {
			return new Promise(function (resolve, reject) {
				var r = new FileReader();
				var events = [];
				r.addEventListener("loadend", function () { events.push("loadend"); });
				r.onload = function (e) {
					events.push("load");
					setTimeout(function () { resolve({result: e.target.result, state: r.readyState, events: events}); }, 0);
				};
				r.onerror = function () { reject(r.error); };
				r[method](blob);
			});
		}
		var blob = new Blob(["%PDF-1.4 你好"], {type: "application/pdf"});
		return Promise.all([
			read("readAsDataURL", blob),
			read("readAsText", blob),
			read("readAsArrayBuffer", blob),
		]).then(function (rs) {
			var b64 = rs[0].result.split(",")[1];
			return {
				prefix: rs[0].result.slice(0, 28),
				roundTrip: new TextDecoder().decode(Uint8Array.from(atob(b64), function (c) { return c.charCodeAt(0); })),
				text: rs[1].result,
				bytes: rs[2].result.byteLength,
				state: rs[0].state,
				events: rs[0].events.join(","),
			};
		});
	})()`)
	want := `{"prefix":"data:application/pdf;base64,","roundTrip":"%PDF-1.4 你好","text":"%PDF-1.4 你好","bytes":15,"state":2,"events":"load,loadend"}`
	if got != want {
		t.Fatalf("FileReader = %s\nwant %s", got, want)
	}
}

func TestShimXULElementBase(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		class Base extends XULElementBase {
			init() { this.ran = true; }
		}
		class Pane extends Base {}
		customElements.define("demo-pane", Pane);
		var el = new Pane();
		el.connectedCallback();
		var frag = MozXULElement.parseXULToFragment('<vbox id="a"><label value="x"/></vbox>');
		return {
			defined: customElements.get("demo-pane") === Pane,
			inherits: el instanceof MozXULElement && el instanceof XULElement,
			init: !!el.ran && el.initialized,
			viaWindow: window.XULElementBase === XULElementBase && typeof window.MozXULElement.insertFTLIfNeeded,
			frag: frag.childNodes.length + ":" + frag.firstChild.id,
		};
	})()`)
	want := `{"defined":true,"inherits":true,"init":true,"viaWindow":"function","frag":"1:a"}`
	if got != want {
		t.Fatalf("XULElementBase = %s\nwant %s", got, want)
	}
}

func TestShimFileIsSpecial(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.md")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := startLoopPlugin(t)
	got := evalJSON(t, p, fmt.Sprintf(`(function () {
		function f(path) { var x = Cc["@mozilla.org/file/local;1"].createInstance(Ci.nsIFile); x.initWithPath(path); return x; }
		return [f(%q).isSpecial(), f(%q).isSpecial(), f(%q).isSpecial()];
	})()`, file, dir, filepath.Join(dir, "none")))
	if got != `[false,false,false]` {
		t.Fatalf("isSpecial = %s", got)
	}
}

func TestShimRegisterWindowActorRecorded(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalString(t, p, `(function () {
		ChromeUtils.unregisterWindowActor("Demo");
		ChromeUtils.registerWindowActor("Demo", {child: {esModuleURI: "x.mjs"}});
		return "ok";
	})()`)
	if got != "ok" {
		t.Fatalf("registerWindowActor = %s", got)
	}
	found := false
	for _, m := range p.Missing() {
		if strings.Contains(m, "registerWindowActor(Demo)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("registerWindowActor not recorded as missing: %v", p.Missing())
	}
}

func TestMainWindowLoadOncePerStyle(t *testing.T) {
	cases := []struct {
		name, bootstrap, want string
	}{
		{"hook-only", `function startup(){}
			function onMainWindowLoad(){ Zotero.debug("load"); }
			function onMainWindowUnload(){ Zotero.debug("unload"); }
			function shutdown(d, r){ Zotero.debug("shutdown:" + r); }`, "load,unload,shutdown:2"},
		{"template", `async function startup(){
				await Zotero.uiReadyPromise;
				Zotero.getMainWindows().forEach(function(){ Zotero.debug("load"); });
			}
			function onMainWindowLoad(){ Zotero.debug("load"); }
			function shutdown(d, r){ Zotero.debug("shutdown:" + r); }`, "load,shutdown:2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "p.xpi")
			writeXPI(t, path, c.name+"@test", c.name, c.bootstrap)
			p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs.json"))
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
			var got []string
			for _, l := range p.Logs() {
				got = append(got, strings.TrimPrefix(l, "debug: "))
			}
			if strings.Join(got, ",") != c.want {
				t.Fatalf("hooks = %v, want %s", got, c.want)
			}
		})
	}
}

func TestReaderOpenCloseNotifiesTabsAndFile(t *testing.T) {
	st := openTestStore(t)
	parent := addItem(t, st, 1, "TOPL0001", "journalArticle", "Paper")
	pdf := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	att, err := st.AddAttachment(parent, pdf, true)
	if err != nil {
		t.Fatalf("attachment: %v", err)
	}
	attKey, err := st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveAnnotation(context.Background(), reader.Annotation{Key: "ANNO0001", Data: reader.AnnotationData{
		Key: "ANNO0001", ItemType: "annotation", ParentItem: attKey, AnnotationType: "highlight", AnnotationColor: "#ffd400",
	}}); err != nil {
		t.Fatalf("annotation: %v", err)
	}
	ann, err := st.ItemIDByKey(1, "ANNO0001")
	if err != nil || ann == 0 {
		t.Fatalf("annotation id %d %v", ann, err)
	}

	p := openDataPlugin(t, NewStoreLibrary(st, 1))
	got := evalJSON(t, p, fmt.Sprintf(`Zotero.Items.getTopLevel(Zotero.Items.get([%d, %d, %d])).map(function (i) { return i.id; })`, ann, att, parent))
	if got != fmt.Sprintf("[%d]", parent) {
		t.Fatalf("getTopLevel = %s, want [%d]", got, parent)
	}

	evalString(t, p, `(function () {
		globalThis.events = [];
		Zotero.Notifier.registerObserver({notify: function (e, type, ids, extra) {
			var tabs = Zotero.getMainWindow().Zotero_Tabs._tabs.map(function (t) { return t.id; }).join("+");
			events.push(e + ":" + type + ":" + ids.join(",") + ":" + tabs);
		}}, ["tab", "file"]);
		return "";
	})()`)
	ctx, cancel := startupCtx(t)
	defer cancel()
	notify := func(event string) {
		if _, err := p.postValue(ctx, func() (any, error) { return p.callXPI("notifyReader", att, event) }); err != nil {
			t.Fatalf("notifyReader %s: %v", event, err)
		}
	}
	notify("open")
	notify("select")
	notify("open")
	notify("close")
	tab := fmt.Sprintf("reader-%d", att)
	want := strings.Join([]string{
		"add:tab:" + tab + ":zotero-pane+" + tab,
		fmt.Sprintf("open:file:%d:zotero-pane+%s", att, tab),
		fmt.Sprintf("open:file:%d:zotero-pane+%s", att, tab),
		"close:tab:" + tab + ":zotero-pane+" + tab,
	}, "|")
	if got := evalString(t, p, `events.join("|")`); got != want {
		t.Fatalf("events =\n%s\nwant\n%s", got, want)
	}
	if got := evalString(t, p, `Zotero.getMainWindow().Zotero_Tabs._tabs.length + ""`); got != "1" {
		t.Fatalf("tabs after close = %s", got)
	}
}
