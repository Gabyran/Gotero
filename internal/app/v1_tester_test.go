package app

import (
	"path/filepath"
	"testing"

	"gotero/internal/store"

	"github.com/egoist/mygo/ui"
)

func newV1Tester(t *testing.T, view func(), w, h float32) *ui.Tester {
	t.Helper()
	ui.TakeTurn(t)
	tt := ui.NewTester(view, w, h)
	t.Cleanup(func() { assertTesterClean(t, tt) })
	return tt
}

func assertTesterClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if v := tt.Untracked(); len(v) != 0 {
		t.Errorf("untracked reads: %v", v)
	}
	if v := tt.StaticEffects(); len(v) != 0 {
		t.Errorf("static effects: %v", v)
	}
	if v := tt.OwnedWrites(); len(v) != 0 {
		t.Errorf("owned writes: %v", v)
	}
}

func newV1App(t *testing.T) *App {
	t.Helper()
	return openV1App(t, t.TempDir())
}

func reopenV1App(t *testing.T, a *App) *App {
	t.Helper()
	a.st.Close()
	return openV1App(t, a.dir)
}

func openV1App(t *testing.T, dir string) *App {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1}
}

func drainV1UI(a *App) {
	for {
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}
