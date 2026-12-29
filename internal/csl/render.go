package csl

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/language"
)

type groupFrame struct {
	called  bool
	success bool
	term    bool
}

type citeItem struct {
	id             string
	locator        string
	label          string
	prefix         string
	suffix         string
	suppressAuthor bool
	authorOnly     bool
	hasPosition    bool
	position       int
	firstRefNote   int
	hasNearNote    bool
	nearNote       bool
}

type ctx struct {
	e              *engine
	it             *item
	loc            *localeSet
	layout         *node
	area           string
	areaNode       *node
	sortKey        bool
	noDisambig     bool
	justLooking    bool
	doneYearSuffix bool
	quoteDepth     int
	groups         []*groupFrame
	cite           *citeItem
	position       int
	nearNote       bool
	noteIndex      int
	yearSuffix     string
	citationNumber int
	suppressAuthor bool
	authorOnly     bool
	authorRendered bool
	usedNames      map[string]bool
	usedMacros     map[string]bool
	macroDepth     int
	firstRefNote   int
	substitute     bool
	lastInverted   bool
	subNameNode    *node
	subLabelNode   *node
	nameSort       *nameSortOptions
	decoStack      []decoAttr
	decoBase       int
	pendingQuote   *node
	pendingQuoteAt int
	usedVars       map[string]bool
	nameCapture    *string
	bibSub         *bibSubState
	bibSubDone     bool
	bibSubCleared  bool
	disambigSeen   int
}

const (
	posFirst = iota
	posSubsequent
	posIbid
	posIbidWithLocator
	posNearNote
)

func (c *ctx) markVar(nonEmpty bool) {
	if n := len(c.groups); n > 0 {
		g := c.groups[n-1]
		g.called = true
		if nonEmpty {
			g.success = true
		}
	}
}

func (c *ctx) markTerm() {
	if n := len(c.groups); n > 0 {
		c.groups[n-1].term = true
	}
}

func (c *ctx) propagateGroup(f *groupFrame) {
	if n := len(c.groups); n > 0 {
		g := c.groups[n-1]
		if f.called {
			g.called = true
		}
		if f.success {
			g.success = true
		}
	}
	_ = f
}

var inheritableNameAttrs = map[string]bool{
	"and": true, "delimiter-precedes-et-al": true, "delimiter-precedes-last": true,
	"et-al-min": true, "et-al-use-first": true, "et-al-use-last": true,
	"et-al-subsequent-min": true, "et-al-subsequent-use-first": true,
	"initialize": true, "initialize-with": true, "name-as-sort-order": true,
	"sort-separator": true, "names-delimiter": true, "name-delimiter": true,
	"name-form": true,
}

func (c *ctx) option(n *node, key string) string {
	if n != nil && n.has(key) {
		return n.attrs[key]
	}
	if inheritableNameAttrs[key] {
		for p := n; p != nil; p = p.parent {
			if p.name == "macro" {
				break
			}
			if v, ok := p.attrs[key]; ok {
				return v
			}
		}
	}
	if c.areaNode != nil {
		if v, ok := c.areaNode.attrs[key]; ok {
			return v
		}
	}
	if c.e != nil && c.e.style != nil {
		if v, ok := c.e.style.root.attrs[key]; ok {
			return v
		}
	}
	return ""
}

func (c *ctx) optionBool(n *node, key string, def bool) bool {
	v := c.option(n, key)
	if v == "" {
		return def
	}
	return v == "true"
}

func (c *ctx) optionInt(n *node, key string) int {
	v := c.option(n, key)
	if v == "" {
		return 0
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return i
}

func (c *ctx) renderNode(n *node) *rt {
	if n == nil {
		return nil
	}
	if c.authorOnly && c.authorRendered {
		switch n.name {
		case "text", "number", "label", "date", "names":
			return nil
		}
	}
	quoted := n.attr("quotes") == "true"
	if quoted {
		c.pendingQuote = n
		c.pendingQuoteAt = c.quoteDepth
		c.quoteDepth++
	}
	base := len(c.decoStack)
	for _, d := range nodeDecoAttrs(n) {
		if d.val != "" {
			c.decoStack = append(c.decoStack, d)
		}
	}
	oldBase := c.decoBase
	c.decoBase = base
	var out *rt
	switch n.name {
	case "text":
		out = c.renderText(n)
	case "number":
		out = c.renderNumber(n)
	case "label":
		out = c.renderLabel(n)
	case "group":
		out = c.renderGroup(n)
	case "choose":
		out = c.renderChoose(n)
	case "names":
		out = c.renderNames(n)
	case "date":
		out = c.renderDate(n)
	case "layout":
		out = c.renderLayout(n)
	case "macro":
		out = c.renderMacro(n)
	default:
		out = c.finish(n, joinRT(c.renderKids(n), n.attr("delimiter")))
	}
	c.decoBase = oldBase
	c.decoStack = c.decoStack[:base]
	if quoted {
		c.quoteDepth--
	}
	if quoted && c.pendingQuote == n {
		c.pendingQuote = nil
		if out != nil && !out.empty() {
			out = c.quoted(out, c.quoteDepth)
		}
	}
	return out
}

func nodeDecoAttrs(n *node) []decoAttr {
	return []decoAttr{
		{"vertical-align", n.attr("vertical-align"), false},
		{"text-decoration", n.attr("text-decoration"), false},
		{"font-weight", n.attr("font-weight"), false},
		{"font-variant", n.attr("font-variant"), false},
		{"font-style", n.attr("font-style"), false},
	}
}

func (c *ctx) activeDecoAt(base int, name string) string {
	if base > len(c.decoStack) {
		base = len(c.decoStack)
	}
	for i := base - 1; i >= 0; i-- {
		if c.decoStack[i].name == name {
			return c.decoStack[i].val
		}
	}
	return ""
}

func (c *ctx) applyDecoFrom(base int, r *rt, decos []decoAttr) *rt {
	if r == nil {
		return r
	}
	var add []decoAttr
	for _, d := range decos {
		if d.val == "" {
			continue
		}
		add = append(add, d)
	}
	if len(add) == 0 {
		return r
	}
	return &rt{kids: []*rt{r}, deco: add}
}

func (c *ctx) applyDecoFromNoFlip(base int, r *rt, decos []decoAttr) *rt {
	if r == nil {
		return r
	}
	var add []decoAttr
	for _, d := range decos {
		if d.val == "" {
			continue
		}
		add = append(add, decoAttr{d.name, d.val, true})
	}
	if len(add) == 0 {
		return r
	}
	return &rt{kids: []*rt{r}, deco: add}
}

func (c *ctx) applyDecoDirect(r *rt, decos []decoAttr) *rt {
	if r == nil {
		return r
	}
	var add []decoAttr
	for _, d := range decos {
		if d.val != "" {
			add = append(add, d)
		}
	}
	if len(add) == 0 {
		return r
	}
	if r.text != "" && len(r.kids) == 0 && len(r.deco) == 0 {
		r.deco = add
		return r
	}
	return &rt{kids: []*rt{r}, deco: add}
}

func unescapeAffix(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	r := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", "\"", "&amp;", "&")
	return r.Replace(s)
}

var punctRank = map[rune]int{',': 1, ';': 2, ':': 3, '.': 4, '!': 5, '?': 5}

func adjustSuffix(prev, suffix string) string {
	if suffix == "" || prev == "" {
		return suffix
	}
	pr := []rune(prev)
	sr := []rune(suffix)
	p := pr[len(pr)-1]
	q := sr[0]
	if p == ' ' && q == ' ' {
		return string(sr[1:])
	}
	if _, ok := punctRank[p]; !ok {
		return suffix
	}
	if _, ok := punctRank[q]; !ok {
		return suffix
	}
	if p == q {
		return string(sr[1:])
	}
	if (p == '?' || p == '!') && q == '.' {
		return string(sr[1:])
	}
	return suffix
}

func (c *ctx) renderKids(n *node) []*rt {
	var out []*rt
	for _, k := range n.kids {
		if r := c.renderNode(k); r != nil && !r.empty() {
			out = append(out, r)
		}
	}
	return out
}

func markRawQuotes(r *rt) *rt {
	if r == nil {
		return nil
	}
	r.rawQuotes = true
	for _, k := range r.kids {
		markRawQuotes(k)
	}
	return r
}

func (c *ctx) quoted(inner *rt, depth int) *rt {
	openName, closeName := "open-quote", "close-quote"
	if depth > 0 {
		openName, closeName = "open-inner-quote", "close-inner-quote"
	}
	open, _ := c.loc.term(openName, "long", false)
	closing, _ := c.loc.term(closeName, "long", false)
	if open == "" && closing == "" {
		return inner
	}
	var openRT, closeRT *rt
	if open != "" {
		openRT = &rt{text: open, presetQuote: 1}
	}
	if closing != "" {
		closeRT = &rt{text: closing, presetQuote: 2}
	}
	return concat(openRT, inner, closeRT)
}

func (c *ctx) finish(n *node, inner *rt) *rt {
	return c.finishAffix(n, inner, n.attr("prefix"), n.attr("suffix"))
}

func (c *ctx) finishAffix(n *node, inner *rt, prefix, suffix string) *rt {
	if inner == nil || inner.empty() {
		return nil
	}
	if tc := n.attr("text-case"); tc != "" {
		if tc == "title" && n.name == "text" && !c.isEnglishItem() && isTitleVariable(n.attr("variable")) {
			tc = ""
		}
		applyTextCase(inner, tc, c.caseLang())
	}
	if n.boolAttr("strip-periods") {
		applyStripPeriods(inner)
	}
	if n.name != "layout" {
		if n.name == "text" && (n.has("variable") || n.has("term") || n.has("value")) {
			inner = c.applyDecoDirect(inner, nodeDecoAttrs(n))
		} else {
			inner = c.applyDecoFrom(c.decoBase, inner, nodeDecoAttrs(n))
		}
	}
	if c.pendingQuote == n {
		c.pendingQuote = nil
		if suffix != "" && c.loc != nil && c.loc.boolOpt("punctuation-in-quote") {
			switch suffix[0] {
			case '.', ',', '!', '?':
				if insertPunctuationInsideQuote(inner, rune(suffix[0])) {
					suffix = suffix[1:]
				}
			}
		}
		inner = c.quoted(inner, c.pendingQuoteAt)
	}
	if prefix != "" || suffix != "" {
		var parts []*rt
		if prefix != "" {
			if r := parseRichText(unescapeAffix(prefix)); r != nil {
				parts = append(parts, markRawQuotes(r))
			}
		}
		parts = append(parts, inner)
		if suffix != "" {
			suffix = adjustSuffix(inner.plain(), suffix)
			if suffix != "" {
				if r := parseRichText(unescapeAffix(suffix)); r != nil {
					parts = append(parts, markRawQuotes(r))
				}
			}
		}
		inner = concat(parts...)
	}
	if n.name == "layout" {
		inner = c.applyDecoFrom(c.decoBase, inner, nodeDecoAttrs(n))
	}
	if d := n.attr("display"); d != "" {
		if len(inner.deco) > 0 || inner.text != "" {
			inner = &rt{kids: []*rt{inner}}
		}
		inner.display = d
	}
	return inner
}

var decoFlips = map[string]string{
	"italic":     "normal",
	"normal":     "italic",
	"oblique":    "normal",
	"small-caps": "normal",
	"bold":       "normal",
	"underline":  "none",
	"none":       "underline",
	"sup":        "sup",
	"sub":        "sub",
}

func flipDeco(inner *rt, name, val string) *rt {
	for _, d := range inner.deco {
		if d.name == name {
			if f, ok := decoFlips[d.val]; ok {
				val = f
			}
		}
	}
	return inner.withDeco(name, val)
}

var titleVariables = map[string]bool{
	"title": true, "title-short": true, "container-title": true, "container-title-short": true,
	"collection-title": true, "volume-title": true, "original-title": true, "short-title": true,
	"event-title": true, "section": true, "reviewed-title": true, "part-title": true, "volume-title-short": true,
}

func isTitleVariable(name string) bool {
	return titleVariables[name]
}

func (c *ctx) caseLang() string {
	if c.it != nil {
		if l := c.it.field("language"); l != "" {
			if _, err := language.Parse(l); err == nil {
				return l
			}
		}
	}
	if c.loc != nil && c.loc.primary != "" {
		return c.loc.primary
	}
	return "en-US"
}

func (c *ctx) isEnglishItem() bool {
	lang := ""
	if c.it != nil {
		lang = c.it.field("language")
	}
	if lang == "" && c.loc != nil {
		lang = c.loc.primary
	}
	if lang == "" {
		if c.loc != nil && c.loc.primary != "" {
			return langFamily(c.loc.primary) == "en"
		}
		return true
	}
	return langFamily(lang) == "en"
}

func (c *ctx) renderLayout(n *node) *rt {
	parts := c.renderKids(n)
	moveDisplayPunct(parts)
	parts = hoistLeftMarginSpace(parts)
	delim := n.attr("delimiter")
	inner := joinAdjusted(parts, delim)
	if suf := n.attr("suffix"); suf != "" && inner != nil {
		target := inner
		if len(target.kids) > 0 {
			target = target.kids[len(target.kids)-1]
		}
		if target != nil && target.display == "right-inline" {
			if s := adjustSuffix(target.plain(), suf); s != "" {
				if r := parseRichText(unescapeAffix(s)); r != nil {
					target.kids = append(target.kids, r)
				}
			}
			return c.finishAffix(n, inner, n.attr("prefix"), "")
		}
	}
	return c.finish(n, inner)
}

func hoistLeftMarginSpace(parts []*rt) []*rt {
	for i, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if p.display == "left-margin" && takeLeadingOneSpace(p) {
			out := make([]*rt, 0, len(parts)+1)
			out = append(out, parts[:i]...)
			out = append(out, txt(" "))
			out = append(out, parts[i:]...)
			return out
		}
		break
	}
	return parts
}

func takeLeadingOneSpace(r *rt) bool {
	if r == nil {
		return false
	}
	if r.text != "" {
		if strings.HasPrefix(r.text, " ") {
			r.text = r.text[1:]
			return true
		}
		return false
	}
	for _, k := range r.kids {
		if k == nil || k.empty() {
			continue
		}
		return takeLeadingOneSpace(k)
	}
	return false
}

func moveDisplayPunct(parts []*rt) {
	var prev *rt
	for _, p := range parts {
		if p == nil || p.empty() {
			continue
		}
		if p.display == "right-inline" && prev != nil {
			if ch, ok := takeLeadingPunct(p); ok {
				appendLastText(prev, ch)
			}
		}
		prev = p
	}
}

func takeLeadingPunct(r *rt) (rune, bool) {
	if r == nil {
		return 0, false
	}
	if r.text != "" {
		runes := []rune(r.text)
		if len(runes) > 1 && strings.ContainsRune(".,;:", runes[0]) && runes[1] == ' ' {
			r.text = string(runes[1:])
			return runes[0], true
		}
		return 0, false
	}
	for _, k := range r.kids {
		if k.empty() {
			continue
		}
		return takeLeadingPunct(k)
	}
	return 0, false
}

func appendLastText(r *rt, ch rune) {
	if r == nil {
		return
	}
	for i := len(r.kids) - 1; i >= 0; i-- {
		k := r.kids[i]
		if k == nil || k.empty() {
			continue
		}
		appendLastText(k, ch)
		return
	}
	if strings.HasSuffix(r.text, string(ch)) {
		return
	}
	r.text += string(ch)
}

func (c *ctx) renderMacro(n *node) *rt {
	if n == nil {
		return nil
	}
	if c.macroDepth > 12 {
		return nil
	}
	c.macroDepth++
	frame := &groupFrame{}
	c.groups = append(c.groups, frame)
	parts := c.renderKids(n)
	c.groups = c.groups[:len(c.groups)-1]
	c.macroDepth--
	if frame.called && !frame.success {
		if n := len(c.groups); n > 0 {
			c.groups[n-1].called = true
		}
		return nil
	}
	if frame.success || frame.term || len(parts) > 0 {
		if n := len(c.groups); n > 0 {
			c.groups[n-1].success = true
		}
	}
	c.propagateGroup(frame)
	if len(parts) == 0 {
		return nil
	}
	return c.finish(n, joinAdjusted(parts, n.attr("delimiter")))
}

func (c *ctx) renderMacroByName(name string) *rt {
	m, ok := c.e.style.macros[name]
	if !ok {
		return nil
	}
	return c.renderMacro(m)
}

func (c *ctx) renderText(n *node) *rt {
	if v, ok := n.attrs["variable"]; ok {
		if c.usedVars[v] {
			return nil
		}
		if n.attr("form") == "short" && c.it != nil && c.it.field(v) == "" {
			switch v {
			case "title":
				v = "title-short"
			case "container-title":
				v = "container-title-short"
			}
		}
		val, nonEmpty := c.variableString(v, n.attr("form"))
		if v == "year-suffix" {
			if !nonEmpty || val == "" {
				return nil
			}
			return c.finish(n, parseRichText(c.escapeInput(val)))
		}
		if c.substitute && nonEmpty && val != "" {
			if c.usedVars == nil {
				c.usedVars = map[string]bool{}
			}
			c.usedVars[v] = true
		}
		c.markVar(nonEmpty && val != "")
		if !nonEmpty || val == "" {
			return nil
		}
		val = c.escapeInput(val)
		prefix, suffix := n.attr("prefix"), n.attr("suffix")
		if (v == "URL" || v == "DOI") && c.e != nil && c.e.wrapURLAndDOI {
			if v == "DOI" && reDOIorgPrefix.MatchString(prefix) {
				val = reDOIorgStrip.ReplaceAllString(val, "")
				if !reHTTPPrefix.MatchString(val) {
					val = "https://doi.org/" + val
				}
				prefix = prefix[:len(prefix)-16]
			}
			inner := parseRichText(val)
			if inner != nil {
				inner.addDeco("@"+v, "true")
				return c.finishAffix(n, inner, prefix, suffix)
			}
			return nil
		}
		return c.finish(n, parseRichText(val))
	}
	if m := n.attr("macro"); m != "" {
		if !c.substitute && c.usedMacros[m] {
			return nil
		}
		inner := c.renderMacroByName(m)
		if inner == nil || inner.empty() {
			return nil
		}
		return c.finish(n, inner)
	}
	if t := n.attr("term"); t != "" {
		plural := n.attr("plural") == "true"
		form := n.attr("form")
		val, ok := c.loc.term(t, form, plural)
		if !ok || val == "" {
			return nil
		}
		c.markTerm()
		inner := parseRichText(val)
		if inner != nil && !n.has("text-case") {
			markTermLeaves(inner)
		}
		return c.finish(n, inner)
	}
	if v, ok := n.attrs["value"]; ok {
		if v == "" {
			return nil
		}
		return c.finish(n, parseRichText(v))
	}
	return nil
}

func markTermLeaves(r *rt) {
	if r == nil {
		return
	}
	if r.text != "" {
		r.isTerm = true
	}
	for _, k := range r.kids {
		markTermLeaves(k)
	}
}

var cslNumberVariables = map[string]bool{
	"chapter-number": true, "collection-number": true, "edition": true,
	"issue": true, "number": true, "number-of-pages": true,
	"number-of-volumes": true, "part-number": true, "printing-number": true,
	"section": true, "supplement-number": true, "version": true, "volume": true,
}

func (c *ctx) escapeInput(s string) string {
	return s
}

func (c *ctx) renderGroup(n *node) *rt {
	frame := &groupFrame{}
	c.groups = append(c.groups, frame)
	parts := c.renderKids(n)
	c.groups = c.groups[:len(c.groups)-1]
	if frame.called && !frame.success {
		if n := len(c.groups); n > 0 {
			c.groups[n-1].called = true
		}
		return nil
	}
	if frame.success || frame.term || len(parts) > 0 {
		if n := len(c.groups); n > 0 {
			c.groups[n-1].success = true
		}
	}
	c.propagateGroup(frame)
	if len(parts) == 0 {
		return nil
	}
	return c.finish(n, joinAdjusted(parts, n.attr("delimiter")))
}

func (c *ctx) renderChoose(n *node) *rt {
	for _, br := range n.kids {
		switch br.name {
		case "if", "else-if":
			if c.evalConditions(br) {
				return c.renderBranch(br)
			}
		case "else":
			return c.renderBranch(br)
		}
	}
	return nil
}

func (c *ctx) renderBranch(br *node) *rt {
	parts := c.renderKids(br)
	if len(parts) == 0 {
		return nil
	}
	var inner *rt
	if br.attr("delimiter") != "" {
		inner = joinRT(parts, br.attr("delimiter"))
	} else {
		inner = &rt{kids: parts, splice: true}
	}
	return c.finish(br, inner)
}

func splitList(s string) []string {
	return strings.Fields(s)
}

func (c *ctx) evalConditions(n *node) bool {
	var tests []func() bool
	add := func(attr string, test func(string) bool) {
		if !n.has(attr) {
			return
		}
		for _, v := range splitList(n.attr(attr)) {
			v := v
			tests = append(tests, func() bool {
				return test(v)
			})
		}
	}
	if n.has("type") {
		vals := splitList(n.attr("type"))
		tests = append(tests, func() bool {
			if c.it == nil {
				return false
			}
			for _, v := range vals {
				if c.it.typ == v {
					return true
				}
			}
			return false
		})
	}
	add("variable", func(v string) bool {
		return c.variablePresent(v)
	})
	add("is-numeric", func(v string) bool {
		return c.isNumericVariable(v)
	})
	add("is-uncertain-date", func(v string) bool {
		d, ok := c.variableDate(v)
		return ok && d.circa
	})
	add("locator", func(v string) bool {
		if c.cite == nil || strings.TrimSpace(c.cite.locator) == "" {
			return false
		}
		label := strings.ReplaceAll(c.cite.label, " ", "-")
		if label == "" {
			label = "page"
		}
		return label == strings.ReplaceAll(v, " ", "-")
	})
	add("position", func(v string) bool {
		return c.positionMatches(v)
	})
	add("disambiguate", func(v string) bool {
		if c.e == nil || c.e.disambig == nil || c.it == nil {
			return false
		}
		return c.e.disambig.evalCond(c)
	})
	if len(tests) == 0 {
		return true
	}
	match := n.attr("match")
	if match == "" {
		match = "all"
	}
	switch match {
	case "all":
		for _, t := range tests {
			if !t() {
				return false
			}
		}
		return true
	case "none":
		for _, t := range tests {
			if t() {
				return false
			}
		}
		return true
	}
	for _, t := range tests {
		if t() {
			return true
		}
	}
	return false
}

func (n *node) conditionAttrs() []string {
	var out []string
	for _, k := range []string{"type", "variable", "is-numeric", "is-uncertain-date", "locator", "position", "disambiguate"} {
		if n.has(k) {
			out = append(out, k)
		}
	}
	return out
}

func (c *ctx) testList(value, match string, test func(string) bool) bool {
	items := splitList(value)
	if len(items) == 0 {
		return true
	}
	switch match {
	case "all":
		for _, v := range items {
			if !test(v) {
				return false
			}
		}
		return true
	case "none":
		for _, v := range items {
			if test(v) {
				return false
			}
		}
		return true
	default:
		for _, v := range items {
			if test(v) {
				return true
			}
		}
		return false
	}
}

func (c *ctx) positionMatches(v string) bool {
	if c.area == "bibliography" {
		return false
	}
	switch v {
	case "first":
		return c.position == posFirst
	case "subsequent":
		return c.position == posSubsequent || c.position == posIbid || c.position == posIbidWithLocator || c.position == posNearNote
	case "ibid":
		return c.position == posIbid || c.position == posIbidWithLocator
	case "ibid-with-locator":
		return c.position == posIbidWithLocator
	case "near-note":
		return c.nearNote || c.position == posNearNote
	}
	return false
}

func (c *ctx) variablePresent(name string) bool {
	if c.it == nil {
		return false
	}
	switch name {
	case "locator":
		return c.cite != nil && c.cite.locator != ""
	case "year-suffix":
		return c.yearSuffix != ""
	case "citation-number":
		return c.citationNumber > 0
	}
	if nameVariables[name] {
		return len(c.it.names[name]) > 0
	}
	if dateVariables[name] {
		_, ok := c.it.dates[name]
		return ok
	}
	return c.it.field(name) != ""
}

func (c *ctx) variableDate(name string) (*dateValue, bool) {
	if c.it == nil {
		return nil, false
	}
	d, ok := c.it.dates[name]
	return d, ok
}

func (c *ctx) variableString(name, form string) (string, bool) {
	if c.it == nil && name != "locator" && name != "citation-number" && name != "year-suffix" {
		return "", false
	}
	switch name {
	case "locator":
		if c.cite != nil && strings.TrimSpace(c.cite.locator) != "" {
			return c.mangleLocator(c.cite.locator), true
		}
		return "", false
	case "year-suffix":
		if c.yearSuffix != "" {
			return c.yearSuffix, true
		}
		return "", false
	case "citation-number":
		if c.citationNumber > 0 {
			return strconv.Itoa(c.citationNumber), true
		}
		return "", false
	case "first-reference-note-number":
		if c.firstRefNote > 0 {
			return strconv.Itoa(c.firstRefNote), true
		}
		return "", false
	case "citation-label":
		return c.citationLabel(), true
	case "page-first":
		page := c.it.field("page")
		if page == "" {
			return "", false
		}
		return firstPageNumber(page), true
	case "locator-extra", "locator-label":
		return "", false
	}
	if form == "short" {
		switch name {
		case "title":
			if v := c.it.field("title-short"); v != "" {
				return v, true
			}
		case "container-title":
			if v := c.it.field("container-title-short"); v != "" {
				return v, true
			}
		}
	}
	v := c.it.field(name)
	if v == "" {
		return "", false
	}
	if name == "page" {
		v = c.manglePage(v)
	} else if cslNumberVariables[name] && isNumeric(v) {
		v = reDigitHyphen.ReplaceAllString(v, "${1}\u2013${2}")
	}
	return v, true
}

type trigraphConfig struct {
	authors []int
	year    int
}

var trigraphConfigs = []trigraphConfig{
	{authors: []int{4}, year: 2},
	{authors: []int{2, 2}, year: 2},
	{authors: []int{2, 1, 1}, year: 2},
	{authors: []int{1, 1, 1, 1}, year: 2},
}

var labelNameVariables = []string{
	"author", "chair", "collection-editor", "compiler", "composer", "container-author",
	"contributor", "curator", "director", "editor", "editor-translator", "editorial-director",
	"executive-producer", "guest", "host", "illustrator", "interviewer", "narrator",
	"organizer", "original-author", "performer", "producer", "recipient", "reviewed-author",
	"script-writer", "series-creator", "translator",
}

var labelSkipWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "of": true,
	"in": true, "on": true, "at": true, "to": true, "for": true, "with": true,
	"by": true, "from": true, "as": true, "but": true, "nor": true, "so": true,
	"yet": true, "de": true, "van": true, "von": true, "der": true, "la": true,
	"le": true, "les": true, "el": true, "il": true, "lo": true, "un": true,
	"una": true, "al": true, "et": true, "und": true, "и": true,
}

func labelSkipWord(w string) bool {
	return labelSkipWords[strings.ToLower(w)]
}

var reLabelParticle = regexp.MustCompile(`^[ \x27\x{2019}a-z]+\s+`)
var reLabelArticle = regexp.MustCompile(`^(?i)(a\s+|the\s+|an\s+)`)

func labelWord(name string, max int) string {
	name = reLabelParticle.ReplaceAllString(name, "")
	if m := reLabelArticle.FindString(name); m != "" {
		name = name[len(m):]
	}
	var b strings.Builder
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsMark(r) {
			b.WriteRune(r)
		}
	}
	name = b.String()
	if name == "" {
		return ""
	}
	rs := []rune(name)
	if len(rs) > max {
		rs = rs[:max]
	}
	out := strings.ToUpper(string(rs[:1])) + strings.ToLower(string(rs[1:]))
	return out
}

func (c *ctx) citationLabel() string {
	if c.it == nil {
		return ""
	}
	label := c.it.field("citation-label")
	if label == "" {
		cfg := trigraphConfigs[0]
		for _, v := range labelNameVariables {
			names := c.it.names[v]
			if len(names) == 0 {
				continue
			}
			if len(names) > len(trigraphConfigs) {
				cfg = trigraphConfigs[len(trigraphConfigs)-1]
			} else {
				cfg = trigraphConfigs[len(names)-1]
			}
			for j, nv := range names {
				if j >= len(cfg.authors) {
					break
				}
				name := nv.family
				if nv.literal != "" {
					name = nv.literal
				}
				w := labelWord(name, cfg.authors[j])
				if w == "" {
					break
				}
				label += w
			}
			break
		}
		if label == "" {
			if title := c.it.field("title"); title != "" {
				var words []string
				for _, w := range strings.Fields(title) {
					if labelSkipWord(w) {
						continue
					}
					words = append(words, w)
				}
				label = labelWord(strings.Join(words, ""), cfg.authors[0])
			}
		}
		year := "0000"
		if d := c.it.dates["issued"]; d != nil && d.from.hasYear {
			year = strconv.Itoa(d.from.year)
		}
		if cfg.year > 0 && len(year) > cfg.year {
			year = year[len(year)-cfg.year:]
		}
		label += year
	}
	return label + c.yearSuffix
}

func firstPageNumber(page string) string {
	fields := strings.FieldsFunc(page, func(r rune) bool {
		return r == '-' || r == '–' || r == ',' || r == '&' || r == ';'
	})
	if len(fields) == 0 {
		return page
	}
	return strings.TrimSpace(fields[0])
}

func (c *ctx) isNumericVariable(name string) bool {
	if c.it == nil {
		return false
	}
	if nameVariables[name] || dateVariables[name] {
		return false
	}
	v := c.it.field(name)
	if name == "locator" && c.cite != nil && c.cite.locator != "" {
		v = c.cite.locator
	}
	if v == "" {
		return false
	}
	if name == "title" {
		last := v[len(v)-1]
		return last >= '0' && last <= '9'
	}
	return isNumeric(v)
}

var numberJoiners = []string{"-", "–", ",", "&", ";", " "}

func isNumeric(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	s = strings.ReplaceAll(s, "\\-", "\uE000")
	s = strings.ReplaceAll(s, "–", "-")
	s = strings.ReplaceAll(s, "-", " ")
	s = strings.ReplaceAll(s, " and ", " ")
	s = strings.ReplaceAll(s, "&", " ")
	s = strings.ReplaceAll(s, ",", " ")
	s = strings.ReplaceAll(s, ";", " ")
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return false
	}
	for _, f := range fields {
		if f == "-" {
			continue
		}
		if !isNumericToken(f) {
			return false
		}
	}
	return true
}

func isNumericToken(t string) bool {
	hasDigit := false
	for i, r := range t {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			if i == 0 {
				return false
			}
		case r == '.' || r == ':':
		default:
			return false
		}
	}
	return hasDigit
}

type richToken struct {
	text   string
	node   *rt
	closer string
}

func parseRichText(s string) *rt {
	if s == "" {
		return nil
	}
	if !strings.Contains(s, "<") {
		return &rt{text: s}
	}
	var toks []richToken
	i := 0
	for i < len(s) {
		if s[i] == '<' {
			if j := strings.IndexByte(s[i:], '>'); j > 0 {
				raw := s[i : i+j+1]
				if node, closer := richTag(raw); node != nil {
					toks = append(toks, richToken{node: node, closer: closer})
					i += j + 1
					continue
				}
				if k := richCloser(raw); k != "" {
					toks = append(toks, richToken{closer: k, text: raw})
					i += j + 1
					continue
				}
			}
			j := strings.IndexByte(s[i+1:], '<')
			if j < 0 {
				j = len(s) - i - 1
			}
			text := s[i : i+1+j]
			toks = append(toks, richToken{text: text})
			i += 1 + j
			continue
		}
		j := strings.IndexByte(s[i:], '<')
		if j < 0 {
			j = len(s) - i
		}
		toks = append(toks, richToken{text: s[i : i+j]})
		i += j
	}
	open := []int{}
	for idx := 0; idx < len(toks); idx++ {
		t := toks[idx]
		if t.node != nil {
			open = append(open, idx)
			continue
		}
		if t.closer == "" {
			continue
		}
		if len(open) > 0 && toks[open[len(open)-1]].closer == t.closer {
			open = open[:len(open)-1]
			continue
		}
		toks[idx] = richToken{text: t.text}
	}
	for _, idx := range open {
		toks[idx] = richToken{text: rawTagText(toks[idx].node)}
	}
	root := &rt{}
	stack := []*rt{root}
	for _, t := range toks {
		cur := stack[len(stack)-1]
		if t.node != nil {
			cur.kids = append(cur.kids, t.node)
			stack = append(stack, t.node)
			continue
		}
		if t.closer != "" {
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		if t.text != "" {
			cur.kids = append(cur.kids, &rt{text: t.text})
		}
	}
	if len(root.kids) == 0 {
		return nil
	}
	if len(root.kids) == 1 {
		return root.kids[0]
	}
	return root
}

func rawTagText(n *rt) string {
	if n == nil {
		return ""
	}
	if n.raw != "" {
		return n.raw
	}
	return ""
}

var richTags = map[string]struct {
	deco    []decoAttr
	noCase  bool
	noDecor bool
	closer  string
}{
	"i":          {deco: []decoAttr{{"font-style", "italic", false}}, closer: "i"},
	"b":          {deco: []decoAttr{{"font-weight", "bold", false}}, closer: "b"},
	"sc":         {deco: []decoAttr{{"font-variant", "small-caps", false}}, noCase: true, closer: "sc"},
	"sup":        {deco: []decoAttr{{"vertical-align", "sup", false}}, noCase: true, closer: "sup"},
	"sub":        {deco: []decoAttr{{"vertical-align", "sub", false}}, noCase: true, closer: "sub"},
	"nocase":     {noCase: true, closer: "span"},
	"nodecor":    {noDecor: true, closer: "span"},
	"small-caps": {deco: []decoAttr{{"font-variant", "small-caps", false}}, noCase: true, closer: "span"},
}

func richTag(raw string) (*rt, string) {
	lower := strings.TrimSpace(strings.ToLower(raw))
	switch lower {
	case "<i>", "<b>", "<sc>", "<sup>", "<sub>":
		spec := richTags[lower[1:len(lower)-1]]
		node := &rt{deco: spec.deco, noCase: spec.noCase, noDecor: spec.noDecor, raw: raw}
		return node, spec.closer
	}
	if !strings.HasPrefix(lower, "<span") {
		return nil, ""
	}
	norm := strings.Join(strings.Fields(lower), " ")
	switch {
	case strings.Contains(norm, `class="nocase"`):
		return &rt{noCase: true, raw: raw}, "span"
	case strings.Contains(norm, `class="nodecor"`):
		return &rt{noDecor: true, raw: raw}, "span"
	case strings.Contains(norm, "small-caps"):
		return &rt{deco: []decoAttr{{"font-variant", "small-caps", false}}, noCase: true, raw: raw}, "span"
	}
	return nil, ""
}

func richCloser(raw string) string {
	lower := strings.TrimSpace(strings.ToLower(raw))
	switch lower {
	case "</i>":
		return "i"
	case "</b>":
		return "b"
	case "</sc>":
		return "sc"
	case "</sup>":
		return "sup"
	case "</sub>":
		return "sub"
	case "</span>":
		return "span"
	}
	return ""
}
