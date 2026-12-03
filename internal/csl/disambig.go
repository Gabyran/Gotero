package csl

import (
	"strings"
)

const (
	givenDefault = iota
	givenInitials
	givenFull
)

type ambigConfig struct {
	extraNames int
	givens     map[string]int
	suffix     int
	ambiguous  bool
}

type disambiguator struct {
	e                 *engine
	cfg               map[string]*ambigConfig
	seq               []string
	computing         bool
	clusters          [][]citeItem
	ids               []string
	addNames          bool
	addGivens         bool
	addSuffix         bool
	rule              string
	hasInitializeWith bool
}

func newDisambiguator(e *engine) *disambiguator {
	return &disambiguator{e: e, cfg: map[string]*ambigConfig{}}
}

func (d *disambiguator) config(id string) *ambigConfig {
	if c, ok := d.cfg[id]; ok {
		return c
	}
	c := &ambigConfig{givens: map[string]int{}}
	d.cfg[id] = c
	return c
}

func (d *disambiguator) extraNames(id string) int {
	if c, ok := d.cfg[id]; ok {
		return c.extraNames
	}
	return 0
}

func (e *engine) sortUsesGivens() bool {
	d := e.disambig
	return d != nil && !d.computing && d.addGivens && d.rule != "by-cite"
}

func (d *disambiguator) givenLevel(id, given string) int {
	if c, ok := d.cfg[id]; ok {
		return c.givens[given]
	}
	return givenDefault
}

func (d *disambiguator) yearSuffix(id string) string {
	if c, ok := d.cfg[id]; ok && c.suffix > 0 {
		return suffixLetter(c.suffix)
	}
	return ""
}

func (d *disambiguator) isAmbiguous(id string) bool {
	if d.computing {
		return false
	}
	if c, ok := d.cfg[id]; ok {
		return c.ambiguous
	}
	return false
}

func suffixLetter(n int) string {
	if n <= 0 {
		return ""
	}
	var b []byte
	for n > 0 {
		n--
		b = append([]byte{byte('a' + n%26)}, b...)
		n /= 26
	}
	return string(b)
}

func (d *disambiguator) citOpt(name string) string {
	if d.e.style == nil || d.e.style.citation == nil {
		return ""
	}
	return d.e.style.citation.attr(name)
}

func (d *disambiguator) itemCtx(id string) *ctx {
	it := d.e.items[id]
	if it == nil {
		return nil
	}
	c := d.e.newCtx(it, "citation")
	c.cite = &citeItem{id: id}
	c.citationNumber = d.e.citationNumbers[id]
	c.position = posSubsequent
	c.justLooking = true
	return c
}

func (d *disambiguator) renderText(id string) string {
	layout := d.e.citationLayout()
	c := d.itemCtx(id)
	if layout == nil || c == nil {
		return ""
	}
	r := joinRT(c.renderKids(layout), "")
	if r == nil {
		return ""
	}
	return r.plain()
}

func (d *disambiguator) nameStrings(id string) []string {
	it := d.e.items[id]
	if it == nil {
		return nil
	}
	var out []string
	for _, v := range []string{"author", "editor", "translator", "container-author", "composer", "director"} {
		for _, nv := range it.names[v] {
			if nv.given != "" {
				out = append(out, nv.given)
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

type ambigStep struct {
	names  int
	givens map[string]int
	level  int
}

func (b *ambigStep) clone() *ambigStep {
	c := &ambigStep{names: b.names, level: b.level, givens: map[string]int{}}
	for k, v := range b.givens {
		c.givens[k] = v
	}
	return c
}

func (d *disambiguator) compute(clusters [][]citeItem) {
	d.cfg = map[string]*ambigConfig{}
	if d.e.style == nil || d.e.style.citation == nil || len(clusters) == 0 {
		return
	}
	citeNode := d.e.style.citation
	d.addNames = citeNode.attr("disambiguate-add-names") == "true"
	d.addGivens = citeNode.attr("disambiguate-add-givenname") == "true"
	d.addSuffix = citeNode.attr("disambiguate-add-year-suffix") == "true"
	d.rule = citeNode.attr("givenname-disambiguation-rule")
	if d.rule == "" {
		d.rule = "by-cite"
	}
	d.computing = true
	d.clusters = clusters
	defer func() { d.computing = false }()
	seen := map[string]bool{}
	order := []string{}
	for _, cluster := range clusters {
		for _, ci := range cluster {
			if seen[ci.id] || d.e.items[ci.id] == nil {
				continue
			}
			seen[ci.id] = true
			order = append(order, ci.id)
		}
	}
	if len(order) < 2 || (!d.addNames && !d.addGivens && !d.addSuffix) {
		return
	}
	d.ids = order
	d.hasInitializeWith = d.styleHasInitializeWith()
	baseText := map[string]string{}
	for _, id := range order {
		baseText[id] = d.renderText(id)
	}
	if d.addGivens && d.rule != "by-cite" {
		d.expandGivensByRule(order)
		d.propagateGivens(order)
	}
	groups := map[string][]string{}
	var groupOrder []string
	for _, id := range order {
		key := baseText[id]
		if _, ok := groups[key]; !ok {
			groupOrder = append(groupOrder, key)
		}
		groups[key] = append(groups[key], id)
	}
	for _, key := range groupOrder {
		members := groups[key]
		if len(members) < 2 {
			continue
		}
		for _, id := range members {
			d.config(id).ambiguous = true
		}
		d.solveGroup(members)
	}
	texts := map[string]int{}
	for _, id := range order {
		texts[d.renderText(id)]++
	}
	for _, id := range order {
		d.config(id).ambiguous = texts[d.renderText(id)] > 1
	}
	if d.addSuffix {
		byText := map[string][]string{}
		var textOrder []string
		for _, id := range order {
			t := d.renderText(id)
			if _, ok := byText[t]; !ok {
				textOrder = append(textOrder, t)
			}
			byText[t] = append(byText[t], id)
		}
		for _, t := range textOrder {
			group := byText[t]
			if len(group) < 2 {
				continue
			}
			sorted := d.sortForSuffix(group)
			for i, id := range sorted {
				d.config(id).suffix = i + 1
			}
		}
	}
}

func (e *engine) usesYearSuffixVariable() bool {
	var scan func(n *node, depth int) bool
	scan = func(n *node, depth int) bool {
		if n == nil || depth > 24 {
			return false
		}
		if n.name == "text" && n.attr("variable") == "year-suffix" {
			return true
		}
		if n.name == "text" && n.attr("variable") == "citation-label" {
			return true
		}
		if n.name == "date-part" && n.attr("name") == "year" {
			return false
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
	for _, area := range []*node{e.style.citation, e.style.bibliography} {
		if scan(area, 0) {
			return true
		}
	}
	return false
}

func (c *ctx) implicitYearSuffix() string {
	if c.e == nil || c.yearSuffix == "" {
		return ""
	}
	if c.e.usesYearSuffixVariable() {
		return ""
	}
	return c.yearSuffix
}

func (d *disambiguator) styleHasInitializeWith() bool {
	var scan func(n *node, depth int) bool
	scan = func(n *node, depth int) bool {
		if n == nil || depth > 24 {
			return false
		}
		if n.name == "name" && n.has("initialize-with") {
			return true
		}
		if n.name == "text" && n.attr("macro") != "" {
			return scan(d.e.style.macros[n.attr("macro")], depth+1)
		}
		for _, k := range n.kids {
			if scan(k, depth+1) {
				return true
			}
		}
		return false
	}
	if d.e.style.citation != nil && scan(d.e.style.citation, 0) {
		return true
	}
	return false
}

func (d *disambiguator) propagateGivens(ids []string) {
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	levels := map[string]int{}
	for _, id := range ids {
		cfg := d.config(id)
		for i, nv := range d.nameList(id) {
			if primary && i > 0 {
				break
			}
			if nv.given == "" {
				continue
			}
			key := nv.family + "\x00" + nv.given
			if v := cfg.givens[nv.given]; v > levels[key] {
				levels[key] = v
			}
		}
	}
	for _, id := range ids {
		cfg := d.config(id)
		for i, nv := range d.nameList(id) {
			if primary && i > 0 {
				break
			}
			if nv.given == "" {
				continue
			}
			key := nv.family + "\x00" + nv.given
			if lv := levels[key]; lv > cfg.givens[nv.given] {
				cfg.givens[nv.given] = lv
			}
		}
	}
}

func (d *disambiguator) expandGivensByRule(ids []string) {
	pairs := d.namePairs(ids)
	if len(pairs) == 0 {
		return
	}
	for round := 0; round < 8; round++ {
		before := d.givensAmbiguity(pairs)
		if before == 0 {
			return
		}
		snap := map[string]map[string]int{}
		for _, id := range ids {
			m := map[string]int{}
			for k, v := range d.config(id).givens {
				m[k] = v
			}
			snap[id] = m
		}
		changed := false
		for _, p := range pairs {
			if d.bumpGivens(p[0], p[1], d.rule) {
				changed = true
			}
		}
		if !changed || d.givensAmbiguity(pairs) >= before {
			for id, m := range snap {
				d.config(id).givens = m
			}
			return
		}
	}
}

func (d *disambiguator) maxNamesOf(id string) int {
	n := 0
	for _, v := range []string{"author", "editor", "translator", "container-author", "composer", "director"} {
		if l := len(d.e.items[id].names[v]); l > n {
			n = l
		}
	}
	return n
}

func (d *disambiguator) register(id string, base *ambigStep) {
	cfg := d.config(id)
	cfg.extraNames = base.names
	own := map[string]bool{}
	for _, nv := range d.nameList(id) {
		if nv.given != "" {
			own[nv.given] = true
		}
	}
	cfg.givens = map[string]int{}
	for k, v := range base.givens {
		if !own[k] {
			continue
		}
		cfg.givens[k] = v
	}
	if base.level > 0 {
		cfg.ambiguous = true
	}
}

type ambigCoord struct {
	names bool
	given string
}

type ambigDelta struct {
	names bool
	given map[string]int
}

func (d *disambiguator) applyDelta(base *ambigStep, delta ambigDelta) *ambigStep {
	next := base.clone()
	if delta.names {
		next.names++
	}
	for k, v := range delta.given {
		if next.givens[k] < v {
			next.givens[k] = v
		}
	}
	return next
}

func (d *disambiguator) increment(base *ambigStep, clashing []string) (ambigDelta, bool) {
	maxNames := 0
	for _, id := range clashing {
		if m := d.maxNamesOf(id); m > maxNames {
			maxNames = m
		}
	}
	if d.addNames && base.names < maxNames {
		return ambigDelta{names: true}, false
	}
	if d.addGivens {
		primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
		initialsOnly := strings.HasSuffix(d.rule, "-with-initials")
		names := d.nameList(clashing[0])
		for i := 0; i < len(names); i++ {
			if primary && i > 0 {
				break
			}
			if names[i].given == "" {
				continue
			}
			g := names[i].given
			level := base.givens[g]
			if initialsOnly && level >= givenInitials {
				continue
			}
			if level >= givenFull {
				continue
			}
			delta := ambigDelta{given: map[string]int{}}
			for _, id := range clashing {
				list := d.nameList(id)
				if i < len(list) && list[i].given != "" {
					key := list[i].given
					if delta.given[key] <= level {
						delta.given[key] = level + 1
					}
				}
			}
			return delta, false
		}
	}
	return ambigDelta{}, true
}

func (d *disambiguator) applyCoord(base *ambigStep, c ambigCoord) {
	if c.names {
		base.names++
		return
	}
	base.givens[c.given]++
}

func (d *disambiguator) distinctCount(ids []string, base *ambigStep) int {
	seen := map[string]bool{}
	for _, id := range ids {
		seen[d.renderTextWith(id, base)] = true
	}
	return len(seen)
}

func (d *disambiguator) solveGroup(ids []string) {
	best := &ambigStep{givens: map[string]int{}}
	items := make([]string, len(ids))
	copy(items, ids)
	for round := 0; round < 64 && len(items) > 0; round++ {
		item0 := items[0]
		cite0 := d.renderTextWith(item0, best)
		var partners, nonpartners []string
		for _, id := range items[1:] {
			if d.renderTextWith(id, best) == cite0 {
				partners = append(partners, id)
			} else {
				nonpartners = append(nonpartners, id)
			}
		}
		if len(partners) == 0 {
			d.register(item0, best)
			items = nonpartners
			continue
		}
		clashing := append([]string{item0}, partners...)
		improved := false
		cur := best.clone()
		for step := 0; step < 16; step++ {
			delta, maxed := d.increment(cur, clashing)
			if maxed {
				break
			}
			before := d.distinctCount(clashing, cur)
			cur = d.applyDelta(cur, delta)
			if d.distinctCount(clashing, cur) > before {
				best = d.applyDelta(best, delta)
				improved = true
				break
			}
		}
		if improved {
			continue
		}
		if d.addSuffix {
			sorted := d.sortForSuffix(clashing)
			for i, id := range sorted {
				d.register(id, best)
				d.config(id).suffix = i + 1
			}
		} else {
			for _, id := range clashing {
				d.register(id, best)
			}
		}
		items = nonpartners
	}
}

func (d *disambiguator) renderTextWith(id string, base *ambigStep) string {
	saved, had := d.cfg[id]
	d.cfg[id] = &ambigConfig{extraNames: base.names, givens: base.givens}
	out := d.renderText(id)
	if had {
		d.cfg[id] = saved
	} else {
		delete(d.cfg, id)
	}
	return out
}

func (d *disambiguator) ambiguousPairs(clusters [][]citeItem) [][2]string {
	var out [][2]string
	for _, cluster := range clusters {
		byText := map[string][]string{}
		for _, ci := range cluster {
			if d.e.items[ci.id] == nil {
				continue
			}
			t := d.renderText(ci.id)
			byText[t] = append(byText[t], ci.id)
		}
		for _, group := range byText {
			for i := 1; i < len(group); i++ {
				out = append(out, [2]string{group[0], group[i]})
			}
		}
	}
	return out
}

func (d *disambiguator) ambiguousGroups(clusters [][]citeItem) [][]string {
	var out [][]string
	seen := map[string]bool{}
	for _, cluster := range clusters {
		byText := map[string][]string{}
		var order []string
		for _, ci := range cluster {
			if d.e.items[ci.id] == nil {
				continue
			}
			t := d.renderText(ci.id)
			if _, ok := byText[t]; !ok {
				order = append(order, t)
			}
			byText[t] = append(byText[t], ci.id)
		}
		for _, t := range order {
			group := byText[t]
			if len(group) < 2 {
				continue
			}
			key := t
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, group)
		}
	}
	return out
}

func (d *disambiguator) isAmbiguousNow(id string, clusters [][]citeItem) bool {
	for _, pair := range d.ambiguousPairs(clusters) {
		if pair[0] == id || pair[1] == id {
			return true
		}
	}
	return false
}

func (d *disambiguator) tryImprove(ids []string, pairs, namePairs [][2]string, addNames, addGivens bool, rule string) bool {
	before := len(d.ambiguousPairs(d.clusters))
	beforeGivens := d.givensAmbiguity(namePairs)
	if addNames && len(pairs) > 0 {
		snap := d.snapshot(ids)
		grew := false
		inPair := map[string]bool{}
		for _, p := range pairs {
			inPair[p[0]] = true
			inPair[p[1]] = true
		}
		for _, id := range ids {
			if !inPair[id] {
				continue
			}
			cfg := d.config(id)
			if cfg.extraNames < len(d.nameStrings(id)) {
				cfg.extraNames++
				grew = true
			}
		}
		if grew && len(d.ambiguousPairs(d.clusters)) < before {
			return true
		}
		d.restore(snap)
	}
	if addGivens && beforeGivens > 0 {
		snap := d.snapshot(ids)
		for _, pair := range namePairs {
			d.bumpGivens(pair[0], pair[1], rule)
		}
		if d.givensAmbiguity(namePairs) < beforeGivens {
			return true
		}
		d.restore(snap)
	}
	return false
}

func (d *disambiguator) resetStuckGivens(ids []string) {
	pairs := d.namePairs(ids)
	for _, p := range pairs {
		a := d.nameList(p[0])
		b := d.nameList(p[1])
		if len(a) != len(b) {
			continue
		}
		for i := range a {
			if a[i].family != b[i].family || a[i].given == "" || b[i].given == "" || a[i].given == b[i].given {
				continue
			}
			if d.renderGivenLevel(p[0], a[i].given) != d.renderGivenLevel(p[1], b[i].given) {
				continue
			}
			ca := d.config(p[0])
			cb := d.config(p[1])
			if ca.givens[a[i].given] > 0 {
				ca.givens[a[i].given] = givenDefault
			}
			if cb.givens[b[i].given] > 0 {
				cb.givens[b[i].given] = givenDefault
			}
		}
	}
}

func (d *disambiguator) namePairs(ids []string) [][2]string {
	var out [][2]string
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			a := d.nameList(ids[i])
			b := d.nameList(ids[j])
			if len(a) == 0 || len(a) != len(b) {
				continue
			}
			same := true
			for k := range a {
				if a[k].family != b[k].family || a[k].nonDroppingParticle != b[k].nonDroppingParticle {
					same = false
					break
				}
			}
			if !same {
				continue
			}
			sameGiven := true
			for k := range a {
				if a[k].given != b[k].given {
					sameGiven = false
					break
				}
			}
			if sameGiven {
				continue
			}
			out = append(out, [2]string{ids[i], ids[j]})
		}
	}
	return out
}

func stripDigits(s string) string {
	var b []rune
	for _, r := range s {
		if r >= '0' && r <= '9' {
			continue
		}
		b = append(b, r)
	}
	return string(b)
}

func (d *disambiguator) renderGivenLevel(id, given string) string {
	level := d.givenLevel(id, given)
	switch level {
	case givenFull:
		return given
	case givenInitials:
		if !d.hasInitializeWith {
			return given
		}
		return initializeWithStr(given, ".", true, false)
	}
	return ""
}

func (d *disambiguator) givensAmbiguity(pairs [][2]string) int {
	n := 0
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	for _, p := range pairs {
		a := d.nameList(p[0])
		b := d.nameList(p[1])
		if len(a) == 0 || len(a) != len(b) {
			continue
		}
		for i := range a {
			if primary && i > 0 {
				break
			}
			if a[i].family != b[i].family || a[i].nonDroppingParticle != b[i].nonDroppingParticle {
				continue
			}
			if a[i].given == "" || b[i].given == "" || a[i].given == b[i].given {
				continue
			}
			if d.renderGivenLevel(p[0], a[i].given) == d.renderGivenLevel(p[1], b[i].given) {
				n++
			}
		}
	}
	return n
}

func (d *disambiguator) bumpGivens(a, b, rule string) bool {
	na := d.nameList(a)
	nb := d.nameList(b)
	changed := false
	limit := len(na)
	if len(nb) < limit {
		limit = len(nb)
	}
	for i := 0; i < limit; i++ {
		if rule == "primary-name" || rule == "primary-name-with-initials" {
			if i > 0 {
				break
			}
		}
		ga := na[i]
		gb := nb[i]
		if ga.family != gb.family || ga.nonDroppingParticle != gb.nonDroppingParticle || ga.given == "" || gb.given == "" {
			continue
		}
		la := d.config(a).givens[ga.given]
		lb := d.config(b).givens[gb.given]
		if ga.given == gb.given {
			continue
		}
		if d.renderGivenLevel(a, ga.given) != d.renderGivenLevel(b, gb.given) {
			continue
		}
		if rule == "by-cite" {
			if la < givenInitials {
				d.config(a).givens[ga.given] = givenInitials
				changed = true
			}
			if lb < givenInitials {
				d.config(b).givens[gb.given] = givenInitials
				changed = true
			}
			continue
		}
		if la < givenFull && lb < givenFull {
			d.config(a).givens[ga.given] = la + 1
			d.config(b).givens[gb.given] = lb + 1
			changed = true
		}
	}
	if strings.HasSuffix(rule, "-with-initials") {
		for _, id := range []string{a, b} {
			cfg := d.config(id)
			for k, v := range cfg.givens {
				if v > givenInitials {
					cfg.givens[k] = givenInitials
				}
			}
		}
	}
	return changed
}

func (d *disambiguator) nameList(id string) []*nameValue {
	it := d.e.items[id]
	if it == nil {
		return nil
	}
	for _, v := range []string{"author", "editor", "translator", "container-author", "composer", "director"} {
		if len(it.names[v]) > 0 {
			return it.names[v]
		}
	}
	return nil
}

func (d *disambiguator) distinct(members []string) []string {
	byText := map[string][]string{}
	var order []string
	for _, id := range members {
		t := d.renderText(id)
		if _, ok := byText[t]; !ok {
			order = append(order, t)
		}
		byText[t] = append(byText[t], id)
	}
	var out []string
	for _, t := range order {
		out = append(out, byText[t][0])
	}
	return out
}

type ambigSnapshot struct {
	id     string
	names  int
	givens map[string]int
}

func (d *disambiguator) snapshot(members []string) []ambigSnapshot {
	var out []ambigSnapshot
	for _, id := range members {
		cfg := d.config(id)
		g := map[string]int{}
		for k, v := range cfg.givens {
			g[k] = v
		}
		out = append(out, ambigSnapshot{id: id, names: cfg.extraNames, givens: g})
	}
	return out
}

func (d *disambiguator) restore(snap []ambigSnapshot) {
	for _, s := range snap {
		cfg := d.config(s.id)
		cfg.extraNames = s.names
		cfg.givens = s.givens
	}
}

func (d *disambiguator) nextGivenLevel(members []string) int {
	level := givenInitials
	for _, id := range members {
		cfg := d.config(id)
		for _, g := range d.nameStrings(id) {
			if cfg.givens[g] >= level {
				level = cfg.givens[g] + 1
			}
		}
	}
	if strings.HasSuffix(d.citOpt("givenname-disambiguation-rule"), "-with-initials") && level > givenInitials {
		return givenFull + 1
	}
	return level
}

func (d *disambiguator) applyGiven(id string, level int, rule string) {
	cfg := d.config(id)
	givens := d.nameStrings(id)
	if len(givens) == 0 {
		return
	}
	switch rule {
	case "primary-name", "primary-name-with-initials":
		if cfg.givens[givens[0]] < level {
			cfg.givens[givens[0]] = level
		}
	default:
		for _, g := range givens {
			if cfg.givens[g] < level {
				cfg.givens[g] = level
			}
		}
	}
}

func (d *disambiguator) sortForSuffix(members []string) []string {
	if d.e.style.bibliography != nil {
		if s := d.e.style.bibliography.kid("sort"); s != nil {
			var items []*item
			index := map[string]int{}
			for i, id := range members {
				it := d.e.items[id]
				if it == nil {
					continue
				}
				items = append(items, it)
				index[id] = i
			}
			sorted := d.e.sortItems(items, "bibliography", s)
			var out []string
			for _, it := range sorted {
				out = append(out, it.id)
			}
			if len(out) == len(members) {
				return out
			}
		}
	}
	return members
}

func (c *ctx) disambigGiven(optNode *node, nv *nameValue) (*rt, bool) {
	if c.noDisambig {
		return nil, false
	}
	if c.e == nil || c.e.disambig == nil {
		return nil, false
	}
	if c.it == nil || nv.given == "" {
		return nil, false
	}
	level := c.e.disambig.givenLevel(c.it.id, nv.given)
	switch level {
	case givenFull:
		return c.namePart(optNode, "given", nv.given, true), true
	case givenInitials:
		if c.e.disambig.rule == "by-cite" && !c.e.disambig.hasInitializeWith {
			return c.namePart(optNode, "given", nv.given, true), true
		}
		if c.nameForm(optNode) != "short" {
			return nil, false
		}
		if !c.hasNameOption(optNode, "initialize-with") {
			return c.namePart(optNode, "given", nv.given, true), true
		}
		iw := c.nameOption(optNode, "initialize-with")
		hyphen := true
		if c.e.style != nil {
			hyphen = c.e.style.initializeWithHyphen
		}
		return c.namePart(optNode, "given", initializeWithStr(nv.given, iw, hyphen, false), true), true
	}
	return nil, false
}

func (c *ctx) disambigHasGiven(nv *nameValue) bool {
	if c.noDisambig {
		return false
	}
	if c.e == nil || c.e.disambig == nil || c.it == nil || nv.given == "" {
		return false
	}
	return c.e.disambig.givenLevel(c.it.id, nv.given) > givenDefault
}

func (c *ctx) disambigExtraNames(names int) int {
	if c.e == nil || c.e.disambig == nil || c.it == nil {
		return 0
	}
	extra := c.e.disambig.extraNames(c.it.id)
	if extra > names {
		extra = names
	}
	return extra
}

func (e *engine) usesCitationNumber() bool {
	var scan func(n *node, depth int) bool
	scan = func(n *node, depth int) bool {
		if n == nil || depth > 24 {
			return false
		}
		if n.name == "text" && n.attr("variable") == "citation-number" {
			return true
		}
		if n.name == "number" && n.attr("variable") == "citation-number" {
			return true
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
