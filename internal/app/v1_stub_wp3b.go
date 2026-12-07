// WP-3b 的占位：只给 Wave 1 的基础文件过编译用。
// WP-3b 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
	"golang.org/x/net/html"
)

type aiMarkdown struct {
	size float32
	line float32
	gap  float32
}

type pdfAnnotImportState struct{}

type readerTab struct {
	key string
	r   *nativeReader
}

type readerTabs struct {
	list []*readerTab
}

func (a *App) activeReader() (_r0 *nativeReader) { return }

func (a *App) closeAllTabs() {}

func (a *App) restoreTabSession() {}

func (a *App) rootView() {}

func (a *App) tabs() *readerTabs { return &a.readerTabsState }

func (a *App) viewMenu() (_r0 []*mygo.MenuItem) { return }

func (m *aiMarkdown) render(body *html.Node) {}

func (r *nativeReader) loadAnnotations() {}

func parseAIMarkdown(src string) (_r0 *html.Node) { return }

func (t *readerTab) closeReader() {}
