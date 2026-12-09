package app

import (
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"gotero/internal/wordint"
)

type wordHost struct {
	once sync.Once
	svc  *wordint.Service
	err  error

	dlg   atomic.Pointer[mygo.Window]
	alert atomic.Bool
}

func (a *App) wordService() (*wordint.Service, error) {
	a.word.once.Do(func() {
		path, err := wordint.ExtractDylib(a.dir)
		if err != nil {
			a.word.err = err
			return
		}
		opener, err := wordint.NewDylibOpener(path)
		if err != nil {
			a.word.err = err
			return
		}
		a.word.svc = wordint.NewService(wordint.Deps{
			Opener:           opener,
			Library:          &wordLibrary{a: a},
			Renderer:         &wordRenderer{a: a},
			Dialogs:          &wordDialogs{a: a},
			DefaultStyle:     a.wordDefaultStyle,
			LocalUserKey:     a.wordLocalUserKey,
			OnError:          a.wordReportError,
			SelectNoteDialog: a.wordSelectNote,
			NoteContent:      a.wordNoteContent,
		})
	})
	return a.word.svc, a.word.err
}

func (a *App) wordCommand(agent, command, document, templateVersion string) {
	if w := a.word.dlg.Load(); w != nil {
		mygo.App.Focus()
		w.Focus()
		return
	}
	svc, err := a.wordService()
	if err != nil {
		a.wordReportError(command, &wordint.UnshownError{Err: err})
		return
	}
	svc.Exec(agent, command, document, templateVersion)
}

func (a *App) stopWord() {
	if a.word.svc != nil {
		a.word.svc.Close()
	}
}
