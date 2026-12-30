package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

func customizerApp(t *testing.T) *App {
	t.Helper()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(i18n.DefaultLocale) })
	a, _ := freshApp(t)
	a.loadStyles()
	return a
}

func openCustomizer(t *testing.T, a *App, styleID string) *ui.Tester {
	t.Helper()
	a.openStyleCustomizer(styleID)
	if a.set.customizer == nil {
		t.Fatalf("customizer did not open: %q", a.setSig().styleMsg.Peek())
	}
	settleApp(a)
	d := a.set.customizer
	tt := newV1Tester(t, func() { a.styleCustomizerView(d) }, 820, 580)
	frames(tt, 3)
	return tt
}

func customizerClick(t *testing.T, a *App, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v (texts %v)", label, err, tt.Texts())
	}
	settleApp(a)
	frames(tt, 3)
}

func chooseAuthorLimit(t *testing.T, a *App, tt *ui.Tester, label string) {
	t.Helper()
	if err := clickPopUp(tt, "作者显示上限"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 30)
	customizerClick(t, a, tt, label)
	frames(tt, 30)
}

func styleByTitle(t *testing.T, a *App, title string) *cite.Style {
	t.Helper()
	list, err := a.st.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(s *cite.Style) bool { return s.Title == title })
	if i < 0 {
		t.Fatalf("style %q is not installed", title)
	}
	return list[i]
}

func TestStyleMenuOffersCustomize(t *testing.T) {
	i18n.SetLocale(i18n.ZhCN)
	defer i18n.SetLocale(i18n.DefaultLocale)
	a, _ := settingsTester(t)
	a.set.pane = paneCite
	tt := newV1Tester(t, a.settingsView, 760, 1400)
	tt.Frame()
	if err := tt.RightClick("Nature"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Menu(); !slices.Equal(got, []string{"自定义样式…", "删除样式…"}) {
		t.Fatalf("menu %v", got)
	}
	tt.CloseMenu()
}

func TestCustomizeStylePreviewsAndSavesACopy(t *testing.T) {
	a := customizerApp(t)
	source := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	original, err := a.st.Get(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	tt := openCustomizer(t, a, source)
	for _, want := range []string{"自定义样式", original.Title, "作者显示上限", "默认：3 位", "姓氏全大写", "期刊名缩写", "显示 DOI", "显示网址", "预览", "原样式保持不变", "另存为新样式"} {
		if !testerHasExact(tt, want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	if !tt.HasText("[1] HINTON G E, OSINDERO S, TEH Y W.") || !tt.HasText("DOI:10.1162/neco.2006.18.7.1527") {
		t.Errorf("preview does not show the original style: %v", tt.Texts())
	}
	chooseAuthorLimit(t, a, tt, "6 位")
	customizerClick(t, a, tt, "姓氏全大写")
	customizerClick(t, a, tt, "期刊名缩写")
	customizerClick(t, a, tt, "显示 DOI")
	customizerClick(t, a, tt, "显示网址")
	if want := "[1] Hinton G E, Osindero S, Teh Y W. A Fast Learning Algorithm for Deep Belief Nets[J]. Neural Comput., 2006, 18(7): 1527-1554."; !tt.HasText(want) {
		t.Errorf("preview misses %q: %v", want, tt.Texts())
	}
	saveTestShot(t, tt, "style-customize.png")
	customizerClick(t, a, tt, "另存为新样式")

	title := original.Title + "（自定义）"
	if got, want := a.setSig().styleMsg.Peek(), "已保存样式“"+title+"”"; got != want {
		t.Errorf("message %q, want %q", got, want)
	}
	if a.set.customizer != nil {
		t.Error("window still open after saving")
	}
	custom := styleByTitle(t, a, title)
	if kept, err := a.st.Get(context.Background(), source); err != nil || kept.XML != original.XML || kept.Title != original.Title {
		t.Errorf("the original style changed: %v", err)
	}
	if hidden := a.hiddenCiteFields(source); len(hidden) != 0 {
		t.Errorf("hidden fields leaked into the original: %v", hidden)
	}

	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle", Title: "Deep learning",
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Yann", LastName: "LeCun"}},
		Extra: map[string]any{"date": "2015", "publicationTitle": "Nature Reviews", "journalAbbreviation": "Nat. Rev.",
			"volume": "521", "pages": "436-444", "language": "en", "DOI": "10.1038/nature14539"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []int64{savedItemID(t, a, saved[0].Key)}
	for id, want := range map[string]string{
		custom.ID: "[1] LeCun Y. Deep learning[J]. Nat. Rev., 2015, 521: 436-444.",
		source:    "[1] LECUN Y. Deep learning[J/OL]. Nature Reviews, 2015, 521: 436-444. DOI:10.1038/nature14539.",
	} {
		if err := a.setQuickCopyFormat(quickCopyFormat{style: id, locale: "zh-CN"}); err != nil {
			t.Fatal(err)
		}
		content, err := a.copyContent(context.Background(), ids, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(content.Text); got != want {
			t.Errorf("%s copies %q, want %q", id, got, want)
		}
	}
}

func TestCustomizeStyleNeedsAnUnusedName(t *testing.T) {
	a := customizerApp(t)
	tt := openCustomizer(t, a, bundledStyleID(t, a, "/nature"))
	a.set.customizer.name.Set("nature")
	customizerClick(t, a, tt, "另存为新样式")
	if !testerHasExact(tt, "已有同名样式，请换一个名称") || a.set.customizer == nil {
		t.Errorf("duplicate name was accepted: %v", tt.Texts())
	}
	a.set.customizer.name.Set("  ")
	tt.Frame()
	if info, ok := tt.AccessByRole(ui.RoleButton, "另存为新样式"); !ok || !info.Disabled {
		t.Error("an empty name can be saved")
	}
}

func TestCustomizingTwiceSuggestsANewName(t *testing.T) {
	a := customizerApp(t)
	for _, want := range []string{"Nature（自定义）", "Nature（自定义 2）"} {
		tt := openCustomizer(t, a, bundledStyleID(t, a, "/nature"))
		if got := a.set.customizer.name.Peek(); got != want {
			t.Fatalf("suggested %q, want %q", got, want)
		}
		customizerClick(t, a, tt, "显示 DOI")
		if !tt.HasText("https://doi.org/10.1162/neco.2006.18.7.1527") {
			t.Errorf("Nature preview has no DOI after turning it on: %v", tt.Texts())
		}
		customizerClick(t, a, tt, "另存为新样式")
		styleByTitle(t, a, want)
	}
}

func TestCustomizerStartsFromFieldsHiddenForTheStyle(t *testing.T) {
	a := customizerApp(t)
	source := bundledStyleID(t, a, "/apa")
	if err := a.setCiteFieldHidden(source, "DOI", true); err != nil {
		t.Fatal(err)
	}
	openCustomizer(t, a, source)
	if d := a.set.customizer; d.doi.Peek() || !d.url.Peek() {
		t.Errorf("doi %v url %v, want false true", d.doi.Peek(), d.url.Peek())
	}
}

func TestStyleCustomizerInEnglish(t *testing.T) {
	a := customizerApp(t)
	i18n.SetLocale(i18n.EnUS)
	tt := openCustomizer(t, a, bundledStyleID(t, a, "/american-medical-association"))
	for _, want := range []string{"Customize Style", "Default: 6, then first 3", "Uppercase family names", "Show DOI", "Save as New Style"} {
		if !testerHasExact(tt, want) {
			t.Errorf("missing %q in %v", want, tt.Texts())
		}
	}
	saveTestShot(t, tt, "style-customize-en.png")
}

func TestStyleCustomizerOpensAsItsOwnWindow(t *testing.T) {
	a := customizerApp(t)
	d, err := a.newStyleCustomizer(bundledStyleID(t, a, "/nature"))
	if err != nil {
		t.Fatal(err)
	}
	a.settingsWin = &mygo.Window{}
	defer func() { a.settingsWin = nil }()
	opts := a.styleCustomizerWindow(d)
	if opts.Modal || opts.Parent != nil {
		t.Fatalf("customizer hangs off the narrower settings window: modal=%v parent=%v", opts.Modal, opts.Parent != nil)
	}
	if opts.Title != "自定义样式" {
		t.Fatalf("window title %q", opts.Title)
	}
}

func TestReopeningTheSameStyleKeepsUnsavedEdits(t *testing.T) {
	a := customizerApp(t)
	nature := bundledStyleID(t, a, "/nature")
	openCustomizer(t, a, nature)
	a.set.customizer.name.Set("Nature 组会用")
	openCustomizer(t, a, nature)
	if got := a.set.customizer.name.Peek(); got != "Nature 组会用" {
		t.Fatalf("reopening replaced the unsaved name with %q", got)
	}
	openCustomizer(t, a, bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric"))
	if got := a.set.customizer.name.Peek(); got == "Nature 组会用" {
		t.Fatal("opening another style showed the first style's window")
	}
}

func TestReturningToAnEarlierStyleKeepsItsWindow(t *testing.T) {
	a := customizerApp(t)
	nature := bundledStyleID(t, a, "/nature")
	national := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	openCustomizer(t, a, nature)
	first := a.set.customizer
	first.name.Set("Nature 组会用")
	openCustomizer(t, a, national)
	second := a.set.customizer
	openCustomizer(t, a, nature)
	if a.set.customizer != first {
		t.Fatalf("returning to the first style opened another customizer named %q", a.set.customizer.name.Peek())
	}
	a.closeStyleCustomizer(first)
	openCustomizer(t, a, national)
	if a.set.customizer != second {
		t.Fatal("closing one customizer forgot the other one")
	}
	openCustomizer(t, a, nature)
	if a.set.customizer == first || a.set.customizer.name.Peek() == "Nature 组会用" {
		t.Fatal("a closed customizer came back with its old edits")
	}
}
