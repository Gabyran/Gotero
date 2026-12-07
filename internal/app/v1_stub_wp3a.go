// WP-3a 的占位：只给 Wave 1 的基础文件过编译用。
// WP-3a 把自己的文件迁到 MyGo 1.0、去掉 mygo_v0_pending 标签时，整个删掉本文件。

package app

import (
	"github.com/egoist/mygo"
)

type cajConvertCache struct{}

func (a *App) goMenu() (_r0 []*mygo.MenuItem) { return }

func (a *App) openAttachment(attID int64, content string) {}

func (a *App) openAttachmentFind(attID int64, content, find string) {}

func (a *App) releaseReaderDocsForPath(path string, self *nativeReader) (_r0 []*nativeReader) { return }

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

type nativeReader struct {
	pages    int
	openPage int
}

func (r *nativeReader) currentPage() (_r0 int) { return }

func (r *nativeReader) reopenDocument() (_r0 error) { return }
