package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
)

const commentMarkdownMaxRunes = 600

func clipCommentMarkdown(src string, maxRunes int) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = strings.TrimSpace(src)
	if maxRunes <= 0 {
		return src
	}
	rs := []rune(src)
	if len(rs) <= maxRunes {
		return src
	}
	return strings.TrimRight(string(rs[:maxRunes]), " \t\n") + "…"
}

type commentMarkdown struct {
	size  float32
	color s.Color
}

func renderCommentMarkdown(src string, color s.Color) {
	clipped := clipCommentMarkdown(src, commentMarkdownMaxRunes)
	if clipped == "" {
		return
	}
	body := parseAIMarkdown(clipped)
	if body == nil || body.FirstChild == nil {
		ui.Text(clipped).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(color), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		return
	}
	m := commentMarkdown{size: 12, color: color}
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
		m.blocks(body)
	})
}

func (m *commentMarkdown) blocks(n *html.Node) {
	var loose []*html.Node
	flush := func() {
		if len(loose) == 0 {
			return
		}
		parts := loose
		loose = nil
		m.para(parts, m.size, 0, m.color)
	}
	first := true
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.TextNode && strings.TrimSpace(ch.Data) == "" && len(loose) == 0 {
			continue
		}
		if ch.Type != html.ElementNode || aiInlineTag(ch.Data) {
			loose = append(loose, ch)
			first = false
			continue
		}
		flush()
		isFirst := first
		first = false
		switch ch.Data {
		case "p":
			m.para(aiKids(ch), m.size, 0, m.color)
		case "h1":
			m.heading(ch, m.size+3.5, 700, isFirst)
		case "h2":
			m.heading(ch, m.size+2, 600, isFirst)
		case "h3":
			m.heading(ch, m.size+1, 600, isFirst)
		case "h4", "h5", "h6":
			m.heading(ch, m.size, 600, isFirst)
		case "ul", "ol":
			m.list(ch)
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
			m.blocks(ch)
		case "blockquote":
			m.quote(ch)
		case "hr":
			ui.Divider()
		default:
			m.blocks(ch)
		}
	}
	flush()
}

func (m *commentMarkdown) heading(n *html.Node, size float32, weight int, first bool) {
	topPad := float32(4)
	if first {
		topPad = 0
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(topPad, 0, 0, 0)).Children(func() {
		m.para(aiKids(n), size, weight, s.Palette.Text)
	})
}

func (m *commentMarkdown) para(nodes []*html.Node, size float32, weight int, color s.Color) {
	if len(nodes) == 0 {
		return
	}
	attrs := []s.Attr{
		s.FontSize(size), s.LineHeight(1.42), s.TextColor(color), s.Width(s.Fill),
	}
	if weight > 0 {
		attrs = append(attrs, s.FontWeight(s.Weight(weight)))
	}
	ui.RichText(func() {
		afterBR := false
		for _, n := range nodes {
			m.inline(n, aiInline{}, &afterBR)
		}
	}).Style(attrs...)
}

func (m *commentMarkdown) inline(n *html.Node, st aiInline, afterBR *bool) {
	switch n.Type {
	case html.TextNode:
		txt := n.Data
		if *afterBR && strings.HasPrefix(txt, "\n") {
			txt = txt[1:]
		}
		*afterBR = false
		if txt == "" {
			return
		}
		m.run(txt, st)
		return
	case html.ElementNode:
	default:
		return
	}
	switch n.Data {
	case "span":
		if aiIsMathInline(n) {
			m.mathInline(aiText(n))
			*afterBR = false
			return
		}
		if aiIsMathBlock(n) {
			m.mathInline(aiText(n))
			*afterBR = false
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
		*afterBR = true
		return
	case "input":
		if isTaskCheckbox(n) {
			if hasAttr(n, "checked") {
				ui.Text("☑ ")
			} else {
				ui.Text("☐ ")
			}
		}
		return
	case "img":
		return
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		m.inline(ch, st, afterBR)
	}
}

func (m *commentMarkdown) mathInline(latex string) {
	latex = strings.TrimSpace(latex)
	if latex == "" {
		return
	}
	display := aiMathDisplayLabel(latex)
	ui.Text(display).Style(
		s.Font(flowSerif), s.Italic(true), s.Background(marginStyle.Fill.Alpha(0.55)),
		s.Radius(3), s.Padding(0, spaceTight),
	)
}

func (m *commentMarkdown) mathBlock(latex string) {
	latex = strings.TrimSpace(latex)
	if latex == "" {
		return
	}
	display := aiMathDisplayLabel(latex)
	mb := prepareMathBox(latex, max(m.size*1.12, 13.5), true)
	padX := float32(spacePair)
	padY := float32(spaceGroup)
	h := max(mb.box.Height+padY*2, 30)
	ui.Box().Label(display).Style(
		s.Width(s.Fill), s.Height(h), s.Radius(6),
		s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Draw(func(p *ui.Painter, r ui.Rect) {
		fg := p.Theme().Text
		if !fg.IsSet() {
			fg = s.Hex("#1f2328")
		}
		paintMathBox(p, mb, r, padX, fg)
	})
}

func isTaskCheckbox(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "type" && a.Val == "checkbox" {
			return true
		}
	}
	return false
}

func hasAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func (m *commentMarkdown) run(txt string, st aiInline) {
	var attrs []s.Attr
	if st.href != "" {
		attrs = append(attrs, s.TextColor(s.Palette.Accent), s.Underline(true))
	}
	if st.bold {
		attrs = append(attrs, s.FontWeight(s.Bold))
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
			s.Background(s.Palette.SurfacePressed), s.Radius(3), s.Padding(0, spaceTight),
		)
	}
	e := ui.Text(txt)
	if len(attrs) > 0 {
		e.Style(attrs...)
	}
}

func (m *commentMarkdown) list(n *html.Node) {
	ordered := n.Data == "ol"
	start := 1
	for _, a := range n.Attr {
		if a.Key == "start" {
			if v, err := strconv.Atoi(a.Val); err == nil {
				start = v
			}
		}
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
			item := li
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Align(s.Start)).Children(func() {
				ui.Text(mark).Style(
					s.FontSize(m.size), s.LineHeight(1.42),
					s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"),
					s.NoShrink(true),
				)
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
					if aiHasBlock(item) {
						m.blocks(item)
						return
					}
					m.para(aiKids(item), m.size, 0, m.color)
				})
			})
		}
	})
}

func (m *commentMarkdown) code(n *html.Node) {
	src := strings.TrimRight(aiText(n), "\n")
	if src == "" {
		return
	}
	ui.Box().Style(
		s.Width(s.Fill), s.Padding(spaceTight, spaceGroup), s.Radius(5),
		s.Background(marginStyle.Margin),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(src).Style(s.Font(aiMono), s.FontSize(11), s.LineHeight(1.4), s.TextColor(s.Palette.Text))
	})
}

func (m *commentMarkdown) quote(n *html.Node) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Stretch)).Children(func() {
		ui.Box().Style(s.Width(2.5), s.Radius(1.25), s.Background(s.Palette.Border), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			inner := *m
			inner.color = s.Palette.TextMuted
			inner.blocks(n)
		})
	})
}
