// WP-4a 的占位：只给 Wave 1 的基础文件过编译用。
// WP-4a 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
	"gotero/internal/store"
)

type graphState struct{}

type matrixState struct {
	win *mygo.Window
}

type noteEditor struct{}

type noteHub struct{}

type noteTemplatesState struct{}

type notesHubState struct {
	win *mygo.Window
}

type pluginsPageState struct{}

type xpiBridgeState struct{}

type xpiColumnState struct{}

type xpiInfoState struct{}

type xpiMenuState struct{}

type xpiViewsState struct{}

func (a *App) flushNote() {}

func (a *App) pluginBarItems(target string) (_r0 []*mygo.MenuItem) { return }

func (a *App) sortRowsByPlugin(rows []store.Row) (_r0 bool) { return }

func (a *App) startXPI() {}

func (a *App) stopXPI() {}
