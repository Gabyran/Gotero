package app

import (
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const (
	tabSwitchDelay                     = 600 * time.Millisecond
	tabTearOffDistance                 = 40
	tabDragFormat      transfer.Format = "application/x-gotero-tab"
)

var (
	tabStripElsMu sync.Mutex
	tabStripEls   = map[*App]ui.Element{}
)

func (a *App) trackTabStripElement(el ui.Element) {
	if a == nil || !el.Valid() {
		return
	}
	tabStripElsMu.Lock()
	tabStripEls[a] = el
	tabStripElsMu.Unlock()
	ui.OnCleanup(func() {
		tabStripElsMu.Lock()
		if cur, ok := tabStripEls[a]; ok && cur == el {
			delete(tabStripEls, a)
		}
		tabStripElsMu.Unlock()
	})
}

func (a *App) canNativeTabDrag() bool {
	if a == nil {
		return false
	}
	if mygo.CurrentWindow() != nil {
		return true
	}
	mw, w := a.mainWindowRef()
	if mw != nil || w != nil {
		return true
	}
	wc := a.windows()
	wc.mu.Lock()
	ok := wc.newWin != nil || len(wc.apps) > 1
	wc.mu.Unlock()
	return ok
}

func (a *App) tabDragID(tab *readerTab) string {
	if tab == nil {
		return "home-lib"
	}
	if tab.key != "" {
		return tab.key
	}
	if tab.att != 0 {
		return strconv.FormatInt(tab.att, 10)
	}
	return "tab"
}

func (a *App) bindTabDrag(el ui.Element, tab *readerTab) {
	if a == nil || tab == nil || !el.Valid() {
		return
	}
	d := tabDrag{tab: tab, from: a}
	el.Drag(d)
	el.DragDataFrom(func() transfer.Data {
		return transfer.New(transfer.NewItem(
			transfer.Bytes(tabDragFormat, []byte(a.tabDragID(tab))),
		))
	}, transfer.DragOptions{
		Operations:      transfer.Move,
		LocalOperations: transfer.Move,
		Done: func(r transfer.Result) {
			a.finishTabDrag(d, r)
		},
	})
}

func (a *App) findEquivalentTab(tab *readerTab) *readerTab {
	if a == nil || tab == nil {
		return nil
	}
	for _, existing := range a.tabs().list {
		if existing == nil {
			continue
		}
		if existing == tab {
			return existing
		}
		switch tab.kind {
		case tabNote:
			if existing.kind == tabNote && ((tab.item != 0 && existing.item == tab.item) || (tab.key != "" && existing.key == tab.key)) {
				return existing
			}
		case tabAdvanced:
			if existing.kind == tabAdvanced {
				return existing
			}
		case tabReader:
			if existing.kind == tabReader && tab.att != 0 && existing.att == tab.att {
				return existing
			}
		}
	}
	return nil
}

func moveOrFocusTabInWindow(src, dst *App, tab *readerTab, index int) {
	if dst == nil || tab == nil || dst.isWindowClosed() || !dst.isLiveWindow() {
		return
	}
	if src == nil || (src != dst && src.tabIndex(tab) < 0) {
		src = dst.ownerWindowOfTab(tab)
	}
	if src == dst {
		to := index
		if to < 0 || to >= len(dst.tabs().list) {
			to = max(0, len(dst.tabs().list)-1)
		}
		dst.moveTab(tab, to)
		return
	}
	if src != nil && tab.kind == tabNote {
		src.flushNote()
	}
	if existing := dst.findEquivalentTab(tab); existing != nil {
		var advSnap *advTabSnapshot
		if tab.kind == tabAdvanced {
			if src != nil && src.tabs().cur == tab {
				live := src.captureAdvTab()
				if live != nil && (len(live.Conds) > 0 || tab.adv == nil) {
					advSnap = cloneAdvTabSnapshot(live)
				} else {
					advSnap = cloneAdvTabSnapshot(tab.adv)
				}
			} else if tab.adv != nil {
				advSnap = cloneAdvTabSnapshot(tab.adv)
			} else if src != nil {
				advSnap = cloneAdvTabSnapshot(src.captureAdvTab())
			}
		}
		if src != nil {
			src.detachTab(tab)
		}
		if existing.kind == tabNote && existing.item != 0 && dst.st != nil {
			if n, err := dst.st.Note(existing.item); err == nil && n != nil {
				if t := store.NoteTitle(n.HTML); t != "" {
					existing.title = t
				}
			}
		}
		if existing.kind == tabAdvanced && advSnap != nil {
			existing.adv = cloneAdvTabSnapshot(advSnap)
			dst.applyAdvTabSnapshot(existing.adv)
			existing.adv = dst.captureAdvTab()
		}
		dst.selectTab(existing)
		dst.syncPopoutRefForTab(existing)
		dst.focusMainWindow()
		dst.saveWindowSession()
		return
	}
	if src == nil {
		dst.attachTab(tab, index)
		dst.selectTab(tab)
		dst.syncPopoutRefForTab(tab)
		dst.focusMainWindow()
		return
	}
	src.moveTabToWindow(tab, dst, index)
}

func (a *App) acceptTabDrop(d tabDrag, index int) {
	if a == nil || d.tab == nil {
		return
	}
	moveOrFocusTabInWindow(d.from, a, d.tab, index)
}

func isWaylandWithoutCursorPos(pt image.Point) bool {
	if pt != (image.Point{}) {
		return false
	}
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("WAYLAND_DISPLAY") == "" {
		return false
	}
	return !strings.EqualFold(os.Getenv("GDK_BACKEND"), "x11")
}

func (a *App) tabStripScreenRect() mygo.Rectangle {
	wb := mygo.Rectangle{X: 0, Y: 0, Width: 1240, Height: 800}
	mw, w := a.mainWindowRef()
	if w != nil {
		cb := w.ContentBounds()
		if cb.Width > 0 && cb.Height > 0 {
			wb = cb
		} else {
			wb = w.Bounds()
		}
	} else if mw != nil {
		wb = mw.Bounds()
	}

	tabStripElsMu.Lock()
	el, hasEl := tabStripEls[a]
	tabStripElsMu.Unlock()
	if hasEl && el.Valid() {
		b := el.Bounds()
		if b.W > 0 && b.H > 0 {
			return mygo.Rectangle{
				X:      wb.X + int(math.Round(float64(b.X))),
				Y:      wb.Y + int(math.Round(float64(b.Y))),
				Width:  int(math.Round(float64(b.W))),
				Height: int(math.Round(float64(b.H))),
			}
		}
	}

	if a.tabsVertical() {
		railW := 196
		if a.tabsCollapsed() {
			railW = 46
		}
		return mygo.Rectangle{X: wb.X, Y: wb.Y, Width: railW, Height: max(wb.Height, 480)}
	}
	if a.showWindowMenuBar() {
		return mygo.Rectangle{X: wb.X, Y: wb.Y + 30, Width: max(wb.Width, 820), Height: 32}
	}
	return mygo.Rectangle{X: wb.X, Y: wb.Y, Width: max(wb.Width, 820), Height: 34}
}

func (a *App) finishTabDrag(d tabDrag, r transfer.Result) {
	src := d.from
	if src == nil {
		src = a
	}
	if src == nil || d.tab == nil {
		return
	}
	if !r.Canceled || r.Escaped || r.Err != nil {
		return
	}
	if src.tabIndex(d.tab) < 0 {
		return
	}
	if len(src.tabOrder()) <= 1 {
		return
	}
	if isWaylandWithoutCursorPos(r.Point) {
		src.moveTabToNewWindow(d.tab, nil)
		return
	}
	strip := src.tabStripScreenRect()
	if !tabTearsOff(strip, r.Point) {
		return
	}
	pt := mygo.Point{X: r.Point.X, Y: r.Point.Y}
	src.moveTabToNewWindow(d.tab, &pt)
}

func tabTearsOff(strip mygo.Rectangle, at image.Point) bool {
	if strip.Width <= 0 || strip.Height <= 0 {
		return false
	}
	dx := 0
	if at.X < strip.X {
		dx = strip.X - at.X
	} else if right := strip.X + strip.Width; at.X > right {
		dx = at.X - right
	}
	dy := 0
	if at.Y < strip.Y {
		dy = strip.Y - at.Y
	} else if bottom := strip.Y + strip.Height; at.Y > bottom {
		dy = at.Y - bottom
	}
	return dx*dx+dy*dy > tabTearOffDistance*tabTearOffDistance
}

func (a *App) bindTabHoverSwitch(el ui.Element, tab *readerTab) {
	if a == nil || !el.Valid() {
		return
	}
	c := ui.Current()
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	start := func() {
		stop()
		if a.winPref(prefTabsDragSwitch, "true") != "true" {
			return
		}
		cancel = c.After(tabSwitchDelay, func() {
			cancel = nil
			if a.winPref(prefTabsDragSwitch, "true") != "true" {
				return
			}
			if tab == nil {
				if a.tabs().noHome || a.tabs().cur == nil {
					return
				}
				a.selectTab(nil)
				return
			}
			if a.tabIndex(tab) < 0 || a.tabs().cur == tab {
				return
			}
			a.selectTab(tab)
		})
	}
	el.OnDragOver(func(_ libItemsDrag, over bool) {
		if over {
			start()
		} else {
			stop()
		}
	})
	el.OnDrop(func(_ libItemsDrag, _ ui.Point) {
		stop()
	})
	el.OnDragOver(func(_ libCollDrag, over bool) {
		if over {
			start()
		} else {
			stop()
		}
	})
	el.OnDrop(func(_ libCollDrag, _ ui.Point) {
		stop()
	})
	ui.OnCleanup(stop)
}

func (a *App) bindTabStripSurfaceDrops(el ui.Element) {
	if a == nil || !el.Valid() {
		return
	}
	c := ui.Current()
	el.OnDropOperation(func(_ tabDrag, _ transfer.Offer) transfer.Operation {
		return transfer.Move
	})
	el.OnDrop(func(d tabDrag, _ ui.Point) {
		c.Post(func() {
			a.acceptTabDrop(d, len(a.tabs().list))
		})
	})
	el.OnDragOver(func(_ libItemsDrag, _ bool) {})
	el.OnDrop(func(d libItemsDrag, _ ui.Point) {
		a.dropOnTabStrip(d, -1)
	})
	el.OnDragOver(func(_ libCollDrag, _ bool) {})
	el.OnDrop(func(d libCollDrag, _ ui.Point) {
		a.dropOnTabStrip(d, -1)
	})
}

func isTabStripReadableViewType(vt string) bool {
	return vt == "pdf" || vt == "epub" || vt == "snapshot"
}

func tabStripAttachmentPriority(vt string) int {
	switch vt {
	case "pdf":
		return 0
	case "epub":
		return 1
	case "snapshot":
		return 2
	default:
		return 99
	}
}

func (a *App) readableChildAttachment(parentID int64) (int64, bool) {
	if a == nil || a.st == nil || parentID == 0 {
		return 0, false
	}
	rows, err := a.st.Query(`SELECT i.id AS id, COALESCE(att.content_type, '') AS ct
		FROM items i
		JOIN attachments att ON att.item = i.id
		WHERE i.parent = ? AND i.deleted = 0
		ORDER BY i.id`, parentID)
	if err != nil {
		return 0, false
	}
	bestID := int64(0)
	bestPrio := 99
	for rows.Next() {
		id := rows.Int("id")
		ct := rows.Str("ct")
		vt := a.attachmentViewType(id, ct)
		if !isTabStripReadableViewType(vt) {
			continue
		}
		prio := tabStripAttachmentPriority(vt)
		if prio < bestPrio {
			bestPrio = prio
			bestID = id
		}
	}
	return bestID, bestID != 0
}

func (a *App) dropStripOpenNoteTab(noteID int64, index int) *readerTab {
	if a == nil || a.st == nil || noteID == 0 {
		return nil
	}
	target := a.liveTargetApp()
	if target == nil {
		target = a
	}
	for _, t := range target.tabs().list {
		if t != nil && t.kind == tabNote && t.item == noteID {
			if index >= 0 {
				target.moveTab(t, index)
			}
			target.selectTab(t)
			return t
		}
	}
	title := tr("笔记")
	if n, err := target.st.Note(noteID); err == nil && n != nil {
		if t := store.NoteTitle(n.HTML); t != "" {
			title = t
		}
	}
	tab := &readerTab{
		key:   "note:" + strconv.FormatInt(noteID, 10),
		kind:  tabNote,
		item:  noteID,
		title: title,
	}
	if index >= 0 {
		target.attachTab(tab, index)
	} else {
		target.insertNewTab(tab)
	}
	target.selectTab(tab)
	return tab
}

func (a *App) collExistsForTabDrop(collID int64) bool {
	if collID <= 0 || a == nil || a.st == nil {
		return false
	}
	if a.hasColl(collID) {
		return true
	}
	rows, err := a.st.Query(`SELECT id FROM collections WHERE id = ? LIMIT 1`, collID)
	if err != nil {
		return false
	}
	return rows.Next()
}

func (a *App) dropOnTabStrip(v any, index int) bool {
	if a == nil || a.st == nil {
		return false
	}
	if collID, ok := a.draggedColl(v); ok {
		if !a.collExistsForTabDrop(collID) {
			return false
		}
		tab := a.openLibraryTab(libTabState{Nav: fmt.Sprintf("coll:%d", collID)})
		if tab == nil {
			return false
		}
		if index >= 0 {
			a.moveTab(tab, clampInt(index, 0, max(0, len(a.tabs().list)-1)))
		}
		return true
	}
	ids, ok := a.draggedItems(v)
	if !ok {
		return false
	}
	var atts []int64
	var noteIDs []int64
	seenAtt := map[int64]bool{}
	seenNote := map[int64]bool{}
	for _, id := range ids {
		if id == 0 {
			continue
		}
		rows, err := a.st.Query(`SELECT type, deleted FROM items WHERE id = ? LIMIT 1`, id)
		if err != nil || !rows.Next() {
			continue
		}
		if rows.Int("deleted") != 0 {
			continue
		}
		switch rows.Str("type") {
		case "note":
			if !seenNote[id] {
				seenNote[id] = true
				noteIDs = append(noteIDs, id)
			}
		case "attachment":
			vt := a.attachmentViewType(id, "")
			if isTabStripReadableViewType(vt) && !seenAtt[id] {
				seenAtt[id] = true
				atts = append(atts, id)
			}
		case "annotation":
		default:
			if attID, found := a.readableChildAttachment(id); found && !seenAtt[attID] {
				seenAtt[attID] = true
				atts = append(atts, attID)
			}
		}
	}
	if len(atts) == 0 && len(noteIDs) == 0 {
		return false
	}
	if len(atts) > 0 {
		a.openTabs(atts)
		if index >= 0 {
			pos := index
			for _, att := range atts {
				for _, t := range a.tabs().list {
					if t != nil && t.kind == tabReader && t.att == att {
						a.moveTab(t, clampInt(pos, 0, max(0, len(a.tabs().list)-1)))
						pos++
						break
					}
				}
			}
		}
	}
	for i, nid := range noteIDs {
		at := index
		if at >= 0 {
			at += len(atts) + i
		}
		a.dropStripOpenNoteTab(nid, at)
	}
	return true
}
