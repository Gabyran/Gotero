// WP-2c 的占位：只给 Wave 1 的基础文件过编译用。
// WP-2c 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"fmt"
	"os"
)

const prefColorScheme = "general.colorScheme"

const prefMCPWriteEnabled = "mcp.writeEnabled"

type plugTryState struct{}

type settingsState struct {
	applyLang func(string)
}

type styleInstallAsk struct{}

func (a *App) applyColorScheme() {}

func (a *App) handleOpenFile(path string) {}

func (a *App) installBundledStyles() (_r0 error) { return }

func (a *App) logf(format string, args ...any) {
	fmt.Fprintln(os.Stderr, fmt.Sprintf(format, args...))
}

func (a *App) openPlugins() {}

func (a *App) openSettings() {}

func installBundledTranslators(dir string) (_r0 error) { return }
