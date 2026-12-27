package app

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

const prefItemMenuCfg = "menus.itemContext"

var itemMenuDefaults = []string{
	"查看附件",
	"查看快照",
	"在文库中显示",
	"在文件管理器中显示",
	"在访达中显示",
	"在资源管理器中显示",
	"在线查看",
	"查看关系图谱",
	"添加笔记",
	"从批注添加笔记",
	"添加附件",
	"添加到分类",
	"从分类中移除条目…",
	"从分类中移除多个条目…",
	"状态与评级",
	"阅读进度",
	"清除阅读时长",
	"改变上级条目…",
	"创建图书章节",
	"从章节创建图书",
	"创建条目副本",
	"合并条目…",
	"关联条目",
	"复制引文",
	"复制参考文献",
	"复制引用键",
	"导出条目…",
	"导出批注为 Markdown…",
	"用所选条目创建参考文献表…",
	"生成条目报告…",
	"文献矩阵…",
	"更新期刊分区",
	"更新被引次数",
	"检索元数据",
	"查找全文",
	"识别文字（OCR）…",
	"创建上级条目…",
	"创建上级条目",
	"按上级元数据重命名文件",
	"重建条目索引",
	"移到回收站…",
}

type itemMenuConfig struct {
	Order  []string `json:"order"`
	Hidden []string `json:"hidden"`
}

type itemMenuConfigState struct {
	loaded bool
	order  []string
	hidden map[string]bool
	seen   []string
	seenOn map[string]bool
}

func (a *App) menuCfg() *itemMenuConfigState {
	st := &a.mencfg
	if st.loaded {
		return st
	}
	st.loaded = true
	st.hidden = map[string]bool{}
	st.seenOn = map[string]bool{}
	raw := strings.TrimSpace(a.st.Pref(prefItemMenuCfg, ""))
	var cfg itemMenuConfig
	if raw != "" && json.Unmarshal([]byte(raw), &cfg) == nil {
		st.order = mergeMenuOrder(itemMenuDefaults, cfg.Order)
		for _, l := range cfg.Hidden {
			if strings.TrimSpace(l) != "" {
				st.hidden[l] = true
			}
		}
		return st
	}
	st.order = append([]string(nil), itemMenuDefaults...)
	return st
}

func mergeMenuOrder(defaults, stored []string) []string {
	clean := make([]string, 0, len(stored))
	seen := map[string]bool{}
	for _, l := range stored {
		l = strings.TrimSpace(l)
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		clean = append(clean, l)
	}
	pos := make(map[string]int, len(clean))
	for i, l := range clean {
		pos[l] = i
	}
	out := make([]string, 0, len(defaults)+len(clean))
	have := map[string]bool{}
	add := func(l string) {
		if have[l] {
			return
		}
		have[l] = true
		out = append(out, l)
	}
	j := 0
	for _, d := range defaults {
		if p, ok := pos[d]; ok {
			for j <= p && j < len(clean) {
				add(clean[j])
				j++
			}
			continue
		}
		add(d)
	}
	for ; j < len(clean); j++ {
		add(clean[j])
	}
	return out
}

func (a *App) saveMenuCfg() {
	st := a.menuCfg()
	cfg := itemMenuConfig{Order: st.order}
	for _, l := range st.order {
		if st.hidden[l] {
			cfg.Hidden = append(cfg.Hidden, l)
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if err := a.st.SetPref(prefItemMenuCfg, string(raw)); err != nil {
		a.setStatus(err.Error())
	}
	a.prefsChanged()
}

func (a *App) menuEntryHidden(label string) bool {
	return a.menuCfg().hidden[label]
}

func (a *App) setMenuItemHidden(label string, on bool) {
	st := a.menuCfg()
	if on {
		st.hidden[label] = true
	} else {
		delete(st.hidden, label)
	}
	a.saveMenuCfg()
}

func (a *App) menuNoteSeen(labels []string) {
	st := a.menuCfg()
	for _, l := range labels {
		if l == "" || st.seenOn[l] {
			continue
		}
		st.seenOn[l] = true
		st.seen = append(st.seen, l)
	}
}

func (a *App) menuMoveEntry(from, to int) {
	st := a.menuCfg()
	n := len(st.order)
	if from < 0 || from >= n || to < 0 || to >= n || from == to {
		return
	}
	moved := st.order[from]
	st.order = append(st.order[:from], st.order[from+1:]...)
	st.order = append(st.order[:to], append([]string{moved}, st.order[to:]...)...)
	a.saveMenuCfg()
}

func (a *App) resetItemMenu() {
	st := a.menuCfg()
	st.order = append([]string(nil), itemMenuDefaults...)
	st.hidden = map[string]bool{}
	if err := a.st.SetPref(prefItemMenuCfg, ""); err != nil {
		a.setStatus(err.Error())
	}
	a.prefsChanged()
}

func (a *App) menuRankedLabels() []string {
	st := a.menuCfg()
	seen := make([]string, 0, len(st.seen))
	for _, l := range st.order {
		if st.seenOn[l] {
			seen = append(seen, l)
		}
	}
	return seen
}

type itemMenuPlanEntry struct {
	label     string
	anchor    string
	section   int
	show      func() bool
	item      func(*ui.MenuItem)
	sub       func(*ui.Menu)
	block     func(*itemMenuBuild)
	container func(*itemMenuPlan)
}

type itemMenuPlan struct {
	entries []itemMenuPlanEntry
	section int
}

func (p *itemMenuPlan) item(label string, build func(*ui.MenuItem)) {
	p.entries = append(p.entries, itemMenuPlanEntry{label: label, section: p.section, item: build})
}

func (p *itemMenuPlan) sub(label string, build func(*ui.Menu)) {
	p.entries = append(p.entries, itemMenuPlanEntry{label: label, section: p.section, sub: build})
}

func (p *itemMenuPlan) block(label string, build func(*itemMenuBuild)) {
	p.entries = append(p.entries, itemMenuPlanEntry{label: label, section: p.section, block: build})
}

func (p *itemMenuPlan) blockIf(show func() bool, label string, build func(*itemMenuBuild)) {
	p.entries = append(p.entries, itemMenuPlanEntry{label: label, section: p.section, show: show, block: build})
}

func (p *itemMenuPlan) container(label, anchor string, build func(*itemMenuPlan)) {
	p.entries = append(p.entries, itemMenuPlanEntry{label: label, anchor: anchor, section: p.section, container: build})
}

func (p *itemMenuPlan) sep() { p.section++ }

func sortPlanEntries(entries []itemMenuPlanEntry, rank map[string]float64) []itemMenuPlanEntry {
	keys := make([]float64, len(entries))
	last := -1.0
	for i, e := range entries {
		if r, ok := rank[e.label]; ok {
			keys[i] = r
			last = r
			continue
		}
		if last >= 0 {
			keys[i] = last + 0.001*float64(i+1)
		} else {
			keys[i] = -1 + 0.001*float64(i)
		}
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool { return keys[order[x]] < keys[order[y]] })
	out := make([]itemMenuPlanEntry, len(entries))
	for pos, i := range order {
		out[pos] = entries[i]
	}
	return out
}

func emitPlanEntry(m *ui.Menu, e itemMenuPlanEntry) {
	label := tr(e.label)
	if e.label == "批量编辑字段…" {
		label = batchEditText("批量编辑字段…", "Batch Edit Fields…")
	}
	switch {
	case e.sub != nil:
		m.Submenu(label, e.sub)
	case e.block != nil:
		e.block(&itemMenuBuild{m: m})
	case e.item != nil:
		e.item(m.Item(label))
	}
}

func (p *itemMenuPlan) flush(a *App, m *ui.Menu, cfg *itemMenuConfigState) {
	entries := append([]itemMenuPlanEntry(nil), p.entries...)
	if a != nil && !a.inTrash() {
		hasBatch := false
		hasUnrelate := false
		relateIdx := -1
		relateSec := p.section
		batchSec := p.section
		for i, e := range entries {
			if e.label == "批量编辑字段…" {
				hasBatch = true
			}
			if e.label == "关联条目" {
				relateIdx = i
				relateSec = e.section
			}
			if e.label == "取消关联条目" {
				hasUnrelate = true
			}
			if e.label == "关联条目" || e.label == "合并条目…" {
				batchSec = e.section
			}
		}
		if relateIdx >= 0 && !hasUnrelate {
			if relIDs := a.wp2bRegularIDs(a.wp2bTopIDs(a.wp2bChosenIDs())); len(relIDs) > 1 && a.hasRelatedPair(relIDs) {
				unrelateEntry := itemMenuPlanEntry{
					label:   "取消关联条目",
					section: relateSec,
					item: func(it *ui.MenuItem) {
						it.OnClick(func() { a.unrelateItems(relIDs) })
					},
				}
				entries = append(entries[:relateIdx+1], append([]itemMenuPlanEntry{unrelateEntry}, entries[relateIdx+1:]...)...)
			}
		}
		if !hasBatch {
			if batchIDs := a.wp2bRegularIDs(a.wp2bTopIDs(a.wp2bChosenIDs())); len(batchIDs) > 1 {
				entries = append(entries, itemMenuPlanEntry{
					label:   "批量编辑字段…",
					section: batchSec,
					item: func(it *ui.MenuItem) {
						it.OnClick(func() { a.openBatchEdit(batchIDs) })
					},
				})
			}
		}
	}
	if len(entries) == 0 {
		return
	}
	rank := make(map[string]float64, len(cfg.order))
	for i, l := range cfg.order {
		rank[l] = float64(i + 1)
	}
	type resolved struct {
		entry itemMenuPlanEntry
		vis   []itemMenuPlanEntry
		key   float64
	}
	items := make([]resolved, 0, len(entries))
	labels := make([]string, 0, len(entries))
	last := -1.0
	for i, e := range entries {
		if e.container == nil {
			if e.label != "批量编辑字段…" && e.label != "取消关联条目" {
				labels = append(labels, e.label)
			}
			if cfg.hidden[e.label] || e.show != nil && !e.show() {
				continue
			}
			k := 0.0
			if r, ok := rank[e.label]; ok {
				k = r
				last = r
			} else if e.label == "取消关联条目" {
				if r, ok := rank["关联条目"]; ok {
					k = r + 0.0005
				} else if last >= 0 {
					k = last + 0.001*float64(i+1)
				} else {
					k = -1 + 0.001*float64(i)
				}
			} else if last >= 0 {
				k = last + 0.001*float64(i+1)
			} else {
				k = -1 + 0.001*float64(i)
			}
			items = append(items, resolved{entry: e, key: k})
			continue
		}
		sub := &itemMenuPlan{section: e.section}
		e.container(sub)
		var vis []itemMenuPlanEntry
		for _, se := range sub.entries {
			labels = append(labels, se.label)
			if cfg.hidden[se.label] || se.show != nil && !se.show() {
				continue
			}
			vis = append(vis, se)
		}
		if len(vis) == 0 {
			continue
		}
		vis = sortPlanEntries(vis, rank)
		minRank := -1.0
		for _, se := range vis {
			if r, ok := rank[se.label]; ok && (minRank < 0 || r < minRank) {
				minRank = r
			}
		}
		if minRank < 0 && e.anchor != "" {
			if r, ok := rank[e.anchor]; ok {
				minRank = r + 0.001
			}
		}
		k := 0.0
		if minRank >= 0 {
			k = minRank
			last = minRank
		} else if last >= 0 {
			k = last + 0.001*float64(i+1)
		} else {
			k = -1 + 0.001*float64(i)
		}
		items = append(items, resolved{entry: e, vis: vis, key: k})
	}
	a.menuNoteSeen(labels)
	sort.SliceStable(items, func(x, y int) bool { return items[x].key < items[y].key })
	wrote := false
	section := -1
	for _, it := range items {
		if wrote && it.entry.section != section {
			m.Separator()
		}
		section = it.entry.section
		wrote = true
		if it.entry.container == nil {
			emitPlanEntry(m, it.entry)
			continue
		}
		if len(it.vis) == 1 && it.vis[0].label != "阅读进度" {
			emitPlanEntry(m, it.vis[0])
			continue
		}
		label := it.entry.label
		vis := it.vis
		m.Submenu(tr(label), func(sm *ui.Menu) {
			for _, se := range vis {
				emitPlanEntry(sm, se)
			}
		})
	}
}
