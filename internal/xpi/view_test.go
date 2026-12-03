package xpi

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type xpiFile struct {
	name string
	body string
}

func writeViewXPI(t *testing.T, path, id, name string, files []xpiFile) {
	t.Helper()
	mf := map[string]any{
		"name":    name,
		"version": "1.0",
		"applications": map[string]any{
			"zotero": map[string]any{"id": id, "version": "1.0"},
		},
	}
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
	all := append([]xpiFile{{name: "manifest.json", body: string(raw)}}, files...)
	for _, entry := range all {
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

const viewTestID = "view-test@example.com"

const viewTestBootstrap = `function install() {}
function startup() {
  Zotero.PreferencePanes.register({
    pluginID: "view-test@example.com",
    id: "prefs",
    src: "content/options.xhtml",
    label: "view-test-pane",
    image: "content/icon.png",
    scripts: ["content/pane.js"],
    defaultXUL: true
  });
  Zotero.ItemPaneManager.registerSection({
    paneID: "panel",
    pluginID: "view-test@example.com",
    header: { l10nID: "view-test-header", icon: "content/sec.svg" },
    sidenav: { l10nID: "view-test-sidenav" },
    bodyXHTML: "<div id='section-root'><label id='section-label'>initial</label></div>",
    onInit: function (e) { globalThis.sectionInit = (globalThis.sectionInit || 0) + 1; },
    onItemChange: function (e) { globalThis.sectionItemChange = e.item ? e.item.id : 0; },
    onRender: function (e) {
      globalThis.sectionRenders = (globalThis.sectionRenders || 0) + 1;
      var label = e.body.querySelector("#section-label");
      label.textContent = "item-" + (e.item ? e.item.id : 0);
    },
    onAsyncRender: function (e) {
      globalThis.sectionAsyncRenders = (globalThis.sectionAsyncRenders || 0) + 1;
    },
    onDestroy: function () { globalThis.sectionDestroyed = true; }
  });
}
function shutdown() {}
function uninstall() {}`

func viewTestFiles() []xpiFile {
	return []xpiFile{
		{name: "bootstrap.js", body: viewTestBootstrap},
		{name: "prefs.js", body: `pref("extensions.viewtest.flag", true);
pref("extensions.viewtest.count", 3);
pref("extensions.viewtest.title", "hi");
pref("extensions.viewtest.mode", "b");
pref("extensions.viewtest.kind", "y");`},
		{name: "locale/en-US/viewtest.dtd", body: `<!ENTITY localetext "locale-value">`},
		{name: "content/options.xhtml", body: `<?xml version="1.0"?>
<!DOCTYPE vbox SYSTEM "viewtest.dtd">
<?xml-stylesheet href="a.css" type="text/css"?>
<vbox id="pane-root">
  <linkset><html:link rel="localization" href="a.ftl"/></linkset>
  <label id="entity-lbl" value="&localetext;"/>
  <label id="entity-lbl2" value="&undefinedent;"/>
  <html:div id="quoted" title="a&quot;b"/>
  <checkbox id="check" preference="extensions.viewtest.flag" data-l10n-id="check-label"/>
  <html:input id="num" type="number" preference="extensions.viewtest.count"/>
  <html:input id="text" type="text" preference="extensions.viewtest.title"/>
  <menulist id="ml" preference="extensions.viewtest.mode">
    <menupopup>
      <menuitem label="A" value="a"/>
      <menuitem label="B" value="b"/>
    </menupopup>
  </menulist>
  <html:select id="sel" preference="extensions.viewtest.kind">
    <html:option value="x">X</html:option>
    <html:option value="y">Y</html:option>
  </html:select>
  <button id="btn" label="go" oncommand="globalThis.commandRan=(globalThis.commandRan||0)+1"/>
  <label id="from-script">before</label>
  <label id="onload-lbl" onload="globalThis.loadRan=(globalThis.loadRan||0)+1"/>
</vbox>`},
		{name: "content/pane.js", body: `(function () {
  document.getElementById("from-script").textContent = "scripted:" + (window.document === document ? "same" : "other");
  window.paneLoaded = true;
  globalThis.paneScriptRan = true;
  globalThis.paneDoc = document;
})();`},
	}
}

func newViewTestManager(t *testing.T, items ...*ItemData) *Manager {
	t.Helper()
	dir := t.TempDir()
	m, err := NewManager(dir, newMemLibrary(items...))
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	return m
}

func installViewXPI(t *testing.T, m *Manager) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "view-test.xpi")
	writeViewXPI(t, src, viewTestID, "View Test", viewTestFiles())
	info, err := m.Install(context.Background(), src)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if info.State != stateRunning {
		t.Fatalf("install state = %+v", info)
	}
}

func findViewNode(n *ViewNode, id string) *ViewNode {
	if n == nil {
		return nil
	}
	if n.Attrs != nil && n.Attrs["id"] == id {
		return n
	}
	for i := range n.Children {
		if found := findViewNode(&n.Children[i], id); found != nil {
			return found
		}
	}
	return nil
}

func findItemByValue(n *ViewNode, value string) *ViewNode {
	if n == nil {
		return nil
	}
	for i := range n.Children {
		child := &n.Children[i]
		if child.Attrs["value"] == value {
			return child
		}
		if found := findItemByValue(child, value); found != nil {
			return found
		}
	}
	return nil
}

func viewPlugin(t *testing.T, m *Manager) *Plugin {
	t.Helper()
	p, ok := m.Plugin(viewTestID)
	if !ok {
		t.Fatal("plugin not running")
	}
	return p
}

func evalInPlugin(t *testing.T, p *Plugin, code string) string {
	t.Helper()
	return evalString(t, p, code)
}

func TestViewPaneSnapshotAndPrefs(t *testing.T) {
	m := newViewTestManager(t)
	installViewXPI(t, m)

	panes := m.PrefPanes("")
	if len(panes) != 1 {
		t.Fatalf("panes = %+v", panes)
	}
	pane := panes[0]
	if pane.ID != "prefs" || pane.PluginID != viewTestID || pane.Label != "view-test-pane" {
		t.Errorf("pane = %+v", pane)
	}
	if pane.PluginName != "View Test" {
		t.Errorf("pane plugin name = %q", pane.PluginName)
	}
	if !strings.HasSuffix(pane.Src, "content/options.xhtml") {
		t.Errorf("pane src = %q", pane.Src)
	}
	if got := m.PrefPanes("other@example.com"); len(got) != 0 {
		t.Errorf("filtered panes = %+v", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := m.OpenPane(ctx, viewTestID, "prefs")
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	defer v.Close(context.Background())

	snap, err := v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Tag != "vbox" {
		t.Fatalf("root tag = %q", snap.Tag)
	}
	if snap.Attrs["id"] != "pane-root" {
		t.Errorf("root attrs = %+v", snap.Attrs)
	}
	check := findViewNode(snap, "check")
	if check == nil {
		t.Fatalf("checkbox not in snapshot: %s", dumpViewNode(snap))
	}
	if !check.Checked {
		t.Errorf("checkbox not checked: %+v", check)
	}
	if check.Attrs["preference"] != "extensions.viewtest.flag" {
		t.Errorf("checkbox attrs = %+v", check.Attrs)
	}
	num := findViewNode(snap, "num")
	if num == nil || num.Value != "3" {
		t.Fatalf("number input = %+v", num)
	}
	text := findViewNode(snap, "text")
	if text == nil || text.Value != "hi" {
		t.Fatalf("text input = %+v", text)
	}
	if ml := findViewNode(snap, "ml"); ml == nil || ml.Value != "b" || findItemByValue(ml, "b") == nil {
		t.Errorf("menulist = %+v", ml)
	} else if findItemByValue(ml, "b").Attrs["selected"] != "true" {
		t.Errorf("menulist selected item = %+v", findItemByValue(ml, "b"))
	}
	if sel := findViewNode(snap, "sel"); sel == nil || sel.Value != "y" {
		t.Errorf("select = %+v", sel)
	}
	if scripted := findViewNode(snap, "from-script"); scripted == nil || !strings.Contains(scripted.Text, "scripted:same") {
		t.Errorf("script did not touch pane document: %+v", scripted)
	}
	if ent := findViewNode(snap, "entity-lbl"); ent == nil || ent.Attrs["value"] != "locale-value" {
		t.Errorf("dtd entity not resolved: %+v", ent)
	}
	if ent := findViewNode(snap, "entity-lbl2"); ent == nil || ent.Attrs["value"] != "&undefinedent;" {
		t.Errorf("unknown entity should stay literal: %+v", ent)
	}
	if quot := findViewNode(snap, "quoted"); quot == nil || quot.Attrs["title"] != "a\"b" {
		t.Errorf("quoted attribute value = %+v", quot)
	}
	if quot := findViewNode(snap, "quoted"); quot == nil || quot.Tag != "div" {
		t.Errorf("html:div should be an html element: %+v", quot)
	}
	p := viewPlugin(t, m)
	if got := evalInPlugin(t, p, "String(globalThis.paneScriptRan)"); got != "true" {
		t.Errorf("pane script global = %q", got)
	}
	if got := evalInPlugin(t, p, "String(globalThis.loadRan)"); got != "1" {
		t.Errorf("inline onload = %q", got)
	}
}

func dumpViewNode(n *ViewNode) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestViewPaneSetValueWritesPrefs(t *testing.T) {
	m := newViewTestManager(t)
	installViewXPI(t, m)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := m.OpenPane(ctx, viewTestID, "prefs")
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	defer v.Close(context.Background())
	p := viewPlugin(t, m)

	snap, err := v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	check := findViewNode(snap, "check")
	num := findViewNode(snap, "num")
	if check == nil || num == nil {
		t.Fatalf("nodes missing")
	}
	if err := v.SetValue(ctx, check.ID, "", false); err != nil {
		t.Fatalf("set checkbox: %v", err)
	}
	if got := evalInPlugin(t, p, `String(Zotero.Prefs.get("extensions.viewtest.flag", true))`); got != "false" {
		t.Errorf("flag pref = %q", got)
	}
	snap, err = v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if findViewNode(snap, "check").Checked {
		t.Error("checkbox still checked")
	}

	if err := v.SetValue(ctx, num.ID, "7", false); err != nil {
		t.Fatalf("set number: %v", err)
	}
	if got := evalInPlugin(t, p, `typeof Zotero.Prefs.get("extensions.viewtest.count", true) + ":" + Zotero.Prefs.get("extensions.viewtest.count", true)`); got != "number:7" {
		t.Errorf("count pref = %q", got)
	}
	textNode := findViewNode(snap, "text")
	if err := v.SetValue(ctx, textNode.ID, "changed", false); err != nil {
		t.Fatalf("set text: %v", err)
	}
	if got := evalInPlugin(t, p, `String(Zotero.Prefs.get("extensions.viewtest.title", true))`); got != "changed" {
		t.Errorf("title pref = %q", got)
	}

	ml := findViewNode(snap, "ml")
	if ml == nil {
		t.Fatal("menulist missing")
	}
	if err := v.SetValue(ctx, ml.ID, "a", false); err != nil {
		t.Fatalf("set menulist: %v", err)
	}
	if got := evalInPlugin(t, p, `String(Zotero.Prefs.get("extensions.viewtest.mode", true))`); got != "a" {
		t.Errorf("mode pref = %q", got)
	}

	changes := make(chan struct{}, 8)
	v.OnChange(func() {
		changes <- struct{}{}
	})
	evalInPlugin(t, p, `(function () {
		var el = globalThis.paneDoc.getElementById("text");
		el.value = "typed";
		el.dispatchEvent(new Event("change"));
		return "ok";
	})()`)
	if got := evalInPlugin(t, p, `String(Zotero.Prefs.get("extensions.viewtest.title", true))`); got != "typed" {
		t.Errorf("pref after script event = %q", got)
	}
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("OnChange not called for script DOM change")
	}
}

func TestViewPaneCommandAndChange(t *testing.T) {
	m := newViewTestManager(t)
	installViewXPI(t, m)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := m.OpenPane(ctx, viewTestID, "prefs")
	if err != nil {
		t.Fatalf("open pane: %v", err)
	}
	defer v.Close(context.Background())
	p := viewPlugin(t, m)

	snap, err := v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	btn := findViewNode(snap, "btn")
	if btn == nil {
		t.Fatal("button missing")
	}
	if err := v.Command(ctx, btn.ID); err != nil {
		t.Fatalf("command: %v", err)
	}
	if got := evalInPlugin(t, p, "String(globalThis.commandRan)"); got != "1" {
		t.Errorf("command handler = %q", got)
	}

	calls := make(chan struct{}, 16)
	v.OnChange(func() {
		calls <- struct{}{}
	})
	check := findViewNode(snap, "check")
	if err := v.SetValue(ctx, check.ID, "", true); err != nil {
		t.Fatalf("set value: %v", err)
	}
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("OnChange was not called")
	}
	for i := 0; i < 3; i++ {
		if err := v.SetValue(ctx, check.ID, "", i%2 == 0); err != nil {
			t.Fatalf("set value %d: %v", i, err)
		}
	}
	time.Sleep(viewChangeDelay + 450*time.Millisecond)
	if extra := len(calls); extra != 1 {
		t.Errorf("merged change notifications = %d, want 1", extra)
	}

	v.OnChange(nil)
	if err := v.Close(ctx); err != nil {
		t.Errorf("close: %v", err)
	}
	if _, err := v.Snapshot(ctx); err == nil {
		t.Error("snapshot after close should fail")
	}
}

func TestViewSectionRender(t *testing.T) {
	m := newViewTestManager(t,
		&ItemData{ID: 1, Key: "A1", LibraryID: 1, ItemType: "journalArticle", Fields: map[string]string{"title": "one"}},
		&ItemData{ID: 2, Key: "A2", LibraryID: 1, ItemType: "journalArticle", Fields: map[string]string{"title": "two"}},
	)
	installViewXPI(t, m)

	sections := m.Sections()
	if len(sections) != 1 {
		t.Fatalf("sections = %+v", sections)
	}
	sec := sections[0]
	if sec.PaneID != "panel" || sec.PluginID != viewTestID {
		t.Errorf("section = %+v", sec)
	}
	if sec.Label != "view-test-header" || sec.Icon != "content/sec.svg" || sec.Summary != "view-test-sidenav" {
		t.Errorf("section labels = %+v", sec)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := m.OpenSection(ctx, viewTestID, "panel", 1)
	if err != nil {
		t.Fatalf("open section: %v", err)
	}
	defer v.Close(context.Background())

	p := viewPlugin(t, m)
	snap, err := v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	label := findViewNode(snap, "section-label")
	if label == nil || label.Text != "item-1" {
		t.Fatalf("section label = %+v (%s)", label, dumpViewNode(snap))
	}
	if got := evalInPlugin(t, p, "String(globalThis.sectionInit)"); got != "1" {
		t.Errorf("sectionInit = %q", got)
	}
	if err := v.SetItem(ctx, 2); err != nil {
		t.Fatalf("set item: %v", err)
	}
	snap, err = v.Snapshot(ctx)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	label = findViewNode(snap, "section-label")
	if label == nil || label.Text != "item-2" {
		t.Fatalf("section label after SetItem = %+v", label)
	}
	if got := evalInPlugin(t, p, "String(globalThis.sectionItemChange)"); got != "2" {
		t.Errorf("sectionItemChange = %q", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if got := evalInPlugin(t, p, "String(globalThis.sectionAsyncRenders)"); got != "undefined" && got != "0" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("onAsyncRender never ran")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := v.Close(ctx); err != nil {
		t.Errorf("close: %v", err)
	}
	if got := evalInPlugin(t, p, "String(globalThis.sectionDestroyed)"); got != "true" {
		t.Errorf("sectionDestroyed = %q", got)
	}
}

func TestViewMissingPlugin(t *testing.T) {
	m := newViewTestManager(t)
	installViewXPI(t, m)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := m.OpenPane(ctx, viewTestID, "nope"); err == nil {
		t.Error("open missing pane should fail")
	}
	if _, err := m.OpenSection(ctx, viewTestID, "nope", 1); err == nil {
		t.Error("open missing section should fail")
	}
	if got := m.PrefPanes("unknown@example.com"); len(got) != 0 {
		t.Errorf("panes for unknown plugin = %+v", got)
	}
	if got := fmt.Sprintf("%v", m.Sections()); got == "" {
		t.Error("sections empty")
	}
}

func realPluginManager(t *testing.T, name string) (*Manager, PluginInfo) {
	t.Helper()
	dir := t.TempDir()
	m, err := NewManager(dir, newMemLibrary())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	info, err := m.Install(ctx, filepath.Join(xpiDir(t), name, "plugin.xpi"))
	if err != nil {
		t.Fatalf("install %s: %v", name, err)
	}
	return m, info
}

func viewLines(n *ViewNode, limit int, out *[]string) {
	if len(*out) >= limit {
		return
	}
	attrs, _ := json.Marshal(n.Attrs)
	*out = append(*out, fmt.Sprintf("%s %s text=%q", n.Tag, attrs, n.Text))
	for i := range n.Children {
		viewLines(&n.Children[i], limit, out)
	}
}

func TestRealPluginPanes(t *testing.T) {
	for _, name := range []string{"shortdoi", "notero", "reading-list"} {
		name := name
		t.Run(name, func(t *testing.T) {
			m, info := realPluginManager(t, name)
			if info.State != stateRunning {
				t.Fatalf("%s state = %s (%s)", name, info.State, info.Err)
			}
			panes := m.PrefPanes("")
			if len(panes) == 0 {
				t.Fatalf("%s registered no pref panes: %+v", name, info)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			for _, pane := range panes {
				v, err := m.OpenPane(ctx, pane.PluginID, pane.ID)
				if err != nil {
					t.Fatalf("open pane %s: %v", pane.ID, err)
				}
				snap, err := v.Snapshot(ctx)
				if err != nil {
					v.Close(ctx)
					t.Fatalf("snapshot %s: %v", pane.ID, err)
				}
				lines := []string{}
				viewLines(snap, 40, &lines)
				t.Logf("%s pane %q root=%s nodes=%d:\n%s", name, pane.ID, snap.Tag, len(lines), strings.Join(lines, "\n"))
				if snap.Tag == "" {
					t.Errorf("%s snapshot has no root tag", name)
				}
				v.Close(ctx)
			}
		})
	}
}

func TestRealPluginsStillStart(t *testing.T) {
	for _, name := range []string{"notero", "reading-list", "shortdoi", "greenfrog", "actions-tags"} {
		name := name
		t.Run(name, func(t *testing.T) {
			_, info := realPluginManager(t, name)
			if info.State != stateRunning {
				t.Fatalf("%s state = %s (%s), missing=%v", name, info.State, info.Err, info.Missing)
			}
			if info.Reg.PrefPanes < 1 {
				t.Errorf("%s pref panes = %d", name, info.Reg.PrefPanes)
			}
		})
	}
}
