package note

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const calloutIDPrefix = "callout:"

var CalloutKinds = []string{"note", "tip", "important", "warning", "caution"}

func NormalizeCalloutKind(k string) string {
	switch strings.ToLower(strings.TrimSpace(k)) {
	case "note", "info":
		return "note"
	case "tip", "hint", "success":
		return "tip"
	case "important", "abstract", "summary":
		return "important"
	case "warning", "warn":
		return "warning"
	case "caution", "danger", "error", "bug":
		return "caution"
	}
	return ""
}

func CalloutOf(st richtext.ParagraphStyle) string {
	if !st.Quote {
		return ""
	}
	rest, ok := strings.CutPrefix(st.ID, calloutIDPrefix)
	if !ok {
		return ""
	}
	return NormalizeCalloutKind(rest)
}

func WithCallout(st richtext.ParagraphStyle, kind string) richtext.ParagraphStyle {
	norm := NormalizeCalloutKind(kind)
	if norm == "" {
		if strings.HasPrefix(st.ID, calloutIDPrefix) {
			st.ID = ""
		}
		return st
	}
	st.Quote = true
	if st.QuoteDepth <= 0 {
		st.QuoteDepth = 1
	}
	st.CodeBlock = false
	st.CodeInfo = ""
	st.Row = richtext.NoRow
	st.ID = calloutIDPrefix + norm
	return st
}

func NewHRAtom() *Atom {
	return &Atom{Kind: AtomHR, Label: "分隔线", HTML: "<hr>", Width: 360, Height: 12}
}

func NewHRAttachment() *richtext.Attachment {
	a := NewHRAtom()
	return &richtext.Attachment{Name: a.Label, Width: a.Width, Height: a.Height, Data: a}
}

func HRStyle(base richtext.ParagraphStyle) richtext.ParagraphStyle {
	return richtext.ParagraphStyle{ID: hrID, Quote: base.Quote, QuoteDepth: base.QuoteDepth}
}

func ParseCSSColor(css string) (s.Color, bool) {
	return parseCSSColor(css)
}

func codeLanguageOf(n *xhtml.Node) string {
	if n == nil || n.Type != xhtml.ElementNode || n.DataAtom != atom.Code {
		return ""
	}
	cls, ok := attrOf(n, "class")
	if !ok {
		return ""
	}
	for _, field := range strings.Fields(cls) {
		if lang, ok := strings.CutPrefix(field, "language-"); ok {
			lang = sanitizeCodeLang(lang)
			if lang != "" {
				return lang
			}
		}
		if lang, ok := strings.CutPrefix(field, "lang-"); ok {
			lang = sanitizeCodeLang(lang)
			if lang != "" {
				return lang
			}
		}
	}
	return ""
}

func sanitizeCodeLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	var b strings.Builder
	for i := 0; i < len(lang); i++ {
		c := lang[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '+' || c == '#' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

func PlainText(t richtext.Text) string {
	var b strings.Builder
	for pi, p := range t.Paragraphs() {
		if pi > 0 {
			b.WriteByte('\n')
		}
		for _, r := range p.Runs {
			if a, ok := AtomOf(r.Attributes.Attachment); ok {
				switch a.Kind {
				case AtomMath:
					if a.Label != "" {
						b.WriteString(a.Label)
					} else {
						b.WriteString(a.Latex)
					}
				case AtomCitation:
					b.WriteString(a.Label)
				case AtomHR:
					b.WriteString("---")
				case AtomImage:
					if a.Label != "" {
						b.WriteString("[" + a.Label + "]")
					}
				}
				continue
			}
			for _, ch := range r.Text {
				switch ch {
				case richtext.CellSeparator:
					b.WriteByte('\t')
				case richtext.CellLineBreak:
					b.WriteByte('\n')
				case richtext.ObjectReplacement:
				default:
					b.WriteRune(ch)
				}
			}
		}
	}
	return b.String()
}

func ToMarkdown(t richtext.Text) string {
	var ps []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		ps = append(ps, p)
	}
	if len(ps) == 0 {
		return ""
	}
	var blocks []string
	for i := 0; i < len(ps); {
		st := ps[i].Style
		switch {
		case st.CodeBlock:
			j := i + 1
			for j < len(ps) && ps[j].Style.CodeBlock && ps[j].Style.CodeInfo == st.CodeInfo && ps[j].Style.List == richtext.NoList {
				j++
			}
			var b strings.Builder
			b.WriteString("```")
			b.WriteString(sanitizeCodeLang(st.CodeInfo))
			b.WriteByte('\n')
			for k := i; k < j; k++ {
				if k > i {
					b.WriteByte('\n')
				}
				for _, r := range ps[k].Runs {
					b.WriteString(r.Text)
				}
			}
			b.WriteString("\n```")
			blocks = append(blocks, b.String())
			i = j
		case st.Row != richtext.NoRow:
			j := i + 1
			for j < len(ps) && sameTableBlock(st, ps[j].Style) {
				j++
			}
			blocks = append(blocks, markdownTable(ps[i:j]))
			i = j
		case st.Quote:
			coKind := CalloutOf(st)
			j := i + 1
			for j < len(ps) && ps[j].Style.Quote && CalloutOf(ps[j].Style) == coKind {
				j++
			}
			var lines []string
			if coKind != "" {
				lines = append(lines, "> [!"+strings.ToUpper(coKind)+"]")
			}
			for k := i; k < j; k++ {
				depth := max(ps[k].Style.QuoteDepth, 1)
				prefix := strings.Repeat("> ", depth)
				lines = append(lines, prefix+markdownRuns(ps[k].Runs))
			}
			blocks = append(blocks, strings.Join(lines, "\n"))
			i = j
		case st.List != richtext.NoList:
			j := i + 1
			for j < len(ps) && ps[j].Style.List != richtext.NoList {
				j++
			}
			var lines []string
			nums := map[int]int{}
			for k := i; k < j; k++ {
				lst := ps[k].Style
				indent := strings.Repeat("  ", max(lst.Indent, 0))
				var marker string
				switch lst.List {
				case richtext.Numbers:
					nums[lst.Indent]++
					marker = fmt.Sprintf("%d. ", nums[lst.Indent])
				case richtext.Tasks:
					if lst.Checked {
						marker = "- [x] "
					} else {
						marker = "- [ ] "
					}
				default:
					marker = "- "
				}
				lines = append(lines, indent+marker+markdownRuns(ps[k].Runs))
			}
			blocks = append(blocks, strings.Join(lines, "\n"))
			i = j
		case isHRParagraph(ps[i]):
			blocks = append(blocks, "---")
			i++
		case isBlockMathParagraph(ps[i]):
			a, _ := AtomOf(ps[i].Runs[0].Attributes.Attachment)
			blocks = append(blocks, "$$\n"+strings.TrimSpace(a.Latex)+"\n$$")
			i++
		default:
			j := i + 1
			for j < len(ps) && ps[j].Style.ID == brID && same(ps[j].Style, st) {
				j++
			}
			var lines []string
			for k := i; k < j; k++ {
				lines = append(lines, markdownRuns(ps[k].Runs))
			}
			body := strings.Join(lines, "  \n")
			if st.Heading > 0 {
				body = strings.Repeat("#", min(st.Heading, 6)) + " " + body
			}
			blocks = append(blocks, body)
			i = j
		}
	}
	return strings.TrimRight(strings.Join(blocks, "\n\n"), "\n") + "\n"
}

func markdownTable(rows []richtext.Paragraph) string {
	if len(rows) == 0 {
		return ""
	}
	cols := rows[0].Style.Columns
	ncols := len(cols)
	for _, r := range rows {
		if n := len(splitRunsByRune(r.Runs, richtext.CellSeparator)); n > ncols {
			ncols = n
		}
	}
	if ncols == 0 {
		ncols = 1
	}
	formatRow := func(p richtext.Paragraph) string {
		cells := splitRunsByRune(p.Runs, richtext.CellSeparator)
		parts := make([]string, ncols)
		for ci := 0; ci < ncols; ci++ {
			if ci < len(cells) {
				lines := splitRunsByRune(cells[ci], richtext.CellLineBreak)
				lparts := make([]string, len(lines))
				for li, line := range lines {
					lparts[li] = strings.ReplaceAll(markdownRuns(line), "|", `\|`)
				}
				parts[ci] = strings.Join(lparts, "<br>")
			}
		}
		return "| " + strings.Join(parts, " | ") + " |"
	}
	sep := make([]string, ncols)
	for ci := 0; ci < ncols; ci++ {
		if ci < len(cols) {
			switch cols[ci] {
			case 'c':
				sep[ci] = ":---:"
			case 'r':
				sep[ci] = "---:"
			default:
				sep[ci] = "---"
			}
		} else {
			sep[ci] = "---"
		}
	}
	var out []string
	out = append(out, formatRow(rows[0]))
	out = append(out, "| "+strings.Join(sep, " | ")+" |")
	for _, r := range rows[1:] {
		out = append(out, formatRow(r))
	}
	return strings.Join(out, "\n")
}

func markdownRuns(runs []richtext.Run) string {
	var b strings.Builder
	for _, r := range runs {
		if a, ok := AtomOf(r.Attributes.Attachment); ok {
			switch a.Kind {
			case AtomMath:
				if a.Block {
					b.WriteString("$$" + strings.TrimSpace(a.Latex) + "$$")
				} else {
					b.WriteString("$" + strings.TrimSpace(a.Latex) + "$")
				}
			case AtomCitation:
				b.WriteString(a.Label)
			case AtomImage:
				if a.Key != "" {
					b.WriteString("![" + a.Label + "](attachment:" + a.Key + ")")
				} else {
					b.WriteString("![" + a.Label + "]()")
				}
			case AtomHR:
				b.WriteString("---")
			}
			continue
		}
		if at := r.Attributes.Attachment; at != nil {
			b.WriteString("![" + at.Name + "](" + at.URL + ")")
			continue
		}
		txt := r.Text
		if txt == "" {
			continue
		}
		if r.Attributes.Code {
			txt = "`" + txt + "`"
		} else {
			if r.Attributes.Bold() {
				txt = "**" + txt + "**"
			}
			if r.Attributes.Italic {
				txt = "*" + txt + "*"
			}
			if r.Attributes.Strikethrough {
				txt = "~~" + txt + "~~"
			}
			if r.Attributes.Underline {
				txt = "<u>" + txt + "</u>"
			}
			switch r.Attributes.Tag {
			case TagSup:
				txt = "<sup>" + txt + "</sup>"
			case TagSub:
				txt = "<sub>" + txt + "</sub>"
			}
		}
		if r.Attributes.Link != "" {
			txt = "[" + txt + "](" + r.Attributes.Link + ")"
		}
		b.WriteString(txt)
	}
	return b.String()
}
