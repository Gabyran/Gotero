package app

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

const prefItemMenuCfg = "menus.itemContext"

var itemMenuDefaults = []string{
	"在文库中显示",
	"查看附件",
	"查看快照",
	"在文件夹中显示",
	"在访达中显示",
	"在资源管理器中显示",
	"在线查看",
	"添加笔记",
	"从批注添加笔记",
	"添加附件",
	"更新期刊分区",
	"更新被引次数",
	"查找全文",
	"改变上级条目…",
	"添加到分类",
	"从分类中移除条目…",
	"从分类中移除多个条目…",
	"创建图书章节",
	"从章节创建图书",
	"创建条目副本",
	"查看关系图谱",
	"移到回收站…",
	"合并条目…",
	"关联条目",
	"阅读进度",
	"状态与评级",
	"清除阅读时长",
	"复制引文",
	"复制参考文献",
	"复制引用键",
	"导出条目…",
	"导出批注为 Markdown…",
	"用所选条目创建参考文献表…",
	"生成条目报告…",
	"文献矩阵…",
	"检索元数据",
	"识别文字（OCR）…",
	"创建上级条目…",
	"创建上级条目",
	"按上级元数据重命名文件",
	"重建条目索引",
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
	a.invalidate()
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
	a.invalidate()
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
	label   string
	section int
	show    func() bool
	item    func(*ui.MenuItem)
	sub     func(*ui.Menu)
	block   func(*itemMenuBuild)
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

func (p *itemMenuPlan) sep() { p.section++ }

func (p *itemMenuPlan) flush(a *App, m *ui.Menu, cfg *itemMenuConfigState) {
	if len(p.entries) == 0 {
		return
	}
	rank := make(map[string]float64, len(cfg.order))
	for i, l := range cfg.order {
		rank[l] = float64(i + 1)
	}
	keys := make([]float64, len(p.entries))
	last := -1.0
	for i, e := range p.entries {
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
	order := make([]int, len(p.entries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool { return keys[order[x]] < keys[order[y]] })
	labels := make([]string, 0, len(p.entries))
	wrote := false
	section := -1
	for _, i := range order {
		e := p.entries[i]
		labels = append(labels, e.label)
		if cfg.hidden[e.label] || e.show != nil && !e.show() {
			continue
		}
		if wrote && e.section != section {
			m.Separator()
		}
		section = e.section
		wrote = true
		switch {
		case e.sub != nil:
			m.Submenu(tr(e.label), e.sub)
		case e.block != nil:
			e.block(&itemMenuBuild{m: m})
		case e.item != nil:
			e.item(m.Item(tr(e.label)))
		}
	}
	a.menuNoteSeen(labels)
}
