//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

const advSearchDelay = 180 * time.Millisecond

type condDef struct {
	id, label, kind string
}

type advCond struct {
	cond, op, val string
	num, unit     string
}

type advState struct {
	conds      []advCond
	any        bool
	recursive  bool
	noKids     bool
	withKin    bool
	key        string
	name       string
	results    []store.Row
	ran        bool
	naming     bool
	draft      string
	collKeys   map[int64]string
	creating   bool
	match      map[int64]bool
	optsOpen   bool
	dirty      bool
	due        time.Time
	selectedID int64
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
		{"collection", tr("分类"), "set"},
		{"savedSearch", tr("已保存搜索"), "set"},
		{"creator", tr("创作者"), "text"},
		{"itemType", tr("条目类型"), "set"},
		{"title", tr("标题"), "text"},
		{"dateAdded", tr("添加日期"), "date"},
		{"dateModified", tr("修改日期"), "date"},
		{"tag", tr("标签"), "text"},
		{"note", tr("笔记"), "note"},
		{"childNote", tr("条目笔记"), "note"},
		{"fulltextContent", tr("附件内容"), "note"},
		{"fileTypeID", tr("附件类型"), "set"},
		{"annotationText", tr("批注文本"), "note"},
		{"annotationComment", tr("批注评论"), "note"},
		{"publicationTitle", fieldName("publicationTitle"), "text"},
		{"date", fieldName("date"), "date"},
		{"accessDate", fieldName("accessDate"), "date"},
		{"anyField", tr("任何字段"), "text"},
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
		a.srch.advWin.Update(func() {})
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
	if key != "" && a.advHasInput() {
		a.runAdvanced()
	}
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

func (a *App) advHasInput() bool {
	for _, ac := range a.srch.adv.conds {
		def := defOf(ac.cond)
		switch {
		case def.kind == "set":
			if strings.TrimSpace(ac.val) != "" {
				return true
			}
		case ac.op == "isInTheLast":
			if strings.TrimSpace(ac.num) != "" {
				return true
			}
		default:
			if strings.TrimSpace(ac.val) != "" {
				return true
			}
		}
	}
	return false
}

func (a *App) syncAdvanced() {
	ad := &a.srch.adv
	if !a.advHasInput() {
		ad.results = nil
		ad.ran = false
		ad.match = nil
		ad.selectedID = 0
		return
	}
	a.runAdvanced()
}

func (a *App) scheduleAdvanced(c *ui.Context) {
	ad := &a.srch.adv
	ad.dirty = true
	ad.due = c.Now().Add(advSearchDelay)
	c.After(advSearchDelay)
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
	keep := false
	for _, r := range rows {
		if r.ID == ad.selectedID {
			keep = true
			break
		}
	}
	if !keep {
		if len(rows) > 0 {
			ad.selectedID = rows[0].ID
		} else {
			ad.selectedID = 0
		}
	}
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
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	ad := &a.srch.adv
	if ad.dirty && !c.Now().Before(ad.due) {
		ad.dirty = false
		a.syncAdvanced()
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(th.Background).Children(func() {
		a.advLeftPane(c, th)
		a.advRightPane(c, th)
	})
}

func (a *App) advLeftPane(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	ui.Column(c).Width(286).FillHeight().Shrink(0).Background(marginColor(th)).
		BorderWidth(0, 1, 0, 0).BorderColor(th.Border).Children(func() {
		ui.Scroll(c.Key("adv.left.scroll")).Fill().Padding(16, 14, 14, 14).Gap(12).Children(func() {
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Text(c, tr("高级搜索")).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.25).TextColor(th.Text)
				ui.Text(c, tr("条件一改，右边马上跟着变。")).FontSize(12).LineHeight(1.4).TextColor(th.TextMuted)
			})
			if ad.key != "" || ad.creating {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("名称:")).FontSize(12).TextColor(th.TextMuted)
					ui.TextInput(c.Key("adv.name"), &ad.name).Grow(1).MinWidth(0).Label(tr("名称"))
				})
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("匹配")).FontSize(13).TextColor(th.Text)
				joinIdx := 0
				if ad.any {
					joinIdx = 1
				}
				if ui.Segmented(c.Key("adv.join"), &joinIdx, tr("全部"), tr("任一")).
					FontSize(12).Background(th.Background).Label(tr("匹配方式")).Changed() {
					ad.any = joinIdx == 1
					ad.dirty = false
					a.syncAdvanced()
				}
			})

			remove, changedImmediate := -1, false
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				for i := range ad.conds {
					ui.Column(c.Key(fmt.Sprintf("adv.cond.%d", i))).
						FillWidth().Background(th.Surface).Border(1, th.Border).Radius(10).
						Padding(8, 10).Gap(7).Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							if a.condFieldSelect(c, i) {
								changedImmediate = true
							}
							ui.Spacer(c)
							rm := ui.ButtonBase(c.Key(fmt.Sprintf("adv.rm.%d", i))).
								Size(22, 22).Radius(6).AlignItems(ui.Center).Justify(ui.Center).
								Label(tr("移除条件")).Tooltip(tr("移除条件")).Disabled(len(ad.conds) == 1)
							hovered := rm.Hovered() && len(ad.conds) > 1
							if hovered {
								rm.Background(th.SurfaceHover)
							}
							hoverFade(rm, hovered)
							rm.Children(func() {
								col := th.TextMuted
								if len(ad.conds) == 1 {
									col = margin(th).InkQuaternary
								}
								ui.Icon(c, icons.Get("x")).FontSize(13).TextColor(col)
							})
							if rm.Clicked() {
								remove = i
							}
						})
						ui.Box(c).FillWidth().Height(1).Background(settingsRuleColor(th))
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							if a.condOpAndValue(c, i) {
								changedImmediate = true
							}
						})
					})
				}
			})
			if remove >= 0 {
				ad.conds = append(ad.conds[:remove], ad.conds[remove+1:]...)
				ad.dirty = false
				a.syncAdvanced()
			} else if changedImmediate {
				ad.dirty = false
				a.syncAdvanced()
			}

			ui.Row(c).FillWidth().Children(func() {
				add := ui.ButtonBase(c.Key("adv.add")).Padding(4, 6).Radius(6).Gap(5).
					AlignItems(ui.Center).Label(tr("添加条件"))
				hovered := add.Hovered()
				if hovered {
					add.Background(margin(th).Fill)
				}
				hoverFade(add, hovered)
				add.Children(func() {
					ui.Icon(c, icons.Get("plus")).FontSize(13).TextColor(th.Text)
					ui.Text(c, tr("添加条件")).FontSize(13).TextColor(th.Text)
				})
				if add.Clicked() {
					nc := advCond{cond: "title", op: "contains", unit: "days"}
					ad.conds = append(ad.conds, nc)
				}
			})

			a.advMoreOptions(c, th)
		})

		a.advLeftFooter(c, th)
	})
}

func (a *App) advMoreOptions(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	optCount := 0
	if ad.recursive {
		optCount++
	}
	if ad.noKids {
		optCount++
	}
	if ad.withKin {
		optCount++
	}
	optSummary := tr("全关")
	if optCount > 0 {
		optSummary = trf("已开 %d 项", optCount)
	}
	chev := "chevron-right"
	if ad.optsOpen {
		chev = "chevron-down"
	}
	ui.Row(c).FillWidth().Children(func() {
		optToggle := ui.ButtonBase(c.Key("adv.opts.toggle")).Padding(4, 6).Radius(6).Gap(5).
			AlignItems(ui.Center).Label(tr("更多选项"))
		hovered := optToggle.Hovered()
		if hovered {
			optToggle.Background(margin(th).Fill)
		}
		hoverFade(optToggle, hovered)
		optToggle.Children(func() {
			ui.Icon(c, icons.Get(chev)).FontSize(13).TextColor(th.TextMuted)
			ui.Text(c, tr("更多选项")).FontSize(12).FontWeight(500).TextColor(th.Text)
			ui.Text(c, "· "+optSummary).FontSize(12).TextColor(th.TextMuted)
		})
		if optToggle.Clicked() {
			ad.optsOpen = !ad.optsOpen
		}
	})
	if ad.optsOpen {
		ui.Column(c).FillWidth().Padding(0, 0, 0, 8).Gap(6).Children(func() {
			if ui.Checkbox(c.Key("adv.opt.recursive"), &ad.recursive, tr("搜索子分类")).Changed() {
				ad.dirty = false
				a.syncAdvanced()
			}
			if ui.Checkbox(c.Key("adv.opt.nokids"), &ad.noKids, tr("只显示根级条目")).Changed() {
				ad.dirty = false
				a.syncAdvanced()
			}
			if ui.Checkbox(c.Key("adv.opt.withkin"), &ad.withKin, tr("包含匹配项的上级和子条目")).Changed() {
				ad.dirty = false
				a.syncAdvanced()
			}
		})
	}
}

func (a *App) advLeftFooter(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	ui.Column(c).FillWidth().Padding(10, 14).BorderWidth(1, 0, 0, 0).BorderColor(th.Border).Children(func() {
		if ad.naming {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				var submitted bool
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("存成")).FontSize(12).TextColor(th.TextMuted)
					in := ui.TextInput(c.Key("adv.draft"), &ad.draft).Grow(1).MinWidth(0).
						AutoFocus().Placeholder(tr("输入搜索名称")).Label(tr("搜索名称"))
					submitted = in.Submitted()
				})
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					if a.advSecondaryButton(c, th, "adv.cancelSave", tr("取消")) {
						ad.naming = false
					}
					ui.Spacer(c)
					if (ui.PrimaryButton(c.Key("adv.confirmSave"), tr("存到侧栏")).
						Disabled(strings.TrimSpace(ad.draft) == "").Clicked() || submitted) &&
						strings.TrimSpace(ad.draft) != "" {
						ad.naming = false
						a.saveAdvanced(strings.TrimSpace(ad.draft))
					}
				})
			})
			return
		}
		ui.Row(c).FillWidth().MinHeight(33).AlignItems(ui.Center).Children(func() {
			if a.advSecondaryButton(c, th, "adv.clear", tr("清空")) {
				key, name, creating := ad.key, ad.name, ad.creating
				a.initAdvanced("")
				a.srch.adv.key, a.srch.adv.name, a.srch.adv.creating = key, name, creating
				if key != "" {
					a.syncAdvanced()
				}
			}
			ui.Spacer(c)
			if ad.key != "" || ad.creating {
				if ui.PrimaryButton(c.Key("adv.save"), tr("保存")).
					Disabled(strings.TrimSpace(ad.name) == "").Clicked() {
					a.saveAdvanced(strings.TrimSpace(ad.name))
				}
			} else {
				if ui.PrimaryButton(c.Key("adv.saveas"), tr("存为搜索...")).Clicked() {
					ad.draft = tr("未命名")
					ad.naming = true
				}
			}
		})
	})
}

func (a *App) advSecondaryButton(c *ui.Context, th *ui.Theme, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Padding(6, 10).Radius(7).AlignItems(ui.Center).Justify(ui.Center).Label(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(th.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(th.Text)
	})
	return b.Clicked()
}

func (a *App) advRightPane(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	ui.Column(c).Grow(1).FillHeight().MinWidth(0).Background(th.Background).Children(func() {
		ui.Row(c).FillWidth().Padding(12, 16).Gap(8).AlignItems(ui.Center).
			BorderWidth(0, 0, 1, 0).BorderColor(th.Border).Children(func() {
			if ad.ran {
				ui.Text(c, trf("%d 个条目", len(ad.results))).FontSize(13).FontWeight(600).TextColor(th.Text)
			} else {
				ui.Text(c, tr("搜索结果")).FontSize(13).FontWeight(600).TextColor(th.Text)
			}
			ui.Text(c, tr("随条件实时更新")).FontSize(12).TextColor(th.TextMuted)
		})

		switch {
		case !ad.ran:
			a.advEmptyFresh(c, th)
		case len(ad.results) == 0:
			a.advEmptyNone(c, th)
		default:
			a.advResultsList(c, th)
		}

		ui.Row(c).FillWidth().MinHeight(54).Padding(10, 16).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(th.Border).Children(func() {
			ui.Text(c, tr("双击在文库中打开")).FontSize(12).TextColor(th.TextMuted)
		})
	})
}

func (a *App) advEmptyFresh(c *ui.Context, th *ui.Theme) {
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(24).Gap(8).Children(func() {
		ui.Icon(c, icons.Get("search")).FontSize(28).TextColor(th.TextMuted)
		ui.Text(c, tr("结果会出现在这里")).FontSize(14).FontWeight(600).TextColor(th.Text)
		ui.Text(c, tr("填好条件，结果会实时更新。加条件点左侧「添加条件」。")).
			FontSize(12).LineHeight(1.45).TextColor(th.TextMuted)
	})
}

func (a *App) advEmptyNone(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Padding(24).Gap(8).Children(func() {
		ui.Icon(c, icons.Get("search")).FontSize(28).TextColor(th.TextMuted)
		if !ad.any && len(ad.conds) > 1 {
			ui.Text(c, trf("没有条目同时满足这 %d 个条件", len(ad.conds))).FontSize(14).FontWeight(600).TextColor(th.Text)
			ui.Text(c, tr("把「全部」换成「任一」，只要满足其中一个就算")).FontSize(12).TextColor(th.TextMuted)
			if ui.Button(c.Key("adv.switchAny"), tr("改成任一")).Margin(6, 0, 0, 0).Clicked() {
				ad.any = true
				ad.dirty = false
				a.syncAdvanced()
			}
			return
		}
		ui.Text(c, tr("没有找到匹配的条目")).FontSize(14).FontWeight(600).TextColor(th.Text)
		ui.Text(c, tr("试试调整关键词或条件，或在更多选项中扩大范围")).FontSize(12).TextColor(th.TextMuted)
	})
}

func (a *App) advResultsList(c *ui.Context, th *ui.Theme) {
	ad := &a.srch.adv
	m := margin(th)
	ui.Scroll(c.Key("adv.results.scroll")).Fill().Children(func() {
		for idx, r := range ad.results {
			title := r.Title
			if title == "" {
				title = tr("(无标题)")
			}
			selected := ad.selectedID == r.ID || (ad.selectedID == 0 && idx == 0)
			b := ui.ButtonBase(c.Key(r.ID)).FillWidth().Padding(10, 16).Gap(10).AlignItems(ui.Start).
				BorderWidth(0, 0, 1, 0).BorderColor(settingsRuleColor(th)).Label(title)
			switch {
			case selected:
				b.Background(m.FillStrong)
			case b.Hovered():
				b.Background(th.SurfaceHover)
			}
			b.Children(func() {
				ui.Icon(c, icons.ItemType(r.Type)).FontSize(15).TextColor(th.TextMuted).Margin(2, 0, 0, 0).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					col := th.Text
					if ad.match != nil && !ad.match[r.ID] {
						col = th.TextMuted
					}
					ui.Text(c, title).FontSize(13).FontWeight(500).LineHeight(1.35).TextColor(col)
					if meta := a.advResultMeta(r); meta != "" {
						ui.Text(c, meta).FontSize(12).TextColor(th.TextMuted).SingleLine()
					}
				})
			})
			if b.Clicked() {
				ad.selectedID = r.ID
			}
			if b.DoubleClicked() {
				a.revealItem(r.ID)
			}
			a.advChildRows(c, th, r.ID)
		}
	})
}

func (a *App) advResultMeta(r store.Row) string {
	var parts []string
	who := a.who[r.ID]
	if who == "" {
		who = r.Creators
	}
	if who != "" {
		parts = append(parts, who)
	}
	if d := displayDate(r.Date); d != "" {
		parts = append(parts, d)
	}
	return strings.Join(parts, " · ")
}

func (a *App) condFieldSelect(c *ui.Context, i int) bool {
	ad := &a.srch.adv
	ac := &ad.conds[i]
	defs := condDefs()
	labels := make([]string, len(defs))
	for j, d := range defs {
		labels[j] = d.label
	}
	def := defOf(ac.cond)
	cur := def.label
	if marginSelect(c.Key(fmt.Sprintf("adv.field.%d", i)), &cur, labels).Width(136).Label(tr("条件")).Changed() {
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
		return true
	}
	return false
}

func (a *App) condOpAndValue(c *ui.Context, i int) bool {
	ad := &a.srch.adv
	ac := &ad.conds[i]
	def := defOf(ac.cond)
	ops := kindOps[def.kind]
	if !containsStr(ops, ac.op) {
		ac.op = ops[0]
	}
	opLabelsList := make([]string, len(ops))
	for j, o := range ops {
		opLabelsList[j] = tr(opLabels[o])
	}
	op := tr(opLabels[ac.op])
	changed := false
	if marginSelect(c.Key(fmt.Sprintf("adv.op.%d", i)), &op, opLabelsList).Width(84).Label(tr("运算符")).Changed() {
		for _, o := range ops {
			if tr(opLabels[o]) == op {
				ac.op = o
			}
		}
		changed = true
	}
	switch {
	case def.kind == "set":
		if a.setValue(c, i, ac) {
			changed = true
		}
	case ac.op == "isInTheLast":
		in := ui.TextInput(c.Key(fmt.Sprintf("adv.num.%d", i)), &ac.num).Width(48).Label(tr("数量"))
		if in.Changed() {
			a.scheduleAdvanced(c)
		}
		if in.Submitted() {
			changed = true
		}
		unit := tr("天")
		unitNames := make([]string, len(unitLabels))
		for j, u := range unitLabels {
			unitNames[j] = tr(u.label)
			if u.id == ac.unit {
				unit = unitNames[j]
			}
		}
		if marginSelect(c.Key(fmt.Sprintf("adv.unit.%d", i)), &unit, unitNames).Grow(1).MinWidth(52).Label(tr("单位")).Changed() {
			for _, u := range unitLabels {
				if tr(u.label) == unit {
					ac.unit = u.id
				}
			}
			changed = true
		}
	default:
		ph := ""
		if ac.cond == "title" {
			ph = tr("比如 transformer")
		}
		in := ui.TextInput(c.Key(fmt.Sprintf("adv.val.%d", i)), &ac.val).Grow(1).MinWidth(0).Placeholder(ph).Label(tr("值"))
		if in.Changed() {
			a.scheduleAdvanced(c)
		}
		if in.Submitted() {
			changed = true
		}
	}
	return changed
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (a *App) setValue(c *ui.Context, i int, ac *advCond) bool {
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
			labels = append(labels, tr(fileTypeLabels[ft.Name]))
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
		ui.Text(c, tr("（无）")).TextColor(c.Theme().TextMuted).Grow(1)
		return false
	}
	cur := ""
	for j, v := range values {
		if v == ac.val {
			cur = labels[j]
		}
	}
	if cur == "" {
		cur, ac.val = labels[0], values[0]
	}
	if marginSelect(c.Key(fmt.Sprintf("adv.setval.%d", i)), &cur, labels).Grow(1).MinWidth(0).Label(tr("值")).Changed() {
		for j, l := range labels {
			if l == cur {
				ac.val = values[j]
			}
		}
		return true
	}
	return false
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
	if m.Item(tr("编辑搜索")).Chosen() {
		a.openAdvanced(key)
	}
	if m.Item(tr("重复搜索")).Chosen() {
		a.afterBuild(func() { a.duplicateSavedSearch(name, conds) })
	}
	if m.Item(tr("重命名…")).Chosen() {
		a.srch.renameKey, a.srch.renameName, a.srch.renaming = key, name, true
	}
	m.Separator()
	if m.Item(tr("删除搜索…")).Chosen() {
		a.srch.deleteKey, a.srch.deleting = key, true
	}
	m.Separator()
	ids := a.savedSearchItemIDs(ss)
	if m.Item(tr("导出…")).Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.exportIDs(ids, name) })
	}
	if m.Item(tr("创建参考文献表…")).Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.openCreateBib(ids) })
	}
	if m.Item(tr("生成报告…")).Disabled(len(ids) == 0).Chosen() {
		a.afterBuild(func() { a.generateItemReport(ids) })
	}
}

func (a *App) searchModals(c *ui.Context) {
	a.tagselDialogs(c)
	marginModal(c, &a.srch.renaming, func() {
		ui.Column(c).Width(300).Gap(10).Children(func() {
			ui.Text(c, tr("重命名搜索")).Bold()
			ok := ui.TextInput(c.Key("srch.rename.input"), &a.srch.renameName).AutoFocus().Label(tr("搜索名称")).Submitted()
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("srch.rename.cancel"), tr("取消")).Clicked() {
					a.srch.renaming = false
				}
				if ui.PrimaryButton(c.Key("srch.rename.ok"), tr("确定")).Clicked() {
					ok = true
				}
			})
			if ok && strings.TrimSpace(a.srch.renameName) != "" {
				a.srch.renaming = false
				a.renameSaved(a.srch.renameKey, strings.TrimSpace(a.srch.renameName))
			}
		})
	})
	marginModal(c, &a.srch.deleting, func() {
		ui.Column(c).Width(320).Gap(10).Children(func() {
			ui.Text(c, tr("删除搜索")).Bold()
			name := ""
			if ss, err := a.st.SavedSearchByKey(a.srch.deleteKey); err == nil && ss != nil {
				name = ss.Name
			}
			ui.Text(c, trf("您确定要删除搜索“%s”吗？", name))
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("srch.delete.cancel"), tr("取消")).Clicked() {
					a.srch.deleting = false
				}
				if ui.PrimaryButton(c.Key("srch.delete.ok"), tr("删除")).Clicked() {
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
