package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/importer"
	"gotero/internal/jrank"
	"gotero/internal/langtr"
	"gotero/internal/plugin"
	"gotero/internal/store"
)

func clickPopUp(tt *ui.Tester, label string) error {
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, label); ok {
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
		return nil
	}
	return tt.Click(label)
}

func TestSettingsLanguageSwitchUI(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a, tt := settingsTester(t)
	if !testerHasExact(tt, "语言") {
		t.Fatalf("expected zh-CN section title, got: %v", tt.Texts())
	}
	if !tt.HasText("界面语言") {
		t.Fatalf("expected zh-CN language label, got: %v", tt.Texts())
	}

	// Open language Select via accessibility label and choose English.
	if err := clickPopUp(tt, "界面语言"); err != nil {
		t.Fatalf("click language select: %v", err)
	}
	if err := tt.Click("English"); err != nil {
		t.Fatalf("click English option: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefUILanguage, ""); got != i18n.EnUS {
		t.Fatalf("pref %s = %q, want %q", prefUILanguage, got, i18n.EnUS)
	}
	if got := i18n.Current(); got != i18n.EnUS {
		t.Fatalf("i18n.Current() = %q, want %q", got, i18n.EnUS)
	}
	for _, want := range []string{"Language", "Interface Language", "General", "Cite", "Appearance", "Menu Manager"} {
		if !tt.HasText(want) {
			t.Fatalf("missing English text %q after language switch; texts=%v", want, tt.Texts())
		}
	}

	// Switch back to Simplified Chinese through the now-English Select label.
	if err := clickPopUp(tt, "Interface Language"); err != nil {
		t.Fatalf("click English language select: %v", err)
	}
	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("click zh-CN option: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefUILanguage, ""); got != i18n.ZhCN {
		t.Fatalf("pref %s = %q, want %q", prefUILanguage, got, i18n.ZhCN)
	}
	if !testerHasExact(tt, "语言") || !tt.HasText("常规") {
		t.Fatalf("expected zh-CN UI restored, got: %v", tt.Texts())
	}

	// Switch to Follow System ("auto").
	if err := clickPopUp(tt, "界面语言"); err != nil {
		t.Fatalf("click language select for auto: %v", err)
	}
	if err := tt.Click("跟随系统"); err != nil {
		t.Fatalf("click auto option: %v", err)
	}
	tt.Frame()

	if got := a.st.Pref(prefUILanguage, ""); got != i18n.Auto {
		t.Fatalf("pref %s = %q, want %q", prefUILanguage, got, i18n.Auto)
	}
}

func TestLanguageLiveRefreshMenuColumnsSchema(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a := prefsTestApp(t)
	a.cur = scope{kind: "lib", id: store.CollAll, name: tr(libName)}
	a.colOn = map[string]bool{"title": true, "creators": true, "type": true}
	a.tblCols = a.visibleColumns()

	if got := typeName("journalArticle"); got != "期刊文章" {
		t.Fatalf("zh typeName(journalArticle) = %q", got)
	}
	if got := fieldName("rights"); got != "版权" {
		t.Fatalf("zh fieldName(rights) = %q", got)
	}
	if !strings.Contains(a.statsLine(), "个条目") {
		t.Fatalf("zh statsLine = %q", a.statsLine())
	}

	var applied string
	a.set.applyLang = func(code string) { applied = code }
	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	if applied != i18n.EnUS {
		t.Fatalf("applyLang callback got %q, want %q", applied, i18n.EnUS)
	}

	// Scope name & stats cache refreshed.
	if a.cur.name != "My Library" {
		t.Fatalf("cur.name = %q, want My Library", a.cur.name)
	}
	if !strings.Contains(a.statsLine(), "items") {
		t.Fatalf("en statsLine = %q", a.statsLine())
	}

	// Schema labels follow active locale.
	if got := typeName("journalArticle"); got != "Journal Article" {
		t.Fatalf("en typeName(journalArticle) = %q", got)
	}
	if got := fieldName("rights"); got != "License" {
		t.Fatalf("en fieldName(rights) = %q, want License", got)
	}
	if got := roleName("author"); got != "Author" {
		t.Fatalf("en roleName(author) = %q", got)
	}

	// Visible table columns translated.
	colTitles := map[string]string{}
	for _, c := range a.tblCols {
		colTitles[c.ID] = c.Title
	}
	if colTitles["title"] != "Title" || colTitles["creators"] != "Creator" || colTitles["type"] != "Item Type" {
		t.Fatalf("translated tblCols = %v", colTitles)
	}

	// Menu bar translated and Settings item preserved on macOS/non-Windows.
	bar := a.menuBarItems()
	topLabels := make([]string, 0, len(bar))
	foundSettings := false
	for _, item := range bar {
		topLabels = append(topLabels, item.Label)
		for _, sub := range item.Submenu {
			if sub.Label == "Settings…" {
				foundSettings = true
			}
		}
	}
	joined := strings.Join(topLabels, ",")
	for _, want := range []string{"File", "Edit", "View", "Go", "Tools", "Window", "Help"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing English menu %q in %v", want, topLabels)
		}
	}
	if !foundSettings {
		t.Fatalf("Settings… menu item missing after switching to en-US")
	}

	// Item context menu config keys stay canonical zh-CN while rendering en-US labels.
	a.setMenuItemHidden("复制引文", true)
	if !a.menuEntryHidden("复制引文") {
		t.Fatalf("canonical hidden key not preserved in en-US mode")
	}
}

func TestI18nLayoutNoOverflowOrBlankSelects(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	// 1. Settings General at MinWidth (640): single-line trash auto-empty & file handling checkbox, zero horizontal overflow.
	{
		a := prefsTestApp(t)
		_ = a.installBundledStyles()
		a.loadStyles()
		_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
		a.set.pane = paneGeneral
		tt := ui.NewTester(a.settingsView, 640, 1250)
		tt.Frame()
		for _, singleLine := range []string{
			"Automatically attach associated PDFs and files when saving",
			"Delete items in Trash after",
		} {
			r, ok := tt.Find(singleLine)
			if !ok {
				t.Fatalf("settings general missing %q", singleLine)
			}
			maxH := 24.0
			if singleLine == "Automatically attach associated PDFs and files when saving" {
				maxH = 36
			}
			if float64(r.H) > maxH {
				t.Errorf("settings general %q wrapped awkwardly at w=640: rect=%+v", singleLine, r)
			}
			if r.X+r.W > 640.5 {
				t.Errorf("settings general %q overflowed w=640: rect=%+v", singleLine, r)
			}
		}
	}

	// 2. Settings Tags at MinWidth (640): Separator and Sort dropdowns must show default values, not blank.
	{
		a := prefsTestApp(t)
		a.set.pane = paneTags
		tt := ui.NewTester(a.settingsView, 640, 600)
		tt.Frame()
		for _, want := range []string{"Slash /", "By Name"} {
			if !tt.HasText(want) {
				t.Errorf("settings tags missing default select text %q; texts=%v", want, tt.Texts())
			}
		}
	}

	// 3. Settings Advanced at MinWidth (640): the base directory row title must not be crushed.
	{
		a := prefsTestApp(t)
		a.set.pane = paneAdvanced
		tt := ui.NewTester(a.settingsView, 640, 900)
		tt.Frame()
		r, ok := tt.Find("Linked Attachment Base Directory")
		if !ok {
			t.Fatalf("settings advanced missing base directory row: %v", tt.Texts())
		}
		if r.W < 120 || r.X+r.W > 640.5 {
			t.Errorf("settings advanced base directory title truncated or overflowing: rect=%+v", r)
		}
	}

	// 4. Main window at MinWidth (820): header toolbar and detail pane must stay within 820px with no title/tabs overlap.
	{
		a := prefsTestApp(t)
		a.plugins, _ = plugin.NewHost(filepath.Join(t.TempDir(), "plugins.toml"), t.TempDir())
		a.load()
		id, _ := a.st.CreateItem("journalArticle", 0)
		_ = a.st.SetField(id, "title", "A Comprehensive Study of Native Desktop Reference Management Systems")
		a.refreshLibrary(id)
		a.cur = scope{kind: "lib", id: store.CollAll, name: tr(libName)}
		tt := ui.NewTester(a.view, 820, 720)
		tt.Frame()
		for _, label := range []string{"Notes Hub", "Quick Search", "Info", "Preview"} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("main window w=820 missing %q", label)
			}
			if r.X+r.W > 820.5 {
				t.Errorf("main window w=820 %q overflowed right edge: rect=%+v", label, r)
			}
		}
		// Detail pane tabs row must sit strictly above the editable title (no overlap).
		tabsRect, ok1 := tt.Find("Right Pane")
		titleRect, ok2 := tt.Find("编辑条目标题")
		if ok1 && ok2 && tabsRect.Y+tabsRect.H > titleRect.Y+1 {
			t.Errorf("detail pane tabs (%+v) overlap title (%+v) at w=820", tabsRect, titleRect)
		}
	}
}

func TestAppTrCallsCoveredInEnUSCatalog(t *testing.T) {
	cat := i18n.CatalogFor(i18n.EnUS)
	hasHan := func(s string) bool {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				return true
			}
		}
		return false
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	missing := map[string][]string{}

	checkKey := func(where, key string) {
		if key == "" || (!hasHan(key) && key != "：") {
			return
		}
		if !cat.Has(key) {
			missing[key] = append(missing[key], where)
		}
	}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(".", name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok {
				return true
			}
			pos := fset.Position(call.Pos()).String()
			switch id.Name {
			case "tr", "trf":
				lit, ok := call.Args[0].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if val, err := strconv.Unquote(lit.Value); err == nil {
					checkKey(pos, val)
				}
			case "trCtx":
				if len(call.Args) < 2 {
					return true
				}
				litCtx, ok1 := call.Args[0].(*ast.BasicLit)
				litMsg, ok2 := call.Args[1].(*ast.BasicLit)
				if !ok1 || !ok2 || litCtx.Kind != token.STRING || litMsg.Kind != token.STRING {
					return true
				}
				ctxVal, err1 := strconv.Unquote(litCtx.Value)
				msgVal, err2 := strconv.Unquote(litMsg.Value)
				if err1 == nil && err2 == nil {
					if !cat.Has(ctxVal+"\x04"+msgVal) && !cat.Has(msgVal) {
						checkKey(pos, ctxVal+"\x04"+msgVal)
					}
				}
			}
			return true
		})
	}

	// Also verify table-driven string arrays translated dynamically.
	for _, s := range paneNames {
		checkKey("paneNames", s)
	}
	for _, c := range libColumnDefs {
		checkKey("libColumnDefs:"+c.ID, c.Title)
		checkKey("libColumnDefs:"+c.ID, c.Label)
	}
	for _, s := range itemMenuDefaults {
		checkKey("itemMenuDefaults", s)
	}
	for _, kb := range zoteroKeyBindings {
		checkKey("zoteroKeyBindings:"+kb.cmd, kb.label)
	}
	for _, qm := range quickModes {
		checkKey("quickModes:"+qm.id, qm.label)
	}
	for _, qa := range quickActionDefs {
		checkKey("quickActionDefs:"+qa.Key, qa.Label)
		checkKey("quickActionDefs:"+qa.Key, qa.Tip)
	}
	for _, ap := range accentPresets {
		checkKey("accentPresets:"+ap.Key, ap.Label)
	}
	for _, sp := range jrank.Specs() {
		checkKey("jrank.Specs:"+sp.Key, sp.Title())
	}
	for _, svc := range trServices {
		checkKey("trServices:"+svc.Kind, svc.Name)
		checkKey("trServices:"+svc.Kind+":note", svc.Note)
		for _, f := range svc.Fields {
			checkKey("trServices:"+svc.Kind+":field:"+f.Key, f.Label)
		}
	}
	for _, tg := range langtr.Targets() {
		checkKey("langtr.Targets:"+tg.Code, tg.Name)
	}
	for _, ch := range webdavIntervalChoices {
		checkKey("webdavIntervalChoices", ch.label)
	}
	for k, v := range webdavFieldNames {
		checkKey("webdavFieldNames:"+k, v)
	}

	for k, locs := range missing {
		t.Errorf("missing en-US translation for %q (used at %s)", k, locs[0])
	}
}

func TestEnUSCorePanesHaveNoChineseResidue(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	assertNoHan := func(name string, texts []string) {
		t.Helper()
		for _, s := range texts {
			for _, r := range s {
				if unicode.Is(unicode.Han, r) {
					t.Errorf("%s contains Han text in en-US mode: %q", name, s)
					break
				}
			}
		}
	}

	a := prefsTestApp(t)
	_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
	_ = a.st.SetPref(prefMCPEnabled, "true")

	for _, p := range []struct {
		name string
		pane int
	}{
		{"settingsSync", paneSync},
		{"settingsCapture", paneCapture},
		{"settingsRank", paneRank},
		{"settingsOCR", paneOCR},
		{"settingsBilingual", paneBilingual},
		{"settingsTranslate", paneTranslate},
		{"settingsCited", paneCited},
		{"settingsAdvanced", paneAdvanced},
	} {
		a.set.pane = p.pane
		tt := ui.NewTester(a.settingsView, 920, 760)
		tt.Frame()
		assertNoHan(p.name, tt.Texts())
	}

	// Capture pairing dialog.
	capSt := a.captureState()
	capSt.mu.Lock()
	capSt.activePair = &connector.PairingChallenge{
		PairID:    "pair-i18n",
		Code:      "1234",
		Name:      "Gotero Capture",
		Browser:   "Chrome",
		ExpiresAt: time.Now().Add(2 * time.Minute),
	}
	capSt.mu.Unlock()
	pairTT := ui.NewTester(a.capturePairDialogView, 480, 340)
	pairTT.Frame()
	assertNoHan("capturePairDialog", pairTT.Texts())

	// Migrate confirmation + profile relay section.
	migApp := migrationApp(t)
	migApp.mig.sel = "/tmp/Zotero"
	migApp.mig.probe = importer.Summary{Items: 10}
	migApp.mig.setProfileSummary(importer.ProfileSummary{
		ProfileDir: "/tmp/Profile",
		MappedPrefs: []importer.RelayedPref{
			{TargetKey: "langtr.key.deepl.key", Label: "DeepL 翻译密钥", Secret: true},
		},
		Extensions: []importer.ProfileExtension{
			{ID: "rl@test", Name: "Reading List", PrefCount: 2},
			{ID: "bbt@test", Name: "Better BibTeX", Builtin: true},
		},
	})
	migApp.mig.totalItems = 10
	migApp.mig.step = migStepConfirm
	migTT := ui.NewTester(migApp.migrateView, 680, 560)
	migTT.Frame()
	assertNoHan("migrateConfirm", migTT.Texts())

	// Plugins window.
	xpiApp := xpiTestApp(t)
	plugTT := ui.NewTester(xpiApp.pluginsView, 820, 560)
	plugTT.Frame()
	assertNoHan("pluginsView", plugTT.Texts())

	// About & Updater.
	aboutTT := ui.NewTester(a.aboutView, 520, 440)
	aboutTT.Frame()
	assertNoHan("aboutView", aboutTT.Texts())
}
