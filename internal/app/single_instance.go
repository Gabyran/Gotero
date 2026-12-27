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
	act := a.activeApp()
	if act == nil {
		act = a
	}
	w := act.windowPtr()
	if w == nil {
		w = a.windowPtr()
	}
	if w == nil {
		return
	}
	msgs := instance.Pop(a.incomingDir())
	if len(msgs) == 0 {
		return
	}
	w.Update(func() {
		for _, args := range msgs {
			a.handleIncomingArgs(args)
		}
	})
}

func (a *App) handleIncomingArgs(args []string) {
	target := a.activeApp()
	if target == nil {
		target = a
	}
	for _, arg := range args {
		if uri.HasScheme(arg) {
			if err := target.HandleURI(arg); err != nil {
				target.setStatus(err.Error())
				if target.windowPtr() == nil {
					target.sig().status.Set(err.Error())
				}
			}
			continue
		}
		if strings.EqualFold(filepath.Ext(arg), ".csl") {
			target.handleOpenFile(arg)
		}
	}
	target.focusMainWindow()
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
