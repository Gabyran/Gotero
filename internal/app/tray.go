package app

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
	"strconv"

	"github.com/egoist/mygo"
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

func (a *App) setTrayPref(show bool) {
	if err := a.st.SetPref(prefShowMenuBarIcon, strconv.FormatBool(show)); err != nil {
		a.setStatus(err.Error())
	}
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
		a.setTrayPref(visible)
	}
	a.syncUI(a.prefsChanged)
}

func (a *App) setShowMenuBarIcon(show bool) {
	if a.st != nil {
		a.setTrayPref(show)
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
