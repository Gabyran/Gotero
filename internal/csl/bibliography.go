package csl

import (
	"sort"
	"strconv"
	"strings"
)

type bibParams struct {
	MaxOffset          int        `json:"maxoffset"`
	EntrySpacing       int        `json:"entryspacing"`
	LineSpacing        int        `json:"linespacing"`
	SecondFieldAlign   any        `json:"second-field-align"`
	EntryIDs           [][]string `json:"entry_ids,omitempty"`
	BibliographyErrors []any      `json:"bibliography_errors"`
	Done               bool       `json:"done"`
	HangingIndent      bool       `json:"hangingindent,omitempty"`
	BibStart           string     `json:"bibstart"`
	BibEnd             string     `json:"bibend"`
}

type bibResult struct {
	params  *bibParams
	entries []string
}

func (e *engine) bibliographyNode() *node {
	return e.style.bibliography
}

func (e *engine) makeBibliography() *bibResult {
	return e.makeBibliographyWith(nil)
}

func (e *engine) makeBibliographyWith(cited map[string]bool) *bibResult {
	bib := e.bibliographyNode()
	if bib == nil {
		return nil
	}
	layout := bib.kid("layout")
	if layout == nil {
		return nil
	}
	items := e.renderItems()
	if s := bib.kid("sort"); s != nil {
		items = e.sortItems(items, "bibliography", s)
	}
	f := e.outFormat()
	params := &bibParams{
		EntrySpacing:       intAttr(bib, "entry-spacing", 1),
		LineSpacing:        intAttr(bib, "line-spacing", 1),
		BibliographyErrors: []any{},
		BibStart:           bibStart(f),
		BibEnd:             bibEnd(f),
	}
	if v := bib.attr("second-field-align"); v != "" {
		params.SecondFieldAlign = v
	} else {
		params.SecondFieldAlign = false
	}
	if bib.attr("hanging-indent") == "true" {
		params.HangingIndent = true
	}
	var entries []string
	var ids [][]string
	maxOffset := 0
	substitute, hasSubstitute := bib.attrs["subsequent-author-substitute"]
	var subState *bibSubState
	if hasSubstitute {
		subState = &bibSubState{
			substitute: substitute,
			rule:       e.subsequentAuthorRule(),
		}
	}
	for idx, it := range items {
		c := e.newCtx(it, "bibliography")
		c.citationNumber = e.citationNumbers[it.id]
		c.yearSuffix = e.yearSuffixFor(it.id)
		c.bibSub = subState
		var r *rt
		if bib.attr("second-field-align") != "" {
			r = c.renderLayoutSecondField(layout)
		} else {
			r = c.renderLayout(layout)
		}
		if r == nil {
			r = &rt{text: ""}
		}
		if subState != nil && !c.bibSubDone {
			subState.prevRendered = ""
			subState.prevShown = nil
		}
		typographicTree(r, e.loc)
		r = e.attachBibLink(r, it.id, cited[it.id])
		text := r.render(f)
		if strings.TrimSpace(text) == "" {
			if e.usesCitationNumber() {
				text = itoa(len(entries)+1) + ". [CSL STYLE ERROR: reference with no printed form.]"
			} else {
				params.BibliographyErrors = append(params.BibliographyErrors, map[string]any{
					"index":      idx,
					"itemID":     it.id,
					"error_code": 1,
				})
				ids = append(ids, []string{it.id})
				continue
			}
		}
		entries = append(entries, bibliographyEntry(f, text))
		ids = append(ids, []string{it.id})
		if v := bib.attr("second-field-align"); v != "" {
			if n := leftMarginWidth(r); n > maxOffset {
				maxOffset = n
			}
		}
	}
	params.MaxOffset = maxOffset
	params.EntryIDs = ids
	return &bibResult{params: params, entries: entries}
}

func (c *ctx) renderLayoutSecondField(layout *node) *rt {
	parts := c.renderKids(layout)
	var first *rt
	var rest []*rt
	for _, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if first == nil {
			first = p
			continue
		}
		rest = append(rest, p)
	}
	if first == nil {
		return nil
	}
	left := &rt{kids: []*rt{first}, display: "left-margin"}
	right := joinRT(rest, layout.attr("delimiter"))
	if right == nil {
		right = &rt{text: ""}
	}
	if suf := layout.attr("suffix"); suf != "" {
		if r := parseRichText(unescapeAffix(adjustSuffix(right.plain(), suf))); r != nil {
			right = concat(right, r)
		}
	}
	trailingSpace := trimTrailingSpace(right)
	right = &rt{kids: []*rt{right}, display: "right-inline"}
	entry := concat(left, right)
	if trailingSpace {
		entry = concat(entry, txt(" "))
	}
	return c.finishAffix(layout, entry, layout.attr("prefix"), "")
}

func intAttr(n *node, name string, def int) int {
	v := n.attr(name)
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return i
}

func bibStart(f *outFormat) string {
	switch f.name {
	case "html":
		return "<div class=\"csl-bib-body\">\n"
	case "rtf":
		return "{\\rtf "
	}
	return ""
}

func bibEnd(f *outFormat) string {
	switch f.name {
	case "html":
		return "</div>"
	case "rtf":
		return "}"
	}
	return ""
}

func bibliographyEntry(f *outFormat, text string) string {
	switch f.name {
	case "html":
		return "  <div class=\"csl-entry\">" + text + "</div>\n"
	case "rtf":
		return text
	}
	return text + "\n"
}

func leftMarginWidth(r *rt) int {
	if r == nil {
		return 0
	}
	for _, k := range r.kids {
		if k.display == "left-margin" {
			return len([]rune(k.plain()))
		}
	}
	if r.display == "left-margin" {
		return len([]rune(r.plain()))
	}
	return 0
}

func (e *engine) renderItems() []*item {
	var out []*item
	if len(e.renderIDs) == 0 {
		for _, id := range e.order {
			if it, ok := e.items[id]; ok {
				out = append(out, it)
			}
		}
		return out
	}
	for _, id := range e.renderIDs {
		if it, ok := e.items[id]; ok {
			out = append(out, it)
		}
	}
	return out
}

func (e *engine) newCtx(it *item, area string) *ctx {
	return &ctx{
		e:         e,
		it:        it,
		loc:       e.loc,
		area:      area,
		areaNode:  e.style.area(area),
		usedNames: map[string]bool{},
		usedVars:  map[string]bool{},
		position:  posFirst,
	}
}

var _ = sort.SliceStable

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func fmtEm(x float64) string {
	s := strconv.FormatFloat(x, 'f', -1, 64)
	return s
}

func inlineCSSHTML(p *bibParams, html string) string {
	entrySpacing := p.EntrySpacing
	lineSpacing := p.LineSpacing
	if lineSpacing == 0 {
		lineSpacing = 1
	}
	hangingIndent := p.HangingIndent
	secondFieldAlign := false
	if s, ok := p.SecondFieldAlign.(string); ok && s != "" {
		secondFieldAlign = true
	}
	maxOffset := maxInt(1, p.MaxOffset-2)
	multiField := strings.Contains(html, `<div class="csl-left-margin"`)
	var rootStyle string
	if lineSpacing <= 1 {
		rootStyle = "line-height: 1.35; "
	} else {
		rootStyle = "line-height: " + strconv.Itoa(lineSpacing) + "; "
	}
	if hangingIndent {
		if !multiField {
			rootStyle += "margin-left: 2em; text-indent:-2em;"
		}
	}
	html = strings.Replace(html, `<div class="csl-bib-body"`, `<div class="csl-bib-body" style="`+rootStyle+`"`, 1)
	entryCount := strings.Count(html, `<div class="csl-entry"`)
	entryIndex := 0
	var b strings.Builder
	for {
		idx := strings.Index(html, `<div class="csl-entry"`)
		if idx < 0 {
			break
		}
		b.WriteString(html[:idx])
		html = html[idx:]
		style := ""
		if multiField {
			style += "clear: left; "
		}
		if entrySpacing != 0 && entryIndex != entryCount-1 {
			style += "margin-bottom: " + strconv.Itoa(entrySpacing) + "em;"
		}
		entryIndex++
		if style != "" {
			b.WriteString(`<div class="csl-entry" style="` + style + `"`)
		} else {
			b.WriteString(`<div class="csl-entry"`)
		}
		html = html[len(`<div class="csl-entry"`):]
	}
	b.WriteString(html)
	html = b.String()
	leftStyle := "float: left; padding-right: 0.5em;"
	if secondFieldAlign {
		leftStyle += "text-align: right; width: " + strconv.Itoa(maxOffset) + "em;"
	}
	html = setDivStyle(html, "csl-left-margin", leftStyle)
	rightMargin := 0.0
	if secondFieldAlign {
		rightMargin = float64(maxOffset) + 0.5
	}
	rightStyle := "margin: 0 .4em 0 " + fmtEm(rightMargin) + "em;"
	if hangingIndent {
		rightStyle += "padding-left: 2em; text-indent:-2em;"
	}
	html = setDivStyle(html, "csl-right-inline", rightStyle)
	html = setDivStyle(html, "csl-indent", "margin: .5em 0 0 2em; padding: 0 0 .2em .5em; border-left: 5px solid #ccc;")
	return html
}

func setDivStyle(html, class, style string) string {
	old := `<div class="` + class + `"`
	return strings.ReplaceAll(html, old, old+` style="`+style+`"`)
}

func trimTrailingSpace(r *rt) bool {
	var last *rt
	var walk func(n *rt)
	walk = func(n *rt) {
		if n == nil {
			return
		}
		for _, k := range n.kids {
			walk(k)
		}
		if n.text != "" {
			last = n
		}
	}
	walk(r)
	if last == nil {
		return false
	}
	runes := []rune(last.text)
	if len(runes) > 0 && runes[len(runes)-1] == ' ' {
		last.text = string(runes[:len(runes)-1])
		return true
	}
	return false
}
