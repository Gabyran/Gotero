//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/wordint"
)

func testWordCiteSample(a *App) *wordCiteDialog {
	return &wordCiteDialog{
		a: a,
		items: []wordint.CitationDialogItem{
			{ItemID: 1, Creators: "Vaswani 等", Year: "2017", Locator: "3", Label: "page", Title: "Attention Is All You Need"},
		},
		active: 0,
		rows: []wordCiteRow{
			{id: 1, title: "Attention Is All You Need", creators: "Vaswani 等", year: "2017", container: "NeurIPS"},
			{id: 2, title: "Large Language Models are Zero-Shot Reasoners", creators: "Kojima 等", year: "2022", container: "NeurIPS"},
			{id: 3, title: "Retrieval-Augmented Generation for Knowledge-Intensive NLP Tasks", creators: "Lewis 等", year: "2020", container: "NeurIPS"},
		},
		sel:  0,
		done: make(chan wordCiteResult, 1),
	}
}

func testWordPrefsSample(t *testing.T, a *App) *wordPrefsDialog {
	t.Helper()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	styles := a.wordPrefsStyles(context.Background())
	sel := 0
	for i, s := range styles {
		if s.class == "note" {
			sel = i
			break
		}
	}
	return &wordPrefsDialog{
		a:           a,
		prefs:       wordint.DocPrefs{FieldType: wordint.FieldTypeField},
		styles:      styles,
		sel:         sel,
		locale:      "zh-CN",
		localeShown: bibLocaleLabel("zh-CN"),
		noteType:    wordint.NoteFootnote,
		auto:        true,
		done:        make(chan wordPrefsResult, 1),
	}
}

func testWordBibSample(a *App) *wordBibDialog {
	entries := []wordint.BibEditEntry{
		{
			ID:     "1",
			Text:   "Vaswani A, Shazeer N, 等. Attention is all you need[C]. 2017.",
			Custom: "Vaswani A, Shazeer N, 等. Attention is all you need[C]. 2017.",
		},
		{
			ID:   "2",
			Text: "Kojima T, 等. Large language models are zero-shot reasoners[C]. 2022.",
		},
		{
			ID:      "3",
			Text:    "Lewis P, 等. Retrieval-augmented generation for knowledge-intensive NLP tasks[C]. 2020.",
			Omitted: true,
		},
		{
			ID:   "4",
			Text: "刘. 数字人文视野下的古籍整理[J]. 2021.",
		},
	}
	plain := make([]string, len(entries))
	for i, e := range entries {
		plain[i] = WordDlgStripRTF(e.Text)
	}
	// Make entry 0 distinct custom text so custom(0) is true and matches screenshot.
	entries[0].Custom = "Vaswani A, Shazeer N, 等. Attention is all you need[C]. 2017 (edited)."
	d := &wordBibDialog{
		a:       a,
		entries: entries,
		plain:   plain,
		sel:     0,
		loaded:  0,
		done:    make(chan wordBibResult, 1),
	}
	d.text = d.display(0)
	return d
}

func TestWordCiteDialogP7UI(t *testing.T) {
	a := prefsTestApp(t)
	d := testWordCiteSample(a)

	var seenTheme *ui.Theme
	tt := ui.NewTester(func(c *ui.Context) {
		d.view(c)
		seenTheme = c.Theme()
	}, 640, 400)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != ui.Hex("#1d3557") {
		t.Fatalf("expected styledTheme accent #1d3557, got %+v", seenTheme)
	}
	for _, want := range []string{
		"Vaswani 等, 2017, p. 3",
		"文库 · 3 条",
		"Attention Is All You Need",
		"Vaswani 等 · 2017 · NeurIPS",
		"选中",
		"插入到 Word",
		"点引文加页码",
		"取消",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing cite dialog text %q: %v", want, tt.Texts())
		}
	}

	// Clicking citation bubble opens locator popover.
	if err := tt.Click("Vaswani 等, 2017, p. 3"); err != nil {
		t.Fatalf("click bubble: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"页码类型", "页码", "前缀", "后缀", "省略作者"} {
		if !tt.HasText(want) {
			t.Fatalf("missing bubble popover text %q: %v", want, tt.Texts())
		}
	}
	d.editing = false

	// No-results empty state.
	d.rows = nil
	d.sel = -1
	d.input = "diffusion 2030"
	tt.Frame()
	for _, want := range []string{"文库里没有「diffusion 2030」", "换个词试试。"} {
		if !tt.HasText(want) {
			t.Fatalf("missing no-results text %q: %v", want, tt.Texts())
		}
	}

	// Dark mode theme check.
	d = testWordCiteSample(a)
	tt.SetDark(true)
	tt.Frame()
	if seenTheme == nil || !seenTheme.Dark || seenTheme.Accent != ui.Hex("#9db8dc") {
		t.Fatalf("expected dark styledTheme accent #9db8dc, got %+v", seenTheme)
	}
}

func TestWordPrefsDialogP7UI(t *testing.T) {
	a := prefsTestApp(t)
	d := testWordPrefsSample(t, a)

	var seenTheme *ui.Theme
	tt := ui.NewTester(func(c *ui.Context) {
		d.view(c)
		seenTheme = c.Theme()
	}, 520, 520)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != ui.Hex("#1d3557") {
		t.Fatalf("expected styledTheme accent #1d3557, got %+v", seenTheme)
	}
	for _, want := range []string{
		"文档设置",
		"只对这份 Word 文档生效。",
		"语言",
		"引文显示为",
		"脚注",
		"尾注",
		"自动更新引文",
		"文档很长时关掉会快一些，改完再点 Refresh",
		"引用双向链接",
		"正文引文与文末参考文献可互相点击跳转，并自动链接 DOI",
		"取消",
		"保存",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing prefs dialog text %q: %v", want, tt.Texts())
		}
	}

	if _, ok := tt.AccessByRole(ui.RoleSwitch, "自动更新引文"); !ok {
		t.Fatalf("expected RoleSwitch for 自动更新引文")
	}
	if _, ok := tt.AccessByRole(ui.RoleSwitch, "引用双向链接"); !ok {
		t.Fatalf("expected RoleSwitch for 引用双向链接")
	}
	if err := tt.Click("引用双向链接"); err != nil {
		t.Fatalf("click 引用双向链接: %v", err)
	}
	tt.Frame()
	if !d.result().BidirectionalLinks {
		t.Fatalf("expected BidirectionalLinks=true after toggle")
	}

	if err := tt.Click("尾注"); err != nil {
		t.Fatalf("click 尾注: %v", err)
	}
	tt.Frame()
	if got := d.result().NoteType; got != wordint.NoteEndnote {
		t.Fatalf("NoteType = %d, want %d", got, wordint.NoteEndnote)
	}

	// Filter styles by query.
	if err := tt.Click("筛选样式"); err != nil {
		t.Fatalf("click filter: %v", err)
	}
	tt.Type("no-such-style-xyz")
	tt.Frame()
	if !tt.HasText("没有匹配的样式") {
		t.Fatalf("expected no matching styles message: %v", tt.Texts())
	}
}

func TestWordBibDialogP7UI(t *testing.T) {
	a := prefsTestApp(t)
	d := testWordBibSample(a)

	var seenTheme *ui.Theme
	tt := ui.NewTester(func(c *ui.Context) {
		d.view(c)
		seenTheme = c.Theme()
	}, 680, 460)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != ui.Hex("#1d3557") {
		t.Fatalf("expected styledTheme accent #1d3557, got %+v", seenTheme)
	}
	for _, want := range []string{
		"编辑参考文献",
		"改这里只影响 Word 里的文末列表，不改文库里的条目。",
		"改过",
		"移除了",
		"这条在 Word 里显示成",
		"从列表移除",
		"改过的这条不再跟着样式自动更新",
		"还原",
		"改了 1 条 · 移除了 1 条",
		"取消",
		"更新到 Word",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing bib dialog text %q: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("还原"); err != nil {
		t.Fatalf("click 还原: %v", err)
	}
	tt.Frame()
	if d.custom(0) {
		t.Fatal("expected entry 0 custom edit to be cleared after 还原")
	}
	if !tt.HasText("移除了 1 条") {
		t.Fatalf("expected updated summary after 还原: %v", tt.Texts())
	}

	if err := tt.Click("从列表移除"); err != nil {
		t.Fatalf("click 从列表移除: %v", err)
	}
	tt.Frame()
	if !d.entries[0].Omitted || !tt.HasText("放回列表") {
		t.Fatalf("expected entry 0 omitted and button changed to 放回列表: %v", tt.Texts())
	}
}

func TestWordDialogsP7EnUSNoHan(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	assertNoHan := func(name string, texts []string) {
		t.Helper()
		for _, s := range texts {
			for _, r := range s {
				if r >= 0x4e00 && r <= 0x9fff {
					t.Fatalf("%s: unexpected Han character in en-US: %q", name, s)
				}
			}
		}
	}

	// Cite dialog (use English sample data).
	cite := &wordCiteDialog{
		a: a,
		items: []wordint.CitationDialogItem{
			{ItemID: 1, Creators: "Vaswani et al.", Year: "2017", Locator: "3", Label: "page", Title: "Attention Is All You Need"},
		},
		active: 0,
		rows: []wordCiteRow{
			{id: 1, title: "Attention Is All You Need", creators: "Vaswani et al.", year: "2017", container: "NeurIPS"},
		},
		sel:  0,
		done: make(chan wordCiteResult, 1),
	}
	ttCite := ui.NewTester(cite.view, 640, 400)
	ttCite.Frame()
	assertNoHan("cite", ttCite.Texts())

	// Cite no-results state.
	cite.rows = nil
	cite.input = "diffusion 2030"
	ttCite.Frame()
	assertNoHan("cite-empty", ttCite.Texts())

	// Prefs dialog (use English sample styles & en-US locale to test UI chrome).
	prefs := &wordPrefsDialog{
		a:     a,
		prefs: wordint.DocPrefs{FieldType: wordint.FieldTypeField},
		styles: []wordPrefsStyle{
			{id: "apa", title: "American Psychological Association 7th edition", class: "in-text"},
			{id: "chicago-notes", title: "Chicago Manual of Style 18th edition (notes and bibliography)", class: "note"},
		},
		sel:         1,
		locale:      "en-US",
		localeShown: bibLocaleLabel("en-US"),
		noteType:    wordint.NoteFootnote,
		auto:        true,
		done:        make(chan wordPrefsResult, 1),
	}
	ttPrefs := ui.NewTester(prefs.view, 520, 520)
	ttPrefs.Frame()
	assertNoHan("prefs", ttPrefs.Texts())

	// Bib dialog (use English sample data).
	bib := &wordBibDialog{
		a: a,
		entries: []wordint.BibEditEntry{
			{ID: "1", Text: "Vaswani A. Attention is all you need. 2017.", Custom: "Vaswani A. Edited. 2017."},
			{ID: "2", Text: "Lewis P. Retrieval-augmented generation. 2020.", Omitted: true},
		},
		plain:  []string{"Vaswani A. Attention is all you need. 2017.", "Lewis P. Retrieval-augmented generation. 2020."},
		sel:    0,
		loaded: 0,
		done:   make(chan wordBibResult, 1),
	}
	bib.text = bib.display(0)
	ttBib := ui.NewTester(bib.view, 680, 460)
	ttBib.Frame()
	assertNoHan("bib", ttBib.Texts())
}

func TestWordPluginVisibleInCiteSettings(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneCite
	tt := ui.NewTester(a.settingsView, 920, 760)
	tt.Frame()
	for _, want := range []string{"文字处理软件", "Microsoft Word 插件"} {
		if !tt.HasText(want) {
			t.Fatalf("settingsCite missing %q: %v", want, tt.Texts())
		}
	}
}

func TestP7WP6Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_P7_WP6_SHOTS") == "" {
		t.Skip("set GOTERO_P7_WP6_SHOTS=1 to write PRD-0007 WP-6 verification screenshots")
	}
	outDir := uxShotsOutDir(t)
	a := prefsTestApp(t)

	// 1. Insert Citation (light, empty, dark)
	cite := testWordCiteSample(a)
	ttCite := uxNewTester(cite.view, 640, 400)
	settle(ttCite, 2)
	uxWriteShot(t, ttCite, outDir, "wp6-cite-light.png")

	ttCite.SetDark(true)
	settle(ttCite, 2)
	uxWriteShot(t, ttCite, outDir, "wp6-cite-dark.png")

	ttCite.SetDark(false)
	cite.rows = nil
	cite.sel = -1
	cite.input = "diffusion 2030"
	settle(ttCite, 2)
	uxWriteShot(t, ttCite, outDir, "wp6-cite-empty-light.png")

	// 2. Document Preferences (light, dark)
	prefs := testWordPrefsSample(t, a)
	ttPrefs := uxNewTester(prefs.view, 520, 520)
	settle(ttPrefs, 2)
	uxWriteShot(t, ttPrefs, outDir, "wp6-wprefs-light.png")

	ttPrefs.SetDark(true)
	settle(ttPrefs, 2)
	uxWriteShot(t, ttPrefs, outDir, "wp6-wprefs-dark.png")

	// 3. Edit Bibliography (light, dark)
	bib := testWordBibSample(a)
	ttBib := uxNewTester(bib.view, 680, 460)
	settle(ttBib, 2)
	uxWriteShot(t, ttBib, outDir, "wp6-wbib-light.png")

	ttBib.SetDark(true)
	settle(ttBib, 2)
	uxWriteShot(t, ttBib, outDir, "wp6-wbib-dark.png")
}
