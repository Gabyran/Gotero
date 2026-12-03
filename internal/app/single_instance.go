package app

import (
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/datadir"
	"gotero/internal/instance"
)

func (a *App) incomingDir() string {
	return filepath.Join(datadir.ConfigDir(), "incoming")
}

func (a *App) drainIncoming() {
	for _, args := range instance.Pop(a.incomingDir()) {
		a.handleIncomingArgs(args)
	}
}

func (a *App) handleIncomingArgs(args []string) {
	for _, arg := range args {
		if strings.EqualFold(filepath.Ext(arg), ".csl") {
			a.handleOpenFile(arg)
		}
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) forwardToRunning() {
	a.forwardArgs(os.Args[1:])
}

func (a *App) forwardArgs(args []string) {
	if len(args) == 0 {
		return
	}
	_ = instance.Push(a.incomingDir(), args)
}
