package app

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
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

const (
	prefShowMenuBarIcon = "showMenuBarIcon"
	trayID              = "gotero.tray"
)

func (a *App) showMenuBarIcon() bool {
	return a.st == nil || a.st.Pref(prefShowMenuBarIcon, "true") != "false"
}

func (a *App) trayUsable() bool {
	return a.tray != nil && platformTrayVisible(a.tray)
}

func (a *App) destroyTray() {
	if a.trayDetach != nil {
		a.trayDetach()
		a.trayDetach = nil
	}
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *App) setTrayVisible(visible bool) {
	if a.tray == nil {
		return
	}
	a.traySyncing = true
	handled := platformSetTrayVisible(a.tray, visible)
	a.traySyncing = false
	if !handled && !visible {
		a.destroyTray()
	}
}

func (a *App) onTrayVisibilityChanged(visible bool) {
	if a.traySyncing {
		return
	}
	if !visible {
		a.closePanel()
	}
	if a.st != nil {
		a.setBoolPref(prefShowMenuBarIcon, visible)
	}
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
}

func (a *App) setShowMenuBarIcon(show bool) {
	if a.st != nil {
		a.setBoolPref(prefShowMenuBarIcon, show)
	}
	if !show {
		a.closePanel()
		if a.tray != nil {
			a.setTrayVisible(false)
		}
		return
	}
	if a.tray == nil {
		if mygo.App.IsReady() {
			a.readyTray()
		}
		return
	}
	a.setTrayVisible(true)
}

func (a *App) readyTray() {
	if !a.showMenuBarIcon() {
		return
	}
	if a.tray != nil {
		a.setTrayVisible(true)
		return
	}
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{
		ID:             trayID,
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "gotero",
	})
	if err != nil {
		return
	}
	a.traySyncing = true
	a.trayDetach = platformConfigureTray(a.tray, a.onTrayVisibilityChanged)
	a.traySyncing = false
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

// trayIcon renders the 36×36 (18pt @2x Retina) monochrome template menu bar
// icon: a rounded dog-ear paper sheet with the Gotero geometric "Go" monogram
// knocked out, 4× supersampled for crisp anti-aliasing.
func trayIcon() []byte {
	const (
		size        = 36
		supersample = 4
	)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	inkR, inkG, inkB := uint8(60), uint8(60), uint8(60)
	if runtime.GOOS == "darwin" {
		inkR, inkG, inkB = 0, 0, 0
	}
	inv := 1.0 / float64(supersample)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			hits := 0
			for dy := 0; dy < supersample; dy++ {
				v := float64(y) + (float64(dy)+0.5)*inv
				for dx := 0; dx < supersample; dx++ {
					u := float64(x) + (float64(dx)+0.5)*inv
					if trayIconFilled(u, v) {
						hits++
					}
				}
			}
			if hits > 0 {
				a := uint8((hits*255 + (supersample*supersample)/2) / (supersample * supersample))
				img.SetNRGBA(x, y, color.NRGBA{R: inkR, G: inkG, B: inkB, A: a})
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func trayIconFilled(u, v float64) bool {
	// Outer rounded paper body (x, y in [3.5, 32.5], r=5.0) with bottom-right dog-ear cut.
	if traySDRoundRect(u, v, 18, 18, 14.5, 14.5, 5.0) > 0 || u+v > 55.5 {
		return false
	}
	// Knockout 1: dog-ear fold crease (stroke-width 2.2).
	dFold := math.Min(
		trayDistSeg(u, v, 23.0, 32.5, 23.0, 25.4),
		trayDistSeg(u, v, 25.4, 23.0, 32.5, 23.0),
	)
	if u <= 25.4 && v <= 25.4 {
		dFold = math.Min(dFold, math.Abs(math.Hypot(u-25.4, v-25.4)-2.4))
	}
	if dFold <= 1.1 {
		return false
	}
	// Knockout 2: geometric "G" (center 12.4, 16.4, r=4.8, opening -40°..0°, stroke-width 2.6).
	const (
		gCX, gCY, gR = 12.4, 16.4, 4.8
		gStartX      = 16.0770133 // gCX + gR*cos(-40°)
		gStartY      = 13.3146204 // gCY + gR*sin(-40°)
	)
	ang := math.Atan2(v-gCY, u-gCX) * 180 / math.Pi
	var dGArc float64
	if ang > -40 && ang < 0 {
		dGArc = math.Min(math.Hypot(u-gStartX, v-gStartY), math.Hypot(u-(gCX+gR), v-gCY))
	} else {
		dGArc = math.Abs(math.Hypot(u-gCX, v-gCY) - gR)
	}
	dG := math.Min(dGArc, math.Min(
		trayDistSeg(u, v, 12.8, 16.4, 17.2, 16.4),
		trayDistSeg(u, v, 17.2, 16.4, 17.2, 19.6),
	))
	if dG <= 1.3 {
		return false
	}
	// Knockout 3: geometric lowercase "o" (center 23.6, 18.3, r=2.55, stroke-width 2.25).
	if math.Abs(math.Hypot(u-23.6, v-18.3)-2.55) <= 1.125 {
		return false
	}
	return true
}

func traySDRoundRect(x, y, cx, cy, hw, hh, r float64) float64 {
	qx := math.Abs(x-cx) - hw + r
	qy := math.Abs(y-cy) - hh + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func trayDistSeg(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	den := dx*dx + dy*dy
	if den == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / den
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}
