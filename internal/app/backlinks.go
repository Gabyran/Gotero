//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type backlinksState struct {
	id   int64
	refs []store.NoteRef
}

func (a *App) loadBacklinks(id int64) {
	if a.st == nil || id == 0 {
		a.bl = backlinksState{}
		return
	}
	if a.bl.id == id {
		return
	}
	refs, err := a.st.Backlinks(id)
	if err != nil {
		a.bl = backlinksState{id: id}
		return
	}
	a.bl = backlinksState{id: id, refs: refs}
}

func (a *App) backlinksSection(c *ui.Context, t *ui.Theme) {
	if a.detail == nil {
		return
	}
	refs := a.bl.refs
	if a.bl.id != a.detail.ID || len(refs) == 0 {
		return
	}
	a.section(c, secBacklinks, tr("被谁引用"), len(refs), func() {
		for _, r := range refs {
			title := strings.TrimSpace(r.Title)
			if title == "" {
				title = tr("笔记")
			}
			row := ui.ButtonBase(c.Key("backlink"+fmt.Sprint(r.ID))).Padding(4, 6).Radius(5).Gap(7).AlignItems(ui.Start).Label(title)
			hovered := row.Hovered()
			if hovered {
				row.Background(t.SurfaceHover)
			}
			hoverFade(row, hovered)
			row.Children(func() {
				ui.Icon(c, icons.Get("link")).FontSize(13).TextColor(t.TextMuted).Margin(1, 0, 0, 0)
				ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
					ui.Text(c, title).FontSize(12.5).SingleLine()
					if r.ParentTitle != "" {
						ui.Text(c, "来自 "+r.ParentTitle).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					}
				})
			})
			if row.Clicked() {
				a.openBacklink(r.ID)
			}
		}
	})
}

func (a *App) openBacklink(id int64) {
	a.flushNote()
	if k, ok := a.kid[id]; ok && k.Parent != 0 {
		a.rows.Open.Add(k.Parent)
		a.openChildNote(id)
		return
	}
	a.showItemInLibrary(id)
}
