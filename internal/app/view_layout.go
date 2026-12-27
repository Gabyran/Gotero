package app

import (
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	prefLayoutCollections = "layout.collectionsPane"
	prefLayoutItem        = "layout.itemPane"
	prefLayoutTags        = "layout.tagSelector"
	prefLayoutMode        = "layout.mode"
	prefSplitPct          = "layout.splitPct"
	prefSplitStackedPct   = "layout.splitStackedPct"
	prefSidebarWidth      = "layout.sidebarWidth"
)

const (
	splitPrefMin = 10
	splitPrefMax = 90

	sidebarDefaultW float32 = 212
	sidebarMinW     float32 = 150
	sidebarMaxW     float32 = 460
)

const (
	layoutStandard = "standard"
	layoutStacked  = "stacked"
)

type layoutState struct {
	collections  bool
	item         bool
	tags         bool
	stacked      bool
	splitWritten float32
	stackWritten float32
	sideWritten  float32
	saving       map[string]*time.Timer
}

func (a *App) loadLayout() {
	a.layout.collections = a.layoutPrefOn(prefLayoutCollections)
	a.layout.item = a.layoutPrefOn(prefLayoutItem)
	a.layout.tags = a.layoutPrefOn(prefLayoutTags)
	a.layout.stacked = strings.TrimSpace(a.winPref(prefLayoutMode, layoutStandard)) == layoutStacked
	sp := a.splitPrefPct(prefSplitPct, splitPct)
	ssp := a.splitPrefPct(prefSplitStackedPct, splitStackedPct)
	if !a.usesWindowConf() {
		splitPct = sp
		splitStackedPct = ssp
	}
	lv, side := a.lv(), a.sig().sideW
	lv.split.Set(sp)
	lv.splitStacked.Set(ssp)
	w := side.Peek()
	if w <= 0 {
		w = sidebarDefaultW
	}
	w = a.sidebarPrefWidth(w)
	side.Set(w)
	a.layout.splitWritten = sp
	a.layout.stackWritten = ssp
	a.layout.sideWritten = w
}

func (a *App) sidebarPrefWidth(fallback float32) float32 {
	v := strings.TrimSpace(a.winPref(prefSidebarWidth, ""))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(v, 32)
	if err != nil || math.IsNaN(n) || n < float64(sidebarMinW) || n > float64(sidebarMaxW) {
		return fallback
	}
	return float32(n)
}

func (a *App) splitPrefPct(key string, fallback float32) float32 {
	v := strings.TrimSpace(a.winPref(key, ""))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseFloat(v, 32)
	if err != nil || math.IsNaN(n) || n < splitPrefMin || n > splitPrefMax {
		return fallback
	}
	return float32(n)
}

func splitPrefValue(v float32) string {
	return strconv.FormatFloat(math.Round(float64(v)*10)/10, 'f', -1, 32)
}

const splitPrefDelay = 400 * time.Millisecond

func (a *App) trackSplitPrefs() {
	lv := a.lv()
	a.trackSplitPref(prefSplitPct, lv.split, &a.layout.splitWritten)
	a.trackSplitPref(prefSplitStackedPct, lv.splitStacked, &a.layout.stackWritten)
	a.trackSplitPref(prefSidebarWidth, a.sig().sideW, &a.layout.sideWritten)
}

func (a *App) trackSplitPref(key string, v *ui.Signal[float32], written *float32) {
	ui.Watch(v.Get, func(cur, _ float32) {
		if !a.usesWindowConf() {
			switch key {
			case prefSplitPct:
				splitPct = cur
			case prefSplitStackedPct:
				splitStackedPct = cur
			}
		}
		if cur <= 0 || cur == *written {
			return
		}
		if *written == 0 {
			*written = cur
			return
		}
		if a.win == nil {
			a.saveSplitPref(key, v, written)
			return
		}
		if a.layout.saving == nil {
			a.layout.saving = map[string]*time.Timer{}
		}
		if t := a.layout.saving[key]; t != nil {
			t.Stop()
		}
		a.layout.saving[key] = time.AfterFunc(splitPrefDelay, func() {
			a.onUI(func() { a.saveSplitPref(key, v, written) })
		})
	})
}

func (a *App) saveSplitPref(key string, v *ui.Signal[float32], written *float32) {
	cur := v.Peek()
	if cur <= 0 || cur == *written {
		return
	}
	*written = cur
	if err := a.setWinPref(key, splitPrefValue(cur)); err != nil {
		a.logf("layout pref: %v", err)
	}
}

func (a *App) layoutPrefOn(key string) bool {
	return strings.TrimSpace(a.winPref(key, "true")) != "false"
}

func (a *App) saveLayoutPref(key string, on bool) {
	if err := a.setWinPref(key, boolPref(on)); err != nil {
		a.logf("layout pref: %v", err)
	}
}

func (a *App) setLayoutStacked(on bool) {
	if a.layout.stacked == on {
		return
	}
	a.layout.stacked = on
	mode := layoutStandard
	if on {
		mode = layoutStacked
	}
	if err := a.setWinPref(prefLayoutMode, mode); err != nil {
		a.logf("layout pref: %v", err)
	}
	a.refreshMain()
}

func (a *App) toggleCollectionsPane() {
	a.layout.collections = !a.layout.collections
	a.saveLayoutPref(prefLayoutCollections, a.layout.collections)
	a.refreshMain()
	a.viewMenuChanged()
}

func (a *App) toggleItemPane() {
	a.layout.item = !a.layout.item
	if !a.layout.item {
		a.flushNote()
	}
	a.saveLayoutPref(prefLayoutItem, a.layout.item)
	a.refreshMain()
	a.viewMenuChanged()
}

func (a *App) toggleTagSelector() {
	a.layout.tags = !a.layout.tags
	a.saveLayoutPref(prefLayoutTags, a.layout.tags)
	a.refreshMain()
	a.viewMenuChanged()
}

func (a *App) layoutMenu() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{ID: "layout-standard", Label: tr("标准视图"), Type: mygo.MenuItemRadio, Checked: !a.layout.stacked,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setLayoutStacked(false) }},
		{ID: "layout-stacked", Label: tr("堆叠视图"), Type: mygo.MenuItemRadio, Checked: a.layout.stacked,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setLayoutStacked(true) }},
		mygo.Separator(),
		{ID: "layout-collections-pane", Label: tr("分类窗格"), Type: mygo.MenuItemCheckbox, Checked: a.layout.collections,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleCollectionsPane() }},
		{ID: "layout-item-pane", Label: tr("条目窗格"), Type: mygo.MenuItemCheckbox, Checked: a.layout.item,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleItemPane() }},
		{ID: "layout-tag-selector", Label: tr("标签选择器"), Type: mygo.MenuItemCheckbox, Checked: a.layout.tags,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleTagSelector() }},
	}
}
