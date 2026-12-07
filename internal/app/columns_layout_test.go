package app

import (
	"testing"
)

func layoutApp(t *testing.T) *App {
	t.Helper()
	a := emptyApp(t)
	return a
}
