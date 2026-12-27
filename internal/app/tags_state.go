package app

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	prefTagNested    = "tagSelector.nested"
	prefTagSeparator = "tagSelector.separator"
	prefTagSort      = "tagSelector.sort"
	prefTagPinned    = "tagSelector.pinned"
	prefTagRecent    = "tagSelector.recent"
)

var tagSeparators = []string{"/", "::", ">", "|"}

type tagPanelSignals struct {
	rev   *ui.Signal[int]
	query *ui.Signal[string]
}

type tagPanelState struct {
	loaded  bool
	nest    bool
	sep     string
	order   string
	pinned  []string
	recent  map[string]int64
	folded  map[string]bool
	tree    []tagRow
	info    map[string]tagInfo
	paths   map[string][]string
	pathSep string
	qt      quickTagState
	merge   tagMergeState
	sigs    *tagPanelSignals
}

func (p *tagPanelState) sig() *tagPanelSignals {
	if p.sigs == nil {
		p.sigs = &tagPanelSignals{
			rev:   ui.NewSignal(0),
			query: ui.NewSignal(""),
		}
	}
	return p.sigs
}

func (a *App) ensureTagPanelLoaded() {
	p := &a.srch.tp
	if p.loaded || a.st == nil {
		return
	}
	a.loadTagPanel()
	if a.srch.itemTags == nil {
		a.srch.showAuto = a.st.Pref("tagSelector.showAutomatic", "true") == "true"
		a.srch.allTags = a.st.Pref("tagSelector.displayAllTags", "false") == "true"
		a.wp2bLoadItemTags()
	}
	a.tagPanelRefresh()
}

func (a *App) loadTagPanel() {
	p := &a.srch.tp
	p.loaded = true
	p.nest = a.st.Pref(prefTagNested, "true") == "true"
	p.sep = tagSeparatorOf(a.st.Pref(prefTagSeparator, "/"))
	p.order = tagOrderOf(a.st.Pref(prefTagSort, tagSortName))
	p.pinned = nil
	p.folded = map[string]bool{}
	p.recent = map[string]int64{}
	if raw := a.st.Pref(prefTagPinned, ""); raw != "" {
		var names []string
		if json.Unmarshal([]byte(raw), &names) == nil {
			for _, n := range names {
				if n = strings.TrimSpace(n); n != "" {
					p.pinned = append(p.pinned, n)
				}
			}
		}
	}
	if raw := a.st.Pref(prefTagRecent, ""); raw != "" {
		var recent map[string]int64
		if json.Unmarshal([]byte(raw), &recent) == nil && recent != nil {
			p.recent = recent
		}
	}
}

func tagSeparatorOf(v string) string {
	for _, s := range tagSeparators {
		if v == s {
			return s
		}
	}
	return tagSeparators[0]
}

func tagOrderOf(v string) string {
	switch v {
	case tagSortCount, tagSortRecent, tagSortName:
		return v
	}
	return tagSortName
}

func (a *App) setTagNested(on bool) {
	a.ensureTagPanelLoaded()
	a.srch.tp.nest = on
	_ = a.st.SetPref(prefTagNested, boolPrefValue(on))
	a.tagPanelRefresh()
	a.prefsChanged()
}

func (a *App) setTagSeparator(sep string) {
	a.ensureTagPanelLoaded()
	a.srch.tp.sep = tagSeparatorOf(sep)
	_ = a.st.SetPref(prefTagSeparator, a.srch.tp.sep)
	a.tagPanelRefresh()
	a.prefsChanged()
}

func (a *App) setTagOrder(order string) {
	a.ensureTagPanelLoaded()
	a.srch.tp.order = tagOrderOf(order)
	_ = a.st.SetPref(prefTagSort, a.srch.tp.order)
	a.tagPanelRefresh()
	a.prefsChanged()
}

func (a *App) wp2bSetTagPref(key string, on *bool, v bool) {
	a.setTagPref(key, on, v)
	if *on != v {
		*on = v
		if a.st != nil {
			_ = a.st.SetPref(key, boolPrefValue(v))
		}
		a.refreshTags()
		a.tagPanelRefresh()
	}
	a.prefsChanged()
}

func (a *App) savePinned() error {
	raw, err := json.Marshal(a.srch.tp.pinned)
	if err != nil {
		return err
	}
	return a.st.SetPref(prefTagPinned, string(raw))
}

func (a *App) tagPinned(name string) bool {
	for _, n := range a.srch.tp.pinned {
		if n == name {
			return true
		}
	}
	return false
}

func (a *App) toggleTagPin(name string) {
	a.ensureTagPanelLoaded()
	p := &a.srch.tp
	if name == "" {
		return
	}
	if a.tagPinned(name) {
		out := make([]string, 0, len(p.pinned))
		for _, n := range p.pinned {
			if n != name {
				out = append(out, n)
			}
		}
		p.pinned = out
		a.setStatus("已取消置顶“" + name + "”")
	} else {
		p.pinned = append(p.pinned, name)
		a.setStatus("已置顶“" + name + "”")
	}
	if err := a.savePinned(); err != nil {
		a.setStatus(err.Error())
	}
	a.tagPanelRefresh()
	a.prefsChanged()
}

func (a *App) tagPinRename(old, name string) {
	p := &a.srch.tp
	if len(p.pinned) == 0 || old == name {
		return
	}
	out := make([]string, 0, len(p.pinned))
	seen := map[string]bool{}
	changed := false
	for _, n := range p.pinned {
		if n == old {
			n = name
			changed = true
		}
		if n == "" || seen[n] {
			changed = true
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	if !changed {
		return
	}
	p.pinned = out
	if err := a.savePinned(); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) tagPinDrop(name string) {
	a.tagPinRename(name, "")
}

func (a *App) tagFoldToggle(path string) {
	p := &a.srch.tp
	if p.folded == nil {
		p.folded = map[string]bool{}
	}
	p.folded[path] = !p.folded[path]
	a.tagPanelRefresh()
}

func (a *App) tagPanelReveal(name string) {
	p := &a.srch.tp
	if !p.nest {
		return
	}
	for _, anc := range tagAncestors(name, p.sep) {
		delete(p.folded, anc)
	}
}

func (a *App) tagPrefixes(name, sep string) []string {
	p := &a.srch.tp
	if p.paths == nil || p.pathSep != sep {
		p.paths = map[string][]string{}
		p.pathSep = sep
	}
	if v, ok := p.paths[name]; ok {
		return v
	}
	v := tagPathPrefixes(tagPathOf(name, tagTreeOpts{sep: sep}), sep)
	p.paths[name] = v
	return v
}

func (a *App) tagPathCached(name, sep string) string {
	if paths := a.tagPrefixes(name, sep); len(paths) > 0 {
		return paths[len(paths)-1]
	}
	return name
}

func (a *App) noteTagUse(names ...string) {
	p := &a.srch.tp
	if p.recent == nil {
		p.recent = map[string]int64{}
	}
	now := time.Now().Unix()
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			p.recent[n] = now
		}
	}
	if len(p.recent) > 500 {
		oldest, key := now+1, ""
		for k, v := range p.recent {
			if v < oldest {
				oldest, key = v, k
			}
		}
		delete(p.recent, key)
	}
	if raw, err := json.Marshal(p.recent); err == nil && a.st != nil {
		_ = a.st.SetPref(prefTagRecent, string(raw))
	}
}

func (a *App) tagPanelInfo(names []string, counts map[string]int, manual map[string]bool, colorMap map[string]string, sep string) map[string]tagInfo {
	p := &a.srch.tp
	info := map[string]tagInfo{}
	for _, name := range names {
		path := a.tagPathCached(name, sep)
		inf, seen := info[path]
		if !seen {
			inf.auto = true
		}
		inf.isTag = true
		if manual[name] {
			inf.auto = false
		}
		if c := colorMap[name]; c != "" && inf.color == "" {
			inf.color = c
		}
		if r := p.recent[name]; r > inf.recent {
			inf.recent = r
		}
		info[path] = inf
	}
	for path, inf := range info {
		inf.count = counts[path]
		if r := p.recent[path]; r > inf.recent {
			inf.recent = r
		}
		info[path] = inf
	}
	return info
}
