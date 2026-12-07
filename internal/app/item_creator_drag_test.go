//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func creatorDragBy(tt *ui.Tester, from, to ui.Rect) {
	x0, y0 := from.X+from.W/2, from.Y+from.H/2
	x1, y1 := to.X+to.W/2, to.Y+to.H/2
	tt.Press(x0, y0)
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	tt.Release(x1, y1)
	settle(tt, 4)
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
	tt := editTester(a)
	cs := a.detail.Creators
	if len(cs) != 2 {
		t.Fatalf("creators = %+v", cs)
	}
	r := creatorRects(t, tt, "第 1 个创建者拖动柄", "编辑第 2 个创建者全称")
	creatorDragBy(tt, r[0], r[1])
	got := a.detail.Creators
	if len(got) != 2 || got[0].Role != "editor" || got[1].Last != cs[0].Last {
		t.Fatalf("after drag = %+v", got)
	}
	if _, synced := itemData(t, a, "BOOK0001"); synced {
		t.Fatal("creator reorder not pending sync")
	}
	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla")
	got = b.detail.Creators
	if len(got) != 2 || got[0].Role != "editor" || got[1].Last != cs[0].Last {
		t.Fatalf("after reload = %+v", got)
	}
}
