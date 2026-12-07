package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func essTags(tags ...string) []any {
	out := make([]any, 0, len(tags))
	for _, t := range tags {
		out = append(out, map[string]any{"tag": t})
	}
	return out
}

func essSetTags(t *testing.T, a *App, id int64, tags ...string) {
	t.Helper()
	if err := a.st.EditItem(id, func(d map[string]any) error {
		d["tags"] = essTags(tags...)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a.srch.colors, _ = a.st.TagColors()
	a.loadItemTags()
	a.loadRowExtras(a.sig().items.Peek())
}

func essShow(t *testing.T, f *libFixture, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if !f.a.columnVisible(id) {
			f.a.toggleColumn(id)
		}
	}
	f.tt.Frame()
}

func TestEsTagTexts(t *testing.T) {
	got := essTagTexts([]string{"#方法/机器学习", "普通标签", "#", "#综述", "# 空格"})
	want := []string{"方法/机器学习", "综述", "空格"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("解析 #标签 得到 %v，想要 %v", got, want)
	}
}

func TestEsTagColumnsRender(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	id := f.item["ITEMAAAA"]
	if err := a.st.SetTagColor("narrativa", "#5FB236", 0); err != nil {
		t.Fatal(err)
	}
	essSetTags(t, a, id, "narrativa", "poesía", "#方法/机器学习", "#综述")
	essShow(t, f, "tags", essTagTextKind)
	a.reload()
	f.tt.Frame()
	if !f.tt.HasText("标签") || !f.tt.HasText("#标签") {
		t.Fatalf("表头缺列 %v", f.tt.Texts())
	}
	if !f.tt.HasText("方法/机器学习") || !f.tt.HasText("综述") {
		t.Fatalf("#标签 列没显示去掉 # 的标签 %v", f.tt.Texts())
	}
	if !f.tt.HasText("poesía") {
		t.Fatalf("标签 列没显示普通标签 %v", f.tt.Texts())
	}
}

func TestEsStatusUsesColoredSlashTags(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	first := f.item["ITEMAAAA"]
	second := f.item["ITEMBBBB"]
	for i, c := range []struct{ name, color string }{{"/未读", "#999999"}, {"/已读", "#5FB236"}, {"/在读", "#FF8C19"}} {
		if err := a.st.SetTagColor(c.name, c.color, i); err != nil {
			t.Fatal(err)
		}
	}
	essSetTags(t, a, first, "/未读", "普通")
	if got := a.statusTagOf(first); got != "/未读" {
		t.Fatalf("状态取到 %q", got)
	}
	if got := a.statusTagOf(second); got != "" {
		t.Fatalf("没设状态的条目取到 %q", got)
	}
	needsEssWrites(t, a, first)
	a.setItemStatus([]int64{first}, "/已读")
	if got := a.statusTagOf(first); got != "/已读" {
		t.Fatalf("切换后状态是 %q", got)
	}
	data, err := a.st.ItemData(first)
	if err != nil {
		t.Fatal(err)
	}
	tags := storeTagsOf(data)
	if tags["/未读"] || !tags["/已读"] || !tags["普通"] {
		t.Fatalf("切换状态把标签改坏了 %v", tags)
	}
	a.setItemStatus([]int64{first}, "")
	if got := a.statusTagOf(first); got != "" {
		t.Fatalf("清除后状态是 %q", got)
	}
}

func storeTagsOf(data map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, v := range essTagList(data["tags"]) {
		out[essTagName(v)] = true
	}
	return out
}

func TestEsStatusLinkedWithProgress(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	if err := a.st.SetTagColor("/已读", "#5FB236", 0); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetTagColor("/在读", "#FF8C19", 1); err != nil {
		t.Fatal(err)
	}
	a.srch.colors, _ = a.st.TagColors()
	item := f.item["ITEMAAAA"]
	needsEssWrites(t, a, item)
	a.progressRecord("ATTAAAAA", store.ReadKindPDF, 100, 100)
	if got := a.statusTagOf(item); got != "/已读" {
		t.Fatalf("读完没有自动标已读，状态是 %q", got)
	}
	other := f.item["ITEMBBBB"]
	essSetTags(t, a, other, "/在读")
	att := progressAttachment(t, a, other, "ATTBBBBB", "application/pdf")
	a.progressRecord("ATTBBBBB", store.ReadKindPDF, 100, 100)
	if got := a.statusTagOf(other); got != "/在读" {
		t.Fatalf("手动设的状态被自动覆盖成 %q", got)
	}
	_ = att
	if got := a.statusTagOf(other); got == "" {
		t.Fatal("状态丢了")
	}
}

func TestEsRatingRoundTripAndLegacy(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	a.loadRowExtras(a.sig().items.Peek())
	needsEssWrites(t, a, item)
	a.setItemRating([]int64{item}, 4)
	data, err := a.st.ItemData(item)
	if err != nil {
		t.Fatal(err)
	}
	if v := extraValue(stringField(data["extra"]), essRateKey); v != "4" {
		t.Fatalf("其它字段里存的是 %q", v)
	}
	a.loadRowExtras(a.sig().items.Peek())
	if got := a.ratingOf(item); got != 4 {
		t.Fatalf("读回评级 %d", got)
	}
	a.clickRating(item, 4)
	a.loadRowExtras(a.sig().items.Peek())
	if got := a.ratingOf(item); got != 0 {
		t.Fatalf("再点同一颗星没清除，评级 %d", got)
	}

	essSetTags(t, a, item, "⭐⭐⭐")
	if got := a.ratingOf(item); got != 3 {
		t.Fatalf("旧的星星标签没读成评级 %d", got)
	}
	a.setItemRating([]int64{item}, 5)
	a.loadRowExtras(a.sig().items.Peek())
	if got := a.ratingOf(item); got != 5 {
		t.Fatalf("新评级 %d", got)
	}
	data, _ = a.st.ItemData(item)
	if storeTagsOf(data)["⭐⭐⭐"] {
		t.Fatalf("旧的星星标签没清掉 %v", data["tags"])
	}
}

func stringField(v any) string {
	s, _ := v.(string)
	return s
}

func TestEsRatingSortAndFilter(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	low := f.item["ITEMBBBB"]
	high := f.item["ITEMCCCC"]
	needsEssWrites(t, a, low)
	a.setItemRating([]int64{low}, 2)
	a.setItemRating([]int64{high}, 5)
	a.sort, a.desc = essRatingKind, true
	a.reload()
	f.tt.Frame()
	if len(a.sig().items.Peek()) == 0 || a.sig().items.Peek()[0].ID != high {
		t.Fatalf("评级倒序第一位不是 5 星 %v", rowTitles(a))
	}
	a.ess.filter = 5
	a.loadRowExtras(a.sig().items.Peek())
	a.runFilter()
	if len(a.sig().items.Peek()) != 1 || a.sig().items.Peek()[0].ID != high {
		t.Fatalf("按 5 星筛选得到 %v", rowTitles(a))
	}
	a.ess.filter = -2
	a.runFilter()
	for _, r := range a.sig().items.Peek() {
		if r.ID == low || r.ID == high {
			t.Fatalf("未评级筛选里出现了评过级的条目 %v", rowTitles(a))
		}
	}
	a.ess.filter = 0
	a.runFilter()
}

func TestEsRemarkInExtra(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	if err := a.st.SetField(item, "extra", "rate: 3\n备注: 别的"); err != nil {
		t.Fatal(err)
	}
	a.loadRowExtras(a.sig().items.Peek())
	needsEssWrites(t, a, item)
	if err := a.setRemark(item, "方法可复现，适合作为实验基线"); err != nil {
		t.Fatal(err)
	}
	data, _ := a.st.ItemData(item)
	extra := stringField(data["extra"])
	if v := extraValue(extra, essRemarkKey); v != "方法可复现，适合作为实验基线" {
		t.Fatalf("简记存的是 %q", v)
	}
	if v := extraValue(extra, essRateKey); v != "3" {
		t.Fatalf("写简记把评级弄丢了 %q", extra)
	}
	if !strings.Contains(extra, "备注: 别的") {
		t.Fatalf("写简记弄丢了别的行 %q", extra)
	}
	if got := a.remarkOf(item); got != "方法可复现，适合作为实验基线" {
		t.Fatalf("读回简记 %q", got)
	}
	if err := a.setRemark(item, ""); err != nil {
		t.Fatal(err)
	}
	data, _ = a.st.ItemData(item)
	extra = stringField(data["extra"])
	if extraValue(extra, essRemarkKey) != "" || !strings.Contains(extra, "rate: 3") {
		t.Fatalf("清空简记后 %q", extra)
	}
}

func TestEsRemarkDoubleClickEdit(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	item := f.item["ITEMAAAA"]
	needsEssWrites(t, a, item)
	if err := a.setRemark(item, "先记一句"); err != nil {
		t.Fatal(err)
	}
	essShow(t, f, essRemarkKind)
	a.reload()
	f.tt.Frame()
	if !f.tt.HasText("先记一句") {
		t.Fatalf("简记列没显示 %v", f.tt.Texts())
	}
	r := f.find("先记一句")
	f.tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	f.tt.ClickCount(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 2)
	f.tt.Frame()
	if a.ess.remID != item {
		t.Fatalf("双击没进入编辑 remID=%d", a.ess.remID)
	}
	f.tt.Type("，补一句")
	f.tt.Frame()
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	got := a.remarkOf(item)
	if !strings.Contains(got, "补一句") {
		t.Fatalf("编辑后简记是 %q", got)
	}
	if a.ess.remID != 0 {
		t.Fatalf("回车后还在编辑 remID=%d", a.ess.remID)
	}
}

func TestEsViewGroupsSaveSwitchRenameDelete(t *testing.T) {
	a := emptyApp(t)
	if !a.columnVisible("title") {
		t.Fatal("标题列该一直显示")
	}
	essShowApp(t, a, "tags", essRatingKind)
	a.setColLayout([]string{"tags", "title", "creators", "date", "type", progressKind, essRatingKind}, map[string]float32{"title": 200})
	a.tblCols = a.visibleColumns()
	a.openViewGroupDialog("save", "")
	a.lv().vgName.Set("阅读")
	a.commitViewGroupDialog()
	if len(a.ess.vgs) != 1 || a.ess.vgs[0].Name != "阅读" || a.ess.vgCur != "阅读" {
		t.Fatalf("保存视图组 %+v cur=%q", a.ess.vgs, a.ess.vgCur)
	}

	a.toggleColumn("tags")
	a.toggleColumn(essRatingKind)
	a.setColLayout(a.colLayout().Order, map[string]float32{"title": 120})
	a.applyViewGroup("阅读")
	if !a.columnVisible("tags") || !a.columnVisible(essRatingKind) {
		t.Fatalf("切换视图后列没回来 %v", a.colOn)
	}
	if got := a.colLayout().Widths["title"]; got != 200 {
		t.Fatalf("宽度没恢复 %v", a.colLayout().Widths)
	}
	if a.effectiveColumnOrder()[0] != "tags" {
		t.Fatalf("列顺序没恢复 %v", a.effectiveColumnOrder())
	}

	a.openViewGroupDialog("rename", "阅读")
	a.lv().vgName.Set("写作")
	a.commitViewGroupDialog()
	if a.ess.vgs[0].Name != "写作" || a.ess.vgCur != "写作" {
		t.Fatalf("改名后 %+v cur=%q", a.ess.vgs, a.ess.vgCur)
	}

	a.ess.vgs = nil
	a.loadViewGroups()
	if len(a.ess.vgs) != 1 || a.ess.vgs[0].Name != "写作" || a.ess.vgCur != "写作" {
		t.Fatalf("重开之后视图组丢了 %+v cur=%q", a.ess.vgs, a.ess.vgCur)
	}

	a.deleteViewGroup("写作")
	if len(a.ess.vgs) != 0 || a.ess.vgCur != "" {
		t.Fatalf("删除后 %+v cur=%q", a.ess.vgs, a.ess.vgCur)
	}
}

func essShowApp(t *testing.T, a *App, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if !a.columnVisible(id) {
			a.toggleColumn(id)
		}
	}
}

func TestEsStatusCellClickOpensPicker(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	for i, c := range []struct{ name, color string }{{"/未读", "#999999"}, {"/已读", "#5FB236"}} {
		if err := a.st.SetTagColor(c.name, c.color, i); err != nil {
			t.Fatal(err)
		}
	}
	item := f.item["ITEMAAAA"]
	essSetTags(t, a, item, "/未读")
	essShow(t, f, essStatusKind)
	a.reload()
	f.tt.Frame()
	if !f.tt.HasText("未读") {
		t.Fatalf("状态列没显示 %v", f.tt.Texts())
	}
	f.click("未读")
	f.tt.Frame()
	if !a.ess.statusOpen {
		t.Fatal("点状态格没弹出选择")
	}
	needsEssWrites(t, a, item)
	f.click("已读")
	f.tt.Frame()
	if got := a.statusTagOf(item); got != "/已读" {
		t.Fatalf("选择后状态是 %q", got)
	}
	if a.ess.statusOpen {
		t.Fatal("选完状态后弹层没关")
	}
}

func TestEsRatingCellClickSetsStars(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	item := f.item["ITEMAAAA"]
	needsEssWrites(t, a, item)
	a.setItemRating([]int64{item}, 3)
	essShow(t, f, essRatingKind)
	a.reload()
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	r, ok := f.tt.Find("★")
	if !ok {
		t.Fatalf("评级列没画出星星 %v", f.tt.Texts())
	}
	f.tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	f.tt.Frame()
	if got := a.ratingOf(item); got != 1 {
		t.Fatalf("点第一颗星后评级 %d", got)
	}
}
