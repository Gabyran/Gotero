// WP-4c 的占位：只给 Wave 1 的基础文件过编译用。
// WP-4c 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

type wordHost struct{}

func (a *App) startCaptureServer() {}

func (a *App) stopCaptureServer() {}

func (a *App) stopWord() {}

func (a *App) wordCommand(agent, command, document, templateVersion string) {}
