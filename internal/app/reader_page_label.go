//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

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
	r.active = a.Key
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

func (r *nativeReader) pageLabelDialog(c *ui.Context) {
	if !r.pageLabelEdit.open {
		return
	}
	d, ok := r.pageLabelData()
	if !ok || r.opts.Store == nil {
		r.pageLabelEdit.open = false
		return
	}
	if scope := r.pageLabelScope(d); r.pageLabelEdit.scope != scope {
		r.pageLabelEdit.scope = scope
	}
	_, numeric := pageLabelNumber(r.pageLabelEdit.label)
	empty := strings.TrimSpace(r.pageLabelEdit.label) == ""
	marginModal(c, &r.pageLabelEdit.open, func() {
		ui.Column(c).Width(300).Gap(10).Children(func() {
			ui.Text(c, "编辑页码").Bold()
			field := ui.TextInput(c, &r.pageLabelEdit.label).AutoFocus().Label("页码")
			submitted := field.Submitted()
			ui.RadioGroup(c, func() {
				if d.single {
					ui.Radio(c, &r.pageLabelEdit.scope, pageLabelSingle, "此批注").Disabled(empty)
				}
				if d.selected {
					ui.Radio(c, &r.pageLabelEdit.scope, pageLabelSelected, "已选批注").Disabled(empty)
				}
				if d.page {
					ui.Radio(c, &r.pageLabelEdit.scope, pageLabelPage, "该页").Disabled(empty)
				}
				if d.from {
					ui.Radio(c, &r.pageLabelEdit.scope, pageLabelFrom, "该页面和之后的页面。").Disabled(empty || !numeric)
				}
				if d.all {
					ui.Radio(c, &r.pageLabelEdit.scope, pageLabelAll, "所有页面").Disabled(empty || !numeric)
				}
			}).Label("页码应用范围")
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					r.pageLabelEdit.open = false
				}
				update := ui.PrimaryButton(c, "更新").Disabled(strings.TrimSpace(r.pageLabelEdit.label) == "")
				if update.Clicked() || submitted {
					if r.applyPageLabel() {
						r.pageLabelEdit.open = false
					}
				}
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
			r.status = "保存失败: " + err.Error()
			return changed
		}
		r.invalidatePage(a.Page)
		changed++
	}
	if changed > 0 {
		r.rebuildGroups()
		r.status = fmt.Sprintf("已更新 %d 个批注的页码", changed)
	}
	return changed
}
