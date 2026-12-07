//go:build mygo_v0_pending

package app

import (
	"testing"
)

func toggleColumnVia(t *testing.T, f *libFixture, label string) {
	t.Helper()
	f.tt.RightClick("日期")
	f.tt.Frame()
	if err := f.tt.ChooseMenuItem(label); err != nil {
		t.Fatalf("勾选列 %q: %v", label, err)
	}
	f.tt.Frame()
}
