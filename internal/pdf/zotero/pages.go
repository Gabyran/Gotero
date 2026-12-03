package zotero

import (
	"context"
	"errors"
	"math"
	"sort"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

var (
	ErrLastPage       = errors.New("zotero: at least one page must remain")
	errRotateDegrees  = errors.New("zotero: invalid degrees value")
	errNoCatalogPages = errors.New("zotero: document has no page tree")
)

func RotatePages(ctx context.Context, doc *pdf.Document, pages []int, degrees int) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.COS() == nil {
		return nil, errWriteNilDoc
	}
	if degrees%90 != 0 || degrees < 0 {
		return nil, errRotateDegrees
	}
	u := doc.COS().NewUpdate()
	rot := map[int]int{}
	var order []int
	for i, idx := range pages {
		if i&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		p, err := doc.Page(idx)
		if err != nil {
			return nil, err
		}
		if p.Ref.Num == 0 {
			continue
		}
		r, ok := rot[idx]
		if !ok {
			r = p.Rotate
			order = append(order, idx)
		}
		rot[idx] = (r + degrees%360) % 360
	}
	for _, idx := range order {
		p, _ := doc.Page(idx)
		d := p.Dict.Clone()
		d["Rotate"] = cos.Int(rot[idx])
		u.Set(p.Ref, d)
	}
	return u.Bytes(ctx)
}

type pageEditor struct {
	ctx     context.Context
	doc     *pdf.Document
	u       *cos.Update
	del     map[uint32]bool
	seen    map[uint32]bool
	steps   int
	err     error
	rootRef cos.Ref
}

func DeletePages(ctx context.Context, doc *pdf.Document, pages []int) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.COS() == nil {
		return nil, errWriteNilDoc
	}
	n := doc.NumPages()
	set := map[int]bool{}
	for _, i := range pages {
		if i >= 0 && i < n {
			set[i] = true
		}
	}
	idxs := make([]int, 0, len(set))
	for i := range set {
		idxs = append(idxs, i)
	}
	sort.Ints(idxs)
	if len(idxs) >= n {
		return nil, ErrLastPage
	}
	e := &pageEditor{ctx: ctx, doc: doc, u: doc.COS().NewUpdate(), del: map[uint32]bool{}, seen: map[uint32]bool{}}
	e.rootRef, _ = doc.COS().Trailer()["Root"].(cos.Ref)
	var keep []*pdf.Page
	for i := 0; i < n; i++ {
		p, _ := doc.Page(i)
		if set[i] {
			if p.Ref.Num != 0 {
				e.del[p.Ref.Num] = true
			}
			continue
		}
		keep = append(keep, p)
	}
	if err := e.prunePages(keep); err != nil {
		return nil, err
	}
	e.regenerateLabels(n, set)
	target := keep[0].Ref
	for num := range e.del {
		e.u.Redirect(cos.Ref{Num: num}, target)
	}
	return e.u.Rewrite(ctx)
}

func (e *pageEditor) catalog() cos.Dict {
	if e.rootRef.Num == 0 {
		return nil
	}
	d, _ := cos.AsDict(e.u.Get(e.rootRef))
	return d
}

func (e *pageEditor) tick() bool {
	if e.err != nil {
		return false
	}
	e.steps++
	if e.steps&255 == 0 {
		if err := e.ctx.Err(); err != nil {
			e.err = err
			return false
		}
	}
	return true
}

func (e *pageEditor) prunePages(keep []*pdf.Page) error {
	cat := e.catalog()
	if cat == nil {
		return errNoCatalogPages
	}
	root, count := e.prune(cat["Pages"], 0)
	if e.err != nil {
		return e.err
	}
	if root != nil && count == len(keep) {
		if _, isRef := cat["Pages"].(cos.Ref); !isRef {
			nc := cat.Clone()
			nc["Pages"] = root
			e.u.Set(e.rootRef, nc)
		}
		return nil
	}
	return e.rebuild(cat, keep)
}

func (e *pageEditor) prune(o cos.Object, depth int) (cos.Object, int) {
	if depth > 64 || !e.tick() {
		return nil, 0
	}
	ref, isRef := o.(cos.Ref)
	if isRef {
		if e.del[ref.Num] || e.seen[ref.Num] {
			return nil, 0
		}
		e.seen[ref.Num] = true
	}
	n, ok := cos.AsDict(e.u.Resolve(o))
	if !ok || n == nil {
		return nil, 0
	}
	typ, _ := cos.AsName(e.u.Resolve(n["Type"]))
	kids, hasKids := cos.AsArray(e.u.Resolve(n["Kids"]))
	if typ != "Pages" && (typ == "Page" || !hasKids) {
		return o, 1
	}
	nk := make(cos.Array, 0, len(kids))
	total := 0
	for _, k := range kids {
		if ko, c := e.prune(k, depth+1); ko != nil {
			nk = append(nk, ko)
			total += c
		}
	}
	if total == 0 && depth > 0 {
		return nil, 0
	}
	nd := n.Clone()
	nd["Kids"] = nk
	nd["Count"] = cos.Int(total)
	if isRef {
		e.u.Set(ref, nd)
		return ref, total
	}
	return nd, total
}

func (e *pageEditor) rebuild(cat cos.Dict, keep []*pdf.Page) error {
	if e.rootRef.Num == 0 {
		return errNoCatalogPages
	}
	pr := e.u.Alloc()
	kids := make(cos.Array, 0, len(keep))
	for _, p := range keep {
		if !e.tick() {
			return e.err
		}
		ref := p.Ref
		if ref.Num == 0 {
			ref = e.u.Alloc()
		}
		d, ok := cos.AsDict(e.u.Get(ref))
		if !ok || d == nil {
			d = p.Dict
		}
		nd := d.Clone()
		nd["Type"] = cos.Name("Page")
		nd["Parent"] = pr
		if nd["Resources"] == nil && p.Resources != nil {
			nd["Resources"] = p.Resources
		}
		box := func(r [4]float64) cos.Array {
			return cos.Array{cos.Real(r[0]), cos.Real(r[1]), cos.Real(r[2]), cos.Real(r[3])}
		}
		if nd["MediaBox"] == nil {
			nd["MediaBox"] = box([4]float64{p.MediaBox.X0, p.MediaBox.Y0, p.MediaBox.X1, p.MediaBox.Y1})
		}
		if nd["CropBox"] == nil && p.CropBox != p.MediaBox {
			nd["CropBox"] = box([4]float64{p.CropBox.X0, p.CropBox.Y0, p.CropBox.X1, p.CropBox.Y1})
		}
		if nd["Rotate"] == nil && p.Rotate != 0 {
			nd["Rotate"] = cos.Int(p.Rotate)
		}
		e.u.Set(ref, nd)
		kids = append(kids, ref)
	}
	if len(kids) == 0 {
		return ErrLastPage
	}
	e.u.Set(pr, cos.Dict{"Type": cos.Name("Pages"), "Kids": kids, "Count": cos.Int(len(kids))})
	nc := cat.Clone()
	nc["Pages"] = pr
	e.u.Set(e.rootRef, nc)
	return nil
}

type pageLabel struct {
	st   int64
	s, p cos.Object
}

func (e *pageEditor) labelInt(o cos.Object) (int64, bool) {
	switch v := o.(type) {
	case cos.Int:
		return int64(v), true
	case cos.Real:
		f := float64(v)
		if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
			return int64(f), true
		}
	}
	return 0, false
}

func (e *pageEditor) collectLabels(node cos.Dict, out map[int64]cos.Dict, visited map[uint32]bool, depth int) bool {
	if depth > 32 || !e.tick() || len(out) > 1<<20 {
		return false
	}
	if nums, ok := cos.AsArray(e.u.Resolve(node["Nums"])); ok {
		if len(nums)%2 != 0 {
			return false
		}
		for i := 0; i+1 < len(nums); i += 2 {
			k, ok := e.labelInt(e.u.Resolve(nums[i]))
			if !ok || k < 0 {
				return false
			}
			v, ok := cos.AsDict(e.u.Resolve(nums[i+1]))
			if !ok || v == nil {
				return false
			}
			if st, has := v["St"]; has {
				if n, ok := e.labelInt(e.u.Resolve(st)); !ok || n < 1 {
					return false
				}
			}
			out[k] = v
		}
		return true
	}
	kids, ok := cos.AsArray(e.u.Resolve(node["Kids"]))
	if !ok || depth == 0 && len(kids) == 0 {
		return false
	}
	for _, k := range kids {
		if r, isRef := k.(cos.Ref); isRef {
			if visited[r.Num] {
				return false
			}
			visited[r.Num] = true
		}
		kd, ok := cos.AsDict(e.u.Resolve(k))
		if !ok || kd == nil {
			return false
		}
		if !e.collectLabels(kd, out, visited, depth+1) {
			return false
		}
	}
	return true
}

func (e *pageEditor) sameLabel(a, b cos.Object) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case cos.Name:
		y, ok := b.(cos.Name)
		return ok && x == y
	case cos.String:
		y, ok := b.(cos.String)
		return ok && x == y
	}
	return false
}

func (e *pageEditor) regenerateLabels(n int, deleted map[int]bool) {
	cat := e.catalog()
	if cat == nil {
		return
	}
	plObj := cat["PageLabels"]
	pl, ok := cos.AsDict(e.u.Resolve(plObj))
	if !ok || pl == nil {
		return
	}
	entries := map[int64]cos.Dict{}
	if !e.collectLabels(pl, entries, map[uint32]bool{}, 0) {
		return
	}
	kept := make([]pageLabel, 0, n-len(deleted))
	cur := int64(1)
	var ld cos.Dict
	for i := 0; i < n; i++ {
		if v, ok := entries[int64(i)]; ok {
			ld = v
			cur = 1
			if st, ok := e.labelInt(e.u.Resolve(v["St"])); ok {
				cur = st
			}
		}
		lb := pageLabel{st: cur}
		if ld != nil {
			if s := e.u.Resolve(ld["S"]); !cos.IsNull(s) {
				lb.s = s
			}
			if p := e.u.Resolve(ld["P"]); !cos.IsNull(p) {
				lb.p = p
			}
		}
		cur++
		if !deleted[i] {
			kept = append(kept, lb)
		}
	}
	nums := cos.Array{}
	for i := range kept {
		v := kept[i]
		if i > 0 {
			prev := kept[i-1]
			if e.sameLabel(prev.s, v.s) && e.sameLabel(prev.p, v.p) && prev.st+1 == v.st {
				continue
			}
		}
		d := cos.Dict{"St": cos.Int(v.st)}
		if v.s != nil {
			d["S"] = v.s
		}
		if v.p != nil {
			d["P"] = v.p
		}
		nums = append(nums, cos.Int(i), d)
	}
	npl := pl.Clone()
	delete(npl, "Kids")
	delete(npl, "Limits")
	npl["Nums"] = nums
	if r, isRef := plObj.(cos.Ref); isRef {
		e.u.Set(r, npl)
		return
	}
	nc := cat.Clone()
	nc["PageLabels"] = npl
	e.u.Set(e.rootRef, nc)
}
