package app

import (
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/datadir"
	"gotero/internal/instance"
	"gotero/internal/uri"
)

func (a *App) incomingDir() string {
	return filepath.Join(datadir.ConfigDir(), "incoming")
}

func (a *App) pollIncoming() {
	if a.win == nil {
		return
	}
	msgs := instance.Pop(a.incomingDir())
	if len(msgs) == 0 {
		return
	}
	a.win.Update(func() {
		for _, args := range msgs {
			a.handleIncomingArgs(args)
		}
	})
}

func (a *App) handleIncomingArgs(args []string) {
	for _, arg := range args {
		if uri.HasScheme(arg) {
			if err := a.HandleURI(arg); err != nil {
				a.setStatus(err.Error())
				if a.win == nil {
					a.sig().status.Set(err.Error())
				}
			}
			continue
		}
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
