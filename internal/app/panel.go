package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: tr("快速搜索…"), Click: func(*mygo.MenuItem, *mygo.Window) { a.togglePanel() }},
		{Label: tr("显示文库"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.win.Show()
			a.win.Focus()
		}},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
}

func (a *App) refreshTrayMenu() {
	if a.tray != nil && runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu())
	}
}

func (a *App) readyTray() {
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "gotero",
	})
	if err != nil {
		return
	}
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(a.trayMenu())
	} else {
		a.tray.OnClick(a.togglePanel)
		a.tray.OnRightClick(func() {
			if a.panel != nil {
				a.panel.Close()
			}
			a.tray.SetMenu(a.trayMenu())
			defer a.tray.SetMenu(nil)
			a.tray.PopUpMenu()
		})
	}
}

func (a *App) togglePanel() {
	if a.panel != nil {
		a.panel.Close()
		a.panel = nil
		return
	}
	a.query = ""
	a.hits = nil
	a.hitSel = -1
	a.inputFocused = false
	a.panelPainted = false
	a.panelOpened = time.Now()
	a.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       4,
		Width:     560,
		Height:    440,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Content:   ui.View(a.panelView),
	})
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

func trayIcon() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	ink := color.NRGBA{R: 60, G: 60, B: 60, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	for y := 6; y < 26; y++ {
		for x := 7; x < 25; x++ {
			if y == 6 || y == 15 || y == 25 || x == 7 || x == 25 || x == 16 {
				img.Set(x, y, ink)
			}
		}
	}
	for y := 9; y < 13; y++ {
		for x := 9; x < 23; x++ {
			img.Set(x, y, ink)
		}
	}
	for y := 18; y < 24; y++ {
		for x := 10; x < 22; x++ {
			img.Set(x, y, ink)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}
