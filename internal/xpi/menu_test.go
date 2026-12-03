package xpi

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeUI struct {
	mu       sync.Mutex
	notifies []string
	alerts   [][2]string
	answers  []string
	confirm  bool
	promptIn string
	promptTo string
	promptOK bool
	urls     []string
	files    []string
}

func (f *fakeUI) Notify(plugin, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notifies = append(f.notifies, text)
}

func (f *fakeUI) Alert(plugin, title, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alerts = append(f.alerts, [2]string{title, text})
}

func (f *fakeUI) Confirm(plugin, title, text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, title+"|"+text)
	return f.confirm
}

func (f *fakeUI) Prompt(plugin, title, text, value string) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.promptIn = value
	f.answers = append(f.answers, title+"|"+text)
	return f.promptTo, f.promptOK
}

func (f *fakeUI) OpenURL(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.urls = append(f.urls, url)
}

func (f *fakeUI) ShowFile(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files = append(f.files, path)
}

func (f *fakeUI) snapshot() (notifies, urls, files []string, alerts [][2]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.notifies...), append([]string(nil), f.urls...),
		append([]string(nil), f.files...), append([][2]string(nil), f.alerts...)
}

func newMenuManager(t *testing.T, lib Library) *Manager {
	t.Helper()
	m, err := NewManager(t.TempDir(), lib)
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

func installMenuPlugin(t *testing.T, m *Manager, id, name, bootstrap string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.xpi")
	writeXPI(t, path, id, name, bootstrap)
	info, err := m.Install(context.Background(), path)
	if err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	if info.State != stateRunning {
		t.Fatalf("install %s: state %q err %q", id, info.State, info.Err)
	}
}

func menuTestLib() *memLibrary {
	return newMemLibrary(
		&ItemData{ID: 1, Key: "AAAA1111", LibraryID: 1, ItemType: "journalArticle",
			Fields: map[string]string{"title": "One"}},
		&ItemData{ID: 2, Key: "BBBB2222", LibraryID: 1, ItemType: "journalArticle",
			Fields: map[string]string{"title": "Two"}},
	)
}

func menuByPlugin(menus []PluginMenu, id string) (PluginMenu, bool) {
	for _, menu := range menus {
		if menu.PluginID == id {
			return menu, true
		}
	}
	return PluginMenu{}, false
}

func nodeTypes(nodes []MenuNode) string {
	parts := make([]string, 0, len(nodes))
	for _, n := range nodes {
		parts = append(parts, n.Type+":"+n.Label)
	}
	return strings.Join(parts, ",")
}

func nodeIDs(nodes []MenuNode) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.ID)
		for _, c := range n.Children {
			out = append(out, c.ID)
		}
	}
	return out
}

func menuEvalJSON(t *testing.T, p *Plugin, code string, out any) {
	t.Helper()
	raw := evalString(t, p, code)
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		t.Fatalf("eval %s => %q: %v", code, raw, err)
	}
}

const registeredMenuBootstrap = `function install(){} function shutdown(){} function uninstall(){}
function startup() {
  Zotero.MenuManager.registerMenu({
    menuID: "t-item",
    pluginID: "menu@test",
    target: "main/library/item",
    menus: [
      { menuType: "separator" },
      { menuType: "menuitem", label: "First", onCommand: function (event, context) {
          globalThis.cmdItems = context.items.length;
          globalThis.cmdEvent = event.type + ":" + context.menuElem.getAttribute("label");
        } },
      { menuType: "separator" },
      { menuType: "separator" },
      { menuType: "menuitem", l10nID: "second-id" },
      { menuType: "menuitem", label: "Hidden", onShowing: function (event, context) { context.setVisible(false); } },
      { menuType: "menuitem", label: "Disabled", onShowing: function (event, context) { context.setEnabled(false); } },
      { menuType: "submenu", label: "More", menus: [
          { menuType: "menuitem", label: "Child" }
      ] },
      { menuType: "submenu", label: "Empty", menus: [
          { menuType: "menuitem", label: "Gone", onShowing: function (event, context) { context.setVisible(false); } }
      ] },
      { menuType: "separator" }
    ]
  });
}`

func TestMenusRegisteredNodes(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "menu@test", "Menu Test", registeredMenuBootstrap)

	menus := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1, 2}, LibraryID: 1})
	menu, ok := menuByPlugin(menus, "menu@test")
	if !ok {
		t.Fatalf("menus = %+v", menus)
	}
	if menu.PluginName != "Menu Test" {
		t.Errorf("plugin name = %q", menu.PluginName)
	}
	want := "item:First,separator:,item:second-id,item:Disabled,submenu:More"
	if got := nodeTypes(menu.Nodes); got != want {
		t.Fatalf("nodes = %s, want %s", got, want)
	}
	if !menu.Nodes[3].Disabled {
		t.Errorf("Disabled node = %+v", menu.Nodes[3])
	}
	if menu.Nodes[0].Disabled {
		t.Errorf("First node disabled")
	}
	if len(menu.Nodes[4].Children) != 1 || menu.Nodes[4].Children[0].Label != "Child" {
		t.Errorf("submenu children = %+v", menu.Nodes[4].Children)
	}
	if got := menu.Nodes[0].ID; got != "t-item/1" {
		t.Errorf("first id = %q", got)
	}

	p, ok := m.Plugin("menu@test")
	if !ok {
		t.Fatal("plugin not running")
	}
	if err := m.InvokeMenu(context.Background(), "menu@test", "t-item/1", Selection{ItemIDs: []int64{1, 2}, LibraryID: 1}); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	var got []any
	menuEvalJSON(t, p, `JSON.stringify([globalThis.cmdItems, globalThis.cmdEvent])`, &got)
	if fmt.Sprint(got) != "[2 command:First]" {
		t.Errorf("onCommand got %v", got)
	}

	if err := m.InvokeMenu(context.Background(), "menu@test", "t-item/missing", Selection{}); err == nil {
		t.Error("invoke missing node: want error")
	}
	if err := m.InvokeMenu(context.Background(), "nope@test", "t-item/1", Selection{}); err == nil {
		t.Error("invoke missing plugin: want error")
	}
}

func TestMenuIDsStable(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "menu@test", "Menu Test", registeredMenuBootstrap)

	first := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1}})
	second := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1, 2}})
	a, _ := menuByPlugin(first, "menu@test")
	b, _ := menuByPlugin(second, "menu@test")
	if fmt.Sprint(nodeIDs(a.Nodes)) != fmt.Sprint(nodeIDs(b.Nodes)) {
		t.Fatalf("ids changed: %v vs %v", nodeIDs(a.Nodes), nodeIDs(b.Nodes))
	}
	if len(a.Nodes) == 0 {
		t.Fatal("no nodes")
	}
}

const domMenuBootstrap = `function install(){} function shutdown(){} function uninstall(){}
function startup() {
  var doc = Zotero.getMainWindow().document;
  var popup = doc.getElementById("zotero-itemmenu");
  var menu = doc.createXULElement("menu");
  menu.id = "dom-sub";
  menu.setAttribute("label", "DOM Sub");
  var sub = doc.createXULElement("menupopup");
  var one = doc.createXULElement("menuitem");
  one.id = "dom-one";
  one.setAttribute("label", "DOM One");
  one.setAttribute("oncommand", "globalThis.domAttr = event.type + ':' + this.id");
  one.addEventListener("command", function () { globalThis.domListener = true; });
  var sep = doc.createXULElement("menuseparator");
  var two = doc.createXULElement("menuitem");
  two.id = "dom-two";
  two.setAttribute("data-l10n-id", "dom-l10n");
  two.hidden = true;
  var three = doc.createXULElement("menuitem");
  three.id = "dom-three";
  sub.appendChild(one);
  sub.appendChild(sep);
  sub.appendChild(two);
  sub.appendChild(three);
  menu.appendChild(sub);
  popup.appendChild(menu);
  popup.addEventListener("popupshowing", function (event) {
    globalThis.showing = event.type;
    one.setAttribute("label", "DOM One Shown");
    two.hidden = false;
  });
  var doc2 = doc.getElementById("zotero-itemmenu");
  var plain = doc2.ownerDocument.createElement("menuitem");
  plain.setAttribute("label", "Plain");
  doc2.appendChild(plain);
}`

func TestMenusDomInjection(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "dom@test", "DOM Test", domMenuBootstrap)

	menus := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1}})
	menu, ok := menuByPlugin(menus, "dom@test")
	if !ok {
		t.Fatalf("menus = %+v", menus)
	}
	if len(menu.Nodes) != 2 {
		t.Fatalf("nodes = %s", nodeTypes(menu.Nodes))
	}
	if menu.Nodes[0].Type != "submenu" || menu.Nodes[0].Label != "DOM Sub" {
		t.Fatalf("submenu = %+v", menu.Nodes[0])
	}
	if got := nodeTypes(menu.Nodes[0].Children); got != "item:DOM One Shown,separator:,item:dom-l10n,item:" {
		t.Fatalf("children = %s", got)
	}
	if menu.Nodes[1].Label != "Plain" {
		t.Fatalf("plain = %+v", menu.Nodes[1])
	}

	p, _ := m.Plugin("dom@test")
	if got := evalString(t, p, `String(globalThis.showing)`); got != "popupshowing" {
		t.Errorf("popupshowing = %q", got)
	}
	if err := m.InvokeMenu(context.Background(), "dom@test", "dom-one", Selection{ItemIDs: []int64{1}}); err != nil {
		t.Fatalf("invoke: %v", err)
	}
	if got := evalString(t, p, `String(globalThis.domAttr)`); got != "command:dom-one" {
		t.Errorf("oncommand = %q", got)
	}
	if got := evalString(t, p, `String(globalThis.domListener)`); got != "true" {
		t.Errorf("command listener = %q", got)
	}
}

func TestMenusSkipBrokenPlugin(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "broken@test", "Broken", `function install(){} function shutdown(){} function uninstall(){}
		function startup() {
			Zotero.MenuManager.registerMenu({ menuID: "bad", target: "main/library/item", menus: 5 });
		}`)
	installMenuPlugin(t, m, "ok@test", "Ok", `function install(){} function shutdown(){} function uninstall(){}
		function startup() {
			Zotero.MenuManager.registerMenu({ menuID: "ok", target: "main/library/item", menus: [
				{ menuType: "menuitem", label: "Fine" }
			]});
		}`)

	menus := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1}})
	if _, ok := menuByPlugin(menus, "broken@test"); ok {
		t.Errorf("broken plugin returned menus: %+v", menus)
	}
	ok, found := menuByPlugin(menus, "ok@test")
	if !found || len(ok.Nodes) != 1 || ok.Nodes[0].Label != "Fine" {
		t.Fatalf("ok menu = %+v", menus)
	}
	if info, _ := m.Plugin("broken@test"); info == nil {
		t.Error("broken plugin no longer running")
	}
}

func TestMenusTargetsDoNotMix(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "menu@test", "Menu Test", registeredMenuBootstrap)
	if menus := m.Menus(context.Background(), "tools", Selection{}); len(menus) != 0 {
		t.Errorf("tools menus = %+v", menus)
	}
	if menus := m.Menus(context.Background(), "bogus", Selection{}); len(menus) != 0 {
		t.Errorf("bogus menus = %+v", menus)
	}
}

const uiBootstrap = `function install(){} function shutdown(){} function uninstall(){}
function startup() {
  globalThis.pw = new Zotero.ProgressWindow({ closeOnClick: false });
  pw.changeHeadline("Head");
  pw.addDescription("Body");
  var line = new pw.ItemProgress("chrome://icon.png", "Line");
  line.setProgress(40);
  pw.show();
  pw.show();
  pw.changeHeadline("Changed");
  pw.show();
  globalThis.res = [
    Services.prompt.confirm(null, "CT", "CM"),
    Services.prompt.confirmEx(null, "XT", "XM", Services.prompt.STD_OK_CANCEL_BUTTONS, null, null, null, null, {}),
    Zotero.alert(null, "AT", "AM"),
    window.confirm("WC")
  ];
  var boxed = { value: "old" };
  globalThis.pr = [Services.prompt.prompt(null, "PT", "PM", boxed, null, {}), boxed.value];
  Zotero.launchURL("https://example.com/a");
  Zotero.launchFile("/tmp/x.pdf");
  Zotero.openInViewer("https://example.com/b");
  globalThis.str = Zotero.getString("missing.key");
}`

func TestProgressWindowAndPrompt(t *testing.T) {
	ui := &fakeUI{confirm: true, promptTo: "typed", promptOK: true}
	m := newMenuManager(t, menuTestLib())
	m.SetUI(ui)
	installMenuPlugin(t, m, "ui@test", "UI Test", uiBootstrap)

	notifies, urls, files, alerts := ui.snapshot()
	if len(notifies) != 1 || notifies[0] != "Head\nBody\nLine" {
		t.Fatalf("notifies = %q", notifies)
	}
	if len(alerts) != 1 || alerts[0] != [2]string{"AT", "AM"} {
		t.Errorf("alerts = %v", alerts)
	}
	if fmt.Sprint(urls) != "[https://example.com/a https://example.com/b]" {
		t.Errorf("urls = %v", urls)
	}
	if fmt.Sprint(files) != "[/tmp/x.pdf]" {
		t.Errorf("files = %v", files)
	}
	if ui.promptIn != "old" {
		t.Errorf("prompt input = %q", ui.promptIn)
	}

	p, _ := m.Plugin("ui@test")
	var res []any
	menuEvalJSON(t, p, `JSON.stringify(globalThis.res)`, &res)
	if fmt.Sprint(res) != "[true 0 <nil> true]" {
		t.Errorf("res = %v", res)
	}
	var pr []any
	menuEvalJSON(t, p, `JSON.stringify(globalThis.pr)`, &pr)
	if fmt.Sprint(pr) != "[true typed]" {
		t.Errorf("pr = %v", pr)
	}
	if got := evalString(t, p, `String(globalThis.str)`); got != "missing.key" {
		t.Errorf("getString = %q", got)
	}

	time.Sleep(550 * time.Millisecond)
	evalString(t, p, `pw.show();"ok"`)
	notifies, _, _, _ = ui.snapshot()
	if len(notifies) != 2 || notifies[1] != "Changed\nBody\nLine" {
		t.Fatalf("notifies after change = %q", notifies)
	}
	evalString(t, p, `pw.show();"ok"`)
	evalString(t, p, `pw.close(); pw.show();"ok"`)
	notifies, _, _, _ = ui.snapshot()
	if len(notifies) != 2 {
		t.Fatalf("notifies after close = %q", notifies)
	}
}

func TestSelectionReachesZoteroPane(t *testing.T) {
	m := newMenuManager(t, menuTestLib())
	installMenuPlugin(t, m, "sel@test", "Sel Test", `function install(){} function shutdown(){} function uninstall(){}
		function startup() {
			Zotero.MenuManager.registerMenu({ menuID: "sel", target: "main/library/item", menus: [
				{ menuType: "menuitem", label: "Sel", onShowing: function (event, context) {
					globalThis.seen = [
						context.items.length,
						context.tabType,
						ZoteroPane.getSelectedItems().length,
						ZoteroPane.getSelectedItems(true).length,
						ZoteroPane.getSelectedLibraryID(),
						context.collectionTreeRow.isCollection()
					];
				} }
			]});
		}`)

	p, _ := m.Plugin("sel@test")
	m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1, 2}, LibraryID: 1, CollectionID: 7})
	var seen []any
	menuEvalJSON(t, p, `JSON.stringify(globalThis.seen)`, &seen)
	if fmt.Sprint(seen) != "[2 library 2 2 1 true]" {
		t.Errorf("seen = %v", seen)
	}
}

func logMenus(t *testing.T, name string, menus []PluginMenu) {
	t.Helper()
	for _, menu := range menus {
		var walk func(nodes []MenuNode, depth int)
		walk = func(nodes []MenuNode, depth int) {
			for _, n := range nodes {
				t.Logf("%s  %s%s [%s] disabled=%v checked=%v icon=%q id=%s", name,
					strings.Repeat("  ", depth), n.Label, n.Type, n.Disabled, n.Checked, n.Icon, n.ID)
				walk(n.Children, depth+1)
			}
		}
		walk(menu.Nodes, 0)
	}
}

func TestRealPluginMenus(t *testing.T) {
	dir := xpiDir(t)
	lib := newMemLibrary(&ItemData{
		ID:        1,
		Key:       "AAAA1111",
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields: map[string]string{
			"title":            "A paper",
			"DOI":              "10.1000/xyz",
			"extra":            "Read_Status: To Read",
			"url":              "https://example.com/paper",
			"publicationTitle": "Journal",
		},
	})
	for _, name := range []string{"reading-list", "shortdoi", "notero"} {
		t.Run(name, func(t *testing.T) {
			m := newMenuManager(t, lib)
			info, err := m.Install(context.Background(), filepath.Join(dir, name, "plugin.xpi"))
			if err != nil {
				t.Fatalf("install: %v", err)
			}
			if info.State != stateRunning {
				t.Fatalf("state %q err %q", info.State, info.Err)
			}
			menus := m.Menus(context.Background(), "item", Selection{ItemIDs: []int64{1}, LibraryID: 1})
			p, _ := m.Plugin(info.ID)
			if p != nil {
				for _, log := range p.Logs() {
					t.Logf("log %s", log)
				}
			}
			if len(menus) == 0 {
				t.Fatalf("no menus")
			}
			logMenus(t, name, menus)
		})
	}
}
