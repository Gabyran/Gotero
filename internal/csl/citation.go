package csl

import (
	"strconv"
	"strings"
	"unicode"
)

type citationCluster struct {
	id         string
	items      []citeItem
	properties map[string]any
	noteIndex  int
}

func (e *engine) citationLayout() *node {
	return e.layouts["citation"].main
}

type lastCiteInfo struct {
	id          string
	locator     string
	label       string
	hasLocator  bool
	clusterSize int
	noteIndex   int
}

type docState struct {
	firstNote      map[string]int
	seen           map[string]bool
	notes          map[string]int
	noteCiteCount  map[int]int
	linkedBookmark map[string]bool
	lastInText     lastCiteInfo
	hasLastInText  bool
	lastNoteCite   lastCiteInfo
	hasLastNote    bool
}

func newDocState() *docState {
	return &docState{
		firstNote:      map[string]int{},
		seen:           map[string]bool{},
		notes:          map[string]int{},
		noteCiteCount:  map[int]int{},
		linkedBookmark: map[string]bool{},
	}
}

func normLocatorLabel(label string) string {
	l := strings.ReplaceAll(strings.TrimSpace(label), " ", "-")
	if l == "" {
		return "page"
	}
	return l
}

func resolveIbid(prevHasLoc bool, prevLoc, prevLabel string, curHasLoc bool, curLoc, curLabel string) (int, bool) {
	if !prevHasLoc {
		if !curHasLoc {
			return posIbid, true
		}
		return posIbidWithLocator, true
	}
	if !curHasLoc {
		return posSubsequent, false
	}
	if curLoc == prevLoc && curLabel == prevLabel {
		return posIbid, true
	}
	return posIbidWithLocator, true
}

func (s *docState) position(ci citeItem, clusterLen, noteIndex, nearNote int) (int, bool) {
	if !s.seen[ci.id] {
		return posFirst, false
	}
	near := false
	if noteIndex > 0 {
		if last, ok := s.notes[ci.id]; ok && noteIndex-last <= nearNote {
			near = true
		}
	}
	curLoc := strings.TrimSpace(ci.locator)
	curHasLoc := curLoc != ""
	curLabel := normLocatorLabel(ci.label)
	if clusterLen == 1 {
		if noteIndex == 0 {
			if s.hasLastInText && s.lastInText.clusterSize == 1 && s.lastInText.id == ci.id {
				if p, ok := resolveIbid(s.lastInText.hasLocator, s.lastInText.locator, s.lastInText.label, curHasLoc, curLoc, curLabel); ok {
					return p, near
				}
			}
		} else if s.hasLastNote && s.lastNoteCite.clusterSize == 1 && s.lastNoteCite.id == ci.id {
			sameNote := noteIndex == s.lastNoteCite.noteIndex
			adjSingleNote := noteIndex == s.lastNoteCite.noteIndex+1 && s.noteCiteCount[s.lastNoteCite.noteIndex] == 1
			if sameNote || adjSingleNote {
				if p, ok := resolveIbid(s.lastNoteCite.hasLocator, s.lastNoteCite.locator, s.lastNoteCite.label, curHasLoc, curLoc, curLabel); ok {
					return p, near
				}
			}
		}
	}
	if near {
		return posNearNote, true
	}
	return posSubsequent, false
}

func (s *docState) recordItem(ci citeItem, noteIndex int) {
	if !s.seen[ci.id] {
		s.seen[ci.id] = true
		s.firstNote[ci.id] = noteIndex
	}
	if noteIndex > 0 {
		s.notes[ci.id] = noteIndex
	}
}

func (s *docState) recordCluster(rendered []renderedItem, noteIndex int) {
	if len(rendered) == 0 {
		return
	}
	info := lastCiteInfo{
		clusterSize: len(rendered),
		noteIndex:   noteIndex,
	}
	if len(rendered) == 1 {
		ci := rendered[0].ci
		info.id = ci.id
		info.locator = strings.TrimSpace(ci.locator)
		info.hasLocator = info.locator != ""
		info.label = normLocatorLabel(ci.label)
	}
	if noteIndex == 0 {
		s.lastInText = info
		s.hasLastInText = true
	} else {
		s.noteCiteCount[noteIndex]++
		s.lastNoteCite = info
		s.hasLastNote = true
	}
}

func clusterIDs(items []citeItem) []string {
	out := make([]string, 0, len(items))
	for _, ci := range items {
		out = append(out, ci.id)
	}
	return out
}

func (e *engine) nearNoteDistance() int {
	if e.style.citation == nil {
		return 0
	}
	v := e.style.citation.attr("near-note-distance")
	if v == "" {
		return 5
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 5
	}
	return n
}

type renderedItem struct {
	ci         citeItem
	rt         *rt
	noAuthorRT *rt
	text       string
	noAuthor   string
	author     string
	number     int
	suffix     string
	layout     *node
}

func (c *ctx) settleOwnQuotes(r *rt) {
	if r == nil || c.loc == c.e.loc {
		return
	}
	typographicTree(r, c.loc)
	markRawQuotes(r)
}

func (e *engine) citationText(cit *citationCluster) string {
	return e.citationTextWith(cit, nil)
}

func (e *engine) citationTextWith(cit *citationCluster, st *docState) string {
	citeNode := e.style.citation
	layout := e.citationLayout()
	if citeNode == nil || layout == nil {
		return ""
	}
	items := make([]citeItem, len(cit.items))
	copy(items, cit.items)
	if s := citeNode.kid("sort"); s != nil {
		items = e.sortCiteItems(items, s)
	}
	_ = clusterIDs
	nearNote := e.nearNoteDistance()
	rendered := make([]renderedItem, 0, len(items))
	prevID, prevLoc, prevLabel, prevHasLoc := "", "", "", false
	for i := range items {
		ci := items[i]
		it := e.items[ci.id]
		if it == nil {
			continue
		}
		pos := posFirst
		near := false
		if st != nil {
			pos, near = st.position(ci, len(items), cit.noteIndex, nearNote)
		}
		curLoc := strings.TrimSpace(ci.locator)
		curHasLoc := curLoc != ""
		curLabel := normLocatorLabel(ci.label)
		if i > 0 && ci.id == prevID && len(items) > 1 {
			if p, ok := resolveIbid(prevHasLoc, prevLoc, prevLabel, curHasLoc, curLoc, curLabel); ok {
				pos = p
			}
		}
		if ci.hasPosition {
			pos = ci.position
		}
		if ci.hasNearNote {
			near = ci.nearNote
		}
		prevID, prevLoc, prevLabel, prevHasLoc = ci.id, curLoc, curLabel, curHasLoc
		c := e.newCtx(it, "citation")
		c.cite = &ci
		c.noteIndex = cit.noteIndex
		c.position = pos
		c.nearNote = near
		c.suppressAuthor = ci.suppressAuthor
		c.yearSuffix = e.yearSuffixFor(ci.id)
		c.citationNumber = e.citationNumbers[ci.id]
		if e.numberWithinCitation {
			c.citationNumber = i + 1
		}
		if st != nil {
			c.firstRefNote = st.firstNote[ci.id]
		}
		if ci.firstRefNote > 0 {
			c.firstRefNote = ci.firstRefNote
		}
		var r *rt
		if ci.authorOnly {
			r = e.renderAuthorPart(c, c.layout)
		} else {
			r = joinRT(c.renderKids(c.layout), "")
		}
		c.settleOwnQuotes(r)
		if r == nil || r.empty() {
			continue
		}
		if st != nil {
			st.recordItem(ci, cit.noteIndex)
		}
		text := r.plain()
		noAuthor := ""
		var noAuthorRT *rt
		if !ci.authorOnly && citeNode.attr("collapse") != "" {
			c2 := e.newCtx(it, "citation")
			c2.cite = &ci
			c2.noteIndex = cit.noteIndex
			c2.position = pos
			c2.nearNote = near
			c2.suppressAuthor = true
			c2.yearSuffix = c.yearSuffix
			c2.citationNumber = c.citationNumber
			e.strictNoNames = true
			r2 := joinRT(c2.renderKids(c2.layout), "")
			e.strictNoNames = false
			c2.settleOwnQuotes(r2)
			if r2 != nil {
				noAuthor = r2.plain()
				noAuthorRT = r2
			}
		}
		if ci.prefix != "" {
			pre := parseRichText(citationPrefixAffix(ci.prefix))
			preText := ""
			if pre != nil {
				preText = pre.plain()
			}
			r = concat(pre, r)
			text = preText + text
			if noAuthorRT != nil {
				noAuthorRT = concat(parseRichText(citationPrefixAffix(ci.prefix)), noAuthorRT)
				noAuthor = preText + noAuthor
			}
		}
		if ci.suffix != "" {
			suf := parseRichText(citationSuffixAffix(ci.suffix))
			sufText := ""
			if suf != nil {
				sufText = suf.plain()
			}
			r = concat(r, suf)
			text = text + sufText
			if noAuthorRT != nil {
				noAuthorRT = concat(noAuthorRT, parseRichText(citationSuffixAffix(ci.suffix)))
				noAuthor = noAuthor + sufText
			}
		}
		author := ""
		if !ci.authorOnly && citeNode.attr("cite-group-delimiter") != "" && citeNode.attr("collapse") == "" {
			author = e.citationAuthorString(it)
		}
		rendered = append(rendered, renderedItem{
			ci:         ci,
			rt:         r,
			noAuthorRT: noAuthorRT,
			text:       text,
			noAuthor:   noAuthor,
			author:     author,
			number:     c.citationNumber,
			suffix:     c.yearSuffix,
			layout:     c.layout,
		})
	}
	joined := e.collapseCluster(citeNode, rendered, st)
	if len(rendered) > 0 {
		layout = layout.withAttr("suffix", rendered[len(rendered)-1].layout.attr("suffix"))
	}
	if joined == nil {
		onlyAuthor := len(items) > 0
		for _, ci := range items {
			if !ci.authorOnly {
				onlyAuthor = false
				break
			}
		}
		if !onlyAuthor && len(items) > 0 {
			c := e.newCtx(nil, "citation")
			r := c.finish(layout, txt("[CSL STYLE ERROR: reference with no printed form.]"))
			if r != nil {
				typographicTree(r, e.loc)
				return r.render(formatByName(e.formatName))
			}
			return "[CSL STYLE ERROR: reference with no printed form.]"
		}
		return "[NO_PRINTED_FORM]"
	}
	c := e.newCtx(nil, "citation")
	c.cite = nil
	allAuthorOnly := len(rendered) > 0
	for _, ri := range rendered {
		if !ri.ci.authorOnly {
			allAuthorOnly = false
			break
		}
	}
	var inner *rt
	if allAuthorOnly {
		prefix, hasPrefix := layout.attrs["prefix"]
		suffix, hasSuffix := layout.attrs["suffix"]
		delete(layout.attrs, "prefix")
		delete(layout.attrs, "suffix")
		inner = c.finish(layout, joined)
		if hasPrefix {
			layout.attrs["prefix"] = prefix
		}
		if hasSuffix {
			layout.attrs["suffix"] = suffix
		}
	} else {
		inner = c.finish(layout, joined)
	}
	typographicTree(inner, e.loc)
	if e.style.isNote() {
		capitalizeLeadingTerm(inner, e.loc)
	}
	if st != nil {
		st.recordCluster(rendered, cit.noteIndex)
	}
	return inner.render(e.outFormat())
}

func splitAuthorYear(text, noAuthor string) (string, string) {
	if noAuthor == "" {
		return "", text
	}
	if strings.HasSuffix(text, noAuthor) {
		return text[:len(text)-len(noAuthor)], noAuthor
	}
	i := 0
	for i < len(text) && i < len(noAuthor) && text[i] == noAuthor[i] {
		i++
	}
	j := 0
	for j < len(text)-i && j < len(noAuthor)-i && text[len(text)-1-j] == noAuthor[len(noAuthor)-1-j] {
		j++
	}
	return text[i : len(text)-j], noAuthor[i : len(noAuthor)-j]
}

func (e *engine) collapseCluster(citeNode *node, items []renderedItem, st *docState) *rt {
	if len(items) == 0 {
		return nil
	}
	layout := e.citationLayout()
	layoutDelim := layout.attr("delimiter")
	mode := citeNode.attr("collapse")
	afterCollapse := citeNode.attr("after-collapse-delimiter")
	citeGroupDelim := citeNode.attr("cite-group-delimiter")
	yearSuffixDelim := citeNode.attr("year-suffix-delimiter")
	if yearSuffixDelim == "" {
		yearSuffixDelim = layoutDelim
		if citeGroupDelim != "" {
			yearSuffixDelim = citeGroupDelim
		}
	}
	rangeDelim := "\u2013"
	if v, ok := e.loc.term("citation-range-delimiter", "long", false); ok && v != "" {
		rangeDelim = v
	}
	switch mode {
	case "citation-number":
		var parts []*rt
		for i := 0; i < len(items); {
			j := i
			if items[i].ci.prefix == "" && items[i].ci.suffix == "" && items[i].ci.locator == "" {
				for j+1 < len(items) && items[j+1].ci.prefix == "" && items[j+1].ci.suffix == "" &&
					items[j+1].ci.locator == "" && items[j+1].number == items[j].number+1 {
					j++
				}
			}
			if j-i >= 2 {
				e.attachCiteLink(items[i].rt, items[i].ci.id, st)
				dash := txt(rangeDelim)
				for k := i + 1; k < j; k++ {
					e.attachHiddenCiteBookmark(dash, items[k].ci.id, st)
				}
				e.attachCiteLink(items[j].rt, items[j].ci.id, st)
				parts = append(parts, concat(items[i].rt, dash, items[j].rt))
				i = j + 1
				continue
			}
			e.attachCiteLink(items[i].rt, items[i].ci.id, st)
			parts = append(parts, items[i].rt)
			i++
		}
		return joinRT(parts, layoutDelim)
	case "year", "year-suffix", "year-suffix-ranged":
		groupDelim := layoutDelim
		if mode == "year" {
			if d := e.collapseInnerDelimiter(layout); d != "" {
				groupDelim = d
			}
		}
		if e.style.class != "note" && !e.usesCitationNumber() {
			groupDelim = ", "
		}
		if citeGroupDelim != "" {
			groupDelim = citeGroupDelim
		}
		return e.collapseYear(items, mode, layoutDelim, groupDelim, afterCollapse, citeGroupDelim, yearSuffixDelim, rangeDelim, st)
	}
	var parts []*rt
	for i, it := range items {
		if i > 0 {
			prev := items[i-1]
			skip := false
			if prev.ci.suffix != "" && endsWithPunct(prev.ci.suffix) {
				skip = true
				last := prev.ci.suffix[len(prev.ci.suffix)-1]
				if last == ',' || last == ';' || last == ':' {
					parts = append(parts, txt(" "))
				}
			}
			if it.ci.prefix != "" && startsWithPunct(it.ci.prefix) {
				skip = true
			}
			if !skip {
				d := layoutDelim
				if own := prev.layout.attr("delimiter"); own != "" {
					d = own
				}
				if citeGroupDelim != "" && prev.author != "" && it.author == prev.author {
					d = citeGroupDelim
				}
				parts = append(parts, txt(d))
			}
		}
		e.attachCiteLink(it.rt, it.ci.id, st)
		parts = append(parts, it.rt)
	}
	return joinRT(parts, "")
}

func capitalizeLeadingTerm(r *rt, loc *localeSet) {
	var leaves []leafRef
	collectLeaves(r, &leaves)
	prev := ""
	for _, lf := range leaves {
		text := lf.leaf.text
		if strings.TrimSpace(text) == "" {
			prev += text
			continue
		}
		if lf.leaf.isTerm && sentenceStartAfter(prev) {
			rs := []rune(text)
			idx := 0
			for idx < len(rs) && isSpaceRune(rs[idx]) {
				idx++
			}
			if idx < len(rs) {
				rs[idx] = unicode.ToUpper(rs[idx])
				lf.leaf.text = string(rs)
			}
		}
		prev += lf.leaf.text
	}
}

func sentenceStartAfter(prefix string) bool {
	openStripped := strings.TrimLeft(prefix, "([{\"'“‘«\u202f\u00a0 ")
	if openStripped == "" {
		return true
	}
	trimmed := strings.TrimRight(prefix, "\"'\u201d\u2019\u00bb\u202f\u00a0 ")
	if trimmed == "" {
		return true
	}
	rs := []rune(trimmed)
	last := rs[len(rs)-1]
	if strings.ContainsRune(".!?", last) && strings.Contains(trimmed, " ") && strings.HasSuffix(prefix, " ") {
		return true
	}
	return false
}

func endsWithPunct(s string) bool {
	if s == "" {
		return false
	}
	c := s[len(s)-1]
	return strings.ContainsRune(",;:.!?", rune(c))
}

func startsWithPunct(s string) bool {
	if s == "" {
		return false
	}
	return strings.ContainsRune(",;:.!?", rune(s[0]))
}

func (e *engine) subtreeHas(n *node, want string, depth int) bool {
	if n == nil || depth > 6 {
		return false
	}
	if n.name == want {
		return true
	}
	if n.name == "text" {
		if m := n.attr("macro"); m != "" {
			return e.subtreeHas(e.style.macros[m], want, depth+1)
		}
	}
	if n.name == "macro" {
		for _, k := range n.kids {
			if e.subtreeHas(k, want, depth+1) {
				return true
			}
		}
		return false
	}
	for _, k := range n.kids {
		if e.subtreeHas(k, want, depth+1) {
			return true
		}
	}
	return false
}

func (e *engine) subtreeHasNames(n *node, depth int) bool {
	if n == nil || depth > 24 {
		return false
	}
	if n.name == "names" {
		return true
	}
	if n.name == "text" {
		if m := n.attr("macro"); m != "" {
			return e.subtreeHasNames(e.style.macros[m], depth+1)
		}
	}
	for _, k := range n.kids {
		if e.subtreeHasNames(k, depth+1) {
			return true
		}
	}
	return false
}

func (e *engine) collapseInnerDelimiter(layout *node) string {
	var walk func(n *node, depth int) string
	walk = func(n *node, depth int) string {
		if n == nil || depth > 24 {
			return ""
		}
		if n.name == "group" {
			if d := n.attr("delimiter"); d != "" && strings.TrimSpace(d) != "" && e.subtreeHasNames(n, 0) {
				return d
			}
		}
		for _, k := range n.kids {
			if d := walk(k, depth+1); d != "" {
				return d
			}
		}
		return ""
	}
	return walk(layout, 0)
}

func (e *engine) collapseYear(items []renderedItem, mode, layoutDelim, innerDelim, afterCollapse, citeGroupDelim, yearSuffixDelim, rangeDelim string, st *docState) *rt {
	authorOf := func(it renderedItem) string {
		if it.noAuthor == "" {
			return strings.TrimSpace(it.text)
		}
		a, _ := splitAuthorYear(it.text, it.noAuthor)
		return strings.TrimSpace(a)
	}
	var groups [][]renderedItem
	for _, it := range items {
		if len(groups) > 0 {
			prev := groups[len(groups)-1][0]
			if authorOf(it) == authorOf(prev) {
				groups[len(groups)-1] = append(groups[len(groups)-1], it)
				continue
			}
		}
		groups = append(groups, []renderedItem{it})
	}
	delimFor := func(prev renderedItem, prevCollapsed, curCollapsed bool) string {
		if afterCollapse != "" {
			if prev.ci.locator != "" {
				return afterCollapse
			}
			if prevCollapsed && !curCollapsed {
				return afterCollapse
			}
			if !prevCollapsed && !curCollapsed && mode != "year-suffix" && mode != "year-suffix-ranged" {
				return afterCollapse
			}
			return layoutDelim
		}
		if curCollapsed {
			return innerDelim
		}
		return layoutDelim
	}
	var out []*rt
	prevItem := renderedItem{}
	prevCollapsed := false
	havePrev := false
	for _, group := range groups {
		if len(group) == 1 {
			if havePrev {
				out = append(out, txt(delimFor(prevItem, prevCollapsed, false)))
			}
			e.attachCiteLink(group[0].rt, group[0].ci.id, st)
			out = append(out, group[0].rt)
			prevItem, prevCollapsed, havePrev = group[0], false, true
			continue
		}
		if mode == "year" {
			if havePrev {
				out = append(out, txt(delimFor(prevItem, prevCollapsed, false)))
			}
			e.attachCiteLink(group[0].rt, group[0].ci.id, st)
			out = append(out, group[0].rt)
			prevItem, prevCollapsed, havePrev = group[0], false, true
			for _, it := range group[1:] {
				if it.noAuthor == "" && strings.TrimSpace(it.ci.locator) == "" && it.ci.suffix == "" {
					e.attachHiddenCiteBookmark(group[0].rt, it.ci.id, st)
					continue
				}
				d := delimFor(prevItem, prevCollapsed, true)
				if it.noAuthorRT != nil {
					e.attachCiteLink(it.noAuthorRT, it.ci.id, st)
					out = append(out, txt(d), it.noAuthorRT)
				} else {
					_, year := splitAuthorYear(it.text, it.noAuthor)
					yn := txt(year)
					e.attachCiteLink(yn, it.ci.id, st)
					out = append(out, txt(d), yn)
				}
				prevItem, prevCollapsed = it, true
			}
			continue
		}
		yearKey := func(it renderedItem) string {
			k := it.noAuthor
			if it.suffix != "" && strings.HasSuffix(k, it.suffix) {
				k = k[:len(k)-len(it.suffix)]
			}
			return k
		}
		var subs [][]renderedItem
		for _, it := range group {
			if len(subs) > 0 && yearKey(it) == yearKey(subs[len(subs)-1][0]) {
				subs[len(subs)-1] = append(subs[len(subs)-1], it)
				continue
			}
			subs = append(subs, []renderedItem{it})
		}
		for si, sub := range subs {
			if si == 0 {
				if havePrev {
					out = append(out, txt(delimFor(prevItem, prevCollapsed, false)))
				}
				e.attachCiteLink(sub[0].rt, sub[0].ci.id, st)
				out = append(out, sub[0].rt)
			} else {
				out = append(out, txt(delimFor(prevItem, true, true)))
				if sub[0].noAuthorRT != nil {
					e.attachCiteLink(sub[0].noAuthorRT, sub[0].ci.id, st)
					out = append(out, sub[0].noAuthorRT)
				} else {
					yn := txt(sub[0].noAuthor)
					e.attachCiteLink(yn, sub[0].ci.id, st)
					out = append(out, yn)
				}
			}
			prevItem, prevCollapsed, havePrev = sub[len(sub)-1], true, true
			if len(sub) < 2 {
				continue
			}
			for i := 1; i < len(sub); {
				j := i
				if mode == "year-suffix-ranged" {
					for j+1 < len(sub) && len(sub[j+1].suffix) == 1 && len(sub[j].suffix) == 1 &&
						sub[j+1].suffix[0] == sub[j].suffix[0]+1 {
						j++
					}
				}
				if j > i {
					contiguous := i == 1 && len(sub[0].suffix) == 1 && len(sub[1].suffix) == 1 &&
						sub[1].suffix[0] == sub[0].suffix[0]+1
					if contiguous {
						dash := txt(rangeDelim)
						for k := 1; k < j; k++ {
							e.attachHiddenCiteBookmark(dash, sub[k].ci.id, st)
						}
						endNode := txt(sub[j].suffix)
						e.attachCiteLink(endNode, sub[j].ci.id, st)
						out = append(out, dash, endNode)
					} else {
						startNode := txt(sub[i].suffix)
						e.attachCiteLink(startNode, sub[i].ci.id, st)
						dash := txt(rangeDelim)
						for k := i + 1; k < j; k++ {
							e.attachHiddenCiteBookmark(dash, sub[k].ci.id, st)
						}
						endNode := txt(sub[j].suffix)
						e.attachCiteLink(endNode, sub[j].ci.id, st)
						out = append(out, txt(yearSuffixDelim), startNode, dash, endNode)
					}
					i = j + 1
					continue
				}
				sufNode := txt(sub[i].suffix)
				e.attachCiteLink(sufNode, sub[i].ci.id, st)
				out = append(out, txt(yearSuffixDelim), sufNode)
				i++
			}
		}
	}
	return joinRT(out, "")
}

func allConsecutiveSuffixes(group []renderedItem) bool {
	for i := 1; i < len(group); i++ {
		if len(group[i].suffix) != 1 || len(group[i-1].suffix) != 1 {
			return false
		}
		if group[i].suffix[0] != group[i-1].suffix[0]+1 {
			return false
		}
	}
	return true
}

func (e *engine) renderAuthorPart(c *ctx, layout *node) *rt {
	if c.it == nil {
		return nil
	}
	c.authorOnly = true
	c.authorRendered = false
	r := joinRT(c.renderKids(layout), "")
	c.authorOnly = false
	if r == nil || !c.authorRendered {
		return nil
	}
	return r
}

func trimTrailingSpaceRT(r *rt) *rt {
	if r == nil {
		return nil
	}
	if r.text != "" {
		r.text = strings.TrimRight(r.text, " ")
		return r
	}
	for i := len(r.kids) - 1; i >= 0; i-- {
		k := r.kids[i]
		if k.empty() {
			r.kids = append(r.kids[:i], r.kids[i+1:]...)
			continue
		}
		trimTrailingSpaceRT(k)
		break
	}
	if len(r.kids) == 0 && r.text == "" {
		return nil
	}
	return r
}

func trimSubtreeText(r *rt, n int) *rt {
	if r == nil {
		return nil
	}
	if r.text != "" {
		if len(r.text) <= n {
			left := n - len(r.text)
			_ = left
			return nil
		}
		return &rt{text: r.text[:len(r.text)-n], deco: r.deco, display: r.display}
	}
	kids := make([]*rt, len(r.kids))
	copy(kids, r.kids)
	total := len(r.plain())
	excess := total - n
	var out []*rt
	for i := len(kids) - 1; i >= 0; i-- {
		k := kids[i]
		kl := len(k.plain())
		if excess <= 0 {
			out = append([]*rt{k}, out...)
			continue
		}
		if kl <= excess {
			excess -= kl
			continue
		}
		if t := trimSubtreeText(k, excess); t != nil {
			out = append([]*rt{t}, out...)
		}
		excess = 0
	}
	if len(out) == 0 {
		return nil
	}
	return &rt{kids: out, deco: r.deco, display: r.display}
}

func (c *ctx) renderAuthorOnly(layout *node) *rt {
	var out []*rt
	var walk func(n *node) bool
	walk = func(n *node) bool {
		for _, k := range n.kids {
			switch k.name {
			case "names":
				if r := c.renderNode(k); r != nil && !r.empty() {
					out = append(out, r)
					return true
				}
			case "text":
				if k.attr("macro") != "" {
					if r := c.renderNode(k); r != nil && !r.empty() {
						out = append(out, r)
						return true
					}
				}
			case "group", "choose", "if", "else-if", "else", "date":
				if walk(k) {
					return true
				}
			}
		}
		return false
	}
	if !walk(layout) {
		return nil
	}
	return joinRT(out, "")
}

func (e *engine) sortCiteItems(items []citeItem, sortNode *node) []citeItem {
	keys := sortNode.kidsNamed("key")
	if len(keys) == 0 {
		return items
	}
	type pair struct {
		item   citeItem
		keys   []string
		dirs   []bool
		author string
	}
	grouped := e.groupedCitationSort()
	groupedDesc := keys[0].attr("sort") == "descending"
	pairs := make([]pair, 0, len(items))
	for _, ci := range items {
		it := e.items[ci.id]
		if it == nil {
			continue
		}
		p := pair{item: ci}
		if grouped {
			p.author = e.citationAuthorString(it)
			p.keys = append(p.keys, p.author)
			p.dirs = append(p.dirs, groupedDesc)
		}
		for _, kn := range keys {
			desc := kn.attr("sort") == "descending"
			if kn.attr("variable") == "citation-number" {
				n := e.citationNumbers[ci.id]
				p.keys = append(p.keys, padNumber(n))
				p.dirs = append(p.dirs, desc)
				continue
			}
			key := &ci
			p.keys = append(p.keys, e.sortKeyValueFor(it, key, "citation", kn))
			p.dirs = append(p.dirs, desc)
			if v := kn.attr("variable"); v != "" && dateVariables[v] {
				suffix := e.yearSuffixFor(it.id)
				if suffix == "" {
					suffix = "0"
				}
				p.keys = append(p.keys, suffix)
				p.dirs = append(p.dirs, desc)
			}
		}
		pairs = append(pairs, p)
	}
	cmp := func(a, b pair) int {
		for i := range a.keys {
			r := e.compareSortKeys(a.keys[i], b.keys[i], a.dirs[i])
			if r != 0 {
				return r
			}
		}
		return e.compareSeq(a.item, b.item)
	}
	stableSort(pairs, cmp)
	if grouped {
		lastAuthor, groupKey, seen := "", "", false
		for i := range pairs {
			if !seen || pairs[i].author != lastAuthor {
				lastAuthor, seen = pairs[i].author, true
				groupKey = ""
				if len(pairs[i].keys) > 1 {
					groupKey = pairs[i].keys[1]
				}
			}
			pairs[i].keys[0] = groupKey + strconv.Itoa(i)
		}
		stableSort(pairs, cmp)
	}
	out := make([]citeItem, len(pairs))
	for i, p := range pairs {
		out[i] = p.item
	}
	for _, ci := range items {
		if e.items[ci.id] == nil {
			out = append(out, ci)
		}
	}
	return out
}

func (e *engine) citationSeq(id string) (int, bool) {
	if e.seqIndex == nil || e.seqGen != e.itemGen {
		idx := make(map[string]int, len(e.order))
		for i, oid := range e.order {
			idx[oid] = i
		}
		e.seqIndex = idx
		e.seqGen = e.itemGen
	}
	v, ok := e.seqIndex[id]
	return v, ok
}

func (e *engine) compareSeq(a, b citeItem) int {
	sa, oka := e.citationSeq(a.id)
	sb, okb := e.citationSeq(b.id)
	if !oka || !okb || sa == sb {
		return 0
	}
	if sa < sb {
		return -1
	}
	return 1
}

func (e *engine) groupedCitationSort() bool {
	cn := e.style.citation
	if cn == nil {
		return false
	}
	if e.style.class == "in-text" && cn.attr("collapse") != "" {
		return true
	}
	if cn.attr("cite-group-delimiter") == "" {
		return false
	}
	return !e.usesCitationNumber() && !e.citationTracksPosition()
}

func (e *engine) citationTracksPosition() bool {
	c := &ctx{e: e, loc: e.loc, area: "citation", areaNode: e.style.citation}
	var scan func(n *node, depth int) bool
	scan = func(n *node, depth int) bool {
		if n == nil || depth > 24 {
			return false
		}
		for _, pair := range [][2]string{
			{"et-al-subsequent-min", "et-al-min"},
			{"et-al-subsequent-use-first", "et-al-use-first"},
		} {
			if v := c.option(n, pair[0]); v != "" && v != c.option(n, pair[1]) {
				return true
			}
		}
		if n.name == "text" && n.attr("macro") != "" {
			if scan(e.style.macros[n.attr("macro")], depth+1) {
				return true
			}
		}
		for _, k := range n.kids {
			if scan(k, depth+1) {
				return true
			}
		}
		return false
	}
	return scan(e.style.citation, 0)
}

func (e *engine) citationAuthorString(it *item) string {
	if it == nil {
		return ""
	}
	var captured string
	c := e.newCtx(it, "citation")
	c.nameCapture = &captured
	if c.layout == nil {
		return ""
	}
	c.renderKids(c.layout)
	if captured == "" {
		return ""
	}
	return formatByName(e.formatName).escape(captured)
}

func (e *engine) sortKeyValueFor(it *item, ci *citeItem, area string, kn *node) string {
	old := e.sortCite
	e.sortCite = ci
	defer func() { e.sortCite = old }()
	return e.sortKeyValue(it, area, kn)
}

func padNumber(n int) string {
	s := strconv.Itoa(n)
	for len(s) < 8 {
		s = "0" + s
	}
	return s
}

func stableSort[T any](s []T, cmp func(a, b T) int) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && cmp(s[j-1], s[j]) > 0; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

func (e *engine) positionFor(id string) int {
	return posFirst
}

func (e *engine) yearSuffixFor(id string) string {
	if e.disambig != nil {
		if s := e.disambig.yearSuffix(id); s != "" {
			return s
		}
	}
	if e.yearSuffix == nil {
		return ""
	}
	return e.yearSuffix[id]
}

func (e *engine) citationList(ids []string) string {
	f := formatByName(e.formatName)
	var citations []string
	e.numberWithinCitation = true
	e.previewEmptyError = true
	for _, id := range ids {
		text := e.citationText(&citationCluster{items: []citeItem{{id: id}}})
		citations = append(citations, text)
	}
	e.numberWithinCitation = false
	e.previewEmptyError = false
	styleClass := e.style.class
	if styleClass == "note" {
		switch f.name {
		case "html":
			out := "<ol>\n\t<li>"
			for i, c := range citations {
				if i > 0 {
					out += "</li>\n\t<li>"
				}
				out += c
			}
			return out + "</li>\n</ol>"
		case "text":
			out := ""
			for i, c := range citations {
				out += strconv.Itoa(i+1) + ". " + c + "\r\n"
			}
			return out
		default:
			out := "{\\rtf \n{\\*\\listtable{\\list\\listtemplateid1\\listhybrid{\\listlevel\\levelnfc0\\levelnfcn0\\leveljc0\\leveljcn0\\levelfollow0\\levelstartat1\\levelspace360\\levelindent0{\\*\\levelmarker \\{decimal\\}.}{\\leveltext\\leveltemplateid1\\'02\\'00.;}{\\levelnumbers\\'01;}\\fi-360\\li720\\lin720 }{\\listname ;}\\listid1}}\n{\\*\\listoverridetable{\\listoverride\\listid1\\listoverridecount0\\ls1}}\n\\tx720\\li720\\fi-480\\ls1\\ilvl0\n"
			for i, c := range citations {
				out += "{\\listtext " + strconv.Itoa(i+1) + ".\t}" + c + "\\\n"
			}
			return out + "}"
		}
	}
	switch f.name {
	case "html":
		out := ""
		for i, c := range citations {
			if i > 0 {
				out += "<br />"
			}
			out += c
		}
		return out
	case "text":
		out := ""
		for i, c := range citations {
			if i > 0 {
				out += "\r\n"
			}
			out += c
		}
		return out
	}
	out := "<\\rtf \n"
	for i, c := range citations {
		if i > 0 {
			out += "\\\n"
		}
		out += c
	}
	return out + "\n}"
}
