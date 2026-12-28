package app

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func z11SearchClickPopUp(tt *ui.Tester, label string) error {
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, label); ok {
		tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		return nil
	}
	if info, ok := tt.AccessNamed(label); ok && info.Bounds.W > 0 && info.Bounds.H > 0 {
		tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
		return nil
	}
	return tt.Click(label)
}

func z11SearchHasMenuItem(tt *ui.Tester, label string) bool {
	for _, n := range tt.AccessAll() {
		if (n.Role == ui.RoleMenuItem || n.Role == ui.RoleMenuItemCheckBox || n.Role == ui.RoleMenuItemRadio) && n.Name == label {
			return true
		}
	}
	return false
}

func z11SearchClickMenuItem(tt *ui.Tester, label string) error {
	for _, n := range tt.AccessAll() {
		if (n.Role == ui.RoleMenuItem || n.Role == ui.RoleMenuItemCheckBox || n.Role == ui.RoleMenuItemRadio) && n.Name == label {
			tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
			return nil
		}
	}
	return tt.Click(label)
}

func z11SearchCountChromaticPixels(img *image.RGBA, r ui.Rect) int {
	if img == nil {
		return 0
	}
	ab := img.Bounds()
	x0 := max(int(r.X), ab.Min.X)
	y0 := max(int(r.Y), ab.Min.Y)
	x1 := min(int(r.X+r.W), ab.Max.X)
	y1 := min(int(r.Y+r.H), ab.Max.Y)
	count := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px := img.RGBAAt(x, y)
			hi := max(px.R, max(px.G, px.B))
			lo := min(px.R, min(px.G, px.B))
			if int(hi)-int(lo) >= 24 {
				count++
			}
		}
	}
	return count
}

func z11SearchContainsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestZ11SearchSyntaxHighlightInQuickSearchBar(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	a, _ := searchApp(t)
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(spaceInset)).Children(func() {
				a.quickSearchBar()
			})
		})
	}, 520, 260)
	tt.Frame()

	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("zz:elguera")
	tt.Frame()
	if tt.HasText("创作者: elguera") {
		t.Fatalf("unexpected syntax badge for invalid prefix: %v", tt.Texts())
	}
	inInfo, ok := tt.AccessNamed("快速搜索")
	if !ok {
		t.Fatalf("missing quick-search-input access node")
	}
	plainChroma := z11SearchCountChromaticPixels(tt.Image(), inInfo.Bounds)

	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("by:elguera")
	tt.Frame()
	syntaxChroma := z11SearchCountChromaticPixels(tt.Image(), inInfo.Bounds)
	if syntaxChroma-plainChroma < 25 {
		t.Errorf("expected inline TextRanges accent highlight inside input (plainChroma=%d, syntaxChroma=%d)", plainChroma, syntaxChroma)
	}
	if !tt.HasText("创作者: elguera") {
		t.Fatalf("expected recognized condition badge '创作者: elguera', got texts: %v", tt.Texts())
	}

	tt.Type(" tag:poesía")
	tt.Frame()
	if !tt.HasText("创作者: elguera") || !tt.HasText("标签: poesía") {
		t.Fatalf("expected both condition badges in %v", tt.Texts())
	}

	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Quick Search"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Creator: elguera") || !tt.HasText("Tag: poesía") {
		t.Fatalf("expected localized en-US condition badges, got %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if z11SearchContainsHan(txt) {
			t.Fatalf("leaked Han text %q in en-US quick search UI: %v", txt, tt.Texts())
		}
	}
}

func TestZ11SearchAutocompletePopupAndAdoption(t *testing.T) {
	a, _ := searchApp(t)
	a.setQuickMode(store.ModeTitleCreatorYear)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("tag:")
	tt.Frame()
	if !tt.HasExactText("tag:novela") || !tt.HasExactText("tag:poesía") {
		t.Fatalf("expected tag autocomplete candidates after typing 'tag:', got %v", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasExactText("tag:novela") {
		t.Fatalf("expected Escape to close autocomplete popup, texts=%v", tt.Texts())
	}
	if a.srch.text != "tag:" {
		t.Fatalf("Escape altered typed text to %q", a.srch.text)
	}

	tt.Type("nov")
	tt.Frame()
	if !tt.HasExactText("tag:novela") || tt.HasExactText("tag:poesía") {
		t.Fatalf("expected narrowed tag autocomplete for 'tag:nov', got %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.srch.text != "tag:novela " {
		t.Fatalf("adopted text = %q, want %q", a.srch.text, "tag:novela ")
	}
	if tt.HasExactText("tag:novela") {
		t.Fatalf("expected autocomplete popup closed after Enter adoption, got %v", tt.Texts())
	}
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos", "La sombra del relojero"}) {
		t.Fatalf("filtered titles after adopting tag:novela in ModeTitleCreatorYear = %v", got)
	}

	if err := tt.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("by:elg")
	tt.Frame()
	if !tt.HasExactText("by:Elguera") {
		t.Fatalf("expected creator autocomplete 'by:Elguera', got %v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.srch.text != "by:Elguera " {
		t.Fatalf("Tab adopted text = %q, want %q", a.srch.text, "by:Elguera ")
	}
	if got := shownTitles(a); !slices.Equal(got, []string{"Geografía de la niebla"}) {
		t.Fatalf("filtered titles after adopting by:Elguera = %v", got)
	}

	checkSuggest := func(typed, want string) {
		t.Helper()
		a.setQuickText("")
		a.runFilter()
		tt.Frame()
		if err := tt.Click("快速搜索"); err != nil {
			t.Fatal(err)
		}
		tt.Type(typed)
		tt.Frame()
		joined := strings.Join(tt.Texts(), "\n")
		if !strings.Contains(joined, want) {
			t.Fatalf("typing %q did not offer %q in autocomplete; texts=%v", typed, want, tt.Texts())
		}
	}
	checkSuggest("cr", "creator is")
	checkSuggest("added ", "added between")
	checkSuggest("number ", "number of tags between")
	checkSuggest("type:jou", "type:journalArticle")
}

func TestZ11SearchAdvancedCollectionSubmenuAndOriginalDate(t *testing.T) {
	a, _ := searchApp(t)
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := a.st.PutObject(ctx, fixtureLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "COLLPOSG", map[string]any{"name": "Posguerra", "parentCollection": "COLLPOES"})
	put(sync.TypeCollection, "COLLENSY", map[string]any{"name": "Ensayo"})
	put(sync.TypeItem, "ITEMPOSG", map[string]any{
		"itemType": "book", "title": "Poema de posguerra", "date": "1956",
		"collections":  []any{"COLLPOSG"},
		"dateAdded":    "2024-01-01 00:00:00",
		"dateModified": "2024-01-01 00:00:00",
	})
	put(sync.TypeItem, "ITEMORIG", map[string]any{
		"itemType": "book", "title": "Manuscrito antiguo", "date": "2015",
		"extra":        "Original Date: 1859-11-24",
		"dateAdded":    "2024-01-01 00:00:00",
		"dateModified": "2024-01-01 00:00:00",
	})
	a.load()
	a.initAdvanced("")

	tt := newV1Tester(t, a.advView, 720, 560)
	tt.Frame()

	if err := z11SearchClickPopUp(tt, "条件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("分类"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	if err := z11SearchClickPopUp(tt, "值"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !z11SearchHasMenuItem(tt, "Ensayo") || !z11SearchHasMenuItem(tt, "Poesía") {
		t.Fatalf("expected top-level collection menu items Ensayo and Poesía, access=%+v", tt.AccessAll())
	}
	if z11SearchHasMenuItem(tt, "Posguerra") {
		t.Fatalf("did not expect child collection Posguerra flattened at top level before opening Poesía submenu")
	}
	if err := z11SearchClickMenuItem(tt, "Poesía"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !z11SearchHasMenuItem(tt, "Posguerra") {
		t.Fatalf("expected child collection Posguerra inside Poesía submenu, texts=%v", tt.Texts())
	}
	if err := z11SearchClickMenuItem(tt, "Posguerra"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "Poema de posguerra" {
		t.Fatalf("selecting subcollection Posguerra got results %+v, want Poema de posguerra", a.srch.adv.results)
	}

	if err := z11SearchClickPopUp(tt, "条件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("原出版日期"); err != nil {
		t.Fatalf("expected Original Date ('原出版日期') in advanced search fields: %v", err)
	}
	tt.Frame()
	if err := z11SearchClickPopUp(tt, "运算符"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("早于"); err != nil {
		t.Fatalf("expected date operator '早于' for Original Date: %v", err)
	}
	tt.Frame()
	if err := tt.Click("值"); err != nil {
		t.Fatal(err)
	}
	tt.Type("1900")
	tt.Advance(advSearchDelay + 30*time.Millisecond)
	tt.Frame()
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "Manuscrito antiguo" {
		t.Fatalf("Original Date isBefore 1900 got results %+v, want Manuscrito antiguo", a.srch.adv.results)
	}
}

func TestZ11SearchAutocompleteLargeCatalogAndInvalidCmpNotHighlighted(t *testing.T) {
	a, _ := searchApp(t)
	ctx := context.Background()
	for i := 1; i <= 150; i++ {
		key := fmt.Sprintf("ITAB%04d", i)
		last := fmt.Sprintf("Abbot%03d", i)
		tg := fmt.Sprintf("alpha%03d", i)
		data := map[string]any{
			"key":          key,
			"itemType":     "journalArticle",
			"title":        fmt.Sprintf("Early Paper %03d", i),
			"creators":     []any{map[string]any{"creatorType": "author", "firstName": "Alice", "lastName": last}},
			"tags":         []any{map[string]any{"tag": tg}},
			"dateAdded":    "2024-01-01 00:00:00",
			"dateModified": "2024-01-01 00:00:00",
		}
		if err := a.st.PutObject(ctx, fixtureLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	zData := map[string]any{
		"key":          "ITZHANG1",
		"itemType":     "journalArticle",
		"title":        "Quantum Lattice Dynamics",
		"creators":     []any{map[string]any{"creatorType": "author", "firstName": "Wei", "lastName": "Zhang"}},
		"tags":         []any{map[string]any{"tag": "zoology"}},
		"dateAdded":    "2024-01-02 00:00:00",
		"dateModified": "2024-01-02 00:00:00",
	}
	if err := a.st.PutObject(ctx, fixtureLib, sync.TypeItem, &sync.Object{Key: "ITZHANG1", Version: 1, Synced: true, Data: zData}); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.setQuickMode(store.ModeTitleCreatorYear)

	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("by:Zha")
	tt.Frame()
	if !tt.HasExactText("by:Zhang") {
		t.Fatalf("expected 'by:Zhang' in 150+ creator catalog, got texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if a.srch.text != "by:Zhang " {
		t.Fatalf("adopted creator = %q, want %q", a.srch.text, "by:Zhang ")
	}
	if got := shownTitles(a); !slices.Equal(got, []string{"Quantum Lattice Dynamics"}) {
		t.Fatalf("filtered titles for by:Zhang = %v", got)
	}

	a.setQuickText("")
	a.runFilter()
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("creator is Zha")
	tt.Frame()
	if !tt.HasExactText("creator is Zhang") {
		t.Fatalf("expected 'creator is Zhang' in 150+ creator catalog, got texts=%v", tt.Texts())
	}

	a.sig().tags.Set(nil)
	a.setQuickText("")
	a.runFilter()
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("tag:zoo")
	tt.Frame()
	if !tt.HasExactText("tag:zoology") {
		t.Fatalf("expected 'tag:zoology' via SQL fallback in 150+ tag catalog, got texts=%v", tt.Texts())
	}

	a.setQuickText("")
	a.runFilter()
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("plain text")
	tt.Frame()
	inInfo, ok := tt.AccessNamed("快速搜索")
	if !ok {
		t.Fatal("missing quick-search-input access node")
	}
	plainChroma := z11SearchCountChromaticPixels(tt.Image(), inInfo.Bounds)

	a.setQuickText("")
	a.runFilter()
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("title > foo")
	tt.Frame()
	invalidChroma := z11SearchCountChromaticPixels(tt.Image(), inInfo.Bounds)
	if invalidChroma > plainChroma+20 {
		t.Fatalf("expected invalid comparison 'title > foo' NOT to be highlighted above plain baseline (%d), got chroma=%d", plainChroma, invalidChroma)
	}
	if tt.HasText("标题 > foo") {
		t.Fatalf("expected no condition badge for invalid 'title > foo', texts=%v", tt.Texts())
	}
	if parsed := store.ParseQuickSearch("title > foo"); parsed.HasSyntax {
		t.Fatalf("expected invalid comparison 'title > foo' to have HasSyntax==false, got %+v", parsed.Tokens)
	}

	a.setQuickText("")
	a.runFilter()
	tt.Frame()
	if err := tt.Click("快速搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Type("volume > 5")
	tt.Frame()
	validChroma := z11SearchCountChromaticPixels(tt.Image(), inInfo.Bounds)
	if validChroma < plainChroma+15 {
		t.Fatalf("expected valid comparison 'volume > 5' to be highlighted above plain baseline (%d), got chroma=%d", plainChroma, validChroma)
	}
}
