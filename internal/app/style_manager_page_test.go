//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func styleWindowTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := testApp(t)
	a.loadStyles()
	tt := ui.NewTester(a.view, 1240, 780)
	tt.Frame()
	return a, tt
}
