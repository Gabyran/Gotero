package app

import (
	"testing"
)

func toggleColumnVia(t *testing.T, f *libFixture, label string) {
	t.Helper()
	f.tt.RightClick("日期")
	f.tt.Frame()
	if err := pickMenu(f.tt, label); err != nil {
		t.Fatalf("勾选列 %q: %v", label, err)
	}
	f.tt.Frame()
}
