package note

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui/richtext"
)

const (
	TemplateScopeItem       = "item"
	TemplateScopeStandalone = "standalone"
	TemplateScopeBoth       = "both"

	TemplateFormatHTML     = "html"
	TemplateFormatMarkdown = "markdown"

	TemplateSourceBuiltin     = "builtin"
	TemplateSourceUser        = "user"
	TemplateSourceBetterNotes = "zotero-betternotes"

	PrefTemplates = "note.templates"
)

type Template struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Scope   string `json:"scope"`
	Format  string `json:"format"`
	Content string `json:"content"`
	Builtin bool   `json:"builtin,omitempty"`
	Source  string `json:"source,omitempty"`
}

type StoredTemplates struct {
	Templates []Template `json:"templates"`
	Hidden    []string   `json:"hidden,omitempty"`
}

type TemplateCreator struct {
	FirstName   string
	LastName    string
	Name        string
	CreatorType string
}

func (c TemplateCreator) DisplayName() string {
	if s := strings.TrimSpace(c.Name); s != "" {
		return s
	}
	first, last := strings.TrimSpace(c.FirstName), strings.TrimSpace(c.LastName)
	switch {
	case first != "" && last != "":
		return first + " " + last
	case last != "":
		return last
	default:
		return first
	}
}

type TemplateAnnotation struct {
	Type    string
	Text    string
	Comment string
	Page    string
	Color   string
}

type TemplateContext struct {
	Key         string
	ItemType    string
	Title       string
	Creators    []TemplateCreator
	Fields      map[string]string
	Tags        []string
	Collections []string
	CiteKey     string
	Annotations []TemplateAnnotation
	Now         time.Time
}

func (t Template) MatchesScope(forItem bool) bool {
	switch NormalizeTemplateScope(t.Scope) {
	case TemplateScopeItem:
		return forItem
	case TemplateScopeStandalone:
		return !forItem
	default:
		return true
	}
}

func NormalizeTemplateScope(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case TemplateScopeItem:
		return TemplateScopeItem
	case TemplateScopeStandalone:
		return TemplateScopeStandalone
	default:
		return TemplateScopeBoth
	}
}

func NormalizeTemplateFormat(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case TemplateFormatMarkdown, "md":
		return TemplateFormatMarkdown
	default:
		return TemplateFormatHTML
	}
}

func BuiltinTemplates() []Template {
	return []Template{
		{
			ID:      "builtin-paper-reading",
			Name:    "文献精读笔记",
			Scope:   TemplateScopeItem,
			Format:  TemplateFormatHTML,
			Builtin: true,
			Source:  TemplateSourceBuiltin,
			Content: `<h1>{{title}}</h1>
<table>
<thead><tr><th>字段</th><th>内容</th></tr></thead>
<tbody>
<tr><td><strong>作者</strong></td><td>{{authors}}</td></tr>
<tr><td><strong>年份 / 期刊</strong></td><td>{{year}} · {{publication}}</td></tr>
<tr><td><strong>DOI / 引用键</strong></td><td>{{doi}} {{citekey}}</td></tr>
<tr><td><strong>标签</strong></td><td>{{tags}}</td></tr>
</tbody>
</table>
<hr>
<h2>研究背景与问题</h2>
<p></p>
<h2>核心方法</h2>
<p></p>
<h2>主要结论</h2>
<p></p>
<h2>批注与思考</h2>
{{annotations}}`,
		},
		{
			ID:      "builtin-reading-log",
			Name:    "文献阅读日志",
			Scope:   TemplateScopeStandalone,
			Format:  TemplateFormatHTML,
			Builtin: true,
			Source:  TemplateSourceBuiltin,
			Content: `<h1>文献阅读日志（{{today}}）</h1>
<p><strong>今日阅读目标：</strong></p>
<table>
<thead><tr><th>文献</th><th>核心观点</th><th>后续跟进</th></tr></thead>
<tbody>
<tr><td></td><td></td><td></td></tr>
</tbody>
</table>
<hr>
<h2>待办事项</h2>
<ul>
<li><input type="checkbox"> 整理关键文献批注</li>
<li><input type="checkbox"> 补充相关对比文献</li>
</ul>`,
		},
		{
			ID:      "builtin-reading-card",
			Name:    "主题/读书卡片",
			Scope:   TemplateScopeBoth,
			Format:  TemplateFormatMarkdown,
			Builtin: true,
			Source:  TemplateSourceBuiltin,
			Content: `# {{title}}

- **日期**：{{today}}
- **作者**：{{authors}}
- **标签**：{{tags}}

---

## 核心观点

- 

## 摘录与思考

> 

## 关联问题

- [ ] `,
		},
	}
}

func LoadTemplates(raw string) ([]Template, []string) {
	builtins := BuiltinTemplates()
	builtinByID := make(map[string]Template, len(builtins))
	for _, b := range builtins {
		builtinByID[b.ID] = b
	}

	var stored StoredTemplates
	raw = strings.TrimSpace(raw)
	if raw != "" {
		if strings.HasPrefix(raw, "[") {
			_ = json.Unmarshal([]byte(raw), &stored.Templates)
		} else {
			_ = json.Unmarshal([]byte(raw), &stored)
		}
	}

	hiddenSet := make(map[string]bool, len(stored.Hidden))
	for _, id := range stored.Hidden {
		if id != "" {
			hiddenSet[id] = true
		}
	}

	seen := make(map[string]bool, len(stored.Templates)+len(builtins))
	out := make([]Template, 0, len(stored.Templates)+len(builtins))
	for _, t := range stored.Templates {
		if strings.TrimSpace(t.Name) == "" {
			continue
		}
		if t.ID == "" {
			t.ID = TemplateID(t.Name)
		}
		t.Scope = NormalizeTemplateScope(t.Scope)
		t.Format = NormalizeTemplateFormat(t.Format)
		if _, isBuiltin := builtinByID[t.ID]; isBuiltin {
			t.Builtin = true
		}
		if seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	for _, b := range builtins {
		if seen[b.ID] || hiddenSet[b.ID] {
			continue
		}
		out = append(out, b)
	}
	return out, stored.Hidden
}

func MarshalTemplates(list []Template, hidden []string) (string, error) {
	b, err := json.Marshal(StoredTemplates{Templates: list, Hidden: hidden})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func TemplateID(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return fmt.Sprintf("tpl-%d", time.Now().UnixNano())
	}
	return s
}

func ParseBetterNotesTemplate(name, content string) Template {
	trimmed := strings.TrimSpace(name)
	lower := strings.ToLower(trimmed)
	scope := TemplateScopeBoth
	switch {
	case strings.HasPrefix(lower, "[item]"):
		scope = TemplateScopeItem
	case strings.HasPrefix(lower, "[text]"):
		scope = TemplateScopeStandalone
	}
	format := TemplateFormatHTML
	if hasMarkdownDirective(content) {
		format = TemplateFormatMarkdown
	}
	return Template{
		ID:      "bn-" + TemplateID(trimmed),
		Name:    trimmed,
		Scope:   scope,
		Format:  format,
		Content: content,
		Source:  TemplateSourceBetterNotes,
	}
}

func ParseTemplateFile(filename, raw string) ([]Template, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if tpls, ok := parseBetterNotesYAML(raw); ok {
		return tpls, nil
	}
	base := filename
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	ext := ""
	if i := strings.LastIndexByte(base, '.'); i >= 0 {
		ext = strings.ToLower(base[i:])
		base = base[:i]
	}
	if strings.TrimSpace(base) == "" {
		base = "导入模板"
	}
	format := TemplateFormatHTML
	if ext == ".md" || ext == ".markdown" || hasMarkdownDirective(raw) {
		format = TemplateFormatMarkdown
	}
	tpl := ParseBetterNotesTemplate(base, raw)
	tpl.Format = format
	tpl.Source = TemplateSourceUser
	tpl.ID = "user-" + TemplateID(base)
	return []Template{tpl}, nil
}

func parseBetterNotesYAML(raw string) ([]Template, bool) {
	docs := strings.Split(raw, "\n---\n")
	var out []Template
	for _, doc := range docs {
		lines := strings.Split(doc, "\n")
		var name string
		var contentLines []string
		inContent := false
		indent := -1
		for _, line := range lines {
			if !inContent {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "name:") {
					v := strings.TrimSpace(strings.TrimPrefix(trimmed, "name:"))
					v = strings.Trim(v, `"'`)
					name = v
					continue
				}
				if strings.HasPrefix(trimmed, "content:") {
					rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "content:"))
					if rest == "|" || rest == "|-" || rest == "|+" || rest == ">" || rest == ">-" {
						inContent = true
						indent = -1
						continue
					}
					if rest != "" {
						contentLines = append(contentLines, strings.Trim(rest, `"'`))
					}
					continue
				}
				continue
			}

			if strings.TrimSpace(line) == "" {
				contentLines = append(contentLines, "")
				continue
			}
			lead := len(line) - len(strings.TrimLeft(line, " "))
			if indent < 0 {
				if lead == 0 {
					inContent = false
					continue
				}
				indent = lead
			}
			if lead < indent {
				inContent = false
				continue
			}
			contentLines = append(contentLines, line[indent:])
		}
		if name != "" && len(contentLines) > 0 {
			body := strings.TrimRight(strings.Join(contentLines, "\n"), "\n")
			out = append(out, ParseBetterNotesTemplate(name, body))
		}
	}
	return out, len(out) > 0
}

func hasMarkdownDirective(s string) bool {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "// @use-markdown" {
			return true
		}
	}
	return false
}

func MarkdownToNoteHTML(md string) string {
	protected, tokens, prefix := protectMarkdownMath(md)
	txt := applyMarkdownCallouts(richtext.ParseMarkdown(protected))
	out := (&Note{}).HTML(txt)
	if len(tokens) == 0 {
		return out
	}
	out = restoreMarkdownMath(out, tokens, prefix)
	if n := Parse(out); !n.ReadOnly {
		if norm := n.HTML(n.Text); norm != "" {
			return norm
		}
	}
	return out
}

func ParseCalloutMarker(text string) (kind, rest string, ok bool) {
	trimmed := strings.TrimLeft(text, " \t")
	if !strings.HasPrefix(trimmed, "[!") {
		return "", "", false
	}
	end := strings.IndexByte(trimmed[2:], ']')
	if end <= 0 {
		return "", "", false
	}
	rawKind := trimmed[2 : 2+end]
	kind = NormalizeCalloutKind(rawKind)
	if kind == "" {
		return "", "", false
	}
	after := trimmed[2+end+1:]
	after = strings.TrimLeft(after, " \t\n\r\u2028")
	return kind, after, true
}

func applyMarkdownCallouts(t richtext.Text) richtext.Text {
	var ps []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		ps = append(ps, p)
	}
	if len(ps) == 0 {
		return t
	}
	changed := false
	var out []richtext.Paragraph
	for i := 0; i < len(ps); {
		if !ps[i].Style.Quote || CalloutOf(ps[i].Style) != "" {
			out = append(out, ps[i])
			i++
			continue
		}
		j := i + 1
		for j < len(ps) && ps[j].Style.Quote {
			j++
		}
		var firstBuf strings.Builder
		for _, r := range ps[i].Runs {
			firstBuf.WriteString(r.Text)
		}
		kind, rest, ok := ParseCalloutMarker(firstBuf.String())
		if !ok {
			out = append(out, ps[i:j]...)
			i = j
			continue
		}
		changed = true
		for k := i; k < j; k++ {
			cp := ps[k]
			cp.Style = WithCallout(cp.Style, kind)
			if k == i {
				if rest == "" && k+1 < j {
					continue
				}
				cp.Runs = nil
				if rest != "" {
					cp.Runs = []richtext.Run{{Text: rest}}
				}
			}
			out = append(out, cp)
		}
		i = j
	}
	if !changed {
		return t
	}
	return richtext.TextOf(out...)
}

func protectMarkdownMath(md string) (string, []MathToken, string) {
	src := strings.ReplaceAll(md, "\r\n", "\n")
	prefix := "GOTEROMATHPH"
	for strings.Contains(src, prefix) {
		prefix += "X"
	}
	var out strings.Builder
	var tokens []MathToken
	var plain strings.Builder

	flushPlain := func() {
		if plain.Len() == 0 {
			return
		}
		seg := plain.String()
		plain.Reset()
		i := 0
		for i < len(seg) {
			if seg[i] == '`' {
				tickEnd := i
				for tickEnd < len(seg) && seg[tickEnd] == '`' {
					tickEnd++
				}
				ticks := seg[i:tickEnd]
				closeIdx := strings.Index(seg[tickEnd:], ticks)
				if closeIdx >= 0 {
					end := tickEnd + closeIdx + len(ticks)
					out.WriteString(seg[i:end])
					i = end
					continue
				}
				out.WriteString(ticks)
				i = tickEnd
				continue
			}
			nextTick := strings.IndexByte(seg[i:], '`')
			chunkEnd := len(seg)
			if nextTick >= 0 {
				chunkEnd = i + nextTick
			}
			for _, tok := range SplitMathTokens(seg[i:chunkEnd]) {
				if !tok.Math {
					out.WriteString(tok.Text)
					continue
				}
				idx := len(tokens)
				tokens = append(tokens, tok)
				fmt.Fprintf(&out, "%s%dEND", prefix, idx)
			}
			i = chunkEnd
		}
	}

	lines := strings.Split(src, "\n")
	inFence := false
	var fenceChar byte
	fenceLen := 0
	for li, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if !inFence {
			if len(line)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
				ch := trimmed[0]
				n := 0
				for n < len(trimmed) && trimmed[n] == ch {
					n++
				}
				if n >= 3 && (ch == '~' || !strings.Contains(trimmed[n:], "`")) {
					flushPlain()
					inFence, fenceChar, fenceLen = true, ch, n
					out.WriteString(line)
					if li < len(lines)-1 {
						out.WriteByte('\n')
					}
					continue
				}
			}
			plain.WriteString(line)
			if li < len(lines)-1 {
				plain.WriteByte('\n')
			}
			continue
		}
		out.WriteString(line)
		if li < len(lines)-1 {
			out.WriteByte('\n')
		}
		if len(line)-len(trimmed) <= 3 && len(trimmed) >= fenceLen && trimmed[0] == fenceChar {
			n := 0
			for n < len(trimmed) && trimmed[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
			}
		}
	}
	flushPlain()
	return out.String(), tokens, prefix
}

func restoreMarkdownMath(rawHTML string, tokens []MathToken, prefix string) string {
	out := rawHTML
	for idx, tok := range tokens {
		marker := fmt.Sprintf("%s%dEND", prefix, idx)
		repl := formatMathHTML(tok.Text, tok.Block)
		if tok.Block {
			out = strings.ReplaceAll(out, "<p>"+marker+"</p>", repl)
		}
		out = strings.ReplaceAll(out, marker, repl)
	}
	return out
}

var bnDirectiveLine = regexp.MustCompile(`(?m)^\s*//\s*@(use-markdown|use-refresh|beforeloop-begin|beforeloop-end|default-begin|default-end|afterloop-begin|afterloop-end|author|link|description|version)\b[^\n]*\n?`)

func RenderTemplate(tpl Template, ctx TemplateContext) (string, error) {
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}
	isMarkdown := NormalizeTemplateFormat(tpl.Format) == TemplateFormatMarkdown || hasMarkdownDirective(tpl.Content)
	body := strings.ReplaceAll(tpl.Content, "\r\n", "\n")
	body = bnDirectiveLine.ReplaceAllString(body, "")

	if strings.Contains(body, "${") {
		body = evalBetterNotesExpressions(body, ctx)
	}
	body = replaceMustacheVars(body, ctx, !isMarkdown)

	if isMarkdown {
		return MarkdownToNoteHTML(body), nil
	}
	wrapped := wrapNoteHTML(body)
	n := Parse(wrapped)
	if out := n.HTML(n.Text); out != "" {
		return out, nil
	}
	return wrapped, nil
}

func wrapNoteHTML(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "<div") && strings.Contains(trimmed[:min(len(trimmed), 120)], "data-schema-version") {
		return trimmed
	}
	if !strings.Contains(trimmed, "<") {
		var b strings.Builder
		b.WriteString(`<div data-schema-version="` + SchemaVersion + `">`)
		for _, line := range strings.Split(trimmed, "\n") {
			b.WriteString("<p>")
			escText(&b, line)
			b.WriteString("</p>\n")
		}
		b.WriteString("</div>")
		return b.String()
	}
	return `<div data-schema-version="` + SchemaVersion + `">` + trimmed + `</div>`
}

var mustacheRe = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

func replaceMustacheVars(s string, ctx TemplateContext, escapeHTML bool) string {
	vars := templateVars(ctx)
	return mustacheRe.ReplaceAllStringFunc(s, func(match string) string {
		sub := mustacheRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		key := strings.ToLower(strings.TrimSpace(sub[1]))
		if key == "annotations" {
			return renderAnnotationsVar(ctx.Annotations, escapeHTML)
		}
		val, ok := vars[key]
		if !ok {
			return match
		}
		if escapeHTML {
			return html.EscapeString(val)
		}
		return val
	})
}

func templateVars(ctx TemplateContext) map[string]string {
	field := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(ctx.Fields[k]); v != "" {
				return v
			}
			for fk, fv := range ctx.Fields {
				if strings.EqualFold(fk, k) && strings.TrimSpace(fv) != "" {
					return strings.TrimSpace(fv)
				}
			}
		}
		return ""
	}
	title := strings.TrimSpace(ctx.Title)
	if title == "" {
		title = field("title")
	}
	authors := make([]string, 0, len(ctx.Creators))
	for _, c := range ctx.Creators {
		if d := c.DisplayName(); d != "" {
			authors = append(authors, d)
		}
	}
	firstAuthor := ""
	if len(authors) > 0 {
		firstAuthor = authors[0]
	}
	dateStr := field("date")
	year := extractYear(dateStr)
	pub := field("publicationTitle", "bookTitle", "proceedingsTitle", "conferenceName", "websiteTitle", "publisher")

	return map[string]string{
		"title":       title,
		"authors":     strings.Join(authors, ", "),
		"creators":    strings.Join(authors, ", "),
		"firstauthor": firstAuthor,
		"year":        year,
		"date":        dateStr,
		"today":       ctx.Now.Format("2006-01-02"),
		"now":         ctx.Now.Format("2006-01-02 15:04"),
		"publication": pub,
		"journal":     pub,
		"doi":         field("DOI", "doi"),
		"url":         field("url", "URL"),
		"abstract":    field("abstractNote", "abstract"),
		"tags":        strings.Join(ctx.Tags, ", "),
		"citekey":     strings.TrimSpace(ctx.CiteKey),
		"itemtype":    strings.TrimSpace(ctx.ItemType),
		"collections": strings.Join(ctx.Collections, ", "),
		"volume":      field("volume"),
		"issue":       field("issue"),
		"pages":       field("pages"),
		"publisher":   field("publisher"),
		"extra":       field("extra"),
		"key":         strings.TrimSpace(ctx.Key),
	}
}

var yearRe = regexp.MustCompile(`\b(1[5-9]\d{2}|20\d{2}|21\d{2})\b`)

func extractYear(dateStr string) string {
	if m := yearRe.FindString(dateStr); m != "" {
		return m
	}
	return ""
}

func renderAnnotationsVar(annots []TemplateAnnotation, asHTML bool) string {
	if len(annots) == 0 {
		if asHTML {
			return "<p></p>"
		}
		return ""
	}
	var b strings.Builder
	for _, a := range annots {
		text := strings.TrimSpace(a.Text)
		comment := strings.TrimSpace(a.Comment)
		if text == "" && comment == "" {
			continue
		}
		if asHTML {
			b.WriteString("<blockquote><p>")
			if text != "" {
				b.WriteString(html.EscapeString(text))
			}
			if a.Page != "" {
				b.WriteString(" (p. " + html.EscapeString(a.Page) + ")")
			}
			b.WriteString("</p></blockquote>\n")
			if comment != "" {
				b.WriteString("<p>" + html.EscapeString(comment) + "</p>\n")
			}
		} else {
			if text != "" {
				b.WriteString("> " + text)
				if a.Page != "" {
					b.WriteString(" (p. " + a.Page + ")")
				}
				b.WriteString("\n\n")
			}
			if comment != "" {
				b.WriteString(comment + "\n\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func evalBetterNotesExpressions(body string, ctx TemplateContext) string {
	rt := newBetterNotesVM(ctx)
	timer := time.AfterFunc(250*time.Millisecond, func() {
		rt.Interrupt("template execution timeout")
	})
	defer timer.Stop()

	evalBlock := func(code string, isBlock bool) string {
		src := strings.TrimSpace(code)
		if src == "" {
			return ""
		}
		if isBlock {
			src = "(function(){\n" + src + "\n})()"
		} else {
			src = "(" + src + ")"
		}
		v, err := rt.RunString(src)
		if err != nil || v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return ""
		}
		return v.String()
	}

	var out strings.Builder
	i := 0
	for i < len(body) {
		if i+2 < len(body) && body[i] == '$' && body[i+1] == '{' && body[i+2] == '{' {
			end := strings.Index(body[i+3:], "}}$")
			if end >= 0 {
				code := body[i+3 : i+3+end]
				out.WriteString(evalBlock(code, true))
				i += 3 + end + 3
				continue
			}
		}
		if i+1 < len(body) && body[i] == '$' && body[i+1] == '{' {
			end := findBalancedBrace(body, i+2)
			if end >= 0 {
				code := body[i+2 : end]
				out.WriteString(evalBlock(code, false))
				i = end + 1
				continue
			}
		}
		out.WriteByte(body[i])
		i++
	}
	return out.String()
}

func findBalancedBrace(s string, start int) int {
	depth := 1
	var quote byte
	escaped := false
	for i := start; i < len(s); i++ {
		ch := s[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func newBetterNotesVM(ctx TemplateContext) *goja.Runtime {
	rt := goja.New()
	vars := templateVars(ctx)

	fieldsLower := make(map[string]string, len(ctx.Fields)+4)
	for k, v := range ctx.Fields {
		fieldsLower[strings.ToLower(k)] = v
	}
	if ctx.Title != "" && fieldsLower["title"] == "" {
		fieldsLower["title"] = ctx.Title
	}
	if vars["year"] != "" && fieldsLower["year"] == "" {
		fieldsLower["year"] = vars["year"]
	}
	if vars["firstauthor"] != "" && fieldsLower["firstcreator"] == "" {
		fieldsLower["firstcreator"] = vars["firstauthor"]
	}
	if ctx.CiteKey != "" && fieldsLower["citationkey"] == "" {
		fieldsLower["citationkey"] = ctx.CiteKey
	}

	creatorsArr := make([]map[string]any, 0, len(ctx.Creators))
	for _, c := range ctx.Creators {
		ct := c.CreatorType
		if ct == "" {
			ct = "author"
		}
		creatorsArr = append(creatorsArr, map[string]any{
			"firstName":   c.FirstName,
			"lastName":    c.LastName,
			"name":        c.DisplayName(),
			"creatorType": ct,
		})
	}
	tagsArr := make([]map[string]any, 0, len(ctx.Tags))
	for _, tag := range ctx.Tags {
		tagsArr = append(tagsArr, map[string]any{"tag": tag})
	}
	annotsArr := make([]map[string]any, 0, len(ctx.Annotations))
	for _, a := range ctx.Annotations {
		annotsArr = append(annotsArr, map[string]any{
			"annotationType":      a.Type,
			"annotationText":      a.Text,
			"annotationComment":   a.Comment,
			"annotationPageLabel": a.Page,
			"annotationColor":     a.Color,
		})
	}

	itemObj := rt.NewObject()
	_ = itemObj.Set("key", ctx.Key)
	_ = itemObj.Set("id", 0)
	_ = itemObj.Set("itemType", ctx.ItemType)
	_ = itemObj.Set("isRegularItem", func() bool { return ctx.ItemType != "" && ctx.ItemType != "note" && ctx.ItemType != "attachment" })
	_ = itemObj.Set("isNote", func() bool { return ctx.ItemType == "note" })
	_ = itemObj.Set("getDisplayTitle", func() string { return vars["title"] })
	_ = itemObj.Set("getField", func(name string, _ ...any) string {
		if v, ok := fieldsLower[strings.ToLower(strings.TrimSpace(name))]; ok {
			return v
		}
		return ""
	})
	_ = itemObj.Set("getCreators", func() []map[string]any { return creatorsArr })
	_ = itemObj.Set("getTags", func() []map[string]any { return tagsArr })
	_ = itemObj.Set("getAnnotations", func() []map[string]any { return annotsArr })
	_ = itemObj.Set("getAttachments", func() []any { return []any{} })
	_ = itemObj.Set("getNotes", func() []any { return []any{} })
	_ = itemObj.Set("getCollections", func() []string { return append([]string(nil), ctx.Collections...) })

	_ = rt.Set("topItem", itemObj)
	_ = rt.Set("item", itemObj)
	_ = rt.Set("items", []*goja.Object{itemObj})
	_ = rt.Set("sharedObj", rt.NewObject())
	targetNote := rt.NewObject()
	_ = targetNote.Set("getNote", func() string { return "" })
	_ = targetNote.Set("getField", func(string) string { return "" })
	_ = rt.Set("targetNoteItem", targetNote)

	zotero := rt.NewObject()
	dateUtil := rt.NewObject()
	_ = dateUtil.Set("strToDate", func(s string) map[string]any {
		return map[string]any{"year": extractYear(s)}
	})
	_ = zotero.Set("Date", dateUtil)
	_ = rt.Set("Zotero", zotero)

	return rt
}

func MergeImportedTemplates(existing, imported []Template) ([]Template, int) {
	out := append([]Template(nil), existing...)
	indexByID := make(map[string]int, len(out))
	indexByName := make(map[string]int, len(out))
	for i, t := range out {
		indexByID[t.ID] = i
		indexByName[strings.ToLower(strings.TrimSpace(t.Name))] = i
	}
	changed := 0

	sorted := append([]Template(nil), imported...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, imp := range sorted {
		if strings.TrimSpace(imp.Name) == "" {
			continue
		}
		if imp.ID == "" {
			imp.ID = TemplateID(imp.Name)
		}
		imp.Scope = NormalizeTemplateScope(imp.Scope)
		imp.Format = NormalizeTemplateFormat(imp.Format)
		if idx, ok := indexByID[imp.ID]; ok {
			if out[idx].Content != imp.Content || out[idx].Scope != imp.Scope || out[idx].Format != imp.Format {
				out[idx] = imp
				changed++
			}
			continue
		}
		if idx, ok := indexByName[strings.ToLower(strings.TrimSpace(imp.Name))]; ok {
			if out[idx].Content != imp.Content || out[idx].Scope != imp.Scope || out[idx].Format != imp.Format {
				imp.ID = out[idx].ID
				out[idx] = imp
				changed++
			}
			continue
		}
		indexByID[imp.ID] = len(out)
		indexByName[strings.ToLower(strings.TrimSpace(imp.Name))] = len(out)
		out = append(out, imp)
		changed++
	}
	return out, changed
}
