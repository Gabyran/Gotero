package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func (a *App) heatTabPos(tab *readerTab) (heatPos, bool) {
	if a.st == nil || tab == nil {
		return heatPos{}, false
	}
	if r := tab.r; r != nil {
		if r.readerPane == nil || r.readerPane.layout == nil || r.pages <= 0 {
			return heatPos{}, false
		}
		page := clampInt(r.currentPage()+1, 1, r.pages)
		sig := fmt.Sprintf("%d:%d:%d", page, int(r.readerPane.scroll/8), int(r.readerPane.scrollX/8))
		return heatPos{key: tab.key, item: tab.att, kind: store.ReadTimeKindPDF, unit: page, total: r.pages, sig: sig}, true
	}
	if f := tab.flow; f != nil {
		if f.failure != nil || f.encrypted {
			return heatPos{}, false
		}
		p := f.currentPos()
		kind, unit, total := f.heatUnit(p)
		sig := fmt.Sprintf("%d:%d:%d:%d", p.Chapter, p.Block, p.Offset/40, unit)
		return heatPos{key: tab.key, item: tab.att, kind: kind, unit: unit, total: total, sig: sig}, true
	}
	return heatPos{}, false
}

func (a *App) heatTabTick(tab *readerTab) {
	a.heatTrack(func() (heatPos, bool) {
		return a.heatTabPos(tab)
	})
}

func (r *flowReader) heatUnit(p flowPos) (string, int, int) {
	n := r.chapterCount()
	if r.kind == flowEPUB && n > 1 {
		return store.ReadTimeKindChapter, clampInt(p.Chapter+1, 1, n), n
	}
	permille := r.progressPermille(p)
	return store.ReadTimeKindSegment, clampInt(permille/100+1, 1, 10), 10
}

func (a *App) heatReaderID(libID int, key string) int64 {
	return a.heatKeyID(libID, key)
}

func (a *App) readerHeatPDF(t *ui.Theme, r *nativeReader) bool {
	if r == nil || r.opts.App == nil || r.opts.Key == "" {
		return false
	}
	id := a.heatReaderID(r.opts.LibraryID, r.opts.Key)
	if id == 0 {
		return false
	}
	return a.heatSidebarBar(t, id, func(unit int) {
		r.jumpToRecorded(clampInt(unit-1, 0, max(0, r.pages-1)))
	})
}

func (a *App) readerHeatFlow(t *ui.Theme, r *flowReader) bool {
	if r == nil || r.opts.App == nil || r.key == "" {
		return false
	}
	id := a.heatReaderID(r.opts.LibraryID, r.key)
	if id == 0 {
		return false
	}
	n := r.chapterCount()
	return a.heatSidebarBar(t, id, func(unit int) {
		if r.kind == flowEPUB && n > 1 {
			r.setChapter(clampInt(unit-1, 0, n-1), "")
			return
		}
		blocks := len(r.blocks())
		if blocks <= 0 {
			return
		}
		r.jumpToBlock(clampInt((unit-1)*blocks/10, 0, blocks-1))
	})
}
