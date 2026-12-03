package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type paneSection struct {
	icon  string
	title string
	y     float32
}

type paneState struct {
	sections []paneSection
	scroll   ui.ScrollState
	active   int
}

var sectionIcons = map[int]string{
	secInfo:        "info",
	secAbstract:    "align-left",
	secAttachments: "paperclip",
	secNotes:       "notebook-pen",
	secLibColl:     "library-big",
	secRelated:     "link",
	secBacklinks:   "link",
	secTags:        "tag",
	secAnnotations: "highlighter",
}

func (a *App) paneSectionsReset() {
	a.pane.sections = a.pane.sections[:0]
}

func (a *App) paneSection(e ui.Element, icon, title string) {
	a.pane.sections = append(a.pane.sections, paneSection{icon: icon, title: title, y: e.Bounds().Y})
}

func (a *App) paneTail(c *ui.Context, scroll ui.Element) {
	if h := scroll.Bounds().H; h > 0 {
		ui.Box(c).Height(h).Shrink(0)
	}
}

func (a *App) sectionNav(c *ui.Context, t *ui.Theme, scroll ui.Element) {
	if len(a.pane.sections) == 0 {
		ui.Box(c).Width(28).Shrink(0)
		return
	}
	view := scroll.Bounds().Y
	active := 0
	for i, s := range a.pane.sections {
		if s.y-view <= 24 {
			active = i
		}
	}
	a.pane.active = active
	ui.Column(c).Width(28).Shrink(0).Padding(6, 2).Gap(2).AlignItems(ui.Center).Children(func() {
		for i, s := range a.pane.sections {
			b := ui.ButtonBase(c.Key("nav:"+s.title)).Size(24, 24).Shrink(0).Radius(4).Justify(ui.Center).AlignItems(ui.Center).
				Label("跳到" + s.title).Tooltip(s.title)
			switch {
			case i == a.pane.active:
				b.Background(t.Selection)
			case b.Hovered():
				b.Background(t.SurfaceHover)
			}
			col := t.TextMuted
			if i == a.pane.active {
				col = t.AccentText
			}
			b.Children(func() { ui.Icon(c, icons.Get(s.icon)).FontSize(13).TextColor(col) })
			if b.Clicked() {
				a.scrollToPaneSection(i, view)
			}
		}
	})
}

func (a *App) scrollToPaneSection(i int, view float32) {
	if i < 0 || i >= len(a.pane.sections) {
		return
	}
	s := a.pane.sections[i]
	a.pane.scroll.Y = max(0, a.pane.scroll.Y+s.y-view)
}
