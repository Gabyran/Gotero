package epub

import (
	"bytes"
	"encoding/xml"
	"strings"

	"golang.org/x/net/html"
)

type ncxDocument struct {
	NavMap struct {
		Points []ncxPoint `xml:"navPoint"`
	} `xml:"navMap"`
	PageList struct {
		Targets []ncxTarget `xml:"pageTarget"`
	} `xml:"pageList"`
}

type ncxPoint struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Points []ncxPoint `xml:"navPoint"`
}

type ncxTarget struct {
	Label struct {
		Text string `xml:"text"`
	} `xml:"navLabel"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
}

func (b *Book) TOC() []TOCItem {
	return cloneTOC(b.toc)
}

func (b *Book) PageList() []TOCItem {
	return cloneTOC(b.pageList)
}

func cloneTOC(items []TOCItem) []TOCItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]TOCItem, len(items))
	for i, item := range items {
		out[i] = TOCItem{Title: item.Title, Href: item.Href, Children: cloneTOC(item.Children)}
	}
	return out
}

func (b *Book) loadTOC() {
	navHref := b.findNavHref()
	ncxHref := b.findNCXHref()
	if navHref != "" {
		toc, pages := b.parseNav(navHref)
		b.toc = toc
		b.pageList = pages
	}
	if len(b.toc) == 0 && ncxHref != "" {
		toc, pages := b.parseNCX(ncxHref)
		b.toc = toc
		if len(b.pageList) == 0 {
			b.pageList = pages
		}
	}
}

func (b *Book) findNavHref() string {
	for _, item := range b.manifest {
		if hasProperty(item.Properties, "nav") {
			return item.Href
		}
	}
	return ""
}

func (b *Book) findNCXHref() string {
	if b.ncxID != "" {
		for _, item := range b.manifest {
			if item.ID == b.ncxID {
				return item.Href
			}
		}
	}
	for _, item := range b.manifest {
		if item.MediaType == "application/x-dtbncx+xml" {
			return item.Href
		}
	}
	return ""
}

func (b *Book) parseNav(href string) ([]TOCItem, []TOCItem) {
	data, err := b.ReadFile(href)
	if err != nil {
		return nil, nil
	}
	doc, err := html.Parse(bytes.NewReader(decodeMarkup(data)))
	if err != nil {
		return nil, nil
	}
	var toc, pages []TOCItem
	for _, nav := range findAllElements(doc, "nav") {
		kind := attrValue(nav, "epub:type")
		if kind == "" {
			kind = attrValue(nav, "role")
		}
		hasTOC := strings.Contains(kind, "toc") || strings.Contains(kind, "doc-toc")
		hasPages := strings.Contains(kind, "page-list")
		if !hasTOC && !hasPages {
			continue
		}
		list := findFirstElement(nav, "ol")
		if list == nil {
			continue
		}
		items := b.parseNavList(list, href)
		if hasTOC && len(toc) == 0 {
			toc = items
		}
		if hasPages && len(pages) == 0 {
			pages = items
		}
	}
	return toc, pages
}

func (b *Book) parseNavList(list *html.Node, base string) []TOCItem {
	var items []TOCItem
	for c := list.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "li" {
			continue
		}
		item := TOCItem{}
		var link *html.Node
		var sublist *html.Node
		for gc := c.FirstChild; gc != nil; gc = gc.NextSibling {
			if gc.Type != html.ElementNode {
				continue
			}
			switch gc.Data {
			case "a", "span":
				if link == nil {
					link = gc
				}
			case "ol":
				if sublist == nil {
					sublist = gc
				}
			}
		}
		if link == nil {
			link = findFirstElement(c, "a")
		}
		if link != nil {
			item.Title = nodeText(link)
			if href := attrValue(link, "href"); href != "" {
				item.Href = b.Resolve(base, href)
			}
		}
		if sublist == nil {
			sublist = findFirstElement(c, "ol")
		}
		if sublist != nil {
			item.Children = b.parseNavList(sublist, base)
		}
		if item.Title != "" || item.Href != "" || len(item.Children) > 0 {
			items = append(items, item)
		}
	}
	return items
}

func (b *Book) parseNCX(href string) ([]TOCItem, []TOCItem) {
	data, err := b.ReadFile(href)
	if err != nil {
		return nil, nil
	}
	data = decodeMarkup(data)
	var doc ncxDocument
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, nil
	}
	var pages []TOCItem
	for _, t := range doc.PageList.Targets {
		pages = append(pages, TOCItem{
			Title: strings.TrimSpace(t.Label.Text),
			Href:  b.Resolve(href, t.Content.Src),
		})
	}
	return b.ncxPoints(doc.NavMap.Points, href), pages
}

func (b *Book) ncxPoints(points []ncxPoint, base string) []TOCItem {
	var items []TOCItem
	for _, p := range points {
		items = append(items, TOCItem{
			Title:    strings.TrimSpace(p.Label.Text),
			Href:     b.Resolve(base, p.Content.Src),
			Children: b.ncxPoints(p.Points, base),
		})
	}
	return items
}
