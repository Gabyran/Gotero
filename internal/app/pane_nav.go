//go:build mygo_v0_pending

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
	m := margin(t)
	if len(a.pane.sections) == 0 {
		ui.Box(c).Width(34).Shrink(0).Background(m.Margin).BorderWidth(0, 0, 0, 1).BorderColor(m.Separator)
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
	ui.Column(c).Width(34).Shrink(0).Padding(12, 0, 8, 0).Gap(2).AlignItems(ui.Center).
		Background(m.Margin).BorderWidth(0, 0, 0, 1).BorderColor(m.Separator).Children(func() {
		for i, s := range a.pane.sections {
			active := i == a.pane.active
			b := ui.ButtonBase(c.Key("nav:"+s.title)).Size(26, 26).Shrink(0).Radius(6).Justify(ui.Center).AlignItems(ui.Center).
				Label("跳到" + s.title).Tooltip(s.title)
			col := t.TextMuted
			switch {
			case active:
				b.Background(t.Accent.Alpha(0.13))
				col = t.Accent
			case b.Hovered():
				b.Background(m.Fill)
				col = t.Text
			}
			b.Children(func() { ui.Icon(c, icons.Get(s.icon)).FontSize(14).TextColor(col) })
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
