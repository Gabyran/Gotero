package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type advOpenTarget int

const (
	advOpenDialog advOpenTarget = iota
	advOpenTab
	advOpenWindow
)

func init() {
	tabBodies[tabAdvanced] = (*App).advTabView
	quickSearchTrailing = append(quickSearchTrailing, (*App).advSearchButton)
}

func advTargetFor(m ui.Modifiers) advOpenTarget {
	if m&ui.Shift != 0 {
		return advOpenWindow
	}
	if m&(ui.Cmd|ui.Ctrl) != 0 {
		return advOpenTab
	}
	return advOpenDialog
}

func (a *App) advTabView(tab *readerTab) {
	if tab != nil {
		want := tr("高级搜索")
		if tab.title != want {
			tab.title = want
			c := ui.Current()
			c.Post(func() {
				a.setMainWindowTitle(want)
				a.bumpTabs()
			})
		}
	}
	a.advBody()
}

func (a *App) advSearchButton() {
	c := ui.Current()
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("quick-search-adv").
		Style(
			s.Width(28), s.Height(28), s.Radius(6),
			s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
			hoverFade(s.Background(marginStyle.Fill)),
		).
		Label(tr("高级搜索…")).
		Tooltip(tr("高级搜索…")).
		OnHover(hovered.Set).
		OnClick(func() {
			a.openAdvancedIn(advTargetFor(c.Modifiers()), a.srch.text, a.srch.mode)
		})
	b.Children(func() {
		icons.Animated("search", icons.AnimOptions{
			Size:    14,
			Hovered: hovered.Get,
			ColorFunc: func() s.Color {
				if hovered.Get() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			},
		})
	})
}

func (a *App) openAdvancedIn(target advOpenTarget, quick, mode string) {
	if a == nil {
		return
	}
	if t := a.liveTargetApp(); t != nil && t != a {
		t.openAdvancedIn(target, quick, mode)
		t.focusMainWindow()
		return
	}
	switch target {
	case advOpenDialog:
		a.openAdvanced("")
		if strings.TrimSpace(quick) != "" {
			a.prefillAdvanced(quick, mode)
		}
	case advOpenTab:
		if a.srch.advWin != nil {
			w := a.srch.advWin
			a.srch.advWin = nil
			w.Close()
		}
		var tab *readerTab
		for _, t := range a.tabs().list {
			if t != nil && t.kind == tabAdvanced {
				tab = t
				break
			}
		}
		if tab == nil {
			tab = &readerTab{
				key:   "adv:" + nextLibTabKey(),
				kind:  tabAdvanced,
				title: tr("高级搜索"),
			}
			a.insertNewTab(tab)
		} else {
			tab.title = tr("高级搜索")
		}
		a.prefillAdvanced(quick, mode)
		a.selectTab(tab)
	case advOpenWindow:
		tab := &readerTab{
			key:   "adv:" + nextLibTabKey(),
			kind:  tabAdvanced,
			title: tr("高级搜索"),
		}
		b := a.openMainWindow(newWindowOptions{
			Tabs: []*readerTab{tab},
		})
		if b != nil {
			b.prefillAdvanced(quick, mode)
		}
	}
}

func quickConditionForMode(mode string) string {
	switch mode {
	case store.ModeFields:
		return "quicksearch-fields"
	case store.ModeEverything:
		return "quicksearch-everything"
	default:
		return "quicksearch-titleCreatorYear"
	}
}

func (a *App) prefillAdvanced(quick, mode string) {
	if a == nil {
		return
	}
	a.initAdvanced("")
	q := strings.TrimSpace(quick)
	if q == "" {
		return
	}
	ad := &a.srch.adv
	fallbackCond := quickConditionForMode(mode)
	parsed := store.ParseQuickSearch(q)
	if parsed.HasSyntax && parsed.Root != nil {
		if conds, anyMode, ok := a.advCondsFromExpr(parsed.Root, fallbackCond); ok && len(conds) > 0 {
			ad.conds = conds
			ad.any = anyMode
		} else {
			ad.conds = []advCond{{cond: fallbackCond, op: "contains", val: q, unit: "days"}}
			ad.any = false
		}
	} else {
		ad.conds = []advCond{{cond: fallbackCond, op: "contains", val: q, unit: "days"}}
		ad.any = false
	}
	ad.ensureCondUIDs()
	if a.st != nil && a.advHasInput() {
		a.runAdvanced()
	}
	a.syncUI(func() { ad.syncAll() })
}

func (a *App) advCondsFromExpr(root *store.SearchExpr, fallbackCond string) ([]advCond, bool, bool) {
	if root == nil {
		return nil, false, false
	}
	anyMode := false
	var leaves []*store.SearchExpr
	switch root.Kind {
	case store.ExprOr:
		anyMode = true
		if !collectFlatExprs(root, store.ExprOr, &leaves) {
			return nil, false, false
		}
	case store.ExprAnd:
		if !collectFlatExprs(root, store.ExprAnd, &leaves) {
			return nil, false, false
		}
	default:
		leaves = []*store.SearchExpr{root}
	}
	out := make([]advCond, 0, len(leaves))
	for _, lf := range leaves {
		ac, ok := a.advCondFromLeaf(lf, fallbackCond)
		if !ok {
			return nil, false, false
		}
		out = append(out, ac)
	}
	return out, anyMode, len(out) > 0
}

func collectFlatExprs(e *store.SearchExpr, kind store.SearchExprKind, out *[]*store.SearchExpr) bool {
	if e == nil {
		return false
	}
	if e.Kind == kind {
		for _, ch := range e.Children {
			if !collectFlatExprs(ch, kind, out) {
				return false
			}
		}
		return true
	}
	if e.Kind == store.ExprAnd || e.Kind == store.ExprOr {
		return false
	}
	*out = append(*out, e)
	return true
}

func invertAdvOp(op string) (string, bool) {
	switch op {
	case "contains":
		return "doesNotContain", true
	case "doesNotContain":
		return "contains", true
	case "is":
		return "isNot", true
	case "isNot":
		return "is", true
	default:
		return "", false
	}
}

func isAdvSelectableField(id string) bool {
	for _, d := range condDefs() {
		if d.id == id {
			return true
		}
	}
	return store.IsDateField(id)
}

func (a *App) advCondFromLeaf(e *store.SearchExpr, fallbackCond string) (advCond, bool) {
	if e == nil {
		return advCond{}, false
	}
	if e.Kind == store.ExprText {
		val := strings.TrimSpace(e.Value)
		if val == "" {
			return advCond{}, false
		}
		return advCond{cond: fallbackCond, op: "contains", val: val, unit: "days"}, true
	}
	neg := false
	if e.Kind == store.ExprNot {
		if len(e.Children) != 1 || e.Children[0].Kind != store.ExprCondition {
			return advCond{}, false
		}
		e = e.Children[0]
		neg = true
	}
	if e.Kind != store.ExprCondition {
		return advCond{}, false
	}
	if e.Negated {
		neg = !neg
	}
	field := e.Field
	op := e.Operator
	val := strings.TrimSpace(e.Value)
	if neg {
		inv, ok := invertAdvOp(op)
		if !ok {
			return advCond{}, false
		}
		op = inv
	}

	switch field {
	case "year":
		switch op {
		case "is", "isNot":
			return advCond{cond: "date", op: op, val: val, unit: "days"}, true
		case ">", "isAfter":
			return advCond{cond: "date", op: "isAfter", val: val, unit: "days"}, true
		case "<", "isBefore":
			return advCond{cond: "date", op: "isBefore", val: val, unit: "days"}, true
		default:
			return advCond{}, false
		}
	case "annotation":
		if op == "contains" || op == "doesNotContain" {
			return advCond{cond: "annotationText", op: op, val: val, unit: "days"}, true
		}
		return advCond{}, false
	case "collection":
		ad := &a.srch.adv
		for _, c := range a.sig().colls.Peek() {
			if strings.EqualFold(c.Name, val) {
				if key := ad.collKeys[c.ID]; key != "" {
					if op == "contains" {
						op = "is"
					} else if op == "doesNotContain" {
						op = "isNot"
					}
					if op == "is" || op == "isNot" {
						return advCond{cond: "collection", op: op, val: key, unit: "days"}, true
					}
				}
			}
		}
		return advCond{}, false
	case "itemType":
		if sc, err := zschema.Load(); err == nil {
			for _, tn := range sc.TypeNames() {
				if strings.EqualFold(tn, val) {
					if op == "is" || op == "isNot" {
						return advCond{cond: "itemType", op: op, val: tn, unit: "days"}, true
					}
				}
			}
		}
		return advCond{}, false
	case "fileTypeID":
		for _, ft := range store.FileTypes {
			if strings.EqualFold(ft.ID, val) || strings.EqualFold(ft.Name, val) {
				if op == "is" || op == "isNot" {
					return advCond{cond: "fileTypeID", op: op, val: ft.ID, unit: "days"}, true
				}
			}
		}
		return advCond{}, false
	case "has", "is", "numTags", "numNotes", "numAttachments", "numAnnotations", "numPages":
		return advCond{}, false
	}

	if !isAdvSelectableField(field) {
		return advCond{}, false
	}
	switch op {
	case "==":
		op = "is"
	case "!=", "<>":
		op = "isNot"
	case ">":
		if store.IsDateField(field) {
			op = "isAfter"
		}
	case "<":
		if store.IsDateField(field) {
			op = "isBefore"
		}
	}
	if _, ok := opLabels[op]; !ok {
		return advCond{}, false
	}
	return advCond{cond: field, op: op, val: val, unit: "days"}, true
}
