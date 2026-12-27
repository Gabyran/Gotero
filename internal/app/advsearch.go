package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	uid           int
}

type advSignals struct {
	key        *ui.Signal[string]
	creating   *ui.Signal[bool]
	name       *ui.Signal[string]
	joinIdx    *ui.Signal[int]
	condUIDs   *ui.Signal[[]int]
	condRev    *ui.Signal[int]
	recursive  *ui.Signal[bool]
	noKids     *ui.Signal[bool]
	withKin    *ui.Signal[bool]
	optsOpen   *ui.Signal[bool]
	naming     *ui.Signal[bool]
	draft      *ui.Signal[string]
	results    *ui.Signal[[]store.Row]
	ran        *ui.Signal[bool]
	selectedID *ui.Signal[int64]
	resultsRev *ui.Signal[int]

	cancelDebounce func()
}

type searchModalSignals struct {
	renameOpen *ui.Signal[bool]
	renameName *ui.Signal[string]
	deleteOpen *ui.Signal[bool]
	deleteKey  *ui.Signal[string]
}

type advState struct {
	once      sync.Once
	s         *advSignals
	modalOnce sync.Once
	ms        *searchModalSignals

	nextUID    int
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

func (ad *advState) ensureCondUIDs() []int {
	uids := make([]int, len(ad.conds))
	for i := range ad.conds {
		if ad.conds[i].uid == 0 {
			ad.nextUID++
			ad.conds[i].uid = ad.nextUID
		}
		uids[i] = ad.conds[i].uid
	}
	return uids
}

func (ad *advState) condIndexByUID(uid int) int {
	for i := range ad.conds {
		if ad.conds[i].uid == uid {
			return i
		}
	}
	return -1
}

func (ad *advState) sig() *advSignals {
	ad.once.Do(func() {
		joinIdx := 0
		if ad.any {
			joinIdx = 1
		}
		ad.s = &advSignals{
			key:        ui.NewSignal(ad.key),
			creating:   ui.NewSignal(ad.creating),
			name:       ui.NewSignal(ad.name),
			joinIdx:    ui.NewSignal(joinIdx),
			condUIDs:   ui.NewSignalFunc(ad.ensureCondUIDs(), slices.Equal),
			condRev:    ui.NewSignal(0),
			recursive:  ui.NewSignal(ad.recursive),
			noKids:     ui.NewSignal(ad.noKids),
			withKin:    ui.NewSignal(ad.withKin),
			optsOpen:   ui.NewSignal(ad.optsOpen),
			naming:     ui.NewSignal(ad.naming),
			draft:      ui.NewSignal(ad.draft),
			results:    ui.NewSignalFunc(ad.results, nil),
			ran:        ui.NewSignal(ad.ran),
			selectedID: ui.NewSignal(ad.selectedID),
			resultsRev: ui.NewSignal(0),
		}
	})
	return ad.s
}

func (ad *advState) modalSig(srch *searchState) *searchModalSignals {
	ad.modalOnce.Do(func() {
		ad.ms = &searchModalSignals{
			renameOpen: ui.NewSignal(srch.renaming),
			renameName: ui.NewSignal(srch.renameName),
			deleteOpen: ui.NewSignal(srch.deleting),
			deleteKey:  ui.NewSignal(srch.deleteKey),
		}
	})
	return ad.ms
}

func (ad *advState) syncAll() {
	as := ad.sig()
	if as.cancelDebounce != nil {
		as.cancelDebounce()
		as.cancelDebounce = nil
	}
	ad.dirty = false
	as.key.Set(ad.key)
	as.creating.Set(ad.creating)
	as.name.Set(ad.name)
	if ad.any {
		as.joinIdx.Set(1)
	} else {
		as.joinIdx.Set(0)
	}
	as.condUIDs.Set(ad.ensureCondUIDs())
	bumpRev(as.condRev)
	as.recursive.Set(ad.recursive)
	as.noKids.Set(ad.noKids)
	as.withKin.Set(ad.withKin)
	as.optsOpen.Set(ad.optsOpen)
	as.naming.Set(ad.naming)
	as.draft.Set(ad.draft)
	ad.syncResults()
}

func (ad *advState) syncResults() {
	as := ad.sig()
	as.results.Set(ad.results)
	as.ran.Set(ad.ran)
	as.selectedID.Set(ad.selectedID)
	bumpRev(as.resultsRev)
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
	}
	for _, df := range advDateFields {
		defs = append(defs, condDef{df, fieldName(df), "date"})
	}
	defs = append(defs,
		condDef{"tag", tr("标签"), "text"},
		condDef{"note", tr("笔记"), "note"},
		condDef{"childNote", tr("条目笔记"), "note"},
		condDef{"fulltextContent", tr("附件内容"), "note"},
		condDef{"fileTypeID", tr("附件类型"), "set"},
		condDef{"annotationText", tr("批注文本"), "note"},
		condDef{"annotationComment", tr("批注评论"), "note"},
		condDef{"publicationTitle", fieldName("publicationTitle"), "text"},
		condDef{"anyField", tr("任何字段"), "text"},
	)
	for _, f := range advExtraFields {
		defs = append(defs, condDef{f, fieldName(f), "text"})
	}
	return defs
}

func defOf(id string) condDef {
	switch id {
	case "quicksearch-titleCreatorYear":
		return condDef{id, tr("标题、创建者、年份"), "text"}
	case "quicksearch-fields":
		return condDef{id, tr("所有字段和标签"), "text"}
	case "quicksearch-everything":
		return condDef{id, tr("所有内容"), "text"}
	case "year":
		return condDef{id, fieldName("date"), "text"}
	}
	for _, d := range condDefs() {
		if d.id == id {
			return d
		}
	}
	if store.IsDateField(id) {
		return condDef{id, fieldName(id), "date"}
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
	ad := &a.srch.adv
	ad.conds = nil
	ad.any = false
	ad.recursive = false
	ad.noKids = false
	ad.withKin = false
	ad.key = ""
	ad.name = ""
	ad.results = nil
	ad.ran = false
	ad.naming = false
	ad.draft = ""
	ad.collKeys = map[int64]string{}
	ad.creating = false
	ad.match = nil
	ad.optsOpen = false
	ad.dirty = false
	ad.due = time.Time{}
	ad.selectedID = 0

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
	ad.ensureCondUIDs()
	if key != "" && a.advHasInput() {
		a.runAdvanced()
	}
	a.syncUI(func() { ad.syncAll() })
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
	as := ad.sig()
	if as.cancelDebounce != nil {
		as.cancelDebounce()
		as.cancelDebounce = nil
	}
	ad.dirty = false
	if !a.advHasInput() {
		ad.results = nil
		ad.ran = false
		ad.match = nil
		ad.selectedID = 0
		ad.syncResults()
		a.syncActiveAdvTab()
		return
	}
	a.runAdvanced()
}

func (a *App) scheduleAdvanced(c *ui.Context) {
	ad := &a.srch.adv
	as := ad.sig()
	if as.cancelDebounce != nil {
		as.cancelDebounce()
		as.cancelDebounce = nil
	}
	ad.dirty = true
	a.syncActiveAdvTab()
	as.cancelDebounce = c.After(advSearchDelay, func() {
		as.cancelDebounce = nil
		if ad.dirty {
			ad.dirty = false
			a.syncAdvanced()
		}
	})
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
	ad.syncResults()
	a.syncActiveAdvTab()
}

func (a *App) saveAdvanced(name string) {
	ad := &a.srch.adv
	key, err := a.st.SaveSearch(ad.key, name, a.advConditions())
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	ad.key, ad.name, ad.creating = key, name, false
	as := ad.sig()
	as.key.Set(key)
	as.name.Set(name)
	as.creating.Set(false)
	a.syncActiveAdvTab()
	a.loadSaved()
	if ss, err := a.st.SavedSearchByKey(key); err == nil && ss != nil {
		nav := fmt.Sprintf("search:%d", ss.ID)
		if a.sig().nav.Peek() == nav || a.sig().cur.Peek().kind != "search" {
			a.goNav(nav)
		}
	}
}

func (a *App) advBody() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
		a.advLeftPane()
		a.advRightPane()
	})
}

func (a *App) advView() {
	a.useTheme()
	a.langScope(a.advBody)
}

func (a *App) advLeftPane() {
	ad := &a.srch.adv
	as := ad.sig()

	ui.Column().Style(
		s.Width(286), s.Height(s.Fill), s.NoShrink(true),
		s.Background(marginStyle.Margin),
		s.BorderWidth(s.Edges{Right: 1}), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.ScrollView().Key("adv.left.scroll").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset, spaceInset, spaceInset, spaceInset), s.Gap(spacePair)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
				ui.Text(tr("高级搜索")).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.25), s.TextColor(s.Palette.Text))
				ui.Text(tr("条件一改，右边马上跟着变。")).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
			})

			ui.Show(func() bool { return as.key.Get() != "" || as.creating.Get() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(tr("名称:")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.TextInput(as.name).OnChange(func() { ad.name = as.name.Peek() }).
						Key("adv.name").Style(s.Grow(1), s.MinWidth(0)).Label(tr("名称"))
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("匹配")).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				ui.Segmented(as.joinIdx, tr("全部"), tr("任一")).Key("adv.join").
					Style(s.FontSize(12), s.Background(s.Palette.Background)).Label(tr("匹配方式")).
					OnChange(func() {
						ad.any = as.joinIdx.Peek() == 1
						a.syncAdvanced()
					})
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				ui.For(as.condUIDs, func(uid int) int { return uid }, func(uid int) {
					a.advCondCard(uid)
				})
			})

			ui.Row().Style(s.Width(s.Fill)).Children(func() {
				ui.ButtonBase().Key("adv.add").
					Style(
						s.Direction(s.Horizontal), s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
						hoverFade(s.Background(marginStyle.Fill)),
					).
					Label(tr("添加条件")).
					OnClick(func() {
						ad.nextUID++
						nc := advCond{cond: "title", op: "contains", unit: "days", uid: ad.nextUID}
						ad.conds = append(ad.conds, nc)
						as.condUIDs.Set(ad.ensureCondUIDs())
					}).Children(func() {
					ui.Icon(icons.Get("plus")).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
					ui.Text(tr("添加条件")).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
				})
			})

			a.advMoreOptions()
		})

		a.advLeftFooter()
	})
}

func (a *App) advCondCard(uid int) {
	c := ui.Current()
	ad := &a.srch.adv
	as := ad.sig()

	idx := ad.condIndexByUID(uid)
	if idx < 0 {
		return
	}
	initCond := ad.conds[idx]
	fieldID := ui.NewSignal(initCond.cond)
	fieldLabel := ui.NewSignal(defOf(initCond.cond).label)
	opID := ui.NewSignal(initCond.op)
	opLabel := ui.NewSignal(tr(opLabels[initCond.op]))
	valSig := ui.NewSignal(initCond.val)
	numSig := ui.NewSignal(initCond.num)
	unitLabel := ui.NewSignal(advUnitLabel(initCond.unit))

	ui.Watch(as.condRev.Get, func(int, int) {
		i := ad.condIndexByUID(uid)
		if i < 0 {
			return
		}
		ac := ad.conds[i]
		fieldID.Set(ac.cond)
		fieldLabel.Set(defOf(ac.cond).label)
		opID.Set(ac.op)
		opLabel.Set(tr(opLabels[ac.op]))
		valSig.Set(ac.val)
		numSig.Set(ac.num)
		unitLabel.Set(advUnitLabel(ac.unit))
	})

	defs := condDefs()
	defLabels := make([]string, len(defs))
	for j, d := range defs {
		defLabels[j] = d.label
	}

	onlyOne := func() bool { return len(as.condUIDs.Get()) <= 1 }

	ui.Column().Key(fmt.Sprintf("adv.cond.%d", uid)).
		Style(
			s.Width(s.Fill), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10),
			s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup),
		).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			marginSelect(fieldLabel, defLabels).Key(fmt.Sprintf("adv.field.%d", uid)).
				Style(s.Width(136)).Label(tr("条件")).
				OnChange(func() {
					i := ad.condIndexByUID(uid)
					if i < 0 {
						return
					}
					ac := &ad.conds[i]
					cur := fieldLabel.Peek()
					oldDef := defOf(ac.cond)
					newDef := oldDef
					for _, d := range defs {
						if d.label == cur {
							if d.kind != oldDef.kind {
								ac.op, ac.val = kindOps[d.kind][0], ""
							}
							ac.cond, newDef = d.id, d
							break
						}
					}
					if newDef.kind == "set" {
						ac.val = ""
					}
					fieldID.Set(ac.cond)
					opID.Set(ac.op)
					opLabel.Set(tr(opLabels[ac.op]))
					valSig.Set(ac.val)
					a.syncAdvanced()
				})
			ui.Spacer()
			ui.ButtonBase().Key(fmt.Sprintf("adv.rm.%d", uid)).
				Style(
					s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
					s.When(func() bool { return !onlyOne() }, hoverFade(s.Background(s.Palette.SurfaceHover))),
				).
				Label(tr("移除条件")).Tooltip(tr("移除条件")).Disabled(onlyOne).
				OnClick(func() {
					i := ad.condIndexByUID(uid)
					if i < 0 || len(ad.conds) <= 1 {
						return
					}
					ad.conds = append(ad.conds[:i], ad.conds[i+1:]...)
					as.condUIDs.Set(ad.ensureCondUIDs())
					a.syncAdvanced()
				}).Children(func() {
				ui.Icon(icons.Get("x")).Style(s.FontSize(13), s.TextColor(func() s.Color {
					if onlyOne() {
						return marginStyle.InkQuaternary
					}
					return s.Palette.TextMuted
				}))
			})
		})

		ui.Box().Style(s.Width(s.Fill), s.Height(1),
			s.Background(func() s.Color { return settingsRuleColor(c.Theme()) }))

		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(fieldID.Get, func(condID string) {
				def := defOf(condID)
				ops := kindOps[def.kind]
				opList := make([]string, len(ops))
				for j, o := range ops {
					opList[j] = tr(opLabels[o])
				}
				marginSelect(opLabel, opList).Key(fmt.Sprintf("adv.op.%d", uid)).
					Style(s.Width(84)).Label(tr("运算符")).
					OnChange(func() {
						i := ad.condIndexByUID(uid)
						if i < 0 {
							return
						}
						lbl := opLabel.Peek()
						for _, o := range ops {
							if tr(opLabels[o]) == lbl {
								ad.conds[i].op = o
								opID.Set(o)
								break
							}
						}
						a.syncAdvanced()
					})

				type valMode struct {
					cond string
					op   string
				}
				ui.DynamicOn(func() valMode {
					return valMode{cond: condID, op: opID.Get()}
				}, func(vm valMode) {
					switch {
					case def.kind == "set":
						a.advSetValue(uid, vm.cond)
					case vm.op == "isInTheLast":
						ui.TextInput(numSig).
							OnChange(func() {
								if i := ad.condIndexByUID(uid); i >= 0 {
									ad.conds[i].num = numSig.Peek()
									a.scheduleAdvanced(c)
								}
							}).
							OnSubmit(a.syncAdvanced).
							Key(fmt.Sprintf("adv.num.%d", uid)).
							Style(s.Width(48)).Label(tr("数量"))
						unitNames := make([]string, len(unitLabels))
						for j, u := range unitLabels {
							unitNames[j] = tr(u.label)
						}
						marginSelect(unitLabel, unitNames).Key(fmt.Sprintf("adv.unit.%d", uid)).
							Style(s.Grow(1), s.MinWidth(52)).Label(tr("单位")).
							OnChange(func() {
								if i := ad.condIndexByUID(uid); i >= 0 {
									lbl := unitLabel.Peek()
									for _, u := range unitLabels {
										if tr(u.label) == lbl {
											ad.conds[i].unit = u.id
											break
										}
									}
									a.syncAdvanced()
								}
							})
					default:
						ph := ""
						if vm.cond == "title" {
							ph = tr("比如 transformer")
						}
						ui.TextInput(valSig).Placeholder(ph).
							OnChange(func() {
								if i := ad.condIndexByUID(uid); i >= 0 {
									ad.conds[i].val = valSig.Peek()
									a.scheduleAdvanced(c)
								}
							}).
							OnSubmit(a.syncAdvanced).
							Key(fmt.Sprintf("adv.val.%d", uid)).
							Style(s.Grow(1), s.MinWidth(0)).Label(tr("值"))
					}
				})
			})
		})
	})
}

func advUnitLabel(unit string) string {
	for _, u := range unitLabels {
		if u.id == unit {
			return tr(u.label)
		}
	}
	return tr("天")
}

func (a *App) advSetValue(uid int, cond string) {
	if cond == "collection" {
		a.advCollectionPicker(uid)
		return
	}
	ad := &a.srch.adv
	var labels, values []string
	switch cond {
	case "savedSearch":
		for _, ss := range a.srch.saved {
			if ss.Key == ad.key {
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
		ui.Text(tr("（无）")).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1))
		return
	}
	cur := ""
	if i := ad.condIndexByUID(uid); i >= 0 {
		for j, v := range values {
			if v == ad.conds[i].val {
				cur = labels[j]
				break
			}
		}
		if cur == "" {
			cur, ad.conds[i].val = labels[0], values[0]
		}
	} else {
		cur = labels[0]
	}
	curSig := ui.NewSignal(cur)
	marginSelect(curSig, labels).Key(fmt.Sprintf("adv.setval.%d", uid)).
		Style(s.Grow(1), s.MinWidth(0)).Label(tr("值")).
		OnChange(func() {
			if i := ad.condIndexByUID(uid); i >= 0 {
				lbl := curSig.Peek()
				for j, l := range labels {
					if l == lbl {
						ad.conds[i].val = values[j]
						break
					}
				}
				a.syncAdvanced()
			}
		})
}

func (a *App) advCollectionPicker(uid int) {
	ad := &a.srch.adv
	rows := a.tree()
	if len(rows) == 0 {
		ui.Text(tr("（无）")).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1))
		return
	}
	nameForVal := func(val string) string {
		for _, r := range rows {
			if ad.collKeys[r.C.ID] == val {
				return r.C.Name
			}
		}
		return ""
	}
	cur := ""
	if i := ad.condIndexByUID(uid); i >= 0 {
		cur = nameForVal(ad.conds[i].val)
		if cur == "" {
			cur = rows[0].C.Name
			ad.conds[i].val = ad.collKeys[rows[0].C.ID]
		}
	} else {
		cur = rows[0].C.Name
	}
	curSig := ui.NewSignal(cur)
	ui.Watch(ad.sig().condRev.Get, func(int, int) {
		if i := ad.condIndexByUID(uid); i >= 0 {
			if nm := nameForVal(ad.conds[i].val); nm != "" {
				curSig.Set(nm)
			}
		}
	})
	btn := ui.ButtonBase().Key(fmt.Sprintf("adv.setval.%d", uid)).
		Style(
			s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0),
			s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(spaceTight),
			s.Padding(spaceTight, spacePair), s.Radius(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
		).
		Label(tr("值"))
	btn.Children(func() {
		ui.Text(curSig).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		a.advBuildCollMenu(m, 0, uid, curSig)
	})
}

func (a *App) advBuildCollMenu(m *ui.Menu, parent int64, uid int, curSig *ui.Signal[string]) {
	ad := &a.srch.adv
	pick := func(c store.Collection) {
		if i := ad.condIndexByUID(uid); i >= 0 {
			ad.conds[i].val = ad.collKeys[c.ID]
		}
		curSig.Set(c.Name)
		a.syncAdvanced()
	}
	isSel := func(id int64) bool {
		if i := ad.condIndexByUID(uid); i >= 0 {
			return ad.collKeys[id] != "" && ad.collKeys[id] == ad.conds[i].val
		}
		return false
	}
	for _, c := range a.childColls(parent) {
		c := c
		if len(a.childColls(c.ID)) == 0 {
			m.Item(c.Name).Checked(isSel(c.ID)).OnClick(func() { pick(c) })
			continue
		}
		sub := m.Submenu(c.Name, func(sub *ui.Menu) {
			sub.Item(c.Name).Checked(isSel(c.ID)).OnClick(func() { pick(c) })
			sub.Separator()
			a.advBuildCollMenu(sub, c.ID, uid, curSig)
		})
		if a.collSubtreeMatches(c.ID, isSel) {
			sub.Trailing("✓")
		}
	}
}

func (a *App) advMoreOptions() {
	ad := &a.srch.adv
	as := ad.sig()

	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		ui.ButtonBase().Key("adv.opts.toggle").
			Style(
				s.Direction(s.Horizontal), s.Padding(spaceTight, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
				hoverFade(s.Background(marginStyle.Fill)),
			).
			Label(tr("更多选项")).
			OnClick(func() {
				next := !as.optsOpen.Peek()
				ad.optsOpen = next
				as.optsOpen.Set(next)
			}).Children(func() {
			ui.Icon(func() *ui.SVG {
				if as.optsOpen.Get() {
					return icons.Get("chevron-down")
				}
				return icons.Get("chevron-right")
			}).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("更多选项")).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text))
			ui.Text(func() string {
				optCount := 0
				if as.recursive.Get() {
					optCount++
				}
				if as.noKids.Get() {
					optCount++
				}
				if as.withKin.Get() {
					optCount++
				}
				if optCount > 0 {
					return "· " + trf("已开 %d 项", optCount)
				}
				return "· " + tr("全关")
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})

	ui.Show(as.optsOpen, func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, spaceGroup), s.Gap(spaceGroup)).Children(func() {
			ui.Checkbox(as.recursive, tr("搜索子分类")).Key("adv.opt.recursive").OnChange(func() {
				ad.recursive = as.recursive.Peek()
				a.syncAdvanced()
			})
			ui.Checkbox(as.noKids, tr("只显示根级条目")).Key("adv.opt.nokids").OnChange(func() {
				ad.noKids = as.noKids.Peek()
				a.syncAdvanced()
			})
			ui.Checkbox(as.withKin, tr("包含匹配项的上级和子条目")).Key("adv.opt.withkin").OnChange(func() {
				ad.withKin = as.withKin.Peek()
				a.syncAdvanced()
			})
		})
	})
}

func (a *App) advLeftFooter() {
	ad := &a.srch.adv
	as := ad.sig()

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(spacePair, spaceInset),
		s.BorderWidth(s.Edges{Top: 1}), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Show(as.naming, func() {
			confirmSave := func() {
				name := strings.TrimSpace(as.draft.Peek())
				if name == "" {
					return
				}
				ad.naming = false
				as.naming.Set(false)
				a.saveAdvanced(name)
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(tr("存成")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.TextInput(as.draft).Placeholder(tr("输入搜索名称")).
						OnChange(func() { ad.draft = as.draft.Peek() }).
						OnSubmit(confirmSave).
						Key("adv.draft").Style(s.Grow(1), s.MinWidth(0)).AutoFocus().Label(tr("搜索名称"))
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					a.advSecondaryButton("adv.cancelSave", tr("取消"), func() {
						ad.naming = false
						as.naming.Set(false)
					})
					ui.Spacer()
					ui.PrimaryButton(tr("存到侧栏")).Key("adv.confirmSave").
						Disabled(func() bool { return strings.TrimSpace(as.draft.Get()) == "" }).
						OnClick(confirmSave)
				})
			})
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(33), s.Align(s.Center)).Children(func() {
				a.advSecondaryButton("adv.clear", tr("清空"), func() {
					key, name, creating := ad.key, ad.name, ad.creating
					a.initAdvanced("")
					ad.key, ad.name, ad.creating = key, name, creating
					ad.syncAll()
					if key != "" {
						a.syncAdvanced()
					}
				})
				ui.Spacer()
				ui.Show(func() bool { return as.key.Get() != "" || as.creating.Get() }, func() {
					ui.PrimaryButton(tr("保存")).Key("adv.save").
						Disabled(func() bool { return strings.TrimSpace(as.name.Get()) == "" }).
						OnClick(func() { a.saveAdvanced(strings.TrimSpace(as.name.Peek())) })
				}, func() {
					ui.PrimaryButton(tr("存为搜索...")).Key("adv.saveas").OnClick(func() {
						ad.draft = tr("未命名")
						ad.naming = true
						as.draft.Set(ad.draft)
						as.naming.Set(true)
					})
				})
			})
		})
	})
}

func (a *App) advSecondaryButton(key, label string, onClick func()) {
	ui.ButtonBase().Key(key).
		Style(
			s.Padding(spaceGroup, spaceGroup), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).
		Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
	})
}

func (a *App) advRightPane() {
	ad := &a.srch.adv
	as := ad.sig()

	ui.Column().Style(s.Grow(1), s.Height(s.Fill), s.MinWidth(0), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
			s.BorderWidth(s.Edges{Bottom: 1}), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text(func() string {
				if as.ran.Get() {
					return trf("%d 个条目", len(as.results.Get()))
				}
				return tr("搜索结果")
			}).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(s.Palette.Text))
			ui.Text(tr("随条件实时更新")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.DynamicOn(func() int {
			if !as.ran.Get() {
				return 0
			}
			if len(as.results.Get()) == 0 {
				return 1
			}
			return 2
		}, func(state int) {
			switch state {
			case 0:
				a.advEmptyFresh()
			case 1:
				a.advEmptyNone()
			default:
				a.advResultsList()
			}
		})

		ui.Row().Style(
			s.Width(s.Fill), s.MinHeight(54), s.Padding(spacePair, spaceInset), s.Align(s.Center),
			s.BorderWidth(s.Edges{Top: 1}), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text(tr("双击在文库中打开")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) advEmptyFresh() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(spaceSection), s.Gap(spaceGroup)).Children(func() {
		ui.Icon(icons.Get("search")).Style(s.FontSize(28), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr("结果会出现在这里")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text(tr("填好条件，结果会实时更新。加条件点左侧「添加条件」。")).
			Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) advEmptyNone() {
	ad := &a.srch.adv
	as := ad.sig()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(spaceSection), s.Gap(spaceGroup)).Children(func() {
		ui.Icon(icons.Get("search")).Style(s.FontSize(28), s.TextColor(s.Palette.TextMuted))
		ui.Show(func() bool { return as.joinIdx.Get() == 0 && len(as.condUIDs.Get()) > 1 }, func() {
			ui.Text(func() string {
				return trf("没有条目同时满足这 %d 个条件", len(as.condUIDs.Get()))
			}).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text))
			ui.Text(tr("把「全部」换成「任一」，只要满足其中一个就算")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Button(tr("改成任一")).Key("adv.switchAny").Style(s.Margin(spaceTight, 0, 0, 0)).OnClick(func() {
				ad.any = true
				as.joinIdx.Set(1)
				a.syncAdvanced()
			})
		}, func() {
			ui.Text(tr("没有找到匹配的条目")).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(s.Palette.Text))
			ui.Text(tr("试试调整关键词或条件，或在更多选项中扩大范围")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) advResultsList() {
	c := ui.Current()
	ad := &a.srch.adv
	as := ad.sig()
	ui.ScrollView().Key("adv.results.scroll").Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.DynamicOn(as.resultsRev.Get, func(int) {
			rows := as.results.Peek()
			for idx, r := range rows {
				idx, r := idx, r
				title := r.Title
				if title == "" {
					title = tr("(无标题)")
				}
				selected := func() bool {
					sid := as.selectedID.Get()
					return sid == r.ID || (sid == 0 && idx == 0)
				}
				b := ui.ButtonBase().Key(r.ID).
					Style(
						s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Start),
						s.BorderWidth(s.Edges{Bottom: 1}),
						s.BorderColor(func() s.Color { return settingsRuleColor(c.Theme()) }),
						s.When(selected, s.Background(marginStyle.FillStrong)),
						s.When(func() bool { return !selected() }, s.Hover(s.Background(s.Palette.SurfaceHover))),
					).
					Label(title).
					OnClick(func() {
						ad.selectedID = r.ID
						as.selectedID.Set(r.ID)
					}).
					OnPointer(func(ev ui.PointerEvent) {
						if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
							a.revealItem(r.ID)
						}
					})
				b.Children(func() {
					ui.Icon(icons.ItemType(r.Type)).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
						col := s.Palette.Text
						if ad.match != nil && !ad.match[r.ID] {
							col = s.Palette.TextMuted
						}
						ui.Text(title).Style(s.FontSize(13), s.FontWeight(500), s.LineHeight(1.35), s.TextColor(col))
						if meta := a.advResultMeta(r); meta != "" {
							ui.Text(meta).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
				})
				a.advChildRows(r.ID)
			}
		})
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

func containsStr(list []string, str string) bool {
	for _, v := range list {
		if v == str {
			return true
		}
	}
	return false
}

func (a *App) revealItem(id int64) {
	if !a.libraryViewActive() {
		a.ensureLibraryView()
	}
	if _, ok := a.index[id]; !ok {
		a.navRow = 0
		a.goNav("lib")
	}
	a.choose(id)
	a.selDirty = true
	a.revealRow()
	if a.win != nil {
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
	curID := a.sig().cur.Peek().id
	var ss *store.SavedSearch
	for i := range a.srch.saved {
		if a.srch.saved[i].ID == curID {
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
	ms := a.srch.adv.modalSig(&a.srch)
	m.Item(tr("编辑搜索")).OnClick(func() { a.openAdvanced(key) })
	m.Item(tr("重复搜索")).OnClick(func() { a.duplicateSavedSearch(name, conds) })
	m.Item(tr("重命名…")).OnClick(func() {
		a.srch.renameKey, a.srch.renameName, a.srch.renaming = key, name, true
		ms.renameName.Set(name)
		ms.renameOpen.Set(true)
	})
	m.Separator()
	m.Item(tr("删除搜索…")).OnClick(func() {
		a.srch.deleteKey, a.srch.deleting = key, true
		ms.deleteKey.Set(key)
		ms.deleteOpen.Set(true)
	})
	m.Separator()
	ids := a.savedSearchItemIDs(ss)
	m.Item(tr("导出…")).Disabled(len(ids) == 0).OnClick(func() { a.exportIDs(ids, name) })
	m.Item(tr("创建参考文献表…")).Disabled(len(ids) == 0).OnClick(func() { a.openCreateBib(ids) })
	m.Item(tr("生成报告…")).Disabled(len(ids) == 0).OnClick(func() { a.generateItemReport(ids) })
}

func (a *App) searchModals() {
	a.tagselDialogs()
	ms := a.srch.adv.modalSig(&a.srch)
	ui.Watch(ms.renameOpen.Get, func(on, _ bool) { a.srch.renaming = on })
	ui.Watch(ms.deleteOpen.Get, func(on, _ bool) { a.srch.deleting = on })

	marginModal(ms.renameOpen, func() {
		confirmRename := func() {
			name := strings.TrimSpace(ms.renameName.Peek())
			if cur := strings.TrimSpace(a.srch.renameName); cur != "" && cur != name {
				name = cur
			}
			if name == "" {
				return
			}
			a.srch.renaming = false
			ms.renameOpen.Set(false)
			a.renameSaved(a.srch.renameKey, name)
		}
		ui.Column().Style(s.Width(300), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("重命名搜索")).Style(s.FontWeight(s.Bold))
			ui.TextInput(ms.renameName).
				OnChange(func() { a.srch.renameName = ms.renameName.Peek() }).
				OnSubmit(confirmRename).
				Key("srch.rename.input").AutoFocus().Label(tr("搜索名称"))
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).Key("srch.rename.cancel").OnClick(func() {
					a.srch.renaming = false
					ms.renameOpen.Set(false)
				})
				ui.PrimaryButton(tr("确定")).Key("srch.rename.ok").OnClick(confirmRename)
			})
		})
	})

	marginModal(ms.deleteOpen, func() {
		ui.Column().Style(s.Width(320), s.Gap(spacePair)).Children(func() {
			ui.Text(tr("删除搜索")).Style(s.FontWeight(s.Bold))
			ui.Text(func() string {
				name := ""
				if key := ms.deleteKey.Get(); key != "" {
					if ss, err := a.st.SavedSearchByKey(key); err == nil && ss != nil {
						name = ss.Name
					}
				}
				return trf("您确定要删除搜索“%s”吗？", name)
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Button(tr("取消")).Key("srch.delete.cancel").OnClick(func() {
					a.srch.deleting = false
					ms.deleteOpen.Set(false)
				})
				ui.PrimaryButton(tr("删除")).Key("srch.delete.ok").OnClick(func() {
					a.srch.deleting = false
					ms.deleteOpen.Set(false)
					a.deleteSaved(a.srch.deleteKey)
				})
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
	cur := a.sig().cur.Peek()
	if cur.kind == "search" {
		if ss := a.savedByNav(a.sig().nav.Peek()); ss != nil {
			a.selectScope(cur.kind, cur.id, ss.Name)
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
	cur := a.sig().cur.Peek()
	if ss != nil && cur.kind == "search" && cur.id == ss.ID {
		a.navRow = 0
		a.goNav("lib")
	}
}
