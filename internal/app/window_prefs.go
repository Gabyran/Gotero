package app

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	prefTabsDragSwitch        = "tabs.dragSwitch"
	prefTabsClosePinned       = "tabs.closePinned"
	prefTabsNewPosition       = "tabs.newPosition"
	prefWindowsRestoreSession = "windows.restoreSession"
	prefPaneOrder             = "panes.order"
)

var defaultPaneSectionOrder = []int{
	secInfo,
	secAbstract,
	secAttachments,
	secNotes,
	secLibColl,
	secBacklinks,
	secRelated,
	secTags,
	secAnnotations,
}

func (a *App) usesWindowConf() bool {
	if a == nil {
		return false
	}
	wc := a.wcore.Load()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conf != nil || (wc != nil && a != wc.host)
}

func (a *App) winPref(key, def string) string {
	if a == nil {
		return def
	}
	a.mu.Lock()
	if a.conf != nil {
		if v, ok := a.conf[key]; ok {
			a.mu.Unlock()
			return v
		}
	}
	st := a.st
	a.mu.Unlock()
	if st == nil {
		return def
	}
	return st.Pref(key, def)
}

func (a *App) setWinPref(key, value string) error {
	if a == nil {
		return nil
	}
	wc := a.wcore.Load()
	a.mu.Lock()
	if a.conf != nil || (wc != nil && a != wc.host) {
		if a.conf == nil {
			a.conf = map[string]string{}
		}
		a.conf[key] = value
		a.mu.Unlock()
		return nil
	}
	st := a.st
	a.mu.Unlock()
	if st == nil {
		return nil
	}
	return st.SetPref(key, value)
}

func (a *App) columnsPrefString() string {
	defs := a.columnDefs()
	ids := make([]string, 0, len(defs)+len(a.colOn))
	seen := make(map[string]bool, len(defs))
	for _, c := range defs {
		seen[c.ID] = true
		if a.columnVisible(c.ID) {
			ids = append(ids, c.ID)
		}
	}
	off := make([]string, 0, len(a.colOn))
	for id, on := range a.colOn {
		if !on || seen[id] || !strings.HasPrefix(id, xcolsPrefix) {
			continue
		}
		off = append(off, id)
	}
	slices.Sort(off)
	ids = append(ids, off...)
	return strings.Join(ids, ",")
}

func (a *App) exportWinConf() map[string]string {
	out := map[string]string{}
	if a == nil {
		return out
	}
	a.mu.Lock()
	if a.conf != nil {
		maps.Copy(out, a.conf)
	}
	a.mu.Unlock()
	if a.colOn == nil {
		return out
	}
	out[colsPref] = a.columnsPrefString()
	if a.columnVisible(progressKind) {
		out[prefProgressCol] = "1"
	} else {
		out[prefProgressCol] = "0"
	}
	out[tableLayoutPref] = a.tableLayoutJSON()
	if a.sort != "" {
		out[sortPref] = a.sortPrefValue()
	}
	out[prefLayoutCollections] = boolPref(a.layout.collections)
	out[prefLayoutItem] = boolPref(a.layout.item)
	out[prefLayoutTags] = boolPref(a.layout.tags)
	if a.layout.stacked {
		out[prefLayoutMode] = layoutStacked
	} else {
		out[prefLayoutMode] = layoutStandard
	}
	if a.lib.v != nil {
		if sp := a.lib.v.split.Peek(); sp > 0 {
			out[prefSplitPct] = splitPrefValue(sp)
		}
		if ssp := a.lib.v.splitStacked.Peek(); ssp > 0 {
			out[prefSplitStackedPct] = splitPrefValue(ssp)
		}
	}
	if a.sigs != nil {
		if sw := a.sigs.sideW.Peek(); sw > 0 {
			out[prefSidebarWidth] = splitPrefValue(sw)
		}
	}
	if a.srch.mode != "" {
		out["search.quicksearchMode"] = a.srch.mode
	}
	out["tagSelector.showAutomatic"] = strconv.FormatBool(a.srch.showAuto)
	out["tagSelector.displayAllTags"] = strconv.FormatBool(a.srch.allTags)
	for sec, name := range paneSectionNames {
		out["panes."+name+".open"] = strconv.FormatBool(!a.shut[sec])
	}
	if po := a.winPref(prefPaneOrder, ""); po != "" {
		out[prefPaneOrder] = po
	}
	return out
}

func (a *App) reloadWindowPrefs() {
	if a == nil || a.st == nil {
		return
	}
	a.loadColumns()
	a.loadTableLayout()
	a.loadViewGroups()
	a.loadLayout()
	a.loadViewOptions()
	a.loadPaneSections()
	a.loadSort()
	a.loadSearch()
	a.tblCols = a.visibleColumns()
	a.columnsChanged()
	a.refreshMain()
}

func normalizePaneSectionOrder(in []int) []int {
	out := make([]int, 0, len(defaultPaneSectionOrder))
	seen := make(map[int]bool, len(defaultPaneSectionOrder))
	for _, sec := range in {
		if _, ok := paneSectionNames[sec]; !ok || seen[sec] {
			continue
		}
		seen[sec] = true
		out = append(out, sec)
	}
	for _, sec := range defaultPaneSectionOrder {
		if !seen[sec] {
			seen[sec] = true
			out = append(out, sec)
		}
	}
	return out
}

func parsePaneOrderToken(tok string) (int, bool) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return 0, false
	}
	for sec, name := range paneSectionNames {
		if name == tok {
			return sec, true
		}
	}
	if n, err := strconv.Atoi(tok); err == nil {
		if _, ok := paneSectionNames[n]; ok {
			return n, true
		}
	}
	return 0, false
}

func (a *App) paneOrder() []int {
	raw := strings.TrimSpace(a.winPref(prefPaneOrder, ""))
	if raw == "" {
		return slices.Clone(defaultPaneSectionOrder)
	}
	var parsed []int
	for _, part := range strings.Split(raw, ",") {
		if sec, ok := parsePaneOrderToken(part); ok {
			parsed = append(parsed, sec)
		}
	}
	return normalizePaneSectionOrder(parsed)
}

func (a *App) setPaneOrder(order []int) {
	norm := normalizePaneSectionOrder(order)
	names := make([]string, 0, len(norm))
	for _, sec := range norm {
		if name, ok := paneSectionNames[sec]; ok {
			names = append(names, name)
		}
	}
	_ = a.setWinPref(prefPaneOrder, strings.Join(names, ","))
}
