package pdfengine

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

func flattenOutline(items []zotero.OutlineItem) []pdfapi.OutlineItem {
	var out []pdfapi.OutlineItem
	var walk func(items []zotero.OutlineItem, depth int)
	walk = func(items []zotero.OutlineItem, depth int) {
		for _, it := range items {
			pg := firstPage(it)
			if pg < 0 {
				continue
			}
			out = append(out, pdfapi.OutlineItem{Title: it.Title, Page: pg, Depth: depth})
			walk(it.Items, depth+1)
		}
	}
	walk(items, 0)
	return out
}

type nestedOutline struct {
	item zotero.OutlineItem
	kids []*nestedOutline
}

func (n *nestedOutline) flatten() zotero.OutlineItem {
	it := n.item
	it.Items = make([]zotero.OutlineItem, 0, len(n.kids))
	for _, k := range n.kids {
		it.Items = append(it.Items, k.flatten())
	}
	return it
}

func nestOutline(items []pdfapi.OutlineItem, pages int) ([]zotero.OutlineItem, error) {
	var roots []*nestedOutline
	var stack []*nestedOutline
	prev := -1
	for _, it := range items {
		title := strings.TrimSpace(it.Title)
		if title == "" {
			continue
		}
		depth := it.Depth
		if prev < 0 {
			depth = 0
		} else {
			if depth < 0 {
				depth = 0
			}
			if depth > prev+1 {
				depth = prev + 1
			}
		}
		n := &nestedOutline{item: zotero.OutlineItem{Title: title}}
		switch {
		case it.URL != "":
			n.item.URL = it.URL
		case it.Page < 0:
		case it.Page >= pages:
			return nil, fmt.Errorf("pdfengine: outline page %d out of range", it.Page)
		default:
			n.item.Location = &zotero.Location{Position: zotero.DestPosition{PageIndex: it.Page, Rect: it.Rect}}
		}
		for len(stack) > depth {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, n)
		} else {
			parent := stack[len(stack)-1]
			parent.kids = append(parent.kids, n)
		}
		stack = append(stack, n)
		prev = depth
	}
	out := make([]zotero.OutlineItem, 0, len(roots))
	for _, r := range roots {
		out = append(out, r.flatten())
	}
	return out, nil
}

func (d *Document) WriteOutline(ctx context.Context, items []pdfapi.OutlineItem) ([]byte, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	nested, err := nestOutline(items, d.PageCount())
	if err != nil {
		return nil, err
	}
	out, err := zotero.WriteOutline(ctx, d.doc, nested)
	return out, mapErr(err)
}

func (d *Document) EditableOutline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	var out []pdfapi.OutlineItem
	var walk func(items []zotero.OutlineItem, depth int)
	walk = func(items []zotero.OutlineItem, depth int) {
		for _, it := range items {
			row := pdfapi.OutlineItem{Title: it.Title, Page: -1, Depth: depth}
			switch {
			case it.Location != nil:
				row.Page = it.Location.Position.PageIndex
				row.Rect = it.Location.Position.Rect
			case it.URL != "":
				row.URL = it.URL
			}
			out = append(out, row)
			walk(it.Items, depth+1)
		}
	}
	walk(zotero.Outline(d.doc), 0)
	return out, ctx.Err()
}

func (d *Document) DetectOutline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	if err := d.live(); err != nil {
		return nil, err
	}
	items, err := zotero.DetectOutline(ctx, d.doc)
	if err != nil {
		return nil, mapErr(err)
	}
	return flattenOutline(items), nil
}

func (d *Document) OutlineFromTOC(ctx context.Context, lines []string, offset *int) ([]pdfapi.OutlineItem, int, error) {
	if err := d.live(); err != nil {
		return nil, 0, err
	}
	entries := zotero.ParseTOC(lines)
	pages := d.PageCount()
	off := 0
	if offset != nil {
		off = *offset
	} else {
		off = zotero.BestPageOffset(entries, pages, func(i int) string {
			quads, err := d.Text(ctx, i)
			if err != nil {
				return ""
			}
			parts := make([]string, 0, len(quads))
			for _, q := range quads {
				parts = append(parts, q.Text)
			}
			return strings.Join(parts, " ")
		})
	}
	return flattenOutline(zotero.TOCOutline(entries, off, pages)), off, nil
}
