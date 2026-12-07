package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func styleWindowTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := st2cApp(t)
	a.loadStyles()
	tt := newV1Tester(t, a.settingsView, 1240, 780)
	tt.Frame()
	return a, tt
}
