// WP-3d 的占位：只给 Wave 1 的基础文件过编译用。
// WP-3d 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
)

type biSettingsState struct{}

type langtrState struct{}

type termbaseState struct{}

type vocabState struct {
	win *mygo.Window
}

func (a *App) reloadTerms() {}
