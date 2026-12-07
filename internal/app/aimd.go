//go:build mygo_v0_pending

package app

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/icons"
	"gotero/internal/mdhtml"
	"gotero/internal/platform"
)

var (
	aiMono    = platform.FontStack(runtime.GOOS, platform.FontMono)
	aiPageRef = regexp.MustCompile(`[\[【]\s*[pP]\.\s*([^\]】\s,，;；]+)(?:[^\]】]*)[\]】]`)
)

type aiMarkdown struct {
	key    string
	size   float32
	line   float32
	gap    float32
	caret  bool
	onPage func(label string)
	onCopy func(text string)
	pageOK func(label string) bool
	n      int
}

func parseAIMarkdown(src string) *html.Node {
	res := mdhtml.Parse([]byte(src), mdhtml.Options{})
	if res == nil || res.Root == nil {
		return nil
	}
	return aiFind(res.Root, "body")
}

func aiFind(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if f := aiFind(ch, tag); f != nil {
			return f
		}
	}
	return nil
}

func (m *aiMarkdown) render(c *ui.Context, body *html.Node) {
	if body == nil {
		return
	}
	ui.Column(c).FillWidth().Gap(m.gap).Children(func() {
		m.blocks(c, body, m.caret)
	})
}

func aiLastBlock(n *html.Node) *html.Node {
	var last *html.Node
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode || strings.TrimSpace(ch.Data) != "" {
			last = ch
		}
	}
	return last
}

func (m *aiMarkdown) blocks(c *ui.Context, n *html.Node, caret bool) {
	t := c.Theme()
	last := aiLastBlock(n)
	var loose []*html.Node
	flush := func(withCaret bool) {
		if len(loose) == 0 {
			return
		}
		parts := loose
		loose = nil
		m.para(c, parts, m.size, 0, t.Text, withCaret)
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		tail := caret && ch == last
		if ch.Type != html.ElementNode || aiInlineTag(ch.Data) {
			loose = append(loose, ch)
			if ch == last {
				flush(tail)
			}
			continue
		}
		flush(false)
		switch ch.Data {
		case "p":
			m.para(c, aiKids(ch), m.size, 0, t.Text, tail)
		case "h1", "h2", "h3":
			m.heading(c, ch, m.size+1.5, tail)
		case "h4", "h5", "h6":
			m.heading(c, ch, m.size+0.5, tail)
		case "ul", "ol":
			m.list(c, ch, tail)
		case "pre":
			m.code(c, ch)
		case "blockquote":
			m.quote(c, ch, tail)
		case "table":
			m.table(c, ch)
		case "hr":
			ui.Divider(c)
		default:
			m.blocks(c, ch, tail)
		}
	}
	flush(caret)
}

func aiInlineTag(tag string) bool {
	switch tag {
	case "strong", "b", "em", "i", "code", "a", "span", "del", "s", "br", "sup", "sub", "img":
		return true
	}
	return false
}

func aiKids(n *html.Node) []*html.Node {
	var out []*html.Node
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		out = append(out, ch)
	}
	return out
}

type aiInline struct {
	bold, italic, code, strike bool
	href                       string
}

func (m *aiMarkdown) heading(c *ui.Context, n *html.Node, size float32, caret bool) {
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(4, 0, 0, 0).Children(func() {
		m.para(c, aiKids(n), size, 600, t.Text, caret)
	})
}

func (m *aiMarkdown) para(c *ui.Context, nodes []*html.Node, size float32, weight int, color ui.Color, caret bool) {
	if len(nodes) == 0 && !caret {
		return
	}
	rt := ui.RichText(c).FontSize(size).LineHeight(m.line / m.size).TextColor(color).Selectable().FillWidth()
	if weight > 0 {
		rt.FontWeight(weight)
	}
	rt.Children(func() {
		for _, n := range nodes {
			m.inline(c, n, aiInline{})
		}
		if caret {
			ui.Text(c, "▍").TextColor(c.Theme().Accent).FontWeight(400)
		}
	})
}

func (m *aiMarkdown) inline(c *ui.Context, n *html.Node, st aiInline) {
	switch n.Type {
	case html.TextNode:
		m.text(c, n.Data, st)
		return
	case html.ElementNode:
	default:
		return
	}
	switch n.Data {
	case "strong", "b":
		st.bold = true
	case "em", "i":
		st.italic = true
	case "code":
		st.code = true
	case "del", "s":
		st.strike = true
	case "a":
		for _, a := range n.Attr {
			if a.Key == "href" {
				st.href = a.Val
			}
		}
	case "br":
		ui.Text(c, "\n")
		return
	case "img":
		return
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		m.inline(c, ch, st)
	}
}

func (m *aiMarkdown) text(c *ui.Context, s string, st aiInline) {
	if s == "" {
		return
	}
	if st.code {
		m.run(c, s, st)
		return
	}
	at := 0
	for _, loc := range aiPageRef.FindAllStringSubmatchIndex(s, -1) {
		if loc[0] > at {
			m.run(c, s[at:loc[0]], st)
		}
		m.pageChip(c, s[loc[2]:loc[3]])
		at = loc[1]
	}
	if at < len(s) {
		m.run(c, s[at:], st)
	}
}

func (m *aiMarkdown) run(c *ui.Context, s string, st aiInline) {
	t := c.Theme()
	if st.href != "" {
		e := ui.Link(c, s, st.href)
		if st.bold {
			e.FontWeight(600)
		}
		return
	}
	e := ui.Text(c, s)
	if st.bold {
		e.FontWeight(600)
	}
	if st.italic {
		e.Italic()
	}
	if st.strike {
		e.Strikethrough()
	}
	if st.code {
		e.Font(aiMono).FontSize(m.size*0.9).Background(t.SurfacePressed).Radius(4).Padding(1, 4)
	}
}

func (m *aiMarkdown) pageChip(c *ui.Context, label string) {
	t := c.Theme()
	if m.pageOK != nil && !m.pageOK(label) {
		ui.Text(c, "p."+label).TextColor(t.TextMuted)
		return
	}
	m.n++
	chip := ui.Text(c.Key(fmt.Sprintf("%s-pg-%d", m.key, m.n)), "p."+label).
		FontSize(11).FontWeight(500).FontFeatures("tnum").
		TextColor(t.Accent).Radius(4).Padding(1, 5).
		Tooltip(trf("跳到第 %s 页", label)).Cursor(ui.CursorPointer)
	bg := t.Accent.Alpha(0.10)
	hovered := chip.Hovered()
	if hovered {
		bg = t.Accent.Alpha(0.18)
	}
	chip.Background(bg)
	hoverFade(chip, hovered)
	if chip.Clicked() && m.onPage != nil {
		m.onPage(label)
	}
}

func (m *aiMarkdown) list(c *ui.Context, n *html.Node, caret bool) {
	t := c.Theme()
	ordered := n.Data == "ol"
	start := 1
	for _, a := range n.Attr {
		if a.Key == "start" {
			if v, err := strconv.Atoi(a.Val); err == nil {
				start = v
			}
		}
	}
	last := aiLastBlock(n)
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		i := start
		for li := n.FirstChild; li != nil; li = li.NextSibling {
			if li.Type != html.ElementNode || li.Data != "li" {
				continue
			}
			mark := "•"
			if ordered {
				mark = fmt.Sprintf("%d.", i)
			}
			i++
			item, tail := li, caret && li == last
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
				ui.Text(c, mark).FontSize(m.size).LineHeight(m.line / m.size).TextColor(t.TextMuted).FontFeatures("tnum").Width(m.size * 1.2).Shrink(0)
				ui.Column(c).Grow(1).Shrink(1).Gap(4).Children(func() {
					if aiHasBlock(item) {
						m.blocks(c, item, tail)
						return
					}
					m.para(c, aiKids(item), m.size, 0, t.Text, tail)
				})
			})
		}
	})
}

func aiHasBlock(n *html.Node) bool {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && !aiInlineTag(ch.Data) {
			return true
		}
	}
	return false
}

func aiText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return b.String()
}

func (m *aiMarkdown) code(c *ui.Context, n *html.Node) {
	t := c.Theme()
	lang := ""
	if code := aiFind(n, "code"); code != nil {
		for _, a := range code.Attr {
			if a.Key == "class" {
				lang = strings.TrimPrefix(a.Val, "language-")
			}
		}
	}
	src := strings.TrimRight(aiText(n), "\n")
	m.n++
	key := fmt.Sprintf("%s-code-%d", m.key, m.n)
	ui.Column(c).FillWidth().Background(marginColor(t)).Border(1, t.Border).Radius(8).Children(func() {
		ui.Row(c).FillWidth().Padding(4, 6, 4, 10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, lang).FontSize(11).TextColor(t.TextMuted).Grow(1)
			b := ui.ButtonBase(c.Key(key)).Padding(2, 5).Radius(4).Gap(4).AlignItems(ui.Center).Label(tr("复制代码"))
			hovered := b.Hovered()
			if hovered {
				b.Background(t.SurfaceHover)
			}
			hoverFade(b, hovered)
			b.Children(func() {
				ui.Icon(c, icons.Get("copy")).FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, tr("复制")).FontSize(11).TextColor(t.TextMuted)
			})
			if b.Clicked() && m.onCopy != nil {
				m.onCopy(src)
			}
		})
		ui.Scroll(c).FillWidth().ScrollbarAxes(true, false).Children(func() {
			ui.Text(c, src).Font(aiMono).FontSize(12).LineHeight(19.0/12).Padding(9, 12).Selectable()
		})
	})
}

func (m *aiMarkdown) quote(c *ui.Context, n *html.Node, caret bool) {
	t := c.Theme()
	label := ""
	if loc := aiPageRef.FindStringSubmatch(aiText(n)); loc != nil {
		label = loc[1]
	}
	ui.Column(c).FillWidth().Background(marginColor(t)).Radius(8).Padding(10, 14, 12, 14).Gap(5).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("quote")).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, tr("原文")).FontSize(11).TextColor(t.TextMuted).Grow(1)
			if label != "" {
				ui.RichText(c).FontSize(11).Children(func() { m.pageChip(c, label) })
			}
		})
		inner := *m
		inner.key = m.key + "-q"
		ui.Column(c).FillWidth().Gap(m.gap).Children(func() {
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				if ch.Type == html.ElementNode && ch.Data == "p" {
					nodes := aiStripRefs(aiKids(ch))
					tail := caret && ch == aiLastBlock(n)
					rt := ui.RichText(c).FontSize(m.size).LineHeight(m.line / m.size).Font(flowSerif).TextColor(t.Text).Selectable().FillWidth()
					rt.Children(func() {
						for _, x := range nodes {
							inner.inline(c, x, aiInline{})
						}
						if tail {
							ui.Text(c, "▍").TextColor(t.Accent)
						}
					})
					continue
				}
				if ch.Type == html.ElementNode {
					inner.blocks(c, ch, false)
				}
			}
		})
		m.n = inner.n
	})
}

func aiStripRefs(nodes []*html.Node) []*html.Node {
	out := make([]*html.Node, 0, len(nodes))
	for _, n := range nodes {
		if n.Type == html.TextNode && aiPageRef.MatchString(n.Data) {
			cp := *n
			cp.Data = strings.TrimSpace(aiPageRef.ReplaceAllString(n.Data, ""))
			out = append(out, &cp)
			continue
		}
		out = append(out, n)
	}
	return out
}

func (m *aiMarkdown) table(c *ui.Context, n *html.Node) {
	t := c.Theme()
	var rows [][]*html.Node
	var head []bool
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, th bool) {
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != html.ElementNode {
				continue
			}
			switch ch.Data {
			case "thead":
				walk(ch, true)
			case "tbody":
				walk(ch, false)
			case "tr":
				var cells []*html.Node
				for td := ch.FirstChild; td != nil; td = td.NextSibling {
					if td.Type == html.ElementNode && (td.Data == "td" || td.Data == "th") {
						cells = append(cells, td)
					}
				}
				rows = append(rows, cells)
				head = append(head, th)
			}
		}
	}
	walk(n, false)
	ui.Column(c).FillWidth().Border(1, t.Border).Radius(8).Children(func() {
		for i, cells := range rows {
			row := ui.Row(c).FillWidth().AlignItems(ui.Stretch)
			if i > 0 {
				row.BorderWidth(1, 0, 0, 0).BorderColor(t.Border)
			}
			if head[i] {
				row.Background(marginColor(t))
			}
			hd := head[i]
			row.Children(func() {
				for _, td := range cells {
					w := 0
					if hd {
						w = 600
					}
					cell := td
					ui.Column(c).Grow(1).Basis(0).Shrink(1).Padding(5, 8).Children(func() {
						m.para(c, aiKids(cell), m.size-1, w, t.Text, false)
					})
				}
			})
		}
	})
}
