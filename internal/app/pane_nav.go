package app

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type paneSection struct {
	sec   int
	icon  string
	title string
	el    ui.Element
}

type paneState struct {
	sections []paneSection
	scroll   *ui.ScrollState
	active   int
	orderRev *ui.Signal[int]
	navRev   *ui.Signal[int]
	building bool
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

func (a *App) paneOrderSig() *ui.Signal[int] {
	if a.pane.orderRev == nil {
		a.pane.orderRev = ui.NewSignal(0)
	}
	return a.pane.orderRev
}

func (a *App) paneNavSig() *ui.Signal[int] {
	if a.pane.navRev == nil {
		a.pane.navRev = ui.NewSignal(0)
	}
	return a.pane.navRev
}

func (a *App) paneSectionsReset() {
	a.pane.sections = a.pane.sections[:0]
	a.pane.building = true
}

func (a *App) paneSection(e ui.Element, icon, title string) {
	a.paneSectionWithID(e, -1, icon, title)
}

func (a *App) paneSectionWithID(e ui.Element, sec int, icon, title string) {
	replaced := false
	for i := range a.pane.sections {
		if a.pane.sections[i].el == e || (sec >= 0 && a.pane.sections[i].sec == sec) {
			a.pane.sections[i] = paneSection{sec: sec, icon: icon, title: title, el: e}
			replaced = true
			break
		}
	}
	if !replaced {
		a.pane.sections = append(a.pane.sections, paneSection{sec: sec, icon: icon, title: title, el: e})
	}
	c := ui.Current()
	if !a.pane.building && c != nil {
		c.Post(func() { bumpRev(a.paneNavSig()) })
	}
	ui.OnCleanup(func() {
		a.removePaneSection(e, c)
	})
}

func (a *App) removePaneSection(e ui.Element, c *ui.Context) {
	keep := a.pane.sections[:0]
	removed := false
	for _, s := range a.pane.sections {
		if s.el == e {
			removed = true
			continue
		}
		keep = append(keep, s)
	}
	a.pane.sections = keep
	if removed && !a.pane.building && a.pane.navRev != nil && c != nil {
		c.Post(func() { bumpRev(a.paneNavSig()) })
	}
}

func (a *App) orderedPaneSections() []paneSection {
	order := a.paneOrder()
	bySec := make(map[int]paneSection, len(a.pane.sections))
	var extras []paneSection
	for _, s := range a.pane.sections {
		if !s.el.Valid() {
			continue
		}
		if s.sec >= 0 {
			bySec[s.sec] = s
		} else {
			extras = append(extras, s)
		}
	}
	out := make([]paneSection, 0, len(bySec)+len(extras))
	for _, sec := range order {
		if s, ok := bySec[sec]; ok {
			out = append(out, s)
		}
	}
	out = append(out, extras...)
	return out
}

func (a *App) movePaneSection(section, delta int) {
	if a == nil || delta == 0 {
		return
	}
	order := a.paneOrder()
	idx := slices.Index(order, section)
	if idx < 0 {
		return
	}
	target := clampInt(idx+delta, 0, len(order)-1)
	if target == idx {
		return
	}
	next := slices.Delete(slices.Clone(order), idx, idx+1)
	next = slices.Insert(next, target, section)
	a.setPaneOrder(next)
	bumpRev(a.paneOrderSig())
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
	a.pane.building = false
	orderedMemo := ui.NewMemoFunc(func() []paneSection {
		a.paneOrderSig().Get()
		a.paneNavSig().Get()
		return a.orderedPaneSections()
	}, nil)
	st := a.paneScroll()
	top := func() float32 {
		if !scroll.Valid() {
			return 0
		}
		return scroll.Bounds().Y
	}
	active := ui.NewMemo(func() int {
		st.Y()
		sections := orderedMemo.Get()
		view, at := top(), 0
		for i, s := range sections {
			if paneSectionY(s)-view <= 24 {
				at = i
			}
		}
		return at
	})
	ui.Watch(active.Get, func(i, _ int) { a.pane.active = i })
	ui.DynamicOn(func() bool { return len(orderedMemo.Get()) == 0 }, func(empty bool) {
		if empty {
			ui.Box().Style(sectionNavLook)
			return
		}
		ui.Column().Style(sectionNavLook, style.Padding(spacePair, 0, spaceGroup, 0), style.Gap(spaceTight), style.Align(style.Center)).Children(func() {
			ui.For(orderedMemo, func(s paneSection) string {
				return fmt.Sprintf("%d:%s", s.sec, s.title)
			}, func(s paneSection) {
				isActive := func() bool {
					sections := orderedMemo.Get()
					at := active.Get()
					return at >= 0 && at < len(sections) && sections[at].el == s.el
				}
				hovered := ui.NewSignal(false)
				tip := tr(s.title)
				b := ui.ButtonBase().Key("nav:"+s.title).Label("跳到"+s.title).Tooltip(tip).OnHover(hovered.Set).Style(sectionBtnLook, style.Dynamic(func() style.Attr {
					if isActive() {
						return sectionBtnOn
					}
					return style.Attr{}
				}))
				b.Children(func() {
					icons.Animated(s.icon, icons.AnimOptions{
						Size:    14,
						Hovered: hovered.Get,
						ColorFunc: func() style.Color {
							if isActive() {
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
				b.PopoverMenu(func(m *ui.Menu) {
					sections := orderedMemo.Peek()
					idx := -1
					reorderableCount := 0
					for i, cand := range sections {
						if cand.sec >= 0 {
							reorderableCount++
						}
						if cand.el == s.el {
							idx = i
						}
					}
					canUp := s.sec >= 0 && idx > 0
					canDown := s.sec >= 0 && idx >= 0 && idx < reorderableCount-1
					m.Item(tr("上移")).Disabled(!canUp).OnClick(func() {
						if !canUp {
							return
						}
						order := a.paneOrder()
						curPos := slices.Index(order, s.sec)
						prevPos := slices.Index(order, sections[idx-1].sec)
						if curPos >= 0 && prevPos >= 0 {
							a.movePaneSection(s.sec, prevPos-curPos)
						}
					})
					m.Item(tr("下移")).Disabled(!canDown).OnClick(func() {
						if !canDown {
							return
						}
						order := a.paneOrder()
						curPos := slices.Index(order, s.sec)
						nextPos := slices.Index(order, sections[idx+1].sec)
						if curPos >= 0 && nextPos >= 0 {
							a.movePaneSection(s.sec, nextPos-curPos)
						}
					})
				})
			})
		})
	})
}

func (a *App) scrollToPaneSection(i int, view float32) {
	sections := a.orderedPaneSections()
	if i < 0 || i >= len(sections) {
		return
	}
	st := a.paneScroll()
	st.ScrollTo(st.X(), max(0, st.Y()+paneSectionY(sections[i])-view))
}
