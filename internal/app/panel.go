//go:build mygo_v0_pending

package app

import (
	"fmt"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
		opts.Tray = a.tray
		opts.Popover = true
		return opts, true
	}
	if a.win != nil {
		w, _ := a.win.ContentSize()
		if w <= 0 {
			w = 1240
		}
		opts.Parent = a.win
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
	a.query = ""
	a.hits = nil
	a.hitSel = -1
	a.inputFocused = false
	a.panelPainted = false
	a.panelOpened = time.Now()
	a.panel = mygo.NewFlyout(opts)
	a.panel.OnClosed(func() { a.panel = nil })
}

const panelSearchPlaceholder = "搜索条目、笔记、批注"

func (a *App) panelView(c *ui.Context) {
	t := c.Theme()
	if !a.panelPainted {
		a.panelPainted = true
		if !a.panelOpened.IsZero() {
			fmt.Println("panel first frame:", time.Since(a.panelOpened).Round(time.Millisecond))
		}
	}
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	box := ui.Column(c).Fill()
	switch {
	case c.Vibrancy():
	case runtime.GOOS == "windows":
		box.Background(t.Surface)
	default:
		box.Background(t.Surface).Radius(10).Border(1, t.Border)
	}
	box.Children(func() {
		ui.Row(c).Padding(12, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			field := ui.SearchField(c, &a.query).Grow(1).FontSize(15).Placeholder(tr(panelSearchPlaceholder)).Label(tr("快速搜索"))
			field.Bind(&a.input)
			if !a.inputFocused {
				a.inputFocused = true
				a.input.Focus(c)
			}
			if field.Changed() {
				a.runSearch()
			}
		})
		ui.Divider(c)
		a.hitList.Selected = &a.hitSel
		a.hitList.Key = func(i int) any { return a.hits[i].ID }
		list := ui.List(c, &a.hitList, len(a.hits), func(i int) { a.hitRow(c, i) }).Grow(1).Padding(6)
		if list.Changed() && a.hitSel >= 0 && a.hitSel < len(a.hits) {
			a.openHit()
		}
		if c.Shortcut(0, ui.KeyEscape) {
			a.closePanel()
		}
		if c.Shortcut(0, ui.KeyDown) {
			a.moveHit(1)
		}
		if c.Shortcut(0, ui.KeyUp) {
			a.moveHit(-1)
		}
		if c.Shortcut(0, ui.KeyEnter) {
			a.openHit()
		}
		ui.Divider(c)
		ui.Row(c).Padding(8, 14).Children(func() {
			ui.Text(c, tr("↑↓ 选择   ↵ 打开附件   esc 关闭")).FontSize(11).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, trf("%d 条结果", len(a.hits))).FontSize(11).TextColor(t.TextMuted)
		})
	})
}

func (a *App) hitRow(c *ui.Context, i int) {
	hit := a.hits[i]
	t := c.Theme()
	sel := i == a.hitSel
	bg := ui.Transparent
	if sel {
		bg = t.Selection
	}
	ui.Column(c).Padding(7, 10).Gap(2).Radius(6).Background(bg).Children(func() {
		ui.Text(c, hit.Title).FontSize(13).SingleLine()
		line := hit.Creators
		if hit.Snippet != "" {
			if line != "" {
				line += " · "
			}
			line += hit.Snippet
		}
		if line != "" {
			ui.Text(c, line).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
	})
}

func (a *App) runSearch() {
	a.hits = nil
	a.hitSel = -1
	a.hitList.Selected = nil
	if len([]rune(a.query)) < 1 {
		return
	}
	hits, err := a.st.Search(a.query, 50)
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
	a.hitList.Selected = &a.hitSel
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
	a.openFileFind(a.hits[a.hitSel].ID, a.query)
	a.closePanel()
}

func (a *App) closePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
	}
}
