package xpi

import (
	"path/filepath"
	"strings"
	"testing"
)

func openL10nPlugin(t *testing.T, files map[string]string) *Plugin {
	t.Helper()
	return openL10nPluginWith(t, `function startup() {} function shutdown() {}`, files)
}

func openL10nPluginWith(t *testing.T, bootstrap string, files map[string]string) *Plugin {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "p.xpi")
	writeXPIFiles(t, path, "l10n@test", "L10n Test", bootstrap, files)
	p, err := Open(path, newMemLibrary(), filepath.Join(dir, "prefs.json"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(p.Close)
	return p
}

var l10nMessages = map[string]string{
	"locale/zh-CN/messages.ftl": `### 资源注释

# 普通注释
pane-hello = 你好，{ $name }！

pane-attrs =
    .label = 标签
    .tooltip = 提示

pane-multiline = 第一行
    第二行

pane-count = { $n ->
    [one] 一条
   *[other] { $n } 条
}

pane-exact = { $n ->
    [0] 零
   *[other] 非零
}

-brand = 品牌名
    .short = 短名

pane-zh-only = 只有中文
pane-both = 中文
pane-zh-vs-en = 中文优先
pane-msgref = 参见 { pane-zh-only } 与 { -brand } 和 { -brand.short }
pane-escape = 左括号 \{ 加 { "引号" }
pane-attr-only =
    .label = 只有属性
pane-value-attrs = 有值
    .label = 标签值
pane-attr-multi =
    .label = 第一
       第二
pane-platform = { PLATFORM() }
pane-string-select = { $kind ->
    [book] 书
   *[other] 其他
}
pane-missing-ref = { pane-not-there }
`,
	"locale/zh/messages.ftl": `pane-zh-plain = 简体无地区
pane-zh-vs-en = 简体优先
`,
	"locale/en-US/messages.ftl": `pane-hello = Hello, { $name }!
pane-fallback = English only
pane-both = English
pane-zh-vs-en = English
pane-plural-en = { $n ->
    [one] one thing
   *[other] { $n } things
}
`,
	"locale/it-IT/messages.ftl": `pane-it = Ciao
`,
}

func TestFluentSyntax(t *testing.T) {
	p := openL10nPlugin(t, l10nMessages)
	cases := []struct {
		id   string
		args map[string]any
		want string
	}{
		{"pane-hello", map[string]any{"name": "世界"}, "你好，世界！"},
		{"pane-multiline", nil, "第一行\n第二行"},
		{"pane-count", map[string]any{"n": 1}, "1 条"},
		{"pane-count", map[string]any{"n": 3}, "3 条"},
		{"pane-exact", map[string]any{"n": 0}, "零"},
		{"pane-exact", map[string]any{"n": 5}, "非零"},
		{"pane-msgref", nil, "参见 只有中文 与 品牌名 和 短名"},
		{"pane-escape", nil, "左括号 { 加 引号"},
		{"pane-platform", nil, ftlPlatform()},
		{"pane-string-select", map[string]any{"kind": "book"}, "书"},
		{"pane-string-select", map[string]any{"kind": "magazine"}, "其他"},
		{"pane-missing-ref", nil, "pane-not-there"},
		{"pane-plural-en", map[string]any{"n": 1}, "one thing"},
		{"pane-plural-en", map[string]any{"n": 4}, "4 things"},
	}
	for _, c := range cases {
		got, _ := p.l10n(c.id, c.args)
		if got != c.want {
			t.Errorf("l10n(%q, %v) = %q, want %q", c.id, c.args, got, c.want)
		}
	}

	value, attrs := p.l10n("pane-attrs", nil)
	if value != "" {
		t.Errorf("pane-attrs value = %q", value)
	}
	if attrs["label"] != "标签" || attrs["tooltip"] != "提示" {
		t.Errorf("pane-attrs attrs = %v", attrs)
	}
	value, attrs = p.l10n("pane-attr-only", nil)
	if value != "" || attrs["label"] != "只有属性" {
		t.Errorf("pane-attr-only = %q %v", value, attrs)
	}
	value, attrs = p.l10n("pane-value-attrs", nil)
	if value != "有值" || attrs["label"] != "标签值" {
		t.Errorf("pane-value-attrs = %q %v", value, attrs)
	}
	value, attrs = p.l10n("pane-attr-multi", nil)
	if value != "" || attrs["label"] != "第一\n第二" {
		t.Errorf("pane-attr-multi = %q %v", value, attrs)
	}
	if value, attrs := p.l10n("no-such-message", nil); value != "no-such-message" || attrs != nil {
		t.Errorf("missing = %q %v", value, attrs)
	}
	if value, attrs := p.l10n("", nil); value != "" || attrs != nil {
		t.Errorf("empty id = %q %v", value, attrs)
	}
}

func TestFluentLanguageFallback(t *testing.T) {
	p := openL10nPlugin(t, l10nMessages)
	cases := map[string]string{
		"pane-both":     "中文",
		"pane-zh-vs-en": "中文优先",
		"pane-fallback": "English only",
		"pane-zh-plain": "简体无地区",
		"pane-it":       "Ciao",
	}
	for id, want := range cases {
		if got, _ := p.l10n(id, nil); got != want {
			t.Errorf("l10n(%q) = %q, want %q", id, got, want)
		}
	}

	only := openL10nPlugin(t, map[string]string{
		"locale/fr-FR/messages.ftl": "pane-fr = Bonjour\n",
	})
	if got, _ := only.l10n("pane-fr", nil); got != "Bonjour" {
		t.Errorf("first available language = %q", got)
	}

	none := openL10nPlugin(t, nil)
	if got, _ := none.l10n("pane-hello", nil); got != "pane-hello" {
		t.Errorf("no locale = %q", got)
	}
}

var l10nProperties = map[string]string{
	"locale/zh-CN/strings.properties": `# 注释
menu-title=中文菜单
greet=你好，%S
greet2=再见 %1$S 和 %2$S
`,
	"locale/en-US/strings.properties": `menu-title=English menu
only-en=Only English
`,
}

func TestPropertiesBundle(t *testing.T) {
	p := openL10nPlugin(t, l10nProperties)
	checks := []struct{ code, want string }{
		{`Services.strings.createBundle("chrome://l10n@test/locale/strings.properties").GetStringFromName("menu-title")`, "中文菜单"},
		{`Services.strings.createBundle("chrome://l10n@test/locale/strings.properties").GetStringFromName("missing-key")`, "missing-key"},
		{`Services.strings.createBundle("chrome://l10n@test/locale/strings.properties").formatStringFromName("greet", ["世界"])`, "你好，世界"},
		{`Services.strings.createBundle("chrome://l10n@test/locale/strings.properties").formatStringFromName("greet2", ["A", "B"])`, "再见 A 和 B"},
		{`Zotero.Intl.getString("only-en")`, "Only English"},
		{`Zotero.Intl.getString("menu-title")`, "中文菜单"},
		{`Zotero.Intl.strings["only-en"]`, "Only English"},
		{`Zotero.Intl.getString("nope-key")`, "nope-key"},
	}
	for _, c := range checks {
		if got := evalString(t, p, c.code); got != c.want {
			t.Errorf("%s = %q, want %q", c.code, got, c.want)
		}
	}
	if got := evalString(t, p, `String(Services.strings.createBundle("chrome://l10n@test/locale/absent.properties").GetStringFromName("x"))`); got != "x" {
		t.Errorf("absent bundle = %q", got)
	}
}

func TestLocalizationShim(t *testing.T) {
	p := openL10nPlugin(t, l10nMessages)
	checks := []struct{ code, want string }{
		{`new Localization([], true).formatValueSync("pane-hello", { name: "世界" })`, "你好，世界！"},
		{`new Localization([], true).formatValueSync("missing-id")`, "missing-id"},
		{`new Localization(["whatever.ftl"], true).formatValueSync("pane-zh-only")`, "只有中文"},
		{`JSON.stringify(new Localization([], true).formatMessagesSync([{ id: "pane-hello", args: { name: "世界" } }, { id: "pane-attrs" }]))`,
			`[{"id":"pane-hello","value":"你好，世界！","attributes":null},{"id":"pane-attrs","value":"","attributes":[{"name":"label","value":"标签"},{"name":"tooltip","value":"提示"}]}]`},
		{`String(document.l10n === window.document.l10n)`, "true"},
	}
	for _, c := range checks {
		if got := evalString(t, p, c.code); got != c.want {
			t.Errorf("%s = %q, want %q", c.code, got, c.want)
		}
	}

	if got := evalString(t, p, `
		var el = document.createElement("label");
		document.l10n.setAttributes(el, "pane-attrs");
		el.getAttribute("label") + "|" + el.getAttribute("tooltip")`); got != "标签|提示" {
		t.Errorf("setAttributes = %q", got)
	}
	if got := evalString(t, p, `
		var el = document.createElement("label");
		document.l10n.setAttributes(el, "pane-attrs");
		JSON.stringify(document.l10n.getAttributes(el))`); got != `{"label":"标签","tooltip":"提示"}` {
		t.Errorf("getAttributes = %q", got)
	}
	if got := evalString(t, p, `
		var el = document.createElement("label");
		document.l10n.setAttributes(el, "pane-attrs.label");
		el.getAttribute("label") + "|" + el.getAttribute("tooltip")`); got != "标签|null" {
		t.Errorf("setAttributes single = %q", got)
	}
	if got := evalString(t, p, `
		var el = document.createElement("span");
		el.setAttribute("data-l10n-id", "pane-zh-only");
		document.l10n.translateElements([el]);
		el.textContent`); got != "只有中文" {
		t.Errorf("translateElements = %q", got)
	}
	if got := evalString(t, p, `
		var root = document.createElement("div");
		var child = document.createElement("span");
		child.setAttribute("data-l10n-id", "pane-zh-only");
		root.appendChild(child);
		document.l10n.connectRoot(root);
		child.textContent`); got != "只有中文" {
		t.Errorf("connectRoot = %q", got)
	}
	if got := evalString(t, p, `
		var el = document.createElement("span");
		el.setAttribute("data-l10n-id", "pane-attrs");
		el.setAttribute("data-l10n-attrs", "label");
		document.l10n.translateFragment(el);
		el.getAttribute("label") + "|" + el.textContent`); got != "标签|" {
		t.Errorf("translateFragment = %q", got)
	}
}

func TestRealPluginL10n(t *testing.T) {
	linter := openPlugin(t, "linter", newMemLibrary())
	t.Cleanup(linter.Close)
	text, _ := linter.l10n("linter-field-abbr", nil)
	t.Logf("linter l10n: linter-field-abbr = %q", text)
	if text != "缩写" {
		t.Fatalf("linter-field-abbr = %q, want 缩写", text)
	}
	js := evalString(t, linter, `new Localization([], true).formatValueSync("linter-field-abbr")`)
	t.Logf("linter JS Localization: %q", js)
	if js != "缩写" {
		t.Fatalf("JS linter-field-abbr = %q", js)
	}
	if !strings.ContainsAny(text, "缩写") {
		t.Errorf("text is not Chinese: %q", text)
	}

	shortdoi := openPlugin(t, "shortdoi", newMemLibrary())
	t.Cleanup(shortdoi.Close)
	label := evalString(t, shortdoi, `Services.strings.createBundle("chrome://zoteroshortdoi/locale/zoteroshortdoi.properties").GetStringFromName("shortdoi-menu-label")`)
	t.Logf("shortdoi properties: shortdoi-menu-label = %q", label)
	if label != "Manage DOIs" {
		t.Errorf("shortdoi-menu-label = %q", label)
	}
	tools := evalString(t, shortdoi, `Zotero.Intl.getString("shortdoi-preferences-label")`)
	t.Logf("shortdoi Zotero.Intl: shortdoi-preferences-label = %q", tools)
	if tools != "DOI Manager Preferences…" {
		t.Errorf("shortdoi-preferences-label = %q", tools)
	}
}

func TestFluentRegisteredLocalePaths(t *testing.T) {
	bootstrap := `function startup() {}
function shutdown() {}
var aomStartup = Components.classes["@mozilla.org/addons/addon-manager-startup;1"].getService(Components.interfaces.amIAddonManagerStartup);
aomStartup.registerChrome(Services.io.newURI("gotero-xpi://l10n@test/manifest.json"), [
  ["locale", "l10npkg", "zh-CN", "resources/zh-CN/"]
]);`
	files := map[string]string{
		"resources/zh-CN/reg.ftl": "pane-reg = 注册路径\n",
		"chrome.manifest":         "locale l10npkg zh-CN res/zh-CN/\n",
		"res/zh-CN/man.ftl":       "pane-man = 清单路径\n",
	}
	p := openL10nPluginWith(t, bootstrap, files)
	if got, _ := p.l10n("pane-reg", nil); got != "注册路径" {
		t.Errorf("bootstrap 注册路径 = %q", got)
	}
	if got, _ := p.l10n("pane-man", nil); got != "清单路径" {
		t.Errorf("chrome.manifest 注册路径 = %q", got)
	}
}

func TestLocalizationAsync(t *testing.T) {
	p := openL10nPlugin(t, l10nMessages)
	evalString(t, p, `new Localization([], true).formatMessages([{ id: "pane-zh-only" }]).then(function (messages) { globalThis.msg = messages[0].value; })`)
	waitGlobal(t, p, "msg", "只有中文")
	evalString(t, p, `new Localization([], true).formatValue("pane-zh-only").then(function (value) { globalThis.val = value; })`)
	waitGlobal(t, p, "val", "只有中文")
	evalString(t, p, `new Localization([], true).formatValues(["pane-zh-only"]).then(function (values) { globalThis.vals = values.join(","); })`)
	waitGlobal(t, p, "vals", "只有中文")
	evalString(t, p, `document.l10n.formatValue("pane-zh-only").then(function (value) { globalThis.domVal = value; })`)
	waitGlobal(t, p, "domVal", "只有中文")
	evalString(t, p, `document.l10n.formatValues(["pane-zh-only"]).then(function (values) { globalThis.domVals = values.join(","); })`)
	waitGlobal(t, p, "domVals", "只有中文")
	if got := evalString(t, p, `var l = new Localization([], true); l.addResourceIds(["a.ftl", "b.ftl"]); l.removeResourceIds(["a.ftl"]); l.resourceIds.join(",")`); got != "b.ftl" {
		t.Errorf("resourceIds = %q", got)
	}
}
