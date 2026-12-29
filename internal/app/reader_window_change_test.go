package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestReaderUpdatesReachNewWindowWhenOldWindowStopsResponding(t *testing.T) {
	r := &nativeReader{}
	view := func() {
		r.mount(ui.Current())
		ui.Box()
	}
	oldWindow := newV1Tester(t, view, 200, 200)
	oldWindow.Frame()
	r.postUI(&r.tilesQueued, func() {})

	newWindow := newV1Tester(t, view, 200, 200)
	newWindow.Frame()
	delivered := 0
	r.postUI(&r.tilesQueued, func() { delivered++ })
	r.postUI(&r.tilesQueued, func() { delivered++ })
	newWindow.Frame()
	if delivered != 1 {
		t.Fatalf("new window got %d updates, want 1", delivered)
	}
	r.postUI(&r.tilesQueued, func() { delivered++ })
	newWindow.Frame()
	if delivered != 2 {
		t.Fatalf("new window got %d updates after the first was handled, want 2", delivered)
	}
}
