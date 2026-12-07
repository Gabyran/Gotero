//go:build mygo_v0_pending

package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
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
	splitSeen    float32
	splitWritten float32
	stackSeen    float32
	stackWritten float32
	sideSeen     float32
	sideWritten  float32
}

func (a *App) loadLayout() {
	a.layout.collections = a.layoutPrefOn(prefLayoutCollections)
	a.layout.item = a.layoutPrefOn(prefLayoutItem)
	a.layout.tags = a.layoutPrefOn(prefLayoutTags)
	a.layout.stacked = strings.TrimSpace(a.st.Pref(prefLayoutMode, layoutStandard)) == layoutStacked
	splitPct = a.splitPrefPct(prefSplitPct, splitPct)
	splitStackedPct = a.splitPrefPct(prefSplitStackedPct, splitStackedPct)
	if a.sideW <= 0 {
		a.sideW = sidebarDefaultW
	}
	a.sideW = a.sidebarPrefWidth(a.sideW)
	a.layout.splitSeen, a.layout.splitWritten = splitPct, splitPct
	a.layout.stackSeen, a.layout.stackWritten = splitStackedPct, splitStackedPct
	a.layout.sideSeen, a.layout.sideWritten = a.sideW, a.sideW
}

func (a *App) sidebarPrefWidth(fallback float32) float32 {
	v := strings.TrimSpace(a.st.Pref(prefSidebarWidth, ""))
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
	v := strings.TrimSpace(a.st.Pref(key, ""))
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

func (a *App) trackSplitPrefs() {
	a.trackSplitPref(prefSplitPct, &splitPct, &a.layout.splitSeen, &a.layout.splitWritten)
	a.trackSplitPref(prefSplitStackedPct, &splitStackedPct, &a.layout.stackSeen, &a.layout.stackWritten)
	a.trackSplitPref(prefSidebarWidth, &a.sideW, &a.layout.sideSeen, &a.layout.sideWritten)
}

func (a *App) trackSplitPref(key string, v, seen, written *float32) {
	cur := *v
	if cur <= 0 {
		return
	}
	if *seen == 0 || *written == 0 {
		*seen, *written = cur, cur
		return
	}
	if cur == *written {
		*seen = cur
		return
	}
	if cur != *seen {
		*seen = cur
		return
	}
	*written = cur
	if err := a.st.SetPref(key, splitPrefValue(cur)); err != nil {
		a.logf("layout pref: %v", err)
	}
}

func (a *App) layoutPrefOn(key string) bool {
	return strings.TrimSpace(a.st.Pref(key, "true")) != "false"
}

func (a *App) saveLayoutPref(key string, on bool) {
	if err := a.st.SetPref(key, boolPref(on)); err != nil {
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
	if err := a.st.SetPref(prefLayoutMode, mode); err != nil {
		a.logf("layout pref: %v", err)
	}
	a.invalidate()
}

func (a *App) toggleCollectionsPane() {
	a.layout.collections = !a.layout.collections
	a.saveLayoutPref(prefLayoutCollections, a.layout.collections)
	a.invalidate()
	a.viewMenuChanged()
}

func (a *App) toggleItemPane() {
	a.layout.item = !a.layout.item
	if !a.layout.item {
		a.flushNote()
	}
	a.saveLayoutPref(prefLayoutItem, a.layout.item)
	a.invalidate()
	a.viewMenuChanged()
}

func (a *App) toggleTagSelector() {
	a.layout.tags = !a.layout.tags
	a.saveLayoutPref(prefLayoutTags, a.layout.tags)
	a.invalidate()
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
