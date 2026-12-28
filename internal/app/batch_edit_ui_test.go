package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

func TestBatchEditEntryPointsCommandPaletteAndMultiContextMenu(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	f := newWP2BLibFixture(t)
	a := f.a

	var foundCmd bool
	for _, cmd := range a.commands() {
		if cmd.ID == "batch-edit" {
			foundCmd = true
			if cmd.Title != "批量编辑字段…" {
				t.Fatalf("command title = %q, want 批量编辑字段…", cmd.Title)
			}
		}
	}
	if !foundCmd {
		t.Fatal("command palette missing batch-edit command")
	}

	f.click("Arco de la niebla")
	singleMenu := wp2bInspectItemMenu(t, f, f.item["ITEMAAAA"])
	if slices.Contains(singleMenu, "批量编辑字段…") {
		t.Fatalf("single-item context menu unexpectedly showed batch edit: %v", singleMenu)
	}

	f.clickWith(ui.Shift, "Cantos de la orilla")
	if a.wp2bChosenLen() != 3 {
		t.Fatalf("expected 3 chosen items, got %d", a.wp2bChosenLen())
	}

	f.rightClick("Bajo la niebla")
	if !f.tt.HasText("批量编辑字段…") {
		t.Fatalf("multi-select context menu missing 批量编辑字段…: %v", f.tt.Texts())
	}
	if err := wp2bChoosePopover(f.tt, "批量编辑字段…"); err != nil {
		t.Fatalf("choose batch edit from menu: %v", err)
	}

	st := batchEditStateOf(a)
	if !st.open || len(st.ids) != 3 {
		t.Fatalf("batch edit did not open for 3 items: open=%v ids=%v", st.open, st.ids)
	}
	if st.field == "citationKey" || st.field == "" {
		t.Fatalf("unexpected default field %q", st.field)
	}

	i18n.SetLocale(i18n.EnUS)
	var foundEn bool
	for _, cmd := range a.commands() {
		if cmd.ID == "batch-edit" && cmd.Title == "Batch Edit Fields…" {
			foundEn = true
		}
	}
	if !foundEn {
		t.Fatalf("command palette did not switch to English title: %+v", a.commands())
	}
	enMenu := wp2bInspectItemMenu(t, f, f.item["ITEMBBBB"])
	if !slices.Contains(enMenu, "Batch Edit Fields…") {
		t.Fatalf("English multi-select menu missing Batch Edit Fields…: %v", enMenu)
	}
}

func TestBatchEditUIDialogPreviewApplyAndUndoFlow(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	f := newWP2BLibFixture(t)
	a := f.a
	ids := []int64{f.item["ITEMAAAA"], f.item["ITEMBBBB"], f.item["ITEMCCCC"]}
	for _, id := range ids {
		if err := a.st.SetField(id, "publisher", "Vallmar Press"); err != nil {
			t.Fatal(err)
		}
	}
	a.wp2bRefreshLibrary(ids[0])

	a.openBatchEdit(ids)
	tt := newV1Tester(t, a.batchEditView, 820, 620)
	frames(tt, 3)

	if !tt.HasText("批量编辑字段") || !tt.HasText("已选 3 个条目") {
		t.Fatalf("batch edit header missing expected texts: %v", tt.Texts())
	}

	if err := tt.Click("目标字段"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("出版社 (publisher)"); err != nil {
		t.Fatalf("select publisher field: %v (texts=%v)", err, tt.Texts())
	}
	tt.Advance(time.Second)

	if err := tt.Click("查找并替换"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)

	if err := tt.Click("查找"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Vallmar")
	if err := tt.Click("替换为"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Editorial Sur")
	frames(tt, 2)

	if !tt.HasText("预计影响 3 个条目") {
		t.Fatalf("preview count missing 预计影响 3 个条目: %v", tt.Texts())
	}
	joined := strings.Join(tt.Texts(), " | ")
	if !strings.Contains(joined, "Vallmar Press") || !strings.Contains(joined, "Editorial Sur Press") {
		t.Fatalf("preview diffs missing before/after text: %s", joined)
	}

	if err := tt.Click("正则表达式"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("查找"); err != nil {
		t.Fatal(err)
	}
	tt.Type("[")
	frames(tt, 2)
	if !tt.HasText("正则") && !tt.HasText("invalid") && !tt.HasText("error") {
		t.Fatalf("expected invalid regex error in preview: %v", tt.Texts())
	}

	tt.Key(0, ui.KeyBackspace)
	if err := tt.Click("正则表达式"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("预计影响 3 个条目") {
		t.Fatalf("preview did not recover after fixing regex: %v", tt.Texts())
	}

	if err := tt.Click("应用更改"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)

	for _, id := range ids {
		d, err := a.st.Detail(id)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, fld := range d.Fields {
			if fld.Name == "publisher" {
				got = fld.Value
				break
			}
		}
		if got != "Editorial Sur Press" {
			t.Fatalf("item %d publisher after apply = %q", id, got)
		}
	}

	if err := tt.Click("撤销上次批量编辑"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)

	for _, id := range ids {
		d, err := a.st.Detail(id)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, fld := range d.Fields {
			if fld.Name == "publisher" {
				got = fld.Value
				break
			}
		}
		if got != "Vallmar Press" {
			t.Fatalf("item %d publisher after undo = %q", id, got)
		}
	}
}

func TestBatchEditOffersConferenceFields(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	for _, tc := range []struct{ field, option string }{
		{"conferenceName", "会议名称 (conferenceName)"},
		{"proceedingsTitle", "会议论文集标题 (proceedingsTitle)"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			a, _ := freshApp(t)
			saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
				{ItemType: "conferencePaper", Title: "Paper one"},
				{ItemType: "conferencePaper", Title: "Paper two"},
			})
			if err != nil {
				t.Fatal(err)
			}
			var ids []int64
			for _, it := range saved {
				id, err := a.st.ItemIDByKey(1, it.Key)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, id)
			}
			a.openBatchEdit(ids)
			tt := newV1Tester(t, a.batchEditView, 820, 620)
			frames(tt, 3)
			if err := tt.Click("目标字段"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if err := tt.Click(tc.option); err != nil {
				t.Fatalf("select %s: %v (texts=%v)", tc.option, err, tt.Texts())
			}
			tt.Advance(time.Second)
			if err := tt.Click("新值"); err != nil {
				t.Fatal(err)
			}
			tt.Type("NeurIPS 2017")
			frames(tt, 2)
			if err := tt.Click("应用更改"); err != nil {
				t.Fatal(err)
			}
			frames(tt, 2)
			for _, id := range ids {
				d, err := a.st.Detail(id)
				if err != nil {
					t.Fatal(err)
				}
				if got := fieldValue(d.Fields, tc.field); got != "NeurIPS 2017" {
					t.Errorf("item %d %s = %q", id, tc.field, got)
				}
			}
		})
	}
}
