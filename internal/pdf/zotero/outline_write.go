package zotero

import (
	"context"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

type outlineWriter struct {
	ctx   context.Context
	doc   *pdf.Document
	u     *cos.Update
	steps int
	err   error
}

type outlineNode struct {
	item  *OutlineItem
	ref   cos.Ref
	kids  []*outlineNode
	count int
}

func WriteOutline(ctx context.Context, doc *pdf.Document, items []OutlineItem) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.COS() == nil {
		return nil, errWriteNilDoc
	}
	root, _ := doc.COS().Trailer()["Root"].(cos.Ref)
	cat, ok := cos.AsDict(doc.COS().Resolve(root))
	if root.Num == 0 || !ok || cat == nil {
		return nil, errWriteNilDoc
	}
	w := &outlineWriter{ctx: ctx, doc: doc, u: doc.COS().NewUpdate()}
	nodes := w.build(items)
	if w.err != nil {
		return nil, w.err
	}
	nc := cat.Clone()
	if len(nodes) == 0 {
		delete(nc, "Outlines")
		w.u.Set(root, nc)
		return w.u.Bytes(ctx)
	}
	ol := w.u.Alloc()
	w.u.Set(ol, cos.Dict{
		"Type":  cos.Name("Outlines"),
		"First": nodes[0].ref,
		"Last":  nodes[len(nodes)-1].ref,
		"Count": cos.Int(outlineTotal(nodes)),
	})
	for i, n := range nodes {
		var prev, next cos.Ref
		if i > 0 {
			prev = nodes[i-1].ref
		}
		if i+1 < len(nodes) {
			next = nodes[i+1].ref
		}
		w.write(n, ol, prev, next)
	}
	if w.err != nil {
		return nil, w.err
	}
	nc["Outlines"] = ol
	w.u.Set(root, nc)
	return w.u.Bytes(ctx)
}

func (w *outlineWriter) tick() bool {
	if w.err != nil {
		return false
	}
	w.steps++
	if w.steps&255 == 0 {
		if err := w.ctx.Err(); err != nil {
			w.err = err
			return false
		}
	}
	return true
}

func (w *outlineWriter) build(items []OutlineItem) []*outlineNode {
	nodes := make([]*outlineNode, 0, len(items))
	for i := range items {
		if !w.tick() {
			return nil
		}
		n := &outlineNode{item: &items[i], ref: w.u.Alloc()}
		n.kids = w.build(items[i].Items)
		if w.err != nil {
			return nil
		}
		for _, k := range n.kids {
			n.count += 1 + k.count
		}
		nodes = append(nodes, n)
	}
	return nodes
}

func (w *outlineWriter) write(n *outlineNode, parent, prev, next cos.Ref) {
	if !w.tick() {
		return
	}
	d := cos.Dict{
		"Title":  outlineTitle(n.item.Title),
		"Parent": parent,
	}
	if prev.Num != 0 {
		d["Prev"] = prev
	}
	if next.Num != 0 {
		d["Next"] = next
	}
	if len(n.kids) > 0 {
		d["First"] = n.kids[0].ref
		d["Last"] = n.kids[len(n.kids)-1].ref
		d["Count"] = cos.Int(n.count)
	}
	if n.item.Location != nil {
		if dest := w.dest(n.item); dest != nil {
			d["Dest"] = dest
		}
	} else if n.item.URL != "" {
		d["A"] = cos.Dict{"S": cos.Name("URI"), "URI": cos.String(n.item.URL)}
	}
	w.u.Set(n.ref, d)
	for i, k := range n.kids {
		var p, x cos.Ref
		if i > 0 {
			p = n.kids[i-1].ref
		}
		if i+1 < len(n.kids) {
			x = n.kids[i+1].ref
		}
		w.write(k, n.ref, p, x)
	}
}

func (w *outlineWriter) dest(item *OutlineItem) cos.Array {
	pos := item.Location.Position
	p, err := w.doc.Page(pos.PageIndex)
	if err != nil || p.Ref.Num == 0 {
		return nil
	}
	r := pos.Rect
	if r[0] == 0 && r[1] == 0 && r[2] == 0 && r[3] == 0 {
		return cos.Array{p.Ref, cos.Name("Fit")}
	}
	return cos.Array{p.Ref, cos.Name("XYZ"), cos.Real(r[0]), cos.Real(r[3]), cos.Null{}}
}

func outlineTotal(nodes []*outlineNode) int {
	total := 0
	for _, n := range nodes {
		total += 1 + n.count
	}
	return total
}

func outlineTitle(s string) cos.String {
	return (&annotWriter{}).text(s)
}
