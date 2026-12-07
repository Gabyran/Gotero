//go:build mygo_v0_pending

package app

import (
	"testing"
)

func layoutApp(t *testing.T) *App {
	t.Helper()
	a, _ := freshApp(t)
	return a
}
