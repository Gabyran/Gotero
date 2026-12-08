package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

func TestWP6ScanBarcodeIconLoads(t *testing.T) {
	svg := icons.Get("scan-barcode")
	if svg == nil {
		t.Fatal("scan-barcode icon is nil")
	}
	if svg == icons.Get("file") {
		t.Fatal("scan-barcode fell back to file icon")
	}
}

func TestWP6LookupTriggerAndPopover(t *testing.T) {
	f := newLibFixture(t)
	if !f.tt.HasText("DOI / 标识符") {
		t.Fatalf("toolbar missing DOI / 标识符 trigger: %v", f.tt.Texts())
	}
	f.click("通过标识符添加条目")
	f.tt.Frame()
	if !f.a.look.open {
		t.Fatalf("lookup popover did not open: %v", f.tt.Texts())
	}
	for _, want := range []string{
		"通过标识符添加条目",
		"支持批量换行粘贴",
		"支持 DOI · ISBN · arXiv ID · PMID · ADS",
		"查找并添加",
	} {
		if !f.tt.HasText(want) {
			t.Fatalf("lookup popover missing %q on empty/single-line input: %v", want, f.tt.Texts())
		}
	}
	f.click("标识符")
	f.tt.Type("not-an-id")
	f.tt.Frame()
	f.click("查找并添加")
	f.tt.Frame()
	if !f.tt.HasText("检索失败") {
		t.Fatalf("expected failure title on invalid identifier: %v", f.tt.Texts())
	}
	if !f.tt.HasText("Gotero 无法在您的输入中找到任何标识符，请验证您的输入，然后重试。") {
		t.Fatalf("expected Gotero error message: %v", f.tt.Texts())
	}
	for _, tx := range f.tt.Texts() {
		if strings.Contains(tx, "gotero ") {
			t.Fatalf("found lowercase gotero in UI text: %q", tx)
		}
	}
}

func TestWP6MultiSelectRightPaneAndActions(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	f.tt.Frame()

	for _, want := range []string{
		"已选择 2 个条目",
		"批量操作",
		"常用操作",
		"打标签…",
		"添加到分类…",
		"复制引文",
		"合并条目…",
		"导出条目…",
		"文献矩阵…",
		"已选清单",
		"Arco de la niebla",
		"Bajo la niebla",
		"仅移入回收站，可随时还原",
		"移到回收站",
	} {
		if !f.tt.HasText(want) {
			t.Fatalf("multi-select pane missing %q: %v", want, f.tt.Texts())
		}
	}

	// Clicking merge on same-type items enters merge pane.
	f.click("合并条目…")
	f.tt.Frame()
	if !f.tt.HasText("合并重复") {
		t.Fatalf("expected merge pane to open: %v", f.tt.Texts())
	}
	f.a.dupAdhoc = nil
	f.a.merge = mergeState{}
	f.a.sig().selID.Set(f.item["ITEMAAAA"])
	f.tt.Frame()

	// Mixed types disable merge button with explanatory tooltip.
	docID, err := f.a.st.CreateItem("document", 0)
	if err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(f.item["ITEMAAAA"])
	f.tt.Frame()
	f.a.lv().chosen.Replace(f.item["ITEMAAAA"], docID)
	f.a.sig().selID.Set(docID)
	f.tt.Frame()
	f.click("合并条目…")
	f.tt.Frame()
	if f.tt.HasText("合并重复") {
		t.Fatalf("mixed types should not enter merge pane: %v", f.tt.Texts())
	}

	// Trash action opens confirmation dialog.
	f.a.lv().chosen.Replace(f.item["ITEMAAAA"], f.item["ITEMBBBB"])
	f.a.sig().selID.Set(f.item["ITEMBBBB"])
	f.tt.Frame()
	f.click("移到回收站")
	f.tt.Frame()
	if !f.tt.HasText("移动到回收站") {
		t.Fatalf("expected trash confirmation dialog: %v", f.tt.Texts())
	}
	f.click("取消")
	f.tt.Frame()
}

func TestWP6MultiSelectOver20AndTrash(t *testing.T) {
	f := newLibFixture(t)
	var ids []int64
	for i := 0; i < 23; i++ {
		id, err := f.a.st.CreateItem("book", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.a.st.SetField(id, "title", fmt.Sprintf("Extra Book %02d", i+1)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	f.a.refreshLibrary(ids[0])
	f.tt.Frame()
	f.a.lv().chosen.Replace(ids...)
	f.a.sig().selID.Set(ids[len(ids)-1])
	f.tt.Frame()
	if !f.tt.HasText("已选择 23 个条目") {
		t.Fatalf("expected 23 items selected: %v", f.tt.Texts())
	}
	if !f.tt.HasText("还有 3 个条目未展开") {
		t.Fatalf("expected overflow footer for >20 items: %v", f.tt.Texts())
	}

	// Trash multi-select shows restore + permanent delete bar.
	if err := f.a.st.TrashItems(ids[:2]); err != nil {
		t.Fatal(err)
	}
	f.a.selectScope("lib", store.CollTrash, trashName)
	f.a.refreshLibrary(ids[0])
	f.tt.Frame()
	f.a.lv().chosen.Replace(ids[:2]...)
	f.a.sig().selID.Set(ids[1])
	f.tt.Frame()
	if !f.tt.HasText("还原到文库中") || !f.tt.HasText("永久删除…") {
		t.Fatalf("trash multi-select missing restore/erase bar: %v", f.tt.Texts())
	}
}
