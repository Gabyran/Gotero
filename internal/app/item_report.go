//go:build mygo_v0_pending

package app

import (
	"context"
	htmlstd "html"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"gotero/internal/platform"
	"gotero/model"
)

type reportItem struct {
	Type        string
	Title       string
	Creators    []model.Creator
	Fields      []model.Field
	Tags        []string
	Notes       []string
	Attachments []string
	Related     []string
}

func reportCSS() string {
	return `body { font: 13px ` + platform.FontStack(runtime.GOOS, platform.FontSans) + `; color: #222; margin: 24px; }
h2 { font-size: 18px; margin: 0 0 8px; }
h3 { font-size: 13px; color: #666; margin: 14px 0 4px; }
table { border-collapse: collapse; }
th { text-align: right; color: #666; font-weight: normal; padding: 2px 12px 2px 0; vertical-align: top; }
td { padding: 2px 0; }
ul.report { list-style: none; padding: 0; }
li.item { margin: 0 0 32px; }
ul.tags li, ul.attachments li, ul.related li { display: inline; margin-right: 12px; }
div.note { border-left: 3px solid #ddd; padding-left: 10px; }
`
}

func reportHTML(items []reportItem) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<title>Zotero 报告</title>\n<style>\n")
	b.WriteString(reportCSS())
	b.WriteString("</style>\n</head>\n<body>\n<ul class=\"report\">\n")
	for _, it := range items {
		b.WriteString("<li class=\"item\">\n<h2>")
		b.WriteString(htmlstd.EscapeString(it.Title))
		b.WriteString("</h2>\n<table>\n")
		reportRow(&b, fieldName("itemType"), typeName(it.Type))
		for _, c := range it.Creators {
			reportRow(&b, roleName(c.Role), c.Display())
		}
		for _, f := range it.Fields {
			if f.Name == "title" || strings.TrimSpace(f.Value) == "" {
				continue
			}
			reportRowHTML(&b, fieldName(f.Name), reportFieldValue(f.Name, f.Value))
		}
		b.WriteString("</table>\n")
		if len(it.Tags) > 0 {
			b.WriteString("<h3>标签：</h3>\n<ul class=\"tags\">\n")
			for _, tag := range it.Tags {
				b.WriteString("<li>" + htmlstd.EscapeString(tag) + "</li>\n")
			}
			b.WriteString("</ul>\n")
		}
		if len(it.Notes) > 0 {
			b.WriteString("<h3>笔记：</h3>\n")
			for _, note := range it.Notes {
				b.WriteString("<div class=\"note\">" + reportNoteHTML(note) + "</div>\n")
			}
		}
		if len(it.Attachments) > 0 {
			b.WriteString("<h3>附件：</h3>\n<ul class=\"attachments\">\n")
			for _, att := range it.Attachments {
				b.WriteString("<li>" + htmlstd.EscapeString(att) + "</li>\n")
			}
			b.WriteString("</ul>\n")
		}
		if len(it.Related) > 0 {
			b.WriteString("<h3>相关：</h3>\n<ul class=\"related\">\n")
			for _, rel := range it.Related {
				b.WriteString("<li>" + htmlstd.EscapeString(rel) + "</li>\n")
			}
			b.WriteString("</ul>\n")
		}
		b.WriteString("</li>\n")
	}
	b.WriteString("</ul>\n</body>\n</html>\n")
	return b.String()
}

func reportRow(b *strings.Builder, label, value string) {
	reportRowHTML(b, label, htmlstd.EscapeString(value))
}

func reportRowHTML(b *strings.Builder, label, value string) {
	b.WriteString("<tr><th>" + htmlstd.EscapeString(label) + "</th><td>" + value + "</td></tr>\n")
}

func reportFieldValue(name, value string) string {
	switch name {
	case "url":
		if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
			esc := htmlstd.EscapeString(value)
			return `<a href="` + esc + `">` + esc + `</a>`
		}
	case "DOI":
		clean := cleanDOI(value)
		if clean == "" {
			return htmlstd.EscapeString(value)
		}
		href := "https://doi.org/" + (&url.URL{Path: clean}).EscapedPath()
		return `<a href="` + htmlstd.EscapeString(href) + `">` + htmlstd.EscapeString(clean) + `</a>`
	case "date":
		return htmlstd.EscapeString(humanDate(value))
	}
	return htmlstd.EscapeString(value)
}

func reportNoteHTML(raw string) string {
	nodes, err := xhtml.ParseFragment(strings.NewReader(raw), &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return htmlstd.EscapeString(raw)
	}
	var b strings.Builder
	for _, n := range nodes {
		if reportScript(n) {
			continue
		}
		cleanReportNode(n)
		if err := xhtml.Render(&b, n); err != nil {
			continue
		}
	}
	return b.String()
}

func reportScript(n *xhtml.Node) bool {
	if n.Type != xhtml.ElementNode {
		return false
	}
	switch n.DataAtom {
	case atom.Script, atom.Iframe, atom.Object, atom.Embed, atom.Base, atom.Meta, atom.Link:
		return true
	}
	return false
}

func reportUnsafeURL(key, val string) bool {
	switch strings.ToLower(key) {
	case "href", "src", "action", "formaction", "xlink:href":
	default:
		return false
	}
	var b strings.Builder
	for _, r := range val {
		if r > ' ' {
			b.WriteRune(r)
		}
	}
	v := strings.ToLower(b.String())
	return strings.HasPrefix(v, "javascript:") || strings.HasPrefix(v, "vbscript:") || strings.HasPrefix(v, "data:text/html")
}

func cleanReportNode(n *xhtml.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if reportScript(c) {
			n.RemoveChild(c)
		} else {
			cleanReportNode(c)
		}
		c = next
	}
	if n.Type != xhtml.ElementNode {
		return
	}
	attrs := n.Attr[:0]
	for _, a := range n.Attr {
		if strings.HasPrefix(strings.ToLower(a.Key), "on") || reportUnsafeURL(a.Key, a.Val) {
			continue
		}
		attrs = append(attrs, a)
	}
	n.Attr = attrs
}

func (a *App) generateItemReport(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		a.setStatus("先选一条条目")
		return
	}
	a.setStatus("正在生成报告…")
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		items := make([]reportItem, 0, len(ids))
		for _, id := range ids {
			it, err := a.collectReportItem(ctx, id)
			if err != nil {
				a.logf("report: %v", err)
				a.setStatus("报告出错：" + err.Error())
				return
			}
			items = append(items, it)
		}
		f, err := os.CreateTemp("", "gotero-report-*.html")
		if err != nil {
			a.setStatus("报告出错：" + err.Error())
			return
		}
		path := f.Name()
		if _, err := f.WriteString(reportHTML(items)); err != nil {
			f.Close()
			a.setStatus("报告出错：" + err.Error())
			return
		}
		if err := f.Close(); err != nil {
			a.setStatus("报告出错：" + err.Error())
			return
		}
		a.setStatus("已生成报告：" + path)
		open := mygo.Shell.OpenPath
		if a.openPath != nil {
			open = a.openPath
		}
		if err := open(path); err != nil {
			a.setStatus(err.Error())
		}
	})
}

func (a *App) collectReportItem(ctx context.Context, id int64) (reportItem, error) {
	d, err := a.st.Detail(id)
	if err != nil {
		return reportItem{}, err
	}
	it := reportItem{Type: d.Type, Title: d.Title, Creators: d.Creators, Fields: d.Fields, Tags: d.Tags}
	for _, n := range d.Notes {
		note, err := a.st.Note(n.ID)
		if err != nil {
			continue
		}
		it.Notes = append(it.Notes, note.HTML)
	}
	for _, att := range d.Attachments {
		title := att.Title
		if title == "" {
			title = "附件"
		}
		it.Attachments = append(it.Attachments, title)
	}
	if rel, err := a.st.RelatedItems(id); err == nil {
		for _, rid := range rel {
			r, err := a.st.Detail(rid)
			if err != nil || r.Title == "" {
				continue
			}
			it.Related = append(it.Related, r.Title)
		}
	}
	return it, nil
}
