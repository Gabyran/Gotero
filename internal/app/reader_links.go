package app

import (
	"context"

	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

type linkCache struct {
	pages  map[int][]pdfapi.Link
	parsed map[int]bool
	parses int
}

func (c *linkCache) get(r *nativeReader, page int) []pdfapi.Link {
	if c.parsed[page] {
		return c.pages[page]
	}
	if c.pages == nil {
		c.pages = map[int][]pdfapi.Link{}
		c.parsed = map[int]bool{}
	}
	c.parsed[page] = true
	c.parses++
	doc, ok := r.doc.(pdfapi.Linker)
	if !ok {
		return nil
	}
	links, err := doc.Links(context.Background(), page)
	if err != nil {
		return nil
	}
	c.pages[page] = links
	return links
}

func (r *nativeReader) linkClickable() bool {
	return r.layout != nil && !r.hand && r.tool == toolSelect && r.textEditKey == ""
}

func (r *nativeReader) linkAt(x, y float32) (pdfapi.Link, bool) {
	if r.layout == nil {
		return pdfapi.Link{}, false
	}
	cy := y + r.scroll
	page := r.layout.PageAtPoint(x+r.scrollX, cy)
	if page < 0 || page >= len(r.layout.Pages) {
		return pdfapi.Link{}, false
	}
	box := r.layout.Pages[page]
	links := r.links.get(r, page)
	return r.layout.LinkAt(box, links, x+r.scrollX-box.X, cy-box.Y)
}

func (r *nativeReader) updateLinkHover() {
	if !r.linkClickable() || !r.ptrSet || r.drag || r.handDrag || r.barDrag != barAxisNone || r.barHover != barAxisNone {
		r.linkHover = false
		r.hideHoverPreview()
		return
	}
	if r.overPopup(r.ptrX, r.ptrY) || r.overAnnotPopup(r.ptrX, r.ptrY) || r.overSizeOverlay(r.ptrX, r.ptrY) {
		r.linkHover = false
		r.hideHoverPreview()
		return
	}
	if r.overHoverPreview(r.ptrX, r.ptrY) && r.hoverPreviewVisible() {
		r.linkHover = false
		return
	}
	link, ok := r.linkAt(r.ptrX, r.ptrY)
	r.linkHover = ok
	if !ok {
		r.hoverPreview.suppressed = false
		r.hideHoverPreview()
		return
	}
	r.syncHoverPreview(link)
}

func (r *nativeReader) followLink(link pdfapi.Link) {
	r.hideHoverPreview()
	if link.URL != "" {
		if r.opts.App != nil {
			r.opts.App.openInBrowser(link.URL)
		}
		return
	}
	r.jumpToLinkTarget(link.Page, link.X, link.Y)
}

func (r *nativeReader) jumpToLinkTarget(page int, x, y float32) {
	if r.layout == nil || page < 0 || page >= r.pages || page >= len(r.layout.Pages) {
		return
	}
	box := r.layout.Pages[page]
	dx, dy := r.layout.DisplayPoint(box, x, y)
	r.recordPosition()
	r.jumpTo(page)
	if r.layout.Scroll == nreader.ScrollHorizontal {
		r.scrollX += dx
	} else {
		r.scroll += dy
	}
	r.clampScroll()
	r.recordPosition()
}
