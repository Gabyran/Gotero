//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEsColumnsScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_ES_SHOTS") == "" {
		t.Skip("set GOTERO_ES_SHOTS=1 to write screenshots")
	}
	f := newLibFixture(t)
	a := f.a
	a.layout.item = false
	for i, c := range []struct{ name, color string }{
		{"/未读", "#999999"}, {"/在读", "#FF8C19"}, {"/已读", "#5FB236"}, {"/精读", "#576DD9"},
		{"narrativa", "#A28AE5"},
	} {
		if err := a.st.SetTagColor(c.name, c.color, i); err != nil {
			t.Fatal(err)
		}
	}
	a.srch.colors, _ = a.st.TagColors()
	items := []int64{f.item["ITEMAAAA"], f.item["ITEMBBBB"], f.item["ITEMCCCC"], f.item["ITEMDDDD"]}
	essSetTags(t, a, items[0], "/已读", "narrativa", "#方法/机器学习", "#综述")
	essSetTags(t, a, items[1], "/在读", "#方法/访谈")
	essSetTags(t, a, items[2], "/未读", "narrativa", "#综述")
	essSetTags(t, a, items[3], "#方法/机器学习")
	a.setItemRating(items[:3], 5)
	a.setItemRating([]int64{items[1]}, 4)
	a.setItemRating([]int64{items[2]}, 3)
	remarks := []string{"方法可复现，适合作为实验基线", "访谈材料很扎实，写作时可以引用", "综述部分写得清楚，先读这一篇", ""}
	for i, id := range items {
		if remarks[i] == "" {
			continue
		}
		if err := a.setRemark(id, remarks[i]); err != nil {
			t.Fatal(err)
		}
	}
	essShow(t, f, "tags", essTagTextKind, essStatusKind, essRatingKind, essRemarkKind)
	a.reload()
	f.tt.Frame()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"标签", "#标签", "状态", "评级", "简记", "已读", "在读", "方法/机器学习", "方法可复现，适合作为实验基线"} {
		if !f.tt.HasText(want) {
			t.Fatalf("截图里缺少 %q: %v", want, f.tt.Texts())
		}
	}
	writeShot(t, f.tt, filepath.Join(dir, "es-columns.png"))

	a.ess.statusFor, a.ess.statusOpen = items[1], true
	f.tt.Frame()
	for _, want := range []string{"未读", "在读", "已读", "精读", "清除状态"} {
		if !f.tt.HasText(want) {
			t.Fatalf("状态选择里缺少 %q: %v", want, f.tt.Texts())
		}
	}
	writeShot(t, f.tt, filepath.Join(dir, "es-status-picker.png"))
	a.ess.statusOpen = false

	a.openViewGroupDialog("save", "")
	a.ess.vgName = "阅读"
	f.tt.Frame()
	if !f.tt.HasText("保存视图组") {
		t.Fatalf("视图组对话框没打开 %v", f.tt.Texts())
	}
	writeShot(t, f.tt, filepath.Join(dir, "es-view-group.png"))
	a.commitViewGroupDialog()
	f.tt.Frame()
	writeShot(t, f.tt, filepath.Join(dir, "es-view-group-saved.png"))
}
