package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func (f *wp2bLibFixture) panelRow(t *testing.T, label string) ui.Rect {
	t.Helper()
	w, h := float32(1240), float32(780)
	for i := 0; i < 40; i++ {
		if r, ok := f.tt.Find(label); ok && r.W > 0 && r.Y >= 0 && r.Y+r.H <= h-40 {
			return r
		}
		f.tt.Scroll(ui.Point{X: w * 3 / 4, Y: h / 2}, 0, 120)
		f.tt.Frame()
	}
	r, _ := f.tt.Find(label)
	t.Fatalf("no %q on screen in panel; rect %+v texts %v", label, r, f.tt.Texts())
	return ui.Rect{}
}

func TestLibCollSectionShowsHierarchyAndRemoves(t *testing.T) {
	f := newWP2BLibFixture(t)
	item := f.item["ITEMBBBB"]
	sub := f.coll["POSGUE01"]
	if _, err := f.a.st.AddToCollection(sub, []int64{item}); err != nil {
		t.Fatal(err)
	}
	f.a.wp2bRefreshLibrary(item)
	f.tt.Frame()

	for _, want := range []string{"文库和分类", "Poesía", "Posguerra"} {
		if !f.tt.HasText(want) {
			t.Fatalf("libCollSection missing %q: %v", want, f.tt.Texts())
		}
	}
	minus := f.panelRow(t, "从分类中移除")
	f.tt.MoveTo(ui.Point{X: minus.X - 24, Y: minus.Y + minus.H/2})
	f.tt.Frame()
	if err := f.tt.Click("从分类中移除"); err != nil {
		t.Fatalf("click remove from collection: %v", err)
	}
	f.tt.Frame()
	if got := f.collItems("POSGUE01"); slices.Contains(got, "ITEMBBBB") {
		t.Fatalf("item still in Posguerra: %v", got)
	}
}
