package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"gotero/internal/nreader"
	"gotero/internal/reader"
)

const annotMergeSkip = "skip"

type annotMergeStore interface {
	AnnotationMerges(ctx context.Context, attachmentKey string) (map[string]string, error)
	SetAnnotationMerge(ctx context.Context, attachmentKey string, keys []string, group string) error
}

type annotGroup struct {
	key        string
	keys       []string
	pageLabels []string
	merged     bool
}

func (g annotGroup) pageLabel() string {
	if len(g.pageLabels) == 0 {
		return "1"
	}
	first, last := g.pageLabels[0], g.pageLabels[len(g.pageLabels)-1]
	if first == last {
		return first
	}
	return first + "–" + last
}

func (r *nativeReader) groupPageText(g annotGroup) string {
	return "第 " + g.pageLabel() + " 页"
}

func annotMergeKind(a nreader.Annotation) bool {
	return a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline
}

func annotSameKind(a, b nreader.Annotation) bool {
	return a.Type == b.Type && strings.EqualFold(nreader.ColorHex(a.Color), nreader.ColorHex(b.Color))
}

func (r *nativeReader) loadMerges() {
	r.merges = map[string]string{}
	ms, ok := r.opts.Store.(annotMergeStore)
	if !ok || r.opts.Key == "" {
		return
	}
	if m, err := ms.AnnotationMerges(context.Background(), r.opts.Key); err == nil {
		r.merges = m
	}
}

func (r *nativeReader) rebuildGroups() {
	r.loadMerges()
	r.groups = nil
	r.groupIdx = map[string]int{}
	assigned := map[string][]nreader.Annotation{}
	groupOf := map[string]string{}
	used := map[string]bool{}

	type bucket struct {
		group   string
		members []nreader.Annotation
	}
	var buckets []bucket
	slot := map[string]int{}
	for _, a := range r.annots {
		g := r.merges[a.Key]
		if g == "" || g == annotMergeSkip {
			continue
		}
		i, ok := slot[g]
		if !ok {
			i = len(buckets)
			slot[g] = i
			buckets = append(buckets, bucket{group: g})
		}
		buckets[i].members = append(buckets[i].members, a)
	}
	for _, b := range buckets {
		if len(b.members) < 2 || !r.groupValid(b.members) {
			continue
		}
		sort.SliceStable(b.members, func(i, j int) bool { return b.members[i].SortIndex < b.members[j].SortIndex })
		for _, m := range b.members {
			used[m.Key] = true
			groupOf[m.Key] = b.group
		}
		assigned[b.group] = b.members
	}

	first := map[int]nreader.Annotation{}
	for _, a := range r.annots {
		if used[a.Key] || r.merges[a.Key] == annotMergeSkip || !annotMergeKind(a) {
			continue
		}
		if _, ok := first[a.Page]; !ok {
			first[a.Page] = a
		}
	}
	var fresh [][]nreader.Annotation
	for _, a := range r.annots {
		if used[a.Key] || r.merges[a.Key] == annotMergeSkip || !annotMergeKind(a) {
			continue
		}
		if b, ok := first[a.Page]; !ok || b.Key != a.Key {
			continue
		}
		chain := []nreader.Annotation{a}
		cur := a
		for len(chain) < 20 {
			next, ok := first[cur.Page+1]
			if !ok || used[next.Key] || !r.annotAdjacent(cur, next) {
				break
			}
			chain = append(chain, next)
			cur = next
		}
		if len(chain) < 2 {
			continue
		}
		gid := "auto:" + chain[0].Key
		for _, m := range chain {
			used[m.Key] = true
			groupOf[m.Key] = gid
		}
		assigned[gid] = chain
		fresh = append(fresh, chain)
	}

	seen := map[string]bool{}
	for _, a := range r.annots {
		gid := groupOf[a.Key]
		if gid == "" {
			r.addGroup([]nreader.Annotation{a})
			continue
		}
		if seen[gid] {
			continue
		}
		seen[gid] = true
		r.addGroup(assigned[gid])
	}

	if len(fresh) == 0 || r.opts.ReadOnly {
		return
	}
	ms, ok := r.opts.Store.(annotMergeStore)
	if !ok || r.opts.Key == "" {
		return
	}
	for _, chain := range fresh {
		keys := annotKeys(chain)
		group := "auto:" + chain[0].Key
		if err := ms.SetAnnotationMerge(context.Background(), r.opts.Key, keys, group); err != nil {
			continue
		}
		for _, k := range keys {
			r.merges[k] = group
		}
	}
}

func (r *nativeReader) groupValid(members []nreader.Annotation) bool {
	if !annotMergeKind(members[0]) {
		return false
	}
	for _, m := range members[1:] {
		if !annotSameKind(members[0], m) {
			return false
		}
	}
	return true
}

func (r *nativeReader) annotAdjacent(a, b nreader.Annotation) bool {
	if a.Page+1 != b.Page || !annotSameKind(a, b) || len(a.Rects) == 0 || len(b.Rects) == 0 {
		return false
	}
	bottom := a.Rects[0].Y1
	for _, rc := range a.Rects[1:] {
		bottom = max(bottom, rc.Y1)
	}
	top := b.Rects[0].Y0
	for _, rc := range b.Rects[1:] {
		top = min(top, rc.Y0)
	}
	return bottom >= r.pageH(a.Page)*0.8 && top <= r.pageH(b.Page)*0.2
}

func (r *nativeReader) addGroup(members []nreader.Annotation) {
	g := annotGroup{key: members[0].Key, merged: len(members) > 1}
	for _, m := range members {
		g.keys = append(g.keys, m.Key)
		g.pageLabels = append(g.pageLabels, m.PageLabel)
	}
	idx := len(r.groups)
	if r.groupIdx == nil {
		r.groupIdx = map[string]int{}
	}
	r.groupIdx[g.key] = idx
	for _, k := range g.keys {
		r.groupIdx[k] = idx
	}
	r.groups = append(r.groups, g)
}

func (r *nativeReader) ensureGroups() {
	n := 0
	for _, g := range r.groups {
		n += len(g.keys)
	}
	if n == len(r.annots) {
		return
	}
	r.rebuildGroups()
}

func (r *nativeReader) groupFor(key string) (annotGroup, bool) {
	i, ok := r.groupIdx[key]
	if !ok || i < 0 || i >= len(r.groups) {
		return annotGroup{}, false
	}
	return r.groups[i], true
}

func (r *nativeReader) expandCardKeys(keys []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		members := []string{k}
		if g, ok := r.groupFor(k); ok {
			members = g.keys
		}
		for _, m := range members {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	return out
}

func (r *nativeReader) cardMemberKeys(key string) []string {
	return r.expandCardKeys([]string{key})
}

func (r *nativeReader) annotTextOf(a nreader.Annotation) string {
	if strings.TrimSpace(a.Text) != "" {
		return a.Text
	}
	return r.filledText(a.Key)
}

func (r *nativeReader) groupText(g annotGroup) string {
	parts := make([]string, 0, len(g.keys))
	for _, k := range g.keys {
		if a, ok := r.annotationByKey(k); ok {
			parts = append(parts, r.annotTextOf(a))
		}
	}
	return joinAnnotText(parts)
}

func (r *nativeReader) groupMatches(g annotGroup) bool {
	for _, k := range g.keys {
		if a, ok := r.annotationByKey(k); ok && r.annotMatches(a) {
			return true
		}
	}
	q := strings.ToLower(strings.TrimSpace(r.annotQ))
	if q == "" {
		return false
	}
	return strings.Contains(strings.ToLower(r.groupText(g)), q)
}

func (r *nativeReader) groupWritable(g annotGroup) bool {
	for _, k := range g.keys {
		if a, ok := r.annotationByKey(k); ok && !a.External {
			return true
		}
	}
	return false
}

func (r *nativeReader) saveMerge(keys []string, group string) bool {
	if r.merges == nil {
		r.merges = map[string]string{}
	}
	if ms, ok := r.opts.Store.(annotMergeStore); ok && r.opts.Key != "" {
		if err := ms.SetAnnotationMerge(context.Background(), r.opts.Key, keys, group); err != nil {
			return false
		}
	}
	for _, k := range keys {
		if group == "" {
			delete(r.merges, k)
			continue
		}
		r.merges[k] = group
	}
	r.rebuildGroups()
	return true
}

func (r *nativeReader) canMergeKeys(keys []string) bool {
	if r.opts.ReadOnly {
		return false
	}
	var first nreader.Annotation
	n := 0
	for _, k := range r.expandCardKeys(keys) {
		a, ok := r.annotationByKey(k)
		if !ok || a.External || !annotMergeKind(a) {
			return false
		}
		if n == 0 {
			first = a
		} else if !annotSameKind(first, a) {
			return false
		}
		n++
	}
	return n >= 2
}

func (r *nativeReader) mergeAnnotations(keys []string) bool {
	keys = r.expandCardKeys(keys)
	if !r.canMergeKeys(keys) {
		r.status = "选中同一种颜色和类型的高亮或下划线才能合并"
		return false
	}
	order := map[string]int{}
	for i, a := range r.annots {
		order[a.Key] = i
	}
	sort.SliceStable(keys, func(i, j int) bool { return order[keys[i]] < order[keys[j]] })
	if !r.saveMerge(keys, "m:"+reader.GenerateKey()) {
		r.status = "合并没保存成功"
		r.wp3bBump()
		return false
	}
	r.status = fmt.Sprintf("已合并 %d 条批注", len(keys))
	r.wp3bBump()
	return true
}

func (r *nativeReader) splitGroup(key string) bool {
	g, ok := r.groupFor(key)
	if !ok || !g.merged {
		r.status = "这条批注没有合并"
		r.wp3bBump()
		return false
	}
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	if !r.saveMerge(g.keys, annotMergeSkip) {
		r.status = "拆开没保存成功"
		r.wp3bBump()
		return false
	}
	r.status = fmt.Sprintf("已拆开 %d 条批注", len(g.keys))
	r.wp3bBump()
	return true
}

func (r *nativeReader) mergeSelected() bool {
	return r.mergeAnnotations(r.annotSel.keys)
}

func (r *nativeReader) quoteGroup(key string) string {
	if g, ok := r.groupFor(key); ok && g.merged {
		author := r.opts.Author
		if author == "" {
			author = "gotero"
		}
		return fmt.Sprintf("%s, %s: “%s”", author, g.pageLabel(), wp3bClipText(r.groupText(g), 400))
	}
	a, _ := r.annotationByKey(key)
	return r.wp3bQuote(a)
}

func joinAnnotText(parts []string) string {
	out := ""
	for _, p := range parts {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\n", " "))
		if p == "" {
			continue
		}
		if out == "" {
			out = p
			continue
		}
		if noSpaceBetween(out, p) {
			out += p
			continue
		}
		out += " " + p
	}
	return out
}

func noSpaceBetween(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return true
	}
	return isCJK(ra[len(ra)-1]) && isCJK(rb[0])
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) ||
		(r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFFEF)
}

func groupedReaderAnnotations(list []reader.Annotation, merges map[string]string) [][]reader.Annotation {
	byGroup := map[string][]reader.Annotation{}
	for _, a := range list {
		g := merges[a.Key]
		if g == "" || g == annotMergeSkip {
			continue
		}
		byGroup[g] = append(byGroup[g], a)
	}
	used := map[string]bool{}
	for _, members := range byGroup {
		if len(members) < 2 || !readerGroupValid(members) {
			continue
		}
		sort.SliceStable(members, func(i, j int) bool { return members[i].Data.AnnotationSortIndex < members[j].Data.AnnotationSortIndex })
		for _, m := range members {
			used[m.Key] = true
		}
	}
	var out [][]reader.Annotation
	seen := map[string]bool{}
	for _, a := range list {
		g := merges[a.Key]
		if g == "" || g == annotMergeSkip || !used[a.Key] {
			out = append(out, []reader.Annotation{a})
			continue
		}
		if seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, byGroup[g])
	}
	return out
}

func readerGroupValid(members []reader.Annotation) bool {
	typ := members[0].Data.AnnotationType
	col := members[0].Data.AnnotationColor
	if typ != nreader.TypeHighlight && typ != nreader.TypeUnderline {
		return false
	}
	for _, m := range members[1:] {
		if m.Data.AnnotationType != typ || !strings.EqualFold(m.Data.AnnotationColor, col) {
			return false
		}
	}
	return true
}

func noteAnnotationGroup(grp []reader.Annotation) noteAnnotation {
	out := wp3bNoteAnnotationOf(grp[0])
	if len(grp) == 1 {
		return out
	}
	texts := make([]string, 0, len(grp))
	labels := make([]string, 0, len(grp))
	for _, a := range grp {
		texts = append(texts, a.Data.AnnotationText)
		if l := strings.TrimSpace(a.Data.AnnotationPageLabel); l != "" {
			labels = append(labels, l)
		}
	}
	out.Text = joinAnnotText(texts)
	if len(labels) > 1 && labels[0] != labels[len(labels)-1] {
		out.PageLabel = labels[0] + "–" + labels[len(labels)-1]
	}
	return out
}

func wp3bNoteAnnotationOf(a reader.Annotation) noteAnnotation {
	if len(hubScopeOptions) > 0 {
		return noteAnnotationOf(a)
	}
	return noteAnnotation{
		Key:       a.Key,
		Type:      a.Data.AnnotationType,
		Text:      a.Data.AnnotationText,
		Comment:   a.Data.AnnotationComment,
		Color:     nreader.ColorHex(a.Data.AnnotationColor),
		PageLabel: a.Data.AnnotationPageLabel,
		Position:  a.Data.AnnotationPosition,
	}
}
