package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type backlinksState struct {
	id   int64
	refs []store.NoteRef
}

func (a *App) loadBacklinks(id int64) {
	es := a.ed.sig()
	if a.st == nil || id == 0 {
		a.bl.id = 0
		a.bl.refs = nil
		bumpRev(es.blRev)
		return
	}
	if a.bl.id == id {
		return
	}
	refs, err := a.st.Backlinks(id)
	if err != nil {
		a.bl.id = id
		a.bl.refs = nil
		bumpRev(es.blRev)
		return
	}
	a.bl.id = id
	a.bl.refs = refs
	bumpRev(es.blRev)
}

func (a *App) backlinksSection(t *ui.Theme) {
	es := a.ed.sig()
	refsFn := func() []store.NoteRef {
		es.blRev.Get()
		d := a.sig().detail.Get()
		if d == nil || a.bl.id != d.ID {
			return nil
		}
		return a.bl.refs
	}
	ui.Show(func() bool { return len(refsFn()) > 0 }, func() {
		ui.DynamicOn(func() int { return len(refsFn()) }, func(n int) {
			if n == 0 {
				return
			}
			a.section(secBacklinks, tr("被谁引用"), n, func() {
				ui.For(refsFn, func(r store.NoteRef) int64 { return r.ID }, func(r store.NoteRef) {
					title := strings.TrimSpace(r.Title)
					if title == "" {
						title = tr("笔记")
					}
					ui.ButtonBase().
						Style(s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Gap(spaceGroup), s.Align(s.Start), hoverFade(s.Background(s.Palette.SurfaceHover))).
						Label(title).
						OnClick(func() { a.openBacklink(r.ID) }).
						Children(func() {
							ui.Icon(icons.Get("link")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, 0, 0))
							ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
								ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true))
								if r.ParentTitle != "" {
									ui.Text("来自 "+r.ParentTitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								}
							})
						})
				})
			})
		})
	})
}

func (a *App) openBacklink(id int64) {
	a.flushNote()
	if k, ok := a.kid[id]; ok && k.Parent != 0 {
		a.focusKid = id
		a.openChildNote(id)
		return
	}
	a.showItemInLibrary(id)
}
