package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func creatorDragBy(tt *ui.Tester, from, to ui.Rect) {
	p0 := ui.Point{X: from.X + from.W/2, Y: from.Y + from.H/2}
	p1 := ui.Point{X: to.X + to.W/2, Y: to.Y + to.H/2}
	tt.Drag(p0, p1)
	tt.Frame()
}

func creatorRects(t *testing.T, tt *ui.Tester, labels ...string) []ui.Rect {
	t.Helper()
	out := make([]ui.Rect, 0, len(labels))
	for _, s := range labels {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %v", s, tt.Texts())
		}
		out = append(out, r)
	}
	return out
}

func TestItemCreatorDragByHandle(t *testing.T) {
	a, dir := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := newEditTester(t, a)
	cs := a.sig().detail.Peek().Creators
	if len(cs) != 2 {
		t.Fatalf("creators = %+v", cs)
	}
	r := creatorRects(t, tt, "第 1 个创建者拖动柄", "编辑第 2 个创建者全称")
	creatorDragBy(tt, r[0], r[1])
	got := a.sig().detail.Peek().Creators
	if len(got) != 2 || got[0].Role != "editor" || got[1].Last != cs[0].Last {
		t.Fatalf("after drag = %+v", got)
	}
	if _, synced := itemData(t, a, "BOOK0001"); synced {
		t.Fatal("creator reorder not pending sync")
	}
	assertTesterClean(t, tt)
	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla")
	got = b.sig().detail.Peek().Creators
	if len(got) != 2 || got[0].Role != "editor" || got[1].Last != cs[0].Last {
		t.Fatalf("after reload = %+v", got)
	}
}
