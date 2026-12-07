package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDetailRelatedSection(t *testing.T) {
	f := newWP2BLibFixture(t)
	a, b, c := f.item["ITEMAAAA"], f.item["ITEMBBBB"], f.item["ITEMDDDD"]
	if a == 0 || b == 0 || c == 0 {
		t.Fatalf("fixture items %v", f.item)
	}
	if _, err := f.a.st.AddToCollection(f.coll["NOVELA01"], []int64{a}); err != nil {
		t.Fatal(err)
	}
	if err := f.a.st.AddRelated(a, b); err != nil {
		t.Fatal(err)
	}
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()
	f.click("Novela")
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()

	if !f.tt.HasText("相关") || !f.tt.HasText("Bajo la niebla") {
		t.Fatalf("no related section; texts %v", f.tt.Texts())
	}
	f.panelRow(t, "Bajo la niebla")
	plus := f.find("添加相关条目")
	minus := f.find("移除相关条目")
	if d := plus.X + plus.W - (minus.X + minus.W); d > 8 || d < -8 {
		t.Fatalf("minus not flush right: plus %+v minus %+v", plus, minus)
	}

	f.click("Bajo la niebla")
	f.tt.Frame()
	if f.a.sig().selID.Peek() != b {
		t.Fatalf("selected %d, want %d", f.a.sig().selID.Peek(), b)
	}

	f.click("Novela")
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	row := f.panelRow(t, "Bajo la niebla")
	f.tt.MoveTo(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	f.tt.Frame()
	if err := f.tt.Click("移除相关条目"); err != nil {
		t.Fatalf("click remove: %v; texts %v", err, f.tt.Texts())
	}
	f.tt.Frame()
	f.tt.Frame()
	for _, id := range []int64{a, b} {
		ids, err := f.a.st.RelatedItems(id)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 0 {
			t.Fatalf("item %d still related to %v", id, ids)
		}
	}
	if f.tt.HasText("Bajo la niebla") {
		t.Fatalf("related row still shown; texts %v", f.tt.Texts())
	}

	f.panelRow(t, "相关")
	if err := f.tt.Click("添加相关条目"); err != nil {
		t.Fatalf("click add: %v", err)
	}
	f.tt.Frame()
	if !f.tt.HasText("添加相关条目") {
		t.Fatalf("no picker; texts %v", f.tt.Texts())
	}
	f.tt.Type("lluvia")
	f.tt.Frame()
	if err := f.tt.Click("Discurso de la lluvia"); err != nil {
		t.Fatalf("click candidate: %v; texts %v", err, f.tt.Texts())
	}
	f.tt.Frame()
	ids, err := f.a.st.RelatedItems(a)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids, c) {
		t.Fatalf("related %v, want %d", ids, c)
	}
	back, err := f.a.st.RelatedItems(c)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(back, a) {
		t.Fatalf("reverse related %v, want %d", back, a)
	}
	if !f.tt.HasText("Discurso de la lluvia") {
		t.Fatalf("no related row after add; texts %v", f.tt.Texts())
	}
}
