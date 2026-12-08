package app

import (
	"context"
	"reflect"
	"slices"
	"sort"

	"gotero/internal/nreader"
)

const annotHistoryLimit = 100

type annotChange struct {
	before map[string]*nreader.Annotation
}

type annotHistory struct {
	undo []annotChange
	redo []annotChange
	off  bool
}

func cloneAnnotation(a nreader.Annotation) nreader.Annotation {
	a.Rects = slices.Clone(a.Rects)
	a.Tags = slices.Clone(a.Tags)
	if a.Paths != nil {
		paths := make([][]nreader.Point, len(a.Paths))
		for i, path := range a.Paths {
			paths[i] = slices.Clone(path)
		}
		a.Paths = paths
	}
	return a
}

func annotEqual(a, b nreader.Annotation) bool {
	a.DateModified, b.DateModified = "", ""
	return reflect.DeepEqual(a, b)
}

func (r *nativeReader) annotBefore(keys ...string) map[string]*nreader.Annotation {
	prev := make(map[string]*nreader.Annotation, len(keys))
	for _, key := range keys {
		prev[key] = nil
		if a, ok := r.annotationByKey(key); ok {
			c := cloneAnnotation(a)
			prev[key] = &c
		}
	}
	return prev
}

func (r *nativeReader) annotRecordCreated(key string) {
	r.annotRecord(map[string]*nreader.Annotation{key: nil})
}

func (r *nativeReader) annotRecord(prev map[string]*nreader.Annotation) {
	if r.annotHist.off || r.opts.Store == nil || len(prev) == 0 {
		return
	}
	changed := false
	for key, old := range prev {
		now, ok := r.annotationByKey(key)
		switch {
		case old == nil && ok, old != nil && !ok:
			changed = true
		case old != nil && ok && !annotEqual(*old, now):
			changed = true
		}
		if changed {
			break
		}
	}
	if !changed {
		return
	}
	r.annotHist.undo = append(r.annotHist.undo, annotChange{before: prev})
	if len(r.annotHist.undo) > annotHistoryLimit {
		r.annotHist.undo = r.annotHist.undo[1:]
	}
	r.annotHist.redo = nil
}

func (r *nativeReader) undoAnnotationChange() {
	r.stepAnnotationHistory(true)
}

func (r *nativeReader) redoAnnotationChange() {
	r.stepAnnotationHistory(false)
}

func (r *nativeReader) stepAnnotationHistory(back bool) {
	if r.opts.ReadOnly {
		return
	}
	from, to := &r.annotHist.undo, &r.annotHist.redo
	if !back {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	point := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	keys := make([]string, 0, len(point.before))
	for key := range point.before {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	next := annotChange{before: make(map[string]*nreader.Annotation, len(keys))}
	failed := false
	for _, key := range keys {
		next.before[key] = r.annotBefore(key)[key]
		if !r.applyAnnotationState(key, point.before[key]) {
			failed = true
		}
	}
	*to = append(*to, next)
	sort.SliceStable(r.annots, func(i, j int) bool {
		if r.annots[i].SortIndex != r.annots[j].SortIndex {
			return r.annots[i].SortIndex < r.annots[j].SortIndex
		}
		return r.annots[i].Key < r.annots[j].Key
	})
	if failed {
		return
	}
	if back {
		r.status = "已撤销"
	} else {
		r.status = "已重做"
	}
}

func (r *nativeReader) applyAnnotationState(key string, want *nreader.Annotation) bool {
	if want == nil {
		if _, ok := r.annotationByKey(key); !ok {
			return true
		}
		r.annotHist.off = true
		ok := r.deleteAnnotation(key)
		r.annotHist.off = false
		return ok
	}
	a := cloneAnnotation(*want)
	a.DateModified = isoNow()
	if r.opts.Store != nil {
		if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			r.status = "撤销失败: " + err.Error()
			return false
		}
	}
	r.putAnnotation(a)
	if r.commentKey == a.Key {
		r.commentDraft = a.Comment
	}
	if a.Type == nreader.TypeImage && len(a.Rects) > 0 {
		if err := r.saveAnnotationImage(a.Key, a.Page, a.Rects[0]); err != nil {
			r.status = "图片更新失败: " + err.Error()
		}
	}
	return true
}

func (r *nativeReader) putAnnotation(a nreader.Annotation) {
	if isMarkupType(a.Type) {
		r.invalidatePage(a.Page)
	}
	for i := range r.annots {
		if r.annots[i].Key != a.Key {
			continue
		}
		if isMarkupType(r.annots[i].Type) {
			r.invalidatePage(r.annots[i].Page)
		}
		r.annots[i] = a
		return
	}
	r.annots = append(r.annots, a)
	r.selectSingleAnnot(a.Key)
}
