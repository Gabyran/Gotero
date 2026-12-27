package app

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const (
	pageLabelSingle   = "single"
	pageLabelSelected = "selected"
	pageLabelPage     = "page"
	pageLabelFrom     = "from"
	pageLabelAll      = "all"
)

type pageLabelState struct {
	open  bool
	key   string
	label string
	scope string
}

type pageLabelData struct {
	cur      nreader.Annotation
	sel      []nreader.Annotation
	single   bool
	selected bool
	page     bool
	from     bool
	all      bool
}

func pageLabelNumber(label string) (int, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(label), 64)
	if err != nil || f != math.Trunc(f) || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

func pageLabelDefaultScope(d pageLabelData) string {
	switch {
	case d.from:
		return pageLabelFrom
	case d.all:
		return pageLabelAll
	case d.page:
		return pageLabelPage
	case d.selected:
		return pageLabelSelected
	}
	return pageLabelSingle
}

func (r *nativeReader) beginPageLabelEdit(key string) bool {
	a, ok := r.annotationByKey(key)
	if !ok || a.External || r.opts.ReadOnly || r.opts.Store == nil {
		return false
	}
	r.focusAnnot(a.Key)
	r.pageLabelEdit.key = a.Key
	r.pageLabelEdit.label = a.PageLabel
	r.pageLabelEdit.scope = ""
	r.pageLabelEdit.open = true
	if d, ok := r.pageLabelData(); ok {
		r.pageLabelEdit.scope = pageLabelDefaultScope(d)
	}
	return true
}

func (r *nativeReader) pageLabelData() (pageLabelData, bool) {
	cur, ok := r.annotationByKey(r.pageLabelEdit.key)
	if !ok {
		return pageLabelData{}, false
	}
	sel := r.annotMenuTargets(cur.Key)
	sort.SliceStable(sel, func(i, j int) bool { return sel[i].Page < sel[j].Page })
	inSel := func(a nreader.Annotation) bool {
		for _, s := range sel {
			if s.Key == a.Key {
				return true
			}
		}
		return false
	}
	base := sel[0].Page
	pageCount, fromCount := 0, 0
	pageOther, fromOther := false, false
	for _, a := range r.annots {
		if a.Page == base {
			pageCount++
			if !inSel(a) {
				pageOther = true
			}
		}
		if a.Page >= base {
			fromCount++
			if !inSel(a) {
				fromOther = true
			}
		}
	}
	return pageLabelData{
		cur:      cur,
		sel:      sel,
		single:   len(sel) == 1,
		selected: len(sel) > 1,
		page:     pageOther,
		from:     fromOther,
		all:      len(r.annots) != pageCount && len(r.annots) != fromCount,
	}, true
}

func (r *nativeReader) pageLabelScope(d pageLabelData) string {
	scope := r.pageLabelEdit.scope
	if scope == "" {
		scope = pageLabelDefaultScope(d)
	}
	n, ok := pageLabelNumber(r.pageLabelEdit.label)
	if !ok || n < 1 {
		switch {
		case d.page && scope != pageLabelSingle && scope != pageLabelSelected:
			return pageLabelPage
		case d.single:
			return pageLabelSingle
		}
		return pageLabelSelected
	}
	return scope
}

type pageLabelWatch struct {
	open  bool
	label string
	scope string
}

func (r *nativeReader) pageLabelDialog() {
	e := &r.pageLabelEdit
	open := bind(r, &e.open)
	label := mirrorOf(r, &e.label)
	scope := mirrorOf(r, &e.scope)
	ui.Watch(func() pageLabelWatch {
		return pageLabelWatch{open.Get(), label.Get(), scope.Get()}
	}, func(cur, _ pageLabelWatch) {
		if !cur.open {
			return
		}
		d, ok := r.pageLabelData()
		if !ok || r.opts.Store == nil {
			e.open = false
			open.Set(false)
			return
		}
		if sc := r.pageLabelScope(d); e.scope != sc {
			e.scope = sc
			scope.Set(sc)
		}
	})
	empty := func() bool { return strings.TrimSpace(label.Get()) == "" }
	notNumber := func() bool {
		_, numeric := pageLabelNumber(label.Get())
		return empty() || !numeric
	}
	marginModal(open, func() {
		d, ok := r.pageLabelData()
		if !ok || r.opts.Store == nil {
			return
		}
		submit := r.do(func() {
			if r.applyPageLabel() {
				e.open = false
			}
		})
		ui.Column().Style(style.Width(300), style.Gap(spacePair)).Children(func() {
			ui.Text(tr("编辑页码")).Style(style.FontWeight(style.Bold))
			field := ui.TextInput(label)
			field.OnChange(r.do(func() { e.label = label.Peek() }))
			field.OnSubmit(submit)
			field.AutoFocus().Label(trCtx("pageLabel", "页码"))
			if r.opts.App != nil {
				r.opts.App.trackReaderTextInput(field.Element)
			}
			ui.RadioGroup(func() {
				radio := func(show bool, value, text string, off func() bool) {
					if !show {
						return
					}
					ui.Radio(scope, value, text).Disabled(off).OnChange(r.do(func() { e.scope = scope.Peek() }))
				}
				radio(d.single, pageLabelSingle, tr("此批注"), empty)
				radio(d.selected, pageLabelSelected, tr("已选批注"), empty)
				radio(d.page, pageLabelPage, tr("该页"), empty)
				radio(d.from, pageLabelFrom, tr("该页面和之后的页面。"), notNumber)
				radio(d.all, pageLabelAll, tr("所有页面"), notNumber)
			}).Label(tr("页码应用范围"))
			ui.Row().Style(style.Gap(spaceGroup), style.Justify(style.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(r.do(func() { e.open = false }))
				ui.PrimaryButton(tr("更新")).Disabled(empty).OnClick(submit)
			})
		})
	})
}

func (r *nativeReader) applyPageLabel() bool {
	d, ok := r.pageLabelData()
	if !ok || r.opts.Store == nil {
		return false
	}
	label := strings.TrimSpace(r.pageLabelEdit.label)
	if label == "" {
		return false
	}
	scope := r.pageLabelScope(d)
	n, numeric := pageLabelNumber(label)
	base := d.sel[0].Page
	updates := map[string]string{}
	switch {
	case scope == pageLabelPage:
		for _, a := range r.annots {
			if a.Page == base {
				updates[a.Key] = label
			}
		}
	case !numeric:
		if scope == pageLabelSelected {
			for _, a := range d.sel {
				updates[a.Key] = label
			}
			break
		}
		updates[d.cur.Key] = label
	case scope == pageLabelSingle:
		updates[d.cur.Key] = label
	case scope == pageLabelSelected:
		for _, a := range d.sel {
			if nl := n + a.Page - d.cur.Page; nl >= 1 {
				updates[a.Key] = strconv.Itoa(nl)
			}
		}
	case scope == pageLabelFrom:
		for _, a := range r.annots {
			if a.Page < base {
				continue
			}
			if nl := n + a.Page - d.cur.Page; nl >= 1 {
				updates[a.Key] = strconv.Itoa(nl)
			}
		}
	default:
		for _, a := range r.annots {
			if nl := n + a.Page - d.cur.Page; nl >= 1 {
				updates[a.Key] = strconv.Itoa(nl)
			}
		}
	}
	r.applyPageLabelWrites(updates)
	return true
}

func (r *nativeReader) applyPageLabelWrites(updates map[string]string) int {
	changed := 0
	for i := range r.annots {
		a := &r.annots[i]
		label, ok := updates[a.Key]
		if !ok || a.External || a.PageLabel == label {
			continue
		}
		a.PageLabel = label
		a.DateModified = isoNow()
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
			r.status = trf("保存失败: %s", err.Error())
			return changed
		}
		changed++
	}
	if changed > 0 {
		r.rebuildGroups()
		r.status = trf("已更新 %d 个批注的页码", changed)
	}
	return changed
}
