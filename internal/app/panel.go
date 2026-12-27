package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func (a *App) panelFlyoutOptions(width, height int, content mygo.Content) (mygo.FlyoutOptions, bool) {
	opts := mygo.FlyoutOptions{
		Placement: mygo.PlacementBottom,
		Gap:       4,
		Width:     width,
		Height:    height,
		Focusable: true,
		Shadow:    true,
		Content:   content,
	}
	if a.trayUsable() {
		opts.Tray = a.hostApp().tray
		opts.Popover = true
		return opts, true
	}
	win := a.win
	if win == nil {
		if act := a.activeApp(); act != nil {
			win = act.win
		}
	}
	if win != nil {
		w, _ := win.ContentSize()
		if w <= 0 {
			w = 1240
		}
		opts.Parent = win
		opts.Anchor = mygo.Rectangle{X: w / 2, Y: 44, Width: 1, Height: 1}
		return opts, true
	}
	return mygo.FlyoutOptions{}, false
}

func (a *App) togglePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
		return
	}
	if !a.trayUsable() && a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	opts, ok := a.panelFlyoutOptions(560, 440, ui.View(a.panelView))
	if !ok {
		return
	}
	a.sig().query.Set("")
	a.hits = nil
	a.hitSel = -1
	a.syncHits()
	a.panelPainted = false
	a.panelOpened = time.Now()
	a.panel = mygo.NewFlyout(opts)
	a.panel.OnClosed(func() { a.panel = nil })
}

const panelSearchPlaceholder = "搜索条目、笔记、批注"

var flyoutRowLook = s.Of(s.Padding(0), s.Radius(6))

func flyoutBox(c *ui.Context) ui.Element {
	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Dynamic(func() s.Attr {
		switch {
		case vibrant.Get():
			return s.Attr{}
		case runtime.GOOS == "windows":
			return s.Background(s.Palette.Surface)
		}
		return s.Of(s.Background(s.Palette.Surface), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}))
}

func (a *App) panelView() {
	c := ui.Current()
	if !a.panelPainted {
		a.panelPainted = true
		if !a.panelOpened.IsZero() {
			fmt.Println("panel first frame:", time.Since(a.panelOpened).Round(time.Millisecond))
		}
	}
	a.useTheme()
	sv := a.sv()
	query := a.sig().query
	a.langScope(func() {
		flyoutBox(c).Children(func() {
			ui.Row().Style(s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				field := ui.SearchField(query).Placeholder(tr(panelSearchPlaceholder)).OnChange(a.runSearch)
				field.AutoFocus().Style(s.Grow(1), s.FontSize(15)).Label(tr("快速搜索"))
			})
			ui.Divider()
			list := ui.List(sv.hits, func(h store.Hit) int64 { return h.ID }, a.hitRow).
				Select(sv.hitKey).SelectionColor(s.Palette.Selection).RowStyle(flyoutRowLook).Style(s.Grow(1), s.Padding(spaceGroup))
			kept := false
			ui.Watch(sv.hitKey.Get, func(id, _ int64) {
				if !kept {
					kept = true
					list.KeepFocus()
				}
				for i, h := range a.hits {
					if h.ID == id {
						a.hitSel = i
						list.ScrollTo(i, 0)
						return
					}
				}
			})
			ui.Shortcut(0, ui.KeyEscape, a.closePanel)
			ui.Shortcut(0, ui.KeyDown, func() { a.moveHit(1) })
			ui.Shortcut(0, ui.KeyUp, func() { a.moveHit(-1) })
			ui.Shortcut(0, ui.KeyEnter, a.openHit)
			ui.Divider()
			ui.Row().Style(s.Padding(spaceGroup, spaceInset)).Children(func() {
				ui.Text(tr("↑↓ 选择   ↵ 打开附件   esc 关闭")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.Text(func() string { return trf("%d 条结果", len(sv.hits.Get())) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (a *App) hitRow(hit store.Hit, _ ui.ListRow) {
	row := ui.Column().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceTight))
	row.Children(func() {
		ui.Text(hit.Title).Style(s.FontSize(13), s.SingleLine(true))
		line := hit.Creators
		if hit.Snippet != "" {
			if line != "" {
				line += " · "
			}
			line += hit.Snippet
		}
		if line != "" {
			ui.Text(line).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
	})
	row.OnClick(func() {
		for i, h := range a.hits {
			if h.ID == hit.ID {
				a.hitSel = i
				a.openHit()
				return
			}
		}
	})
}

func (a *App) syncHits() {
	sv := a.sv()
	sv.hits.Set(a.hits)
	var id int64
	if a.hitSel >= 0 && a.hitSel < len(a.hits) {
		id = a.hits[a.hitSel].ID
	}
	sv.hitKey.Set(id)
}

func (a *App) runSearch() {
	a.hits = nil
	a.hitSel = -1
	defer a.syncHits()
	q := a.sig().query.Peek()
	if len([]rune(q)) < 1 {
		return
	}
	hits, err := a.st.Search(q, 50)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.hits = hits
	if len(hits) > 0 {
		a.hitSel = 0
	}
}

func (a *App) moveHit(d int) {
	if len(a.hits) == 0 {
		return
	}
	a.hitSel += d
	if a.hitSel < 0 {
		a.hitSel = 0
	}
	if a.hitSel >= len(a.hits) {
		a.hitSel = len(a.hits) - 1
	}
	a.sv().hitKey.Set(a.hits[a.hitSel].ID)
}

func (a *App) resolveFile(item int64) (string, error) {
	att, err := a.st.FirstAttachment(item)
	if err != nil {
		return "", err
	}
	if att == 0 {
		if rel, _, perr := a.st.AttachmentPath(item); perr != nil || rel == "" {
			return "", fmt.Errorf("%s", tr("该条目没有可打开的附件"))
		}
		att = item
	}
	return a.filePathOf(att)
}

func (a *App) openHit() {
	if a.hitSel < 0 || a.hitSel >= len(a.hits) {
		return
	}
	target := a
	if !target.isLiveWindow() {
		if act := a.activeApp(); act != nil {
			target = act
		}
	}
	target.openFileFind(a.hits[a.hitSel].ID, a.sig().query.Peek())
	a.closePanel()
}

func (a *App) closePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
	}
}
