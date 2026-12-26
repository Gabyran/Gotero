package app

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/icons"
	"gotero/internal/mdhtml"
	"gotero/internal/note"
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
	res := mdhtml.Parse([]byte(src), mdhtml.Options{Math: true})
	if res == nil || res.Root == nil {
		return nil
	}
	return aiFind(res.Root, "body")
}

func aiNodeClass(n *html.Node) string {
	if n == nil || n.Type != html.ElementNode {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == "class" {
			return a.Val
		}
	}
	return ""
}

func aiIsMathBlock(n *html.Node) bool {
	return n != nil && n.Type == html.ElementNode && aiNodeClass(n) == "math-block"
}

func aiIsMathInline(n *html.Node) bool {
	return n != nil && n.Type == html.ElementNode && aiNodeClass(n) == "math-inline"
}

func aiIsCodeMath(n *html.Node) bool {
	if n == nil || n.Type != html.ElementNode || n.Data != "pre" {
		return false
	}
	if code := aiFind(n, "code"); code != nil {
		return aiNodeClass(code) == "language-math"
	}
	return false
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

func (m *aiMarkdown) render(body *html.Node) {
	if body == nil {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(m.gap)).Children(func() {
		m.blocks(body, m.caret)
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

func (m *aiMarkdown) blocks(n *html.Node, caret bool) {
	last := aiLastBlock(n)
	var loose []*html.Node
	flush := func(withCaret bool) {
		if len(loose) == 0 {
			return
		}
		parts := loose
		loose = nil
		m.para(parts, m.size, 0, s.Palette.Text, withCaret)
	}
	first := true
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.TrimSpace(ch.Data) == "" && len(loose) == 0 {
			continue
		}
		tail := caret && ch == last
		if ch.Type != html.ElementNode || aiInlineTag(ch.Data) {
			loose = append(loose, ch)
			first = false
			if ch == last {
				flush(tail)
			}
			continue
		}
		flush(false)
		isFirst := first
		first = false
		switch ch.Data {
		case "p":
			m.para(aiKids(ch), m.size, 0, s.Palette.Text, tail)
		case "h1", "h2", "h3":
			m.heading(ch, m.size+1.5, tail, isFirst)
		case "h4", "h5", "h6":
			m.heading(ch, m.size+0.5, tail, isFirst)
		case "ul", "ol":
			m.list(ch, tail)
		case "pre":
			if aiIsCodeMath(ch) {
				m.mathBlock(aiText(ch))
				continue
			}
			m.code(ch)
		case "div":
			if aiIsMathBlock(ch) {
				m.mathBlock(aiText(ch))
				continue
			}
			m.blocks(ch, tail)
		case "blockquote":
			m.quote(ch, tail)
		case "table":
			m.table(ch)
		case "hr":
			ui.Divider()
		default:
			m.blocks(ch, tail)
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

func (m *aiMarkdown) heading(n *html.Node, size float32, caret bool, first bool) {
	topPad := float32(10)
	if first {
		topPad = 0
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(topPad, 0, 0, 0)).Children(func() {
		m.para(aiKids(n), size, 600, s.Palette.Text, caret)
	})
}

func (m *aiMarkdown) para(nodes []*html.Node, size float32, weight int, color s.Color, caret bool) {
	if len(nodes) == 0 && !caret {
		return
	}
	hasBlock := false
	for _, n := range nodes {
		if aiIsMathBlock(n) {
			hasBlock = true
			break
		}
	}
	if !hasBlock {
		m.richPara(nodes, size, weight, color, caret)
		return
	}
	var seg []*html.Node
	for i, n := range nodes {
		if aiIsMathBlock(n) {
			if len(seg) > 0 {
				m.richPara(seg, size, weight, color, false)
				seg = nil
			}
			m.mathBlock(aiText(n))
			if caret && i == len(nodes)-1 {
				m.richPara(nil, size, weight, color, true)
			}
			continue
		}
		seg = append(seg, n)
	}
	if len(seg) > 0 {
		m.richPara(seg, size, weight, color, caret)
	}
}

func (m *aiMarkdown) richPara(nodes []*html.Node, size float32, weight int, color s.Color, caret bool) {
	if len(nodes) == 0 && !caret {
		return
	}
	lh := float32(1.5)
	if m.size > 0 && m.line > 0 {
		lh = m.line / m.size
	}
	attrs := []s.Attr{
		s.FontSize(size), s.LineHeight(lh), s.TextColor(color), s.Width(s.Fill),
	}
	if weight > 0 {
		attrs = append(attrs, s.FontWeight(s.Weight(weight)))
	}
	ui.RichText(func() {
		for _, n := range nodes {
			m.inline(n, aiInline{})
		}
		if caret {
			ui.Text("▍").Style(s.TextColor(s.Palette.Accent), s.FontWeight(s.Regular))
		}
	}).Selectable().Style(attrs...)
}

func (m *aiMarkdown) inline(n *html.Node, st aiInline) {
	switch n.Type {
	case html.TextNode:
		m.text(n.Data, st)
		return
	case html.ElementNode:
	default:
		return
	}
	switch n.Data {
	case "span":
		if aiIsMathInline(n) {
			m.mathInline(aiText(n), m.size)
			return
		}
		if aiIsMathBlock(n) {
			m.mathInline(aiText(n), m.size)
			return
		}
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
		ui.Text("\n")
		return
	case "img":
		return
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		m.inline(ch, st)
	}
}

func aiMathDisplayLabel(latex string) string {
	display := note.RenderMathUnicode(latex)
	if strings.TrimSpace(display) == "" {
		return latex
	}
	return display
}

func (m *aiMarkdown) mathInline(latex string, size float32) {
	latex = strings.TrimSpace(latex)
	if latex == "" {
		return
	}
	display := aiMathDisplayLabel(latex)
	mathSize := max(size, 13.0)
	mb := prepareMathBox(latex, mathSize, false)
	padX := float32(spaceTight)
	padY := float32(spaceHair)
	w := max(mb.box.Width+padX*2, 16)
	h := max(mb.box.Height+padY*2, mathSize*1.2)
	shift := -(mb.box.Descent + padY)
	ui.Box().Label(display).Tooltip(latex).Style(
		s.Width(w), s.Height(h), s.Margin(0, spaceHair), s.Radius(4),
		s.BaselineShift(shift), s.Background(marginStyle.Fill.Alpha(0.55)),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		fg := p.Theme().Text
		if !fg.IsSet() {
			fg = s.Hex("#1f2328")
		}
		paintMathBox(p, mb, r, padX, fg)
	})
}

func (m *aiMarkdown) mathBlock(latex string) {
	latex = strings.TrimSpace(latex)
	if latex == "" {
		return
	}
	display := aiMathDisplayLabel(latex)
	mathSize := max(m.size*1.12, 15.0)
	mb := prepareMathBox(latex, mathSize, true)
	padX := float32(spaceInset)
	padY := float32(spacePair)
	h := max(mb.box.Height+padY*2, 38)
	m.n++
	onCopy := m.onCopy
	ui.ButtonBase().
		Key(fmt.Sprintf("%s-math-%d", m.key, m.n)).
		Label(display).
		Tooltip(tr("点击复制 LaTeX")).
		OnClick(func() {
			if onCopy != nil {
				onCopy(latex)
			}
		}).
		Style(
			s.Width(s.Fill), s.Height(h), s.Radius(8),
			s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)),
		).
		Draw(func(p *ui.Painter, r ui.Rect) {
			fg := p.Theme().Text
			if !fg.IsSet() {
				fg = s.Hex("#1f2328")
			}
			paintMathBox(p, mb, r, padX, fg)
		})
}

func (m *aiMarkdown) text(txt string, st aiInline) {
	if txt == "" {
		return
	}
	if st.code {
		m.run(txt, st)
		return
	}
	at := 0
	for _, loc := range aiPageRef.FindAllStringSubmatchIndex(txt, -1) {
		if loc[0] > at {
			m.run(txt[at:loc[0]], st)
		}
		m.pageChip(txt[loc[2]:loc[3]])
		at = loc[1]
	}
	if at < len(txt) {
		m.run(txt[at:], st)
	}
}

func (m *aiMarkdown) run(txt string, st aiInline) {
	if st.href != "" {
		e := ui.Link(txt, st.href)
		if st.bold {
			e.Style(s.FontWeight(s.Semibold))
		}
		return
	}
	var attrs []s.Attr
	if st.bold {
		attrs = append(attrs, s.FontWeight(s.Semibold))
	}
	if st.italic {
		attrs = append(attrs, s.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, s.Strikethrough(true))
	}
	if st.code {
		attrs = append(attrs,
			s.Font(aiMono), s.FontSize(m.size*0.9),
			s.Background(s.Palette.SurfacePressed), s.Radius(4), s.Padding(spaceHair, spaceTight),
		)
	}
	e := ui.Text(txt)
	if len(attrs) > 0 {
		e.Style(attrs...)
	}
}

var aiPageChipLook = s.Of(
	s.FontSize(11), s.FontWeight(s.Medium), s.FontFeatures("tnum"),
	s.TextColor(s.Palette.Accent), s.Radius(4), s.Padding(spaceHair, spaceTight),
	s.Cursor(s.CursorPointer),
	s.Background(s.Palette.Accent.Alpha(0.10)),
	hoverFade(s.Background(s.Palette.Accent.Alpha(0.18))),
)

func (m *aiMarkdown) pageChip(label string) {
	if m.pageOK != nil && !m.pageOK(label) {
		ui.Text("p." + label).Style(s.TextColor(s.Palette.TextMuted))
		return
	}
	m.n++
	onPage := m.onPage
	ui.Text("p." + label).
		Key(fmt.Sprintf("%s-pg-%d", m.key, m.n)).
		Tooltip(trf("跳到第 %s 页", label)).
		OnClick(func() {
			if onPage != nil {
				onPage(label)
			}
		}).
		Style(aiPageChipLook)
}

func (m *aiMarkdown) list(n *html.Node, caret bool) {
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
	lh := float32(1.5)
	if m.size > 0 && m.line > 0 {
		lh = m.line / m.size
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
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
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
				ui.Text(mark).Style(
					s.FontSize(m.size), s.LineHeight(lh),
					s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"),
					s.Width(m.size*1.2), s.NoShrink(true),
				)
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(spaceTight)).Children(func() {
					if aiHasBlock(item) {
						m.blocks(item, tail)
						return
					}
					m.para(aiKids(item), m.size, 0, s.Palette.Text, tail)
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

func (m *aiMarkdown) code(n *html.Node) {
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
	onCopy := m.onCopy
	ui.Column().Style(
		s.Width(s.Fill), s.Background(marginStyle.Margin),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(spaceTight, spaceGroup, spaceTight, spacePair), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text(lang).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.ButtonBase().Key(key).Label(tr("复制代码")).Tooltip(tr("复制代码")).OnClick(func() {
				if onCopy != nil {
					onCopy(src)
				}
			}).Style(
				s.Padding(spaceHair, spaceTight), s.Radius(4), s.Gap(spaceTight), s.Align(s.Center),
				hoverFade(s.Background(s.Palette.SurfaceHover)),
			).Children(func() {
				ui.Icon(icons.Get("copy")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(tr("复制")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Direction(s.Horizontal), s.Overflow(s.ScrollX)).Children(func() {
			ui.Text(src).Selectable().Style(s.Font(aiMono), s.FontSize(12), s.LineHeight(19.0/12), s.Padding(spaceGroup, spacePair))
		})
	})
}

func (m *aiMarkdown) quote(n *html.Node, caret bool) {
	label := ""
	if loc := aiPageRef.FindStringSubmatch(aiText(n)); loc != nil {
		label = loc[1]
	}
	lh := float32(1.5)
	if m.size > 0 && m.line > 0 {
		lh = m.line / m.size
	}
	ui.Column().Style(
		s.Width(s.Fill), s.Background(marginStyle.Margin),
		s.Radius(8), s.Padding(spacePair, spaceInset, spacePair, spaceInset), s.Gap(spaceTight),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("quote")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("原文")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			if label != "" {
				ui.RichText(func() { m.pageChip(label) }).Style(s.FontSize(11))
			}
		})
		inner := *m
		inner.key = m.key + "-q"
		ui.Column().Style(s.Width(s.Fill), s.Gap(m.gap)).Children(func() {
			for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
				if ch.Type == html.ElementNode && ch.Data == "p" {
					nodes := aiStripRefs(aiKids(ch))
					tail := caret && ch == aiLastBlock(n)
					ui.RichText(func() {
						for _, x := range nodes {
							inner.inline(x, aiInline{})
						}
						if tail {
							ui.Text("▍").Style(s.TextColor(s.Palette.Accent))
						}
					}).Selectable().Style(
						s.FontSize(m.size), s.LineHeight(lh),
						s.Font(flowSerif), s.TextColor(s.Palette.Text), s.Width(s.Fill),
					)
					continue
				}
				if ch.Type == html.ElementNode {
					inner.blocks(ch, false)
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

func (m *aiMarkdown) table(n *html.Node) {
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
	ui.Column().Style(
		s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8),
	).Children(func() {
		for i, cells := range rows {
			var rowAttrs []s.Attr
			rowAttrs = append(rowAttrs, s.Width(s.Fill), s.Align(s.Stretch))
			if i > 0 {
				rowAttrs = append(rowAttrs, s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border))
			}
			if head[i] {
				rowAttrs = append(rowAttrs, s.Background(marginStyle.Margin))
			}
			hd := head[i]
			ui.Row().Style(rowAttrs...).Children(func() {
				for _, td := range cells {
					w := 0
					if hd {
						w = 600
					}
					cell := td
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Shrink(1), s.Padding(spaceTight, spaceGroup)).Children(func() {
						m.para(aiKids(cell), m.size-1, w, s.Palette.Text, false)
					})
				}
			})
		}
	})
}
