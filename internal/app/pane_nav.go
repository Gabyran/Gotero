package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type paneSection struct {
	icon  string
	title string
	el    ui.Element
}

type paneState struct {
	sections []paneSection
	scroll   *ui.ScrollState
	active   int
}

var sectionIcons = map[int]string{
	secInfo:        "info",
	secAbstract:    "align-left",
	secAttachments: "paperclip",
	secNotes:       "notebook-pen",
	secLibColl:     "library-big",
	secRelated:     "link",
	secBacklinks:   "corner-down-right",
	secTags:        "tag",
	secAnnotations: "highlighter",
}

func (a *App) paneScroll() *ui.ScrollState {
	if a.pane.scroll == nil {
		a.pane.scroll = ui.NewScrollState()
	}
	return a.pane.scroll
}

func (a *App) paneSectionsReset() {
	a.pane.sections = a.pane.sections[:0]
}

func (a *App) paneSection(e ui.Element, icon, title string) {
	a.pane.sections = append(a.pane.sections, paneSection{icon: icon, title: title, el: e})
}

func (a *App) paneTail(scroll ui.Element) {
	size := scroll.Size()
	ui.Box().Style(style.NoShrink(true), style.Height(func() float32 { return size.Get().Height }))
}

var (
	sectionNavLook = style.Of(style.Width(34), style.NoShrink(true), style.Background(marginStyle.Margin), style.BorderColor(marginStyle.Separator), style.BorderWidth(0, 0, 0, 1))
	sectionBtnLook = style.Of(style.Width(26), style.Height(26), style.NoShrink(true), style.Radius(6), style.Justify(style.Center), style.Align(style.Center),
		style.TextColor(style.Palette.TextMuted), style.Hover(style.Background(marginStyle.Fill), style.TextColor(style.Palette.Text)))
	sectionBtnOn = style.Of(style.Background(style.Palette.Accent.Alpha(0.13)), style.TextColor(style.Palette.Accent))
)

func paneSectionY(s paneSection) float32 {
	if !s.el.Valid() {
		return 0
	}
	return s.el.Bounds().Y
}

func (a *App) sectionNav(_ *ui.Theme, scroll ui.Element) {
	sections := append([]paneSection(nil), a.pane.sections...)
	if len(sections) == 0 {
		ui.Box().Style(sectionNavLook)
		return
	}
	st := a.paneScroll()
	top := func() float32 {
		if !scroll.Valid() {
			return 0
		}
		return scroll.Bounds().Y
	}
	active := ui.NewMemo(func() int {
		st.Y()
		view, at := top(), 0
		for i, s := range sections {
			if paneSectionY(s)-view <= 24 {
				at = i
			}
		}
		return at
	})
	ui.Watch(active.Get, func(i, _ int) { a.pane.active = i })
	ui.Column().Style(sectionNavLook, style.Padding(spacePair, 0, spaceGroup, 0), style.Gap(spaceTight), style.Align(style.Center)).Children(func() {
		for i, s := range sections {
			hovered := ui.NewSignal(false)
			b := ui.ButtonBase().Key("nav:"+s.title).Label("跳到"+s.title).Tooltip(s.title).OnHover(hovered.Set).Style(sectionBtnLook, style.Dynamic(func() style.Attr {
				if active.Get() == i {
					return sectionBtnOn
				}
				return style.Attr{}
			}))
			b.Children(func() {
				icons.Animated(s.icon, icons.AnimOptions{
					Size:    14,
					Hovered: hovered.Get,
					ColorFunc: func() style.Color {
						if active.Get() == i {
							return style.Palette.Accent
						}
						if hovered.Get() {
							return style.Palette.Text
						}
						return style.Palette.TextMuted
					},
				})
			})
			b.OnClick(func() {
				st.ScrollTo(st.X(), max(0, st.Y()+paneSectionY(s)-top()))
			})
		}
	})
}

func (a *App) scrollToPaneSection(i int, view float32) {
	if i < 0 || i >= len(a.pane.sections) {
		return
	}
	st := a.paneScroll()
	st.ScrollTo(st.X(), max(0, st.Y()+paneSectionY(a.pane.sections[i])-view))
}
