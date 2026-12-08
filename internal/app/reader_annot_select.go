package app

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

type annotSelection struct {
	keys   []string
	anchor string
}

func (s *annotSelection) has(key string) bool {
	return slices.Contains(s.keys, key)
}

func (s *annotSelection) toggle(key string) {
	if i := slices.Index(s.keys, key); i >= 0 {
		s.keys = slices.Delete(s.keys, i, i+1)
		return
	}
	s.keys = append(s.keys, key)
}

func (s *annotSelection) remove(key string) {
	if i := slices.Index(s.keys, key); i >= 0 {
		s.keys = slices.Delete(s.keys, i, i+1)
	}
	if s.anchor == key {
		s.anchor = ""
	}
}

func (r *nativeReader) cardKey(key string) string {
	if key == "" {
		return ""
	}
	r.ensureGroups()
	if g, ok := r.groupFor(key); ok {
		return g.key
	}
	return key
}

func (r *nativeReader) selectedKeys() []string {
	if r.active == "" || r.annotSel.has(r.active) {
		return r.annotSel.keys
	}
	return append(slices.Clone(r.annotSel.keys), r.active)
}

func (r *nativeReader) annotSelected(key string) bool {
	if key == "" {
		return false
	}
	card := r.cardKey(key)
	for _, k := range r.selectedKeys() {
		if k == key || r.cardKey(k) == card {
			return true
		}
	}
	return false
}

func (r *nativeReader) selectedMembers() map[string]bool {
	keys := r.selectedKeys()
	if len(keys) == 0 {
		return nil
	}
	r.ensureGroups()
	out := make(map[string]bool, len(keys))
	for _, k := range r.expandCardKeys(keys) {
		out[k] = true
	}
	return out
}

func (r *nativeReader) focusAnnot(key string) {
	key = r.cardKey(key)
	if key == "" || !r.annotSel.has(key) {
		r.selectSingleAnnot(key)
		return
	}
	r.active = key
}

func (r *nativeReader) toggleAnnot(key string) {
	key = r.cardKey(key)
	if key == "" {
		return
	}
	if r.active != "" && !r.annotSel.has(r.active) {
		r.annotSel.keys = append(r.annotSel.keys, r.active)
	}
	r.annotSel.toggle(key)
	r.annotSel.anchor = key
	switch {
	case r.annotSel.has(key):
		r.active = key
	case len(r.annotSel.keys) > 0:
		r.active = r.annotSel.keys[len(r.annotSel.keys)-1]
	default:
		r.active = ""
	}
}

func annotToggleMod(mods ui.Modifiers) bool {
	if runtime.GOOS == "darwin" {
		return mods&ui.Cmd != 0
	}
	return mods&(ui.Cmd|ui.Ctrl) != 0
}

func (r *nativeReader) annotAt(page int, pt nreader.Point) (nreader.Annotation, bool) {
	if a, ok := r.textAt(page, pt); ok {
		return a, true
	}
	if a, ok := r.inkAt(page, pt); ok {
		return a, true
	}
	if a, ok := noteAt(r.annots, page, pt); ok {
		return a, true
	}
	if a, ok := imageAt(r.annots, page, pt); ok {
		return a, true
	}
	return markupAt(r.annots, page, pt, r.underlineHitPadPt())
}

func (r *nativeReader) revealAnnotCard(key string, switchTab bool) {
	key = r.cardKey(key)
	if key == "" || !r.sideOpen {
		return
	}
	if r.sideTab != 2 {
		if !switchTab {
			return
		}
		r.sideTab = 2
	}
	if g, ok := r.groupFor(key); ok && !r.groupMatches(g) {
		r.status = tr("这条批注被侧栏的筛选条件挡住了")
		return
	}
	st := sidebarUI(r)
	st.revealKey = key
	if el, ok := st.cards[key]; ok && el.Valid() {
		el.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}

func (r *nativeReader) selectOnCanvas(key string) {
	r.selectSingleAnnot(key)
	r.sel = nreader.Selection{}
	r.revealAnnotCard(key, true)
}

func (r *nativeReader) selectCreated(key string) {
	r.selectSingleAnnot(key)
	r.revealAnnotCard(key, false)
}

func (r *nativeReader) menuAnnot() (nreader.Annotation, bool) {
	if !r.ptrSet || r.layout == nil || r.textEditKey != "" {
		return nreader.Annotation{}, false
	}
	page, pt, ok := r.pagePoint(r.ptrX, r.ptrY)
	if !ok {
		return nreader.Annotation{}, false
	}
	for _, rr := range r.sel.Rects[page] {
		if pt.X >= rr.X0 && pt.X <= rr.X1 && pt.Y >= rr.Y0 && pt.Y <= rr.Y1 {
			return nreader.Annotation{}, false
		}
	}
	hit, ok := r.annotAt(page, pt)
	if !ok {
		return nreader.Annotation{}, false
	}
	if !r.annotSelected(hit.Key) {
		r.selectSingleAnnot(hit.Key)
		r.revealAnnotCard(hit.Key, false)
	}
	r.sel = nreader.Selection{}
	r.annotPopupKey = ""
	r.menuHitKey = hit.Key
	return r.annotationByKey(r.cardKey(hit.Key))
}

func (r *nativeReader) dropAnnotSelection(key string) {
	r.annotSel.remove(key)
	if r.active == key {
		r.active = ""
	}
}

func (r *nativeReader) annotShownKeys() []string {
	r.ensureGroups()
	out := make([]string, 0, len(r.groups))
	for _, g := range r.groups {
		if r.groupMatches(g) {
			out = append(out, g.key)
		}
	}
	return out
}

func (r *nativeReader) pruneAnnotSel() {
	if len(r.annotSel.keys) == 0 && r.annotSel.anchor == "" {
		return
	}
	keep := make([]string, 0, len(r.annotSel.keys))
	for _, key := range r.annotSel.keys {
		if _, ok := r.annotationByKey(key); ok {
			keep = append(keep, key)
		}
	}
	r.annotSel.keys = keep
	if r.annotSel.anchor != "" {
		if _, ok := r.annotationByKey(r.annotSel.anchor); !ok {
			r.annotSel.anchor = ""
		}
	}
}

func (r *nativeReader) selectAnnotCard(a nreader.Annotation, mods ui.Modifiers) {
	switch {
	case mods&ui.Shift != 0:
		r.extendAnnotSel(a.Key)
		r.active = a.Key
	case mods&(ui.Cmd|ui.Ctrl) != 0:
		r.toggleAnnot(a.Key)
	default:
		r.recordPosition()
		r.annotSel.keys = []string{a.Key}
		r.annotSel.anchor = a.Key
		r.active = a.Key
		r.revealAnnotation(a)
		r.recordPosition()
	}
	r.wp3bBump()
}

func (r *nativeReader) extendAnnotSel(key string) {
	keys := r.annotShownKeys()
	i := slices.Index(keys, key)
	if i < 0 {
		return
	}
	anchor := r.annotSelAnchor(keys, i)
	j := slices.Index(keys, anchor)
	if j < 0 {
		r.annotSel.keys = []string{key}
		r.annotSel.anchor = key
		return
	}
	lo, hi := min(i, j), max(i, j)
	r.annotSel.keys = slices.Clone(keys[lo : hi+1])
}

func (r *nativeReader) annotSelAnchor(keys []string, cur int) string {
	sel := r.annotSel.keys
	if len(sel) == 1 {
		return sel[0]
	}
	if len(sel) == 0 {
		return r.annotSel.anchor
	}
	idx := make([]int, 0, len(sel))
	for _, k := range sel {
		if j := slices.Index(keys, k); j >= 0 {
			idx = append(idx, j)
		}
	}
	if len(idx) == 0 {
		return r.annotSel.anchor
	}
	slices.Sort(idx)
	low, high := idx[0], idx[len(idx)-1]
	focus := cur
	if j := slices.Index(keys, r.annotSel.anchor); j >= 0 {
		focus = j
	}
	if focus-low <= high-focus {
		return keys[high]
	}
	return keys[low]
}

func (r *nativeReader) selectAllAnnots() {
	keys := r.annotShownKeys()
	if len(keys) == 0 {
		return
	}
	r.annotSel.keys = keys
	r.annotSel.anchor = keys[0]
	r.wp3bBump()
}

func (r *nativeReader) annotMenuTargets(key string) []nreader.Annotation {
	keys := []string{key}
	if sel := r.selectedKeys(); len(sel) > 1 && slices.Contains(sel, r.cardKey(key)) {
		keys = sel
	}
	out := make([]nreader.Annotation, 0, len(keys))
	seen := map[string]bool{}
	for _, k := range r.expandCardKeys(keys) {
		if a, ok := r.annotationByKey(k); ok && !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

func (r *nativeReader) annotWritable(list []nreader.Annotation) []nreader.Annotation {
	out := make([]nreader.Annotation, 0, len(list))
	if r.opts.ReadOnly {
		return out
	}
	for _, a := range list {
		if !a.External {
			out = append(out, a)
		}
	}
	return out
}

func annotKeys(list []nreader.Annotation) []string {
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.Key)
	}
	return out
}

func (r *nativeReader) setAnnotColorMany(keys []string, color string) {
	for _, key := range keys {
		if a, ok := r.annotationByKey(key); ok && nreader.ColorHex(a.Color) == color {
			continue
		}
		r.setColor(key, color)
	}
	r.wp3bBump()
}

func (r *nativeReader) selectSingleAnnot(key string) {
	key = r.cardKey(key)
	r.active = key
	if key == "" {
		r.annotSel = annotSelection{}
		return
	}
	r.annotSel = annotSelection{keys: []string{key}, anchor: key}
}

func (r *nativeReader) clearAnnotSelection() {
	r.active = ""
	r.annotSel = annotSelection{}
}

func (r *nativeReader) deleteSelectedAnnotations() bool {
	if r.opts.ReadOnly || r.opts.Store == nil || r.annotMenu.delAsk {
		return false
	}
	selected := r.selectedKeys()
	if len(selected) == 0 {
		return false
	}
	targets := make([]nreader.Annotation, 0, len(selected))
	seen := map[string]bool{}
	for _, k := range r.expandCardKeys(selected) {
		if a, ok := r.annotationByKey(k); ok && !seen[k] {
			seen[k] = true
			targets = append(targets, a)
		}
	}
	writable := r.annotWritable(targets)
	if len(writable) == 0 {
		return false
	}
	keys := annotKeys(writable)
	if len(selected) > 1 && len(keys) > 1 {
		r.annotMenu.delKeys, r.annotMenu.delAsk = keys, true
		return true
	}
	return r.deleteAnnots(keys) > 0
}

func (r *nativeReader) annotDeleteConfirm() {
	sg := r.wp3bSigs()
	ui.Watch(sg.rev.Get, func(_, _ int) {
		if r.annotMenu.delAsk && !sg.delAsk.Peek() {
			sg.delAsk.Set(true)
		}
	})
	ui.Watch(sg.delAsk.Get, func(open bool, _ bool) {
		r.annotMenu.delAsk = open
	})
	marginAlertWith(
		sg.delAsk,
		func() string { return tr("删除批注") },
		func() string { return tr("确定要删除选中的批注吗？") },
		ui.AlertButton{
			Label: tr("取消"),
			OnClick: func() {
				r.annotMenu.delAsk = false
				r.annotMenu.delKeys = nil
				r.wp3bBump()
			},
		},
		ui.AlertButton{
			Label:       tr("删除"),
			Destructive: true,
			OnClick: func() {
				keys := r.annotMenu.delKeys
				r.annotMenu.delAsk = false
				r.annotMenu.delKeys = nil
				r.deleteAnnots(keys)
				r.wp3bBump()
			},
		},
	)
}

func (r *nativeReader) deleteAnnots(keys []string) int {
	if len(keys) == 0 {
		return 0
	}
	if len(keys) == 1 {
		if r.deleteAnnotation(keys[0]) {
			return 1
		}
		return 0
	}
	prev := r.annotBefore(keys...)
	wasOff := r.annotHist.off
	r.annotHist.off = true
	n := 0
	for _, key := range keys {
		if r.deleteAnnotation(key) {
			n++
		}
	}
	r.annotHist.off = wasOff
	if n > 0 {
		r.annotRecord(prev)
	}
	if n > 1 {
		r.status = trf("已删除 %d 个批注", n)
	}
	r.wp3bBump()
	return n
}
