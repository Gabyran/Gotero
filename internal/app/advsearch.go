package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type condDef struct {
	id, label, kind string
}

type advCond struct {
	cond, op, val string
	num, unit     string
}

type advState struct {
	conds     []advCond
	any       bool
	recursive bool
	noKids    bool
	withKin   bool
	key       string
	name      string
	results   []store.Row
	ran       bool
	naming    bool
	draft     string
	collKeys  map[int64]string
	creating  bool
	match     map[int64]bool
}

var opLabels = map[string]string{
	"contains":       "包含",
	"doesNotContain": "不包含",
	"is":             "是",
	"isNot":          "不是",
	"beginsWith":     "开头为",
	"isBefore":       "早于",
	"isAfter":        "晚于",
	"isInTheLast":    "在最近",
}

var kindOps = map[string][]string{
	"text": {"contains", "doesNotContain", "is", "isNot"},
	"note": {"contains", "doesNotContain"},
	"set":  {"is", "isNot"},
	"date": {"is", "isNot", "isBefore", "isAfter", "isInTheLast"},
}

var unitLabels = []struct{ id, label string }{{"days", "天"}, {"months", "月"}, {"years", "年"}}

func condDefs() []condDef {
	defs := []condDef{
		{"collection", "分类", "set"},
		{"savedSearch", "已保存搜索", "set"},
		{"creator", "创作者", "text"},
		{"itemType", "条目类型", "set"},
		{"title", "标题", "text"},
		{"dateAdded", "添加日期", "date"},
		{"dateModified", "修改日期", "date"},
		{"tag", "标签", "text"},
		{"note", "笔记", "note"},
		{"childNote", "条目笔记", "note"},
		{"fulltextContent", "附件内容", "note"},
		{"fileTypeID", "附件类型", "set"},
		{"annotationText", "批注文本", "note"},
		{"annotationComment", "批注评论", "note"},
		{"publicationTitle", fieldName("publicationTitle"), "text"},
		{"date", fieldName("date"), "date"},
		{"accessDate", fieldName("accessDate"), "date"},
		{"anyField", "任何字段", "text"},
	}
	for _, f := range advExtraFields {
		defs = append(defs, condDef{f, fieldName(f), "text"})
	}
	return defs
}

func defOf(id string) condDef {
	for _, d := range condDefs() {
		if d.id == id {
			return d
		}
	}
	return condDef{id, fieldName(id), "text"}
}

func (a *App) openAdvanced(key string) {
	a.initAdvanced(key)
	if a.srch.advWin != nil {
		a.srch.advWin.Focus()
		return
	}
	if a.win == nil {
		return
	}
	a.srch.advWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("高级搜索"),
		Width:     720,
		Height:    560,
		MinWidth:  560,
		MinHeight: 380,
		Content:   ui.View(a.advView),
	})
	a.srch.advWin.OnClosed(func() { a.srch.advWin = nil })
	a.srch.advWin.Show()
	a.srch.advWin.Focus()
}

func (a *App) initAdvanced(key string) {
	ad := advState{collKeys: map[int64]string{}}
	if keys, err := a.st.CollectionKeys(); err == nil {
		ad.collKeys = keys
	}
	if key != "" {
		if ss, err := a.st.SavedSearchByKey(key); err == nil && ss != nil {
			ad.key, ad.name = ss.Key, ss.Name
			for _, cd := range ss.Conditions {
				on := cd.Operator == "true" || cd.Value == "true"
				switch cd.Condition {
				case "joinMode":
					ad.any = cd.Operator == "any" || cd.Value == "any"
				case "recursive":
					ad.recursive = on
				case "noChildren":
					ad.noKids = on
				case "includeParentsAndChildren":
					ad.withKin = on
				case "deleted", "libraryID", "blockStart", "blockEnd":
				default:
					ad.conds = append(ad.conds, a.advFrom(cd))
				}
			}
		}
	}
	if len(ad.conds) == 0 {
		ad.conds = []advCond{{cond: "title", op: "contains", unit: "days"}}
	}
	a.srch.adv = ad
}

func (a *App) advFrom(cd store.Condition) advCond {
	ac := advCond{cond: cd.Condition, op: cd.Operator, val: cd.Value, unit: "days"}
	switch cd.Condition {
	case "collection", "savedSearch":
		if i := strings.LastIndexByte(ac.val, '_'); i >= 0 {
			ac.val = ac.val[i+1:]
		}
	}
	if cd.Operator == "isInTheLast" {
		var n int
		var unit string
		fmt.Sscanf(cd.Value, "%d %s", &n, &unit)
		ac.num = strconv.Itoa(n)
		for _, u := range unitLabels {
			if strings.HasPrefix(unit, strings.TrimSuffix(u.id, "s")) {
				ac.unit = u.id
			}
		}
	}
	return ac
}

func (a *App) advConditions() []store.Condition {
	ad := &a.srch.adv
	var out []store.Condition
	if ad.any {
		out = append(out, store.Condition{Condition: "joinMode", Operator: "any"})
	}
	for _, ac := range ad.conds {
		val := ac.val
		if ac.op == "isInTheLast" {
			val = strings.TrimSpace(ac.num) + " " + ac.unit
		}
		out = append(out, store.Condition{Condition: ac.cond, Operator: ac.op, Value: val})
	}
	flag := func(name string, on bool) {
		out = append(out, store.Condition{Condition: name, Operator: strconv.FormatBool(on)})
	}
	flag("recursive", ad.recursive)
	flag("noChildren", ad.noKids)
	flag("includeParentsAndChildren", ad.withKin)
	return out
}

func (a *App) runAdvanced() {
	ad := &a.srch.adv
	res, err := a.st.Find(a.advConditions(), store.FindOptions{})
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	rows, err := a.st.RowsByIDs(res.Top, a.sort, a.desc)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	ad.results, ad.ran, ad.match = rows, true, res.Match
}

func (a *App) saveAdvanced(name string) {
	ad := &a.srch.adv
	key, err := a.st.SaveSearch(ad.key, name, a.advConditions())
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	ad.key, ad.name, ad.creating = key, name, false
	a.loadSaved()
	if ss, err := a.st.SavedSearchByKey(key); err == nil && ss != nil {
		nav := fmt.Sprintf("search:%d", ss.ID)
		if a.nav == nav || a.cur.kind != "search" {
			a.goNav(nav)
		}
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) advView(c *ui.Context) {
	t := c.Theme()
	ad := &a.srch.adv
	ui.Column(c).Fill().Padding(14, 16).Gap(10).Background(t.Background).Children(func() {
		if ad.key != "" || ad.creating {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "名称:")
				ui.TextInput(c, &ad.name).Grow(1).Label("名称")
			})
		}
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "匹配")
			join := "全部"
			if ad.any {
				join = "任意"
			}
			if ui.Select(c, &join, []string{"全部", "任意"}).Width(80).Label("匹配方式").Changed() {
				ad.any = join == "任意"
			}
			ui.Text(c, "条件：")
		})
		remove, insert := -1, -1
		ui.Column(c).Gap(6).Children(func() {
			for i := range ad.conds {
				ui.Row(c.Key(fmt.Sprintf("cond%d", i))).Gap(6).AlignItems(ui.Center).Children(func() {
					a.condRow(c, i)
					minus := ui.Button(c, "").Label("移除条件").Disabled(len(ad.conds) == 1).Children(func() {
						ui.Icon(c, icons.Get("minus")).FontSize(12)
					})
					if minus.Clicked() {
						remove = i
					}
					if ui.Button(c, "").Label("添加条件").Children(func() {
						ui.Icon(c, icons.Get("plus")).FontSize(12)
					}).Clicked() {
						insert = i
					}
				})
			}
		})
		if remove >= 0 {
			ad.conds = append(ad.conds[:remove], ad.conds[remove+1:]...)
		}
		if insert >= 0 {
			nc := advCond{cond: "title", op: "contains", unit: "days"}
			ad.conds = append(ad.conds[:insert+1], append([]advCond{nc}, ad.conds[insert+1:]...)...)
		}
		ui.Row(c).Gap(16).Wrap().Children(func() {
			ui.Checkbox(c, &ad.recursive, "搜索子分类")
			ui.Checkbox(c, &ad.noKids, "只显示根级条目")
			ui.Checkbox(c, &ad.withKin, "包含匹配项的上级和子条目")
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "搜索").Clicked() {
				a.runAdvanced()
			}
			if ui.Button(c, "清除").Clicked() {
				key, name := ad.key, ad.name
				a.initAdvanced("")
				a.srch.adv.key, a.srch.adv.name = key, name
			}
			ui.Spacer(c)
			if ad.key != "" || ad.creating {
				if ui.Button(c, "保存").Disabled(strings.TrimSpace(ad.name) == "").Clicked() {
					a.saveAdvanced(strings.TrimSpace(ad.name))
				}
			} else if ui.Button(c, "保存搜索…").Clicked() {
				ad.draft = "未命名"
				ad.naming = true
			}
		})
		a.advResults(c, t)
		ui.Modal(c, &ad.naming, func() {
			ui.Column(c).Width(300).Gap(10).Children(func() {
				ui.Text(c, "输入搜索结果的名称：")
				ok := ui.TextInput(c, &ad.draft).AutoFocus().Label("搜索名称").Submitted()
				ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
					if ui.Button(c, "取消").Clicked() {
						ad.naming = false
					}
					if ui.PrimaryButton(c, "确定").Clicked() {
						ok = true
					}
				})
				if ok && strings.TrimSpace(ad.draft) != "" {
					ad.naming = false
					a.saveAdvanced(strings.TrimSpace(ad.draft))
				}
			})
		})
	})
}

func (a *App) condRow(c *ui.Context, i int) {
	ad := &a.srch.adv
	ac := &ad.conds[i]
	defs := condDefs()
	labels := make([]string, len(defs))
	for j, d := range defs {
		labels[j] = d.label
	}
	def := defOf(ac.cond)
	cur := def.label
	if ui.Select(c, &cur, labels).Width(120).Label("条件").Changed() {
		for _, d := range defs {
			if d.label == cur {
				if d.kind != def.kind {
					ac.op, ac.val = kindOps[d.kind][0], ""
				}
				ac.cond, def = d.id, d
			}
		}
		if def.kind == "set" {
			ac.val = ""
		}
	}
	ops := kindOps[def.kind]
	if !containsStr(ops, ac.op) {
		ac.op = ops[0]
	}
	opLabelsList := make([]string, len(ops))
	for j, o := range ops {
		opLabelsList[j] = opLabels[o]
	}
	op := opLabels[ac.op]
	if ui.Select(c, &op, opLabelsList).Width(80).Label("运算符").Changed() {
		for _, o := range ops {
			if opLabels[o] == op {
				ac.op = o
			}
		}
	}
	switch {
	case def.kind == "set":
		a.setValue(c, ac)
	case ac.op == "isInTheLast":
		ui.TextInput(c, &ac.num).Width(60).Label("数量")
		unit := "天"
		for _, u := range unitLabels {
			if u.id == ac.unit {
				unit = u.label
			}
		}
		if ui.Select(c, &unit, []string{"天", "月", "年"}).Width(64).Label("单位").Changed() {
			for _, u := range unitLabels {
				if u.label == unit {
					ac.unit = u.id
				}
			}
		}
		ui.Spacer(c)
	default:
		if ui.TextInput(c, &ac.val).Grow(1).Label("值").Submitted() {
			a.runAdvanced()
		}
	}
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (a *App) setValue(c *ui.Context, ac *advCond) {
	var labels, values []string
	switch ac.cond {
	case "collection":
		for _, r := range a.tree() {
			labels = append(labels, strings.Repeat("  ", r.Depth)+r.C.Name)
			values = append(values, a.srch.adv.collKeys[r.C.ID])
		}
	case "savedSearch":
		for _, ss := range a.srch.saved {
			if ss.Key == a.srch.adv.key {
				continue
			}
			labels = append(labels, ss.Name)
			values = append(values, ss.Key)
		}
	case "fileTypeID":
		for _, ft := range store.FileTypes {
			labels = append(labels, fileTypeLabels[ft.Name])
			values = append(values, ft.ID)
		}
	case "itemType":
		if sc, err := zschema.Load(); err == nil {
			for _, tn := range sc.TypeNames() {
				if tn == "annotation" {
					continue
				}
				labels = append(labels, typeName(tn))
				values = append(values, tn)
			}
		}
	}
	if len(values) == 0 {
		ui.Text(c, "（无）").TextColor(c.Theme().TextMuted).Grow(1)
		return
	}
	cur := ""
	for i, v := range values {
		if v == ac.val {
			cur = labels[i]
		}
	}
	if cur == "" {
		cur, ac.val = labels[0], values[0]
	}
	if ui.Select(c, &cur, labels).Grow(1).Label("值").Changed() {
		for i, l := range labels {
			if l == cur {
				ac.val = values[i]
			}
		}
	}
}

func (a *App) advResults(c *ui.Context, t *ui.Theme) {
	ad := &a.srch.adv
	ui.Column(c).Grow(1).Border(1, t.Border).Radius(6).Clip().Children(func() {
		if !ad.ran {
			ui.Text(c, "设置条件后点“搜索”").TextColor(t.TextMuted).Margin(10)
			return
		}
		ui.Row(c).Padding(4, 10).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, fmt.Sprintf("%d 个条目", len(ad.results))).FontSize(11).TextColor(t.TextMuted)
		})
		ui.Scroll(c).Grow(1).Children(func() {
			for _, r := range ad.results {
				b := ui.ButtonBase(c.Key(r.ID)).Padding(3, 10).Gap(8).AlignItems(ui.Center).Label(r.Title)
				if b.Hovered() {
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					ui.Icon(c, icons.ItemType(r.Type)).FontSize(13).TextColor(t.TextMuted)
					title := r.Title
					if title == "" {
						title = "(无标题)"
					}
					col := t.Text
					if ad.match != nil && !ad.match[r.ID] {
						col = t.TextMuted
					}
					ui.Text(c, title).TextColor(col).SingleLine().Grow(1).Shrink(1)
					who := a.who[r.ID]
					if who == "" {
						who = r.Creators
					}
					ui.Text(c, who).TextColor(t.TextMuted).SingleLine().Width(140)
					ui.Text(c, displayDate(r.Date)).TextColor(t.TextMuted).SingleLine().Width(70)
				})
				if b.Clicked() {
					a.revealItem(r.ID)
				}
				a.advChildRows(c, t, r.ID)
			}
		})
	})
}

func (a *App) revealItem(id int64) {
	if _, ok := a.index[id]; !ok {
		a.navRow = 0
		a.goNav("lib")
	}
	if i, ok := a.index[id]; ok {
		a.selectItem(i)
		a.selDirty = true
	}
	if a.win != nil {
		a.win.Update(func() {})
		a.win.Focus()
	}
}

func (a *App) savedByNav(k string) *store.SavedSearch {
	var id int64
	fmt.Sscanf(k, "search:%d", &id)
	for i := range a.srch.saved {
		if a.srch.saved[i].ID == id {
			return &a.srch.saved[i]
		}
	}
	return nil
}

func (a *App) savedSearchRows() ([]store.Row, error) {
	a.srch.scopeMatch = nil
	var ss *store.SavedSearch
	for i := range a.srch.saved {
		if a.srch.saved[i].ID == a.cur.id {
			ss = &a.srch.saved[i]
		}
	}
	if ss == nil {
		return nil, nil
	}
	res, err := a.st.Find(ss.Conditions, store.FindOptions{})
	if err != nil {
		return nil, err
	}
	a.srch.scopeMatch = res.Match
	return a.st.RowsByIDs(res.Top, a.sort, a.desc)
}

func (a *App) savedSearchMenu(m *ui.Menu, k string) {
	ss := a.savedByNav(k)
	if ss == nil {
		return
	}
	key, name := ss.Key, ss.Name
	conds := ss.Conditions
	if m.Item("编辑搜索").Chosen() {
		a.openAdvanced(key)
	}
	if m.Item("重复搜索").Chosen() {
		a.afterBuild(func() { a.duplicateSavedSearch(name, conds) })
	}
	if m.Item("重命名…").Chosen() {
		a.srch.renameKey, a.srch.renameName, a.srch.renaming = key, name, true
	}
	m.Separator()
	if m.Item("删除搜索…").Chosen() {
		a.srch.deleteKey, a.srch.deleting = key, true
	}
	m.Separator()
	ids := a.savedSearchItemIDs(ss)
	if m.Item("导出…").Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.exportIDs(ids, name) })
	}
	if m.Item("创建参考文献表…").Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.openCreateBib(ids) })
	}
	if m.Item("生成报告…").Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.generateItemReport(ids) })
	}
}

func (a *App) searchModals(c *ui.Context) {
	a.tagselDialogs(c)
	ui.Modal(c, &a.srch.renaming, func() {
		ui.Column(c).Width(300).Gap(10).Children(func() {
			ui.Text(c, "重命名搜索").Bold()
			ok := ui.TextInput(c, &a.srch.renameName).AutoFocus().Label("搜索名称").Submitted()
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.srch.renaming = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					ok = true
				}
			})
			if ok && strings.TrimSpace(a.srch.renameName) != "" {
				a.srch.renaming = false
				a.renameSaved(a.srch.renameKey, strings.TrimSpace(a.srch.renameName))
			}
		})
	})
	ui.Modal(c, &a.srch.deleting, func() {
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Text(c, "删除搜索").Bold()
			name := ""
			if ss, err := a.st.SavedSearchByKey(a.srch.deleteKey); err == nil && ss != nil {
				name = ss.Name
			}
			ui.Text(c, "您确定要删除搜索“"+name+"”吗？")
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.srch.deleting = false
				}
				if ui.PrimaryButton(c, "删除").Clicked() {
					a.srch.deleting = false
					a.deleteSaved(a.srch.deleteKey)
				}
			})
		})
	})
}

func (a *App) renameSaved(key, name string) {
	if err := a.st.RenameSearch(key, name); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.loadSaved()
	if a.cur.kind == "search" {
		if ss := a.savedByNav(a.nav); ss != nil {
			a.cur.name = ss.Name
		}
	}
}

func (a *App) deleteSaved(key string) {
	ss, _ := a.st.SavedSearchByKey(key)
	if err := a.st.DeleteSavedSearch(key); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.loadSaved()
	if ss != nil && a.cur.kind == "search" && a.cur.id == ss.ID {
		a.navRow = 0
		a.goNav("lib")
	}
}
