package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/wordint"
)

func testWordCiteSample(a *App) *wordCiteDialog {
	d := newWordCiteDialog(a, []wordint.CitationDialogItem{
		{ItemID: 1, Creators: "Vaswani 等", Year: "2017", Locator: "3", Label: "page", Title: "Attention Is All You Need"},
	})
	d.setRows([]wordCiteRow{
		{id: 1, title: "Attention Is All You Need", creators: "Vaswani 等", year: "2017", container: "NeurIPS"},
		{id: 2, title: "Large Language Models are Zero-Shot Reasoners", creators: "Kojima 等", year: "2022", container: "NeurIPS"},
		{id: 3, title: "Retrieval-Augmented Generation for Knowledge-Intensive NLP Tasks", creators: "Lewis 等", year: "2020", container: "NeurIPS"},
	})
	return d
}

func testWordPrefsSample(t *testing.T, a *App) *wordPrefsDialog {
	t.Helper()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	a.loadStyles()
	styles := a.wordPrefsStyles(context.Background())
	id := ""
	for _, st := range styles {
		if st.class == "note" {
			id = st.id
			break
		}
	}
	if id == "" {
		t.Fatal("no note style bundled")
	}
	return newWordPrefsDialog(a, wordint.DocPrefs{FieldType: wordint.FieldTypeField, NoteType: wordint.NoteFootnote}, styles, id, "zh-CN", false)
}

func testWordBibSample(a *App) *wordBibDialog {
	return newWordBibDialog(a, []wordint.BibEditEntry{
		{
			ID:     "1",
			Text:   "Vaswani A, Shazeer N, 等. Attention is all you need[C]. 2017.",
			Custom: "Vaswani A, Shazeer N, 等. Attention is all you need[C]. 2017 (edited).",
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
	})
}

func wordDlgThemeView(a *App, view func(), seen **ui.Theme) func() {
	return a.wordDlgRoot(func() {
		c := ui.Current()
		ui.Watch(func() bool { return c.Theme().Dark }, func(bool, bool) { *seen = c.Theme() })
		view()
	})
}

func TestWordCiteDialogP7UI(t *testing.T) {
	a := prefsTestApp(t)
	d := testWordCiteSample(a)

	var seenTheme *ui.Theme
	tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 640, 400)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != s.Hex("#1d3557") {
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

	// Clicking a result row keeps the keyboard focus on the search field.
	if err := tt.Click("Large Language Models are Zero-Shot Reasoners"); err != nil {
		t.Fatalf("click row: %v", err)
	}
	tt.Frame()
	if d.sel.Peek() != 2 {
		t.Fatalf("sel = %d, want 2", d.sel.Peek())
	}
	tt.Type("zz")
	tt.Frame()
	if d.input.Peek() != "zz" {
		t.Fatalf("input = %q, focus left the search field", d.input.Peek())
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
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// No-results empty state.
	d.input.Set("diffusion 2030")
	d.setRows(nil)
	tt.Frame()
	for _, want := range []string{"文库里没有「diffusion 2030」", "换个词试试。"} {
		if !tt.HasText(want) {
			t.Fatalf("missing no-results text %q: %v", want, tt.Texts())
		}
	}

	// Dark mode theme check.
	tt.SetDark(true)
	tt.Frame()
	if seenTheme == nil || !seenTheme.Dark || seenTheme.Accent != s.Hex("#9db8dc") {
		t.Fatalf("expected dark styledTheme accent #9db8dc, got %+v", seenTheme)
	}
}

func TestWordPrefsDialogP7UI(t *testing.T) {
	a := prefsTestApp(t)
	d := testWordPrefsSample(t, a)

	var seenTheme *ui.Theme
	tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 520, 520)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != s.Hex("#1d3557") {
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
	tt := newV1Tester(t, wordDlgThemeView(a, d.view, &seenTheme), 680, 460)
	tt.Frame()

	if seenTheme == nil || seenTheme.Accent != s.Hex("#1d3557") {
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
	cite := newWordCiteDialog(a, []wordint.CitationDialogItem{
		{ItemID: 1, Creators: "Vaswani et al.", Year: "2017", Locator: "3", Label: "page", Title: "Attention Is All You Need"},
	})
	cite.setRows([]wordCiteRow{
		{id: 1, title: "Attention Is All You Need", creators: "Vaswani et al.", year: "2017", container: "NeurIPS"},
	})
	ttCite := newV1Tester(t, a.wordDlgRoot(cite.view), 640, 400)
	ttCite.Frame()
	assertNoHan("cite", ttCite.Texts())

	// Cite no-results state.
	cite.input.Set("diffusion 2030")
	cite.setRows(nil)
	ttCite.Frame()
	assertNoHan("cite-empty", ttCite.Texts())

	// Prefs dialog (use English sample styles & en-US locale to test UI chrome).
	prefs := newWordPrefsDialog(a, wordint.DocPrefs{FieldType: wordint.FieldTypeField, NoteType: wordint.NoteFootnote}, []wordPrefsStyle{
		{id: "apa", title: "American Psychological Association 7th edition", class: "in-text"},
		{id: "chicago-notes", title: "Chicago Manual of Style 18th edition (notes and bibliography)", class: "note"},
	}, "chicago-notes", "en-US", false)
	ttPrefs := newV1Tester(t, a.wordDlgRoot(prefs.view), 520, 520)
	ttPrefs.Frame()
	assertNoHan("prefs", ttPrefs.Texts())

	// Bib dialog (use English sample data).
	bib := newWordBibDialog(a, []wordint.BibEditEntry{
		{ID: "1", Text: "Vaswani A. Attention is all you need. 2017.", Custom: "Vaswani A. Edited. 2017."},
		{ID: "2", Text: "Lewis P. Retrieval-augmented generation. 2020.", Omitted: true},
	})
	ttBib := newV1Tester(t, a.wordDlgRoot(bib.view), 680, 460)
	ttBib.Frame()
	assertNoHan("bib", ttBib.Texts())
}

func TestWordPluginVisibleInCiteSettings(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneCite
	tt := newV1Tester(t, a.settingsView, 920, 760)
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
	outDir := filepath.Join("..", "..", "screenshots")
	a := prefsTestApp(t)
	open := func(view func(), w, h float32) *ui.Tester {
		tt := newV1Tester(t, a.wordDlgRoot(view), w, h)
		tt.SetScale(2)
		return tt
	}
	shots := func(tt *ui.Tester, name string) {
		st2cShot(t, tt, outDir, name+"-light.png")
		tt.SetDark(true)
		st2cShot(t, tt, outDir, name+"-dark.png")
		tt.SetDark(false)
	}

	cite := testWordCiteSample(a)
	ttCite := open(cite.view, 640, 400)
	shots(ttCite, "wp6-cite")
	cite.input.Set("diffusion 2030")
	cite.setRows(nil)
	st2cShot(t, ttCite, outDir, "wp6-cite-empty-light.png")

	shots(open(testWordPrefsSample(t, a).view, 520, 520), "wp6-wprefs")
	shots(open(testWordBibSample(a).view, 680, 460), "wp6-wbib")
}
