//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
)

func TestCreateBibDialogP7StatesAndScreenshots(t *testing.T) {
	// 1. Empty styles state
	aEmpty, _ := freshApp(t)
	savedEmpty, err := aEmpty.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book",
		Title:    "Empty Style Sample",
	}})
	if err != nil {
		t.Fatal(err)
	}
	idEmpty, _ := aEmpty.st.ItemIDByKey(1, savedEmpty[0].Key)
	aEmpty.bib = createBibState{
		open:     true,
		ids:      []int64{idEmpty},
		styleIDs: map[string]string{},
	}
	if !aEmpty.bib.open {
		t.Fatal("expected createBib modal to open in empty-style state")
	}
	et := ui.NewTester(aEmpty.createBibView, 720, 560)
	et.SetScale(2)
	et.Frame()
	for _, want := range []string{"生成参考文献", "还没装引用样式", "打开设置", "取消", "复制"} {
		if !et.HasText(want) {
			t.Fatalf("createBib empty view missing %q; texts=%v", want, et.Texts())
		}
	}
	if info, ok := et.AccessByRole(ui.RoleButton, "复制"); !ok || !info.Disabled {
		t.Fatalf("expected disabled copy button when no styles installed, got %+v ok=%v", info, ok)
	}
	saveTestShot(t, et, "p7-wp4-bib-empty.png")

	// 2. Populated styles: bib mode + cite mode + dark mode
	a, _ := freshApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{
			ItemType: "journalArticle",
			Title:    "Attention is all you need",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
			Extra:    map[string]any{"date": "2017", "publicationTitle": "Advances in Neural Information Processing Systems", "pages": "5998-6008"},
		},
		{
			ItemType: "journalArticle",
			Title:    "数字人文视野下的古籍整理",
			Creators: []connector.Creator{{CreatorType: "author", LastName: "刘"}},
			Extra:    map[string]any{"date": "2021", "publicationTitle": "中国图书馆学报"},
		},
		{
			ItemType: "journalArticle",
			Title:    "医学影像分割综述",
			Creators: []connector.Creator{{CreatorType: "author", LastName: "张"}, {CreatorType: "author", LastName: "李"}},
			Extra:    map[string]any{"date": "2023", "publicationTitle": "中国图象图形学报"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, it := range saved {
		id, _ := a.st.ItemIDByKey(1, it.Key)
		ids = append(ids, id)
	}
	a.imp.bibQuote = func(ctx context.Context, items []map[string]any, styleID string, citation bool) (*cite.Content, error) {
		if citation {
			return &cite.Content{Text: "[1 – 3]", HTML: "<span>[1 – 3]</span>"}, nil
		}
		text := "[1] Vaswani A, 等. Attention is all you need[J]. 2017.\n[2] 刘. 数字人文视野下的古籍整理[J]. 中国图书馆学报, 2021.\n[3] 张, 李. 医学影像分割综述[J]. 中国图象图形学报, 2023."
		return &cite.Content{Text: text, HTML: "<div class=\"csl-entry\">" + text + "</div>"}, nil
	}
	gbID := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	_ = a.st.SetPref("cite.style", gbID)
	a.openCreateBib(ids)
	a.settle()

	// Switch to bibliography mode
	tt := ui.NewTester(a.createBibView, 720, 560)
	tt.SetScale(2)
	tt.Frame()
	if err := tt.Click("参考文献表"); err != nil {
		t.Fatalf("click 参考文献表: %v", err)
	}
	a.settle()
	tt.Frame()

	for _, want := range []string{
		"生成参考文献",
		"用选中的 3 个条目。",
		"样式",
		"最近用过：",
		"生成",
		"正文引注",
		"参考文献表",
		"语言",
		"这个样式固定用中文",
		"预览",
		"复制后可以直接粘贴进 Word",
		"取消",
		"存成 HTML...",
		"复制",
	} {
		if !tt.HasText(want) {
			t.Fatalf("createBib bib view missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveTestShot(t, tt, "p7-wp4-bib-light.png")

	// Dark mode (bibliography mode)
	tt.SetDark(true)
	tt.Frame()
	saveTestShot(t, tt, "p7-wp4-bib-dark.png")

	// Citation mode (light)
	tt.SetDark(false)
	if err := tt.Click("正文引注"); err != nil {
		t.Fatalf("click 正文引注: %v", err)
	}
	a.settle()
	tt.Frame()
	for _, want := range []string{"[1 – 3]", "引注粘贴到正文，参考文献表放文末"} {
		if !tt.HasText(want) {
			t.Fatalf("createBib cite view missing %q; texts=%v", want, tt.Texts())
		}
	}
	saveTestShot(t, tt, "p7-wp4-bib-cite.png")
}
