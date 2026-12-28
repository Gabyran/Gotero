package csl

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	reNameSpecial     = regexp.MustCompile(`[-0-9a-zA-Z\x{0e01}-\x{0e5b}\x{00c0}-\x{017f}\x{0370}-\x{03ff}\x{0400}-\x{052f}\x{0590}-\x{05d4}\x{05d6}-\x{05ff}\x{1f00}-\x{1fff}\x{0600}-\x{06ff}]`)
	reStartsWithRoman = regexp.MustCompile(`^[&a-zA-Z\x{00c0}-\x{017f}\x{0370}-\x{03ff}\x{0400}-\x{052f}\x{0590}-\x{05d4}\x{05d6}-\x{05ff}\x{1f00}-\x{1fff}\x{0600}-\x{06ff}\x{200c}\x{200d}\x{200e}\x{0218}\x{0219}\x{021a}\x{021b}\x{202a}-\x{202e}]`)
	reSpaces          = regexp.MustCompile(`\s+`)
	reAroundHyphen    = regexp.MustCompile(`\s*\-\s*`)
	reHyphenLower     = regexp.MustCompile(`-([a-z])`)
	reTrailingSpace   = regexp.MustCompile(`[\t\n\v\f\r \x{feff}\x{00a0}]+$`)
	reInitialEnd      = regexp.MustCompile(`([A-Z\x{00c0}-\x{017f}\x{0400}-\x{042f}])([a-zA-Z\x{00c0}-\x{017f}\x{0400}-\x{052f}]*)(\.)*`)
	reLeadingTags     = regexp.MustCompile(`^(?:<[^>]+>)*`)
	reNoDotEnd        = regexp.MustCompile(`[^.]+$`)
	reHyphenLower2    = regexp.MustCompile(`\x{2013}([a-z])`)
)

func hasRomanesque(s string) bool {
	return reNameSpecial.MatchString(s)
}

func startsRomanesque(s string) bool {
	return reStartsWithRoman.MatchString(s)
}

func (c *ctx) applyNodeDecor(n *node, r *rt) *rt {
	if r == nil || n == nil {
		return r
	}
	if tc := n.attr("text-case"); tc != "" {
		applyTextCase(r, tc, c.caseLang())
	}
	if n.boolAttr("strip-periods") {
		applyStripPeriods(r)
	}
	return c.applyDecoFrom(len(c.decoStack), r, nodeDecoAttrs(n))
}

func (c *ctx) applyNameDecor(n *node, r *rt) *rt {
	if r == nil || n == nil {
		return r
	}
	if tc := n.attr("text-case"); tc != "" {
		applyTextCase(r, tc, c.caseLang())
	}
	if n.boolAttr("strip-periods") {
		applyStripPeriods(r)
	}
	return c.applyDecoFromNoFlip(len(c.decoStack), r, nodeDecoAttrs(n))
}

func hasDecoAttrs(n *node) bool {
	for _, d := range nodeDecoAttrs(n) {
		if d.val != "" {
			return true
		}
	}
	return false
}

func (c *ctx) nameOption(n *node, key string) string {
	return c.option(n, key)
}

func nameFormIsCount(n *node) bool {
	return n != nil && n.attr("form") == "count"
}

func (c *ctx) hasNameOption(n *node, key string) bool {
	if n != nil && n.has(key) {
		return true
	}
	for p := n; p != nil; p = p.parent {
		if p.name == "macro" {
			break
		}
		if p.has(key) {
			return true
		}
	}
	if c.areaNode != nil && c.areaNode.has(key) {
		return true
	}
	if c.e != nil && c.e.style != nil && c.e.style.root.has(key) {
		return true
	}
	return false
}

func (c *ctx) nameForm(n *node) string {
	if n != nil {
		if v := n.attr("form"); v != "" {
			return v
		}
	}
	if v := c.option(n, "name-form"); v != "" {
		return v
	}
	return "long"
}

func (c *ctx) nameDelimiter(n *node) string {
	if n != nil {
		if v := n.attr("delimiter"); v != "" {
			return v
		}
	}
	if v := c.option(n, "name-delimiter"); v != "" {
		return v
	}
	return ", "
}

func (c *ctx) nameOptionInt(n *node, key string) int {
	return c.optionInt(n, key)
}

func (c *ctx) renderNames(n *node) *rt {
	if c.it == nil {
		return nil
	}
	if c.e != nil && c.e.strictNoNames {
		return nil
	}
	nameNode := n.kid("name")
	substNode := n.kid("substitute")
	labelNode := n.kid("label")
	if nameNode == nil && c.subNameNode != nil {
		nameNode = c.subNameNode
	}
	if labelNode == nil && c.subLabelNode != nil && n.kid("name") == nil {
		labelNode = c.subLabelNode
	}
	var vars []string
	if v, ok := n.attrs["variable"]; ok {
		vars = splitList(v)
	}
	var lists []*rt
	fixAffixes := func(list *rt) *rt {
		if nameNode == nil || list == nil {
			return list
		}
		if p := nameNode.attr("prefix"); p != "" {
			list = concat(txt(p), list)
		}
		if sfx := nameNode.attr("suffix"); sfx != "" {
			sfx = adjustSuffix(list.plain(), sfx)
			if sfx != "" {
				list = concat(list, txt(sfx))
			}
		}
		return list
	}
	labelBefore := false
	if labelNode != nil {
		afterLabel := false
		for _, k := range n.kids {
			if k == labelNode {
				afterLabel = true
				continue
			}
			if afterLabel && (k.name == "name" || k.name == "institution") {
				labelBefore = true
				break
			}
		}
	}
	labelTerm := ""
	if len(vars) == 2 && labelNode != nil && nameNode != nil && !nameFormIsCount(nameNode) {
		pair := []string{vars[0], vars[1]}
		sort.Strings(pair)
		combined := pair[0] + pair[1]
		if v, ok := c.loc.term(combined, labelNode.attr("form"), false); ok && v != "" && c.sameNameSets(vars[0], vars[1]) {
			labelTerm = combined
		}
	}
	addLabel := func(v string, list *rt) *rt {
		list = fixAffixes(list)
		if labelNode == nil || c.sortKey {
			return list
		}
		lbl := c.renderNameLabel(n, labelNode, v, labelTerm)
		if lbl == nil || lbl.empty() {
			return list
		}
		if list == nil || list.empty() {
			return lbl
		}
		if labelBefore {
			return joinRT([]*rt{lbl, list}, "")
		}
		return joinRT([]*rt{list, lbl}, "")
	}
	total := 0
	suppressed := false
	hadNames := false
	substituted := false
	substitutedNames := false
	for _, v := range vars {
		if c.usedNames[v] {
			continue
		}
		if c.substitute {
			c.usedNames[v] = true
		}
		names := c.it.names[v]
		if len(names) == 0 {
			continue
		}
		hadNames = true
		if c.suppressAuthor && (v == "author" || v == "container-author") {
			c.usedNames[v] = true
			c.markVar(true)
			continue
		}
		if nameNode != nil && nameFormIsCount(nameNode) {
			total += c.shownNameCount(nameNode, len(names))
			continue
		}
		lst := c.renderNameList(n, nameNode, names, v)
		if lst == nil || lst.empty() {
			continue
		}
		lists = append(lists, addLabel(v, lst))
		if labelTerm != "" {
			break
		}
	}
	if len(lists) == 0 && !suppressed && !hadNames && substNode != nil && !c.substitute {
		c.substitute = true
		substituted = true
		oldName, oldLabel := c.subNameNode, c.subLabelNode
		c.subNameNode, c.subLabelNode = nameNode, labelNode
		for _, ch := range substNode.kids {
			if c.suppressAuthor && ch.name == "names" {
				for _, v := range splitList(ch.attr("variable")) {
					if v == "author" || v == "container-author" {
						return nil
					}
				}
			}
			hasVars := false
			wasUsed := false
			if ch.name == "names" {
				for _, v := range splitList(ch.attr("variable")) {
					if len(c.it.names[v]) > 0 {
						hasVars = true
					}
					if c.usedNames[v] {
						wasUsed = true
					}
				}
			}
			r := c.renderNode(ch)
			if r != nil && !r.empty() {
				substitutedNames = ch.name == "names"
				if ch.name == "text" {
					if name := ch.attr("macro"); name != "" {
						if c.usedMacros == nil {
							c.usedMacros = map[string]bool{}
						}
						c.usedMacros[name] = true
					}
				}
				lists = append(lists, r)
				break
			}
			if ch.name == "text" && ch.attr("term") != "" {
				if _, ok := c.loc.term(ch.attr("term"), ch.attr("form"), ch.attr("plural") == "true"); ok {
					break
				}
			}
			if hasVars {
				suppressedOnly := wasUsed
				for _, v := range splitList(ch.attr("variable")) {
					if !c.usedNames[v] {
						suppressedOnly = false
						break
					}
				}
				if !wasUsed {
					suppressedOnly = false
				}
				if !suppressedOnly {
					break
				}
			}
		}
		c.subNameNode, c.subLabelNode = oldName, oldLabel
		c.substitute = false
	}
	if nameNode != nil && nameFormIsCount(nameNode) {
		if len(lists) > 0 {
			c.markVar(true)
			return c.finish(n, joinRT(lists, ""))
		}
		if total == 0 {
			c.markVar(false)
			return nil
		}
		c.markVar(true)
		return c.finish(n, txt(itoa(total)))
	}
	if len(lists) == 0 {
		c.markVar(false)
		return nil
	}
	c.markVar(true)
	namesDelim := n.attr("delimiter")
	if !n.has("delimiter") {
		namesDelim = c.option(n, "names-delimiter")
	}
	inner := joinRT(lists, namesDelim)
	if substituted && !substitutedNames && c.bibSub != nil && !c.bibSubDone && !c.sortKey && inner != nil {
		c.bibSubDone = true
		st := c.bibSub
		s := inner.plain()
		prev := st.prevRendered
		st.prevRendered = s
		st.prevShown = []string{s}
		if s != "" && s == prev {
			if st.substitute == "" {
				c.markVar(false)
				return nil
			}
			inner = txt(st.substitute)
		}
	}
	if c.nameCapture != nil {
		if s := inner.plain(); s != "" {
			*c.nameCapture = s
		}
	}
	var out *rt
	if substituted && !substitutedNames {
		out = c.finishAffix(n, inner, "", "")
	} else {
		out = c.finish(n, inner)
	}
	if c.authorOnly && out != nil && !out.empty() {
		c.authorRendered = true
	}
	return out
}

func (c *ctx) renderNameLabel(n, labelNode *node, varName, termOverride string) *rt {
	plural := false
	termName := varName
	if termOverride != "" {
		termName = termOverride
	}
	if varName != "" {
		names := c.it.names[varName]
		plural = len(names) > 1
	} else {
		plural = true
	}
	if termName == "" {
		return nil
	}
	switch labelNode.attr("plural") {
	case "always":
		plural = true
	case "never":
		plural = false
	}
	val, ok := c.loc.term(termName, labelNode.attr("form"), plural)
	if !ok || val == "" {
		return nil
	}
	return c.finishTermLabel(labelNode, val)
}

func (c *ctx) renderNameList(n, nameNode *node, names []*nameValue, varName string) *rt {
	optNode := nameNode
	if optNode == nil {
		optNode = n
	}
	shownCount, useLast := c.nameLimits(optNode, len(names))
	shown := names
	etal := false
	if shownCount < len(names) {
		shown = names[:shownCount]
		if !useLast {
			etal = true
		}
	}
	if c.sortKey {
		list := shown
		if useLast {
			list = append(append([]*nameValue{}, shown...), names[len(names)-1])
		}
		var sortParts []*rt
		for i, nv := range list {
			sortParts = append(sortParts, c.renderOneName(n, nameNode, nv, i))
		}
		return joinRT(sortParts, c.nameDelimiter(optNode))
	}
	var parts []*rt
	var inverted []bool
	for i, nv := range shown {
		parts = append(parts, c.renderOneName(n, nameNode, nv, i))
		inverted = append(inverted, c.lastInverted)
	}
	lastLiteral := false
	if useLast {
		lastLiteral = names[len(names)-1].literal != ""
	} else if len(shown) > 0 {
		lastLiteral = shown[len(shown)-1].literal != ""
	}
	if c.bibSub != nil && !c.bibSubDone && !c.sortKey && len(parts) > 0 {
		c.bibSubDone = true
		st := c.bibSub
		curShown := make([]string, len(parts))
		for i, p := range parts {
			if p != nil {
				curShown[i] = p.plain()
			}
		}
		fullParts := make([]*rt, len(parts))
		for i, s := range curShown {
			fullParts[i] = txt(s)
		}
		var fullRT *rt
		if useLast {
			last := names[len(names)-1]
			lastRT := c.renderOneName(n, nameNode, last, len(names)-1)
			delim := c.nameDelimiter(optNode)
			fullRT = joinRT([]*rt{joinRT(fullParts, delim), txt(delim), txt("\u2026"), txt(" "), lastRT}, "")
		} else {
			fullRT = c.joinNames(n, nameNode, fullParts, inverted, etal, lastLiteral)
		}
		curRendered := ""
		if fullRT != nil {
			curRendered = fullRT.plain()
		}
		prevRendered, prevShown := st.prevRendered, st.prevShown
		st.prevRendered = curRendered
		st.prevShown = curShown
		matchedAll := curRendered != "" && curRendered == prevRendered
		switch st.rule {
		case "", "complete-all":
			if matchedAll {
				if st.substitute == "" {
					c.bibSubCleared = true
					return nil
				}
				return txt(st.substitute)
			}
		case "complete-each":
			if matchedAll {
				for i := range parts {
					parts[i] = txt(st.substitute)
				}
			}
		case "partial-each":
			for i := 0; i < len(parts) && i < len(prevShown); i++ {
				if curShown[i] == prevShown[i] {
					parts[i] = txt(st.substitute)
				} else {
					break
				}
			}
		case "partial-first":
			if len(parts) > 0 && len(prevShown) > 0 && curShown[0] == prevShown[0] {
				parts[0] = txt(st.substitute)
			}
		}
	}
	if useLast {
		last := names[len(names)-1]
		lastRT := c.renderOneName(n, nameNode, last, len(names)-1)
		delim := c.nameDelimiter(optNode)
		out := []*rt{joinRT(parts, delim), txt(delim), txt("\u2026"), txt(" "), lastRT}
		return joinRT(out, "")
	}
	return c.joinNames(n, nameNode, parts, inverted, etal, lastLiteral)
}

func (c *ctx) andTerm(optNode *node) (string, bool) {
	switch c.nameOption(optNode, "and") {
	case "text":
		v, _ := c.loc.term("and", "long", false)
		return v, true
	case "symbol":
		if c.e != nil && c.e.style != nil && strings.HasPrefix(c.e.style.version, "1.1m") {
			if v, ok := c.loc.term("and", "symbol", false); ok && v != "" {
				return v, true
			}
		}
		return "&", true
	}
	return "", false
}

func (c *ctx) joinNames(n, nameNode *node, parts []*rt, inverted []bool, etal bool, lastLiteral bool) *rt {
	if len(parts) == 0 {
		return nil
	}
	optNode := nameNode
	if optNode == nil {
		optNode = n
	}
	delim := c.nameDelimiter(optNode)
	if etal {
		etAlTerm := "et-al"
		etAlNode := nameNode.kid("et-al")
		if etAlNode == nil && nameNode != nil && nameNode.parent != nil {
			etAlNode = nameNode.parent.kid("et-al")
		}
		if etAlNode == nil {
			etAlNode = n.kid("et-al")
		}
		if etAlNode != nil && etAlNode.attr("term") != "" {
			etAlTerm = etAlNode.attr("term")
		}
		termText, ok := c.loc.term(etAlTerm, "long", false)
		if !ok {
			termText = "et al."
		}
		if termText == "" {
			return joinRT(parts, delim)
		}
		etRt := txt(termText)
		if etAlNode != nil {
			etRt = c.applyNodeDecor(etAlNode, etRt)
		}
		prefixSingle := " "
		prefixMultiple := delim
		switch c.nameOption(optNode, "delimiter-precedes-et-al") {
		case "always":
			prefixSingle = delim
		case "never":
			prefixMultiple = " "
		case "after-inverted-name":
			prefixSingle = delim
			prefixMultiple = " "
		}
		if !startsRomanesque(termText) {
			if prefixSingle == " " {
				prefixSingle = ""
			}
			if prefixMultiple == " " {
				prefixMultiple = ""
			}
		}
		prefix := prefixSingle
		if len(parts) > 1 {
			prefix = prefixMultiple
		}
		out := []*rt{joinRT(parts, delim), txt(prefix), etRt}
		joined := joinRT(out, "")
		if etAlNode != nil && hasDecoAttrs(etAlNode) {
			joined = c.applyDecoFrom(len(c.decoStack), joined, nodeDecoAttrs(nameNode))
		}
		return joined
	}
	andText, hasAnd := c.andTerm(optNode)
	if !hasAnd || len(parts) == 1 {
		return joinRT(parts, delim)
	}
	prefixSingle := " "
	prefixMultiple := delim
	suffix := " "
	if !startsRomanesque(andText) {
		prefixSingle, prefixMultiple, suffix = "", "", ""
	}
	dpl := c.nameOption(optNode, "delimiter-precedes-last")
	switch dpl {
	case "always":
		prefixSingle = delim
	case "never":
		if prefixMultiple != "" {
			prefixMultiple = " "
		}
	case "after-inverted-name":
		if !lastLiteral {
			if prefixSingle != "" {
				prefixSingle = delim
			}
			if prefixMultiple != "" {
				prefixMultiple = " "
			}
		}
	}
	prefix := prefixSingle
	if len(parts) > 2 {
		prefix = prefixMultiple
	}
	if dpl == "after-inverted-name" && !lastLiteral && len(inverted) > 1 && inverted[len(inverted)-2] {
		prefix = delim
	}
	var out []*rt
	out = append(out, joinRT(parts[:len(parts)-1], delim))
	out = append(out, txt(prefix), txt(andText), txt(suffix), parts[len(parts)-1])
	return joinRT(out, "")
}

func (c *ctx) renderOneName(n, nameNode *node, nv *nameValue, index int) *rt {
	return c.renderOneNameInner(n, nameNode, nv, index)
}

func (c *ctx) renderOneNameInner(n, nameNode *node, nv *nameValue, index int) *rt {
	c.lastInverted = false
	optNode := nameNode
	if optNode == nil {
		optNode = n
	}
	form := c.nameForm(optNode)
	if nv.literal != "" {
		return c.applyNameDecor(nameNode, c.withAffixes(optNode, "family", c.namePart(optNode, "family", nv.literal, false)))
	}
	if form == "short" && !c.disambigHasGiven(nv, index) {
		fam := c.namePart(optNode, "family", nv.family, false)
		ndp := c.namePart(optNode, "family", nv.nonDroppingParticle, false)
		if c.sortKey {
			demote := ""
			if c.e != nil && c.e.style != nil {
				demote = c.e.style.demoteNonDroppingParticle
			}
			if demote == "" {
				demote = "display-and-sort"
			}
			if demote != "never" {
				return c.applyNameDecor(nameNode, concat(fam, txt(" "), ndp))
			}
		}
		var parts []*rt
		if ndp != nil {
			parts = append(parts, ndp)
			if fam != nil {
				last := ""
				if p := ndp.plain(); p != "" {
					last = p[len(p)-1:]
				}
				if last == "-" || last == "'" || last == "\u2019" || last == " " {
					return c.applyNameDecor(nameNode, concat(ndp, fam))
				}
				parts = append(parts, txt(" "))
			}
		}
		if fam != nil {
			parts = append(parts, fam)
		}
		return c.applyNameDecor(nameNode, joinRT(parts, ""))
	}
	language := c.it.field("language")
	romanesque := romanesqueLevel(nv, language)
	demote := ""
	if c.e != nil && c.e.style != nil {
		demote = c.e.style.demoteNonDroppingParticle
	}
	if demote == "" {
		demote = "display-and-sort"
	}
	given := c.givenName(optNode, nv, index)
	family := c.namePart(optNode, "family", nv.family, false)
	ndp := c.namePart(optNode, "family", nv.nonDroppingParticle, false)
	dp := c.namePart(optNode, "given", nv.droppingParticle, false)
	suffix := c.nameSuffix(optNode, nv)
	nbsp := " "
	if c.e != nil && c.e.loc != nil {
		switch langFamily(c.e.loc.primary) {
		case "fr", "ru", "cs":
			nbsp = "\u00a0"
		}
	}
	sortSep := c.nameOption(optNode, "sort-separator")
	if !c.hasNameOption(optNode, "sort-separator") {
		sortSep = ", "
	}
	suffixSep := " "
	if nv.commaSuffix {
		suffixSep = ", "
	}
	hyphenParticle := false
	if ndp != nil {
		p := ndp.plain()
		if p != "" {
			last := []rune(p)[len([]rune(p))-1]
			if last == '-' || last == '\'' || last == '\u2019' || last == ' ' {
				hyphenParticle = true
			}
		}
	}
	joinNDP := func(fam *rt) *rt {
		if ndp == nil {
			return fam
		}
		if hyphenParticle {
			return concat(ndp, fam)
		}
		return concat(ndp, txt(nbsp), fam)
	}
	var core *rt
	sep := suffixSep
	nameAsSortOrder := c.nameOption(optNode, "name-as-sort-order")
	switch {
	case romanesque == 0:
		core = concat(ndp, family, given)
	case romanesque == 1 || nv.staticOrdering:
		merged := joinNDP(family)
		if merged != nil && given != nil {
			core = concat(merged, txt(" "), given)
		} else if merged != nil {
			core = merged
		} else {
			core = given
		}
	case nv.reverseOrdering:
		merged := joinNDP(family)
		core = concat(given, txt(" "), merged)
	case c.sortKey:
		sep = sortSep
		if demote == "never" {
			merged := joinNDP(family)
			if dp != nil {
				merged = concat(merged, txt(" "), dp)
			}
			core = concat(merged, txt(sortSep), given)
		} else {
			second := concat(given, txt(" "), dp, txt(" "), ndp)
			core = concat(c.withAffixes(optNode, "family", family), txt(sortSep), second)
		}
	case nameAsSortOrder == "all" || (nameAsSortOrder == "first" && index == 0):
		c.lastInverted = true
		sep = sortSep
		if demote == "always" || demote == "display-and-sort" {
			second := given
			if dp != nil {
				second = concat(second, txt(" "), dp)
			}
			if ndp != nil {
				second = concat(second, txt(" "), ndp)
			}
			second = c.withAffixes(optNode, "given", second)
			first := c.withAffixes(optNode, "family", family)
			if second != nil {
				core = concat(first, txt(sortSep), second)
			} else {
				core = first
			}
		} else {
			first := c.withAffixes(optNode, "family", joinNDP(family))
			second := given
			if dp != nil {
				second = concat(second, txt(" "), dp)
			}
			second = c.withAffixes(optNode, "given", second)
			if second != nil {
				core = concat(first, txt(sortSep), second)
			} else {
				core = first
			}
		}
	default:
		if nv.droppingParticle != "" && nv.family != "" && nv.nonDroppingParticle == "" {
			r := []rune(nv.droppingParticle)
			last := r[len(r)-1]
			if (last == '\'' || last == '\u2019' || last == '-') && nv.droppingParticle != "de" {
				family = concat(dp, family)
				dp = nil
			}
		}
		var second *rt
		if hyphenParticle {
			second = concat(ndp, family)
		} else {
			second = joinNDP(family)
		}
		if dp != nil {
			second = concat(dp, txt(nbsp), second)
		}
		if second == nil {
			second = given
			given = nil
		} else {
			if suffix != nil {
				second = concat(second, txt(suffixSep), suffix)
				suffix = nil
			}
			second = c.withAffixes(optNode, "family", second)
		}
		given = c.withAffixes(optNode, "given", given)
		if given == nil {
			core = second
		} else {
			sp := " "
			if strings.HasSuffix(given.plain(), "\u00a0") {
				sp = ""
			}
			core = concat(given, txt(sp), second)
		}
	}
	if suffix != nil {
		core = concat(core, txt(sep), suffix)
	}
	return c.applyNameDecor(nameNode, core)
}

func (c *ctx) nameSuffix(optNode *node, nv *nameValue) *rt {
	if nv.suffix == "" {
		return nil
	}
	str := nv.suffix
	if c.hasNameOption(optNode, "initialize-with") {
		str = initializeWithStr(str, c.nameOption(optNode, "initialize-with"), true, true)
	}
	if np := c.namePartNode(optNode, "family"); np != nil && np.boolAttr("strip-periods") {
		str = strings.ReplaceAll(str, ".", "")
	}
	toSuffix := ""
	if strings.HasSuffix(str, ".") {
		str = strings.TrimSuffix(str, ".")
		toSuffix = "."
	}
	if str == "" && toSuffix == "" {
		return nil
	}
	r := txt(str)
	if toSuffix != "" {
		r = concat(r, txt(toSuffix))
	}
	return r
}

func (c *ctx) namePartNode(optNode *node, part string) *node {
	if optNode == nil || optNode.name != "name" {
		return nil
	}
	for _, k := range optNode.kidsNamed("name-part") {
		if k.attr("name") == part {
			return k
		}
	}
	return nil
}

func (c *ctx) withAffixes(optNode *node, part string, inner *rt) *rt {
	if inner == nil {
		return nil
	}
	np := c.namePartNode(optNode, part)
	if np == nil {
		return inner
	}
	var out []*rt
	if p := np.attr("prefix"); p != "" {
		out = append(out, txt(p))
	}
	out = append(out, inner)
	if s := np.attr("suffix"); s != "" {
		out = append(out, txt(s))
	}
	if len(out) == 1 {
		return inner
	}
	return concat(out...)
}

func (c *ctx) namePart(optNode *node, part, value string, affixes bool) *rt {
	if value == "" {
		return nil
	}
	r := parseRichText(value)
	if r == nil {
		r = txt(value)
	}
	var np *node
	if optNode != nil && optNode.name == "name" {
		for _, k := range optNode.kidsNamed("name-part") {
			if k.attr("name") == part {
				np = k
				break
			}
		}
	}
	if np != nil {
		if tc := np.attr("text-case"); tc != "" {
			applyTextCase(r, tc, c.caseLang())
		}
		if np.boolAttr("strip-periods") {
			applyStripPeriods(r)
		}
		r = c.applyDecoFrom(len(c.decoStack), r, nodeDecoAttrs(np))
	}
	if !affixes || np == nil {
		return r
	}
	var out []*rt
	if p := np.attr("prefix"); p != "" {
		out = append(out, txt(p))
	}
	out = append(out, r)
	if s := np.attr("suffix"); s != "" {
		out = append(out, txt(s))
	}
	if len(out) == 1 {
		return r
	}
	return concat(out...)
}

func romanesqueLevel(nv *nameValue, language string) int {
	ret := 2
	if !hasRomanesque(nv.family) {
		ret = 0
	}
	if ret == 0 && nv.given != "" && startsRomanesque(nv.given) {
		ret = 1
	}
	if ret == 2 {
		lang := language
		if i := strings.IndexAny(lang, "-_"); i > 0 {
			lang = lang[:i]
		}
		if lang == "ja" || lang == "zh" {
			ret = 1
		}
	}
	return ret
}

func (c *ctx) givenName(optNode *node, nv *nameValue, index int) *rt {
	if nv.given == "" {
		return nil
	}
	if r, ok := c.disambigGiven(optNode, nv, index); ok {
		return r
	}
	form := c.nameForm(optNode)
	if form == "short" {
		return nil
	}
	if nv.family == "" {
		return c.namePart(optNode, "given", nv.given, false)
	}
	initializeWith := c.nameOption(optNode, "initialize-with")
	initialize := c.nameOption(optNode, "initialize")
	hyphen := true
	if c.e != nil && c.e.style != nil {
		hyphen = c.e.style.initializeWithHyphen
	}
	hasInitializeWith := c.hasNameOption(optNode, "initialize-with")
	var given string
	if hasInitializeWith {
		given = initializeWithStr(nv.given, initializeWith, hyphen, initialize == "false")
	} else {
		given = nv.given
	}
	if given == "" {
		return nil
	}
	return c.namePart(optNode, "given", given, false)
}

func hasMultiOrCtrlSpace(s string) bool {
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ' ' {
			if prevSpace {
				return true
			}
			prevSpace = true
			continue
		}
		if c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v' {
			return true
		}
		prevSpace = false
	}
	return false
}

func isSimpleASCIIWord(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
	}
	return true
}

func initializeWithStr(name, terminator string, hyphen, normalizeOnly bool) string {
	if name == "" {
		return ""
	}
	if name == "Lord" || name == "Lady" {
		return name
	}
	if len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z' && !strings.Contains(terminator, "%s") {
		return strings.TrimRightFunc(name+terminator, unicode.IsSpace)
	}
	hasTag := strings.IndexByte(name, '<') >= 0
	plain := name
	if hasTag {
		plain = reLeadingTags.ReplaceAllString(name, "")
	}
	if !startsRomanesque(plain) && !strings.Contains(terminator, "%s") {
		return name
	}
	hasHyphen := strings.IndexByte(name, '-') >= 0
	if hasHyphen {
		if !hyphen {
			name = strings.ReplaceAll(name, "-", " ")
			hasHyphen = false
		} else {
			name = reAroundHyphen.ReplaceAllString(name, "-")
			name = reHyphenLower.ReplaceAllString(name, "\u2013$1")
		}
	}
	if hasMultiOrCtrlSpace(name) {
		name = reSpaces.ReplaceAllString(name, " ")
	}
	if strings.IndexByte(name, '.') >= 0 {
		for i := len(name) - 2; i >= 0; i-- {
			if name[i] == '.' && name[i+1] != ' ' {
				name = name[:i] + ". " + name[i+1:]
			}
		}
	}
	words, seps := splitNameWords(name)
	if len(words) == 0 {
		return name
	}
	if len(seps) == 0 && !hasTag {
		if m := reNoDotEnd.FindString(name); len([]rune(m)) == 1 && m == strings.ToUpper(m) {
			words[0] += "."
		}
	}
	if normalizeOnly {
		normalizeNameWords(words, seps, terminator)
	} else {
		initializeNameWords(words, seps, terminator)
	}
	var b strings.Builder
	for i, w := range words {
		b.WriteString(w)
		if i < len(seps) {
			b.WriteString(seps[i])
		}
	}
	ret := strings.TrimRightFunc(b.String(), unicode.IsSpace)
	if strings.IndexByte(ret, '-') >= 0 {
		ret = reAroundHyphen.ReplaceAllString(ret, "-")
	}
	if hasMultiOrCtrlSpace(ret) {
		ret = reSpaces.ReplaceAllString(ret, " ")
	}
	if strings.Contains(ret, "\u2013") {
		ret = reHyphenLower2.ReplaceAllString(ret, "-$1")
	}
	return ret
}

func splitNameWords(name string) ([]string, []string) {
	type tok struct {
		sep bool
		s   string
	}
	var toks []tok
	add := func(sep bool, s string) {
		if n := len(toks); n > 0 {
			last := &toks[n-1]
			if last.sep == sep {
				last.s += s
				return
			}
		}
		toks = append(toks, tok{sep, s})
	}
	for i := 0; i < len(name); {
		if name[i] == '<' {
			if j := strings.IndexByte(name[i:], '>'); j > 0 {
				add(true, name[i:i+j+1])
				i += j + 1
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(name[i:])
		if unicode.IsSpace(r) || r == '-' {
			add(true, name[i:i+size])
			i += size
			continue
		}
		add(false, name[i:i+size])
		i += size
	}
	words := []string{""}
	var seps []string
	for idx := 0; idx < len(toks); idx++ {
		if toks[idx].sep {
			seps = append(seps, toks[idx].s)
			words = append(words, "")
			continue
		}
		words[len(words)-1] = toks[idx].s
	}
	return words, seps
}

func tagOnly(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '<' {
			j := strings.IndexByte(s[i:], '>')
			if j > 0 {
				b.WriteString(s[i : i+j+1])
				i += j + 1
				continue
			}
		}
		i++
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func mergeTag(tagstr, newstr string) string {
	var b strings.Builder
	for i := 0; i < len(tagstr); {
		if tagstr[i] == '-' {
			i++
			continue
		}
		if tagstr[i] == '<' {
			j := strings.IndexByte(tagstr[i:], '>')
			if j > 0 {
				b.WriteString(tagstr[i : i+j+1])
				i += j + 1
				continue
			}
		}
		i++
	}
	tags := b.String()
	if tags == "" {
		return newstr
	}
	trimmed := strings.TrimRight(newstr, " ")
	if trimmed == "" {
		return tags + newstr
	}
	return trimmed + tags + newstr[len(trimmed):]
}

func isAbbrevWord(w string) bool {
	plain := reLeadingTags.ReplaceAllString(w, "")
	r := []rune(plain)
	if len(r) > 1 && plain[len(plain)-1] == '.' {
		return true
	}
	return len(r) == 1 && plain == strings.ToUpper(plain)
}

func stripTrailingDot(w string) string {
	i := strings.LastIndex(w, ".")
	if i < 0 {
		return w
	}
	return w[:i] + w[i+1:]
}

func normalizeNameWords(words, seps []string, terminator string) {
	isAbbrev := make([]bool, len(words))
	for i := range words {
		isAbbrev[i] = isAbbrevWord(words[i])
		if isAbbrev[i] {
			words[i] = stripTrailingDot(words[i])
		}
	}
	for i := 0; i < len(words); i++ {
		if !isAbbrev[i] {
			continue
		}
		if i < len(words)-1 {
			seps[i] = tagOnly(seps[i])
			if !isAbbrev[i+1] {
				seps[i] += " "
			}
			if len([]rune(words[i+1])) > 1 {
				seps[i] = strings.TrimSuffix(terminator, "\ufeff") + seps[i]
			} else {
				seps[i] = mergeTag(seps[i], terminator)
			}
		} else {
			words[i] += terminator
		}
	}
}

func initializeNameWords(words, seps []string, terminator string) {
	for i := 0; i < len(words); i++ {
		n := words[i]
		if n == "" {
			continue
		}
		var m []string
		first, rest, dots := "", "", ""
		if isSimpleASCIIWord(n) {
			first = n[:1]
			rest = n[1:]
			m = []string{n, first, rest, ""}
		} else {
			m = reInitialEnd.FindStringSubmatch(n)
			if m != nil {
				first, rest, dots = m[1], m[2], m[3]
			}
		}
		if m == nil && !startsRomanesque(reLeadingTags.ReplaceAllString(n, "")) && len([]rune(n)) > 1 && strings.Contains(terminator, "%s") {
			r := []rune(n)
			first, rest = string(r[0]), string(r[1:])
			m = []string{n, first, rest}
		}
		if m != nil && rest != "" && dots != "" {
			first += rest
			rest = ""
		}
		r0, _ := utf8.DecodeRuneInString(first)
		upper := first != "" && r0 != utf8.RuneError && unicode.IsUpper(r0)
		if m != nil && upper {
			extra := ""
			if rest != "" {
				var b strings.Builder
				for _, r := range rest {
					if r >= 'A' && r <= 'Z' || unicode.IsUpper(r) {
						b.WriteRune(r)
					} else {
						break
					}
				}
				s := b.String()
				if len([]rune(s)) < len([]rune(rest)) {
					extra = strings.ToLower(s)
				}
			}
			words[i] = first + extra
			if i < len(words)-1 {
				if strings.Contains(terminator, "%s") {
					words[i] = strings.ReplaceAll(terminator, "%s", words[i])
				} else if strings.Contains(seps[i], "-") {
					seps[i] = mergeTag(strings.Replace(seps[i], "-", "", 1), terminator) + "-"
				} else {
					seps[i] = mergeTag(seps[i], terminator)
				}
			} else {
				if strings.Contains(terminator, "%s") {
					words[i] = strings.ReplaceAll(terminator, "%s", words[i])
				} else {
					words[i] += terminator
				}
			}
			continue
		}
		if startsRomanesque(reLeadingTags.ReplaceAllString(n, "")) && (m == nil || dots == "") {
			words[i] = " " + n
		}
	}
}

func (c *ctx) nameCount(varName string) int {
	if c.it == nil {
		return 0
	}
	return len(c.it.names[varName])
}

var _ = utf8.RuneLen

func (c *ctx) nameLimits(optNode *node, count int) (int, bool) {
	etAlMin := c.nameOptionInt(optNode, "et-al-min")
	etAlUseFirst := c.nameOptionInt(optNode, "et-al-use-first")
	etAlUseLast := c.nameOption(optNode, "et-al-use-last") == "true"
	if c.position != posFirst {
		if m := c.nameOptionInt(optNode, "et-al-subsequent-min"); m > 0 {
			etAlMin = m
			if u := c.nameOptionInt(optNode, "et-al-subsequent-use-first"); u > 0 {
				etAlUseFirst = u
			}
		}
	}
	if o := c.nameSort; o != nil && c.sortKey {
		if o.hasMin {
			etAlMin = o.min
		}
		if o.hasUseFirst {
			etAlUseFirst = o.useFirst
		}
		if o.hasUseLast {
			etAlUseLast = o.useLast
		}
	}
	if !c.sortKey && !c.noDisambig {
		if extra := c.disambigExtraNames(count); extra > etAlUseFirst {
			etAlUseFirst = extra
		}
	}
	if etAlMin > 0 && count >= etAlMin && etAlUseFirst == 0 && c.hasNameOption(optNode, "et-al-use-first") {
		return 0, false
	}
	if etAlMin <= 0 || count < etAlMin || etAlUseFirst <= 0 || etAlUseFirst >= count {
		return count, false
	}
	useLast := false
	shown := etAlUseFirst
	if etAlUseLast && count > etAlUseFirst+1 {
		useLast = true
		if !c.sortKey && shown > etAlMin-2 {
			shown = etAlMin - 2
			if shown < 1 {
				shown = 1
			}
		}
	}
	return shown, useLast
}

func (c *ctx) shownNameCount(optNode *node, count int) int {
	n, useLast := c.nameLimits(optNode, count)
	if useLast {
		return n + 1
	}
	return n
}

func (c *ctx) sameNameSets(a, b string) bool {
	as := c.it.names[a]
	bs := c.it.names[b]
	if len(as) != len(bs) {
		return false
	}
	for i := range as {
		if as[i].literal != bs[i].literal || as[i].family != bs[i].family || as[i].given != bs[i].given ||
			as[i].suffix != bs[i].suffix || as[i].droppingParticle != bs[i].droppingParticle ||
			as[i].nonDroppingParticle != bs[i].nonDroppingParticle {
			return false
		}
	}
	return true
}

func (c *ctx) finishTermLabel(n *node, val string) *rt {
	if val == "" {
		return nil
	}
	return c.finishInner(n, txt(val))
}

func (c *ctx) finishInner(n *node, r *rt) *rt {
	if r == nil {
		return nil
	}
	if tc := n.attr("text-case"); tc != "" {
		applyTextCase(r, tc, c.caseLang())
	}
	if n.boolAttr("strip-periods") {
		applyStripPeriods(r)
	}
	r = c.applyDecoFrom(c.decoBase, r, nodeDecoAttrs(n))
	prefix, suffix := n.attr("prefix"), n.attr("suffix")
	if prefix == "" && suffix == "" {
		return r
	}
	var parts []*rt
	if prefix != "" {
		parts = append(parts, markRawQuotes(txt(unescapeAffix(prefix))))
	}
	parts = append(parts, r)
	if suffix != "" {
		sfx := adjustSuffix(r.plain(), unescapeAffix(suffix))
		if sfx != "" {
			parts = append(parts, markRawQuotes(txt(sfx)))
		}
	}
	return concat(parts...)
}
