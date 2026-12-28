package csl

import (
	"runtime"
	"strings"
	"sync"
)

const (
	givenDefault = iota
	givenInitials
	givenFull
)

type ambigConfig struct {
	extraNames   int
	givens       map[string]int
	suffix       int
	disambigPass int
	ambiguous    bool
}

func (c *ambigConfig) clone() *ambigConfig {
	out := &ambigConfig{
		extraNames:   c.extraNames,
		suffix:       c.suffix,
		disambigPass: c.disambigPass,
		ambiguous:    c.ambiguous,
		givens:       map[string]int{},
	}
	for k, v := range c.givens {
		out.givens[k] = v
	}
	return out
}

type disambiguator struct {
	e                 *engine
	cfg               map[string]*ambigConfig
	firstNote         map[string]int
	computing         bool
	clusters          [][]citeItem
	ids               []string
	addNames          bool
	addGivens         bool
	addSuffix         bool
	hasDisambigCond   bool
	maxDisambigCond   int
	rule              string
	hasInitializeWith bool
}

func newDisambiguator(e *engine) *disambiguator {
	return &disambiguator{
		e:         e,
		cfg:       map[string]*ambigConfig{},
		firstNote: map[string]int{},
	}
}

func givenKey(nv *nameValue, index int, rule string) string {
	if nv == nil || nv.given == "" {
		return ""
	}
	if rule == "by-cite" {
		return itoa(index) + "\x00" + nv.family + "\x00" + nv.given
	}
	return nv.family + "\x00" + nv.given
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

func (d *disambiguator) givenLevel(id string, nv *nameValue, index int) int {
	c, ok := d.cfg[id]
	if !ok || nv == nil || nv.given == "" {
		return givenDefault
	}
	if lv, ok := c.givens[givenKey(nv, index, d.rule)]; ok {
		return lv
	}
	if lv, ok := c.givens[nv.family+"\x00"+nv.given]; ok {
		return lv
	}
	return givenDefault
}

func (d *disambiguator) yearSuffix(id string) string {
	if c, ok := d.cfg[id]; ok && c.suffix > 0 {
		return suffixLetter(c.suffix)
	}
	return ""
}

func (d *disambiguator) evalCond(c *ctx) bool {
	if c == nil || c.it == nil {
		return false
	}
	c.disambigSeen++
	cfg, ok := d.cfg[c.it.id]
	if !ok {
		return false
	}
	if cfg.disambigPass > 0 {
		return c.disambigSeen <= cfg.disambigPass
	}
	if !d.computing && cfg.ambiguous {
		return true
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

func (d *disambiguator) itemCtx(id string) *ctx {
	it := d.e.items[id]
	if it == nil {
		return nil
	}
	c := d.e.newCtx(it, "citation")
	c.cite = &citeItem{id: id}
	c.citationNumber = d.e.citationNumbers[id]
	c.position = posSubsequent
	c.firstRefNote = d.firstNote[id]
	c.yearSuffix = d.yearSuffix(id)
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

func (d *disambiguator) countDisambigConds() int {
	if d.e.style == nil || d.e.style.citation == nil {
		return 0
	}
	if d.e.style.maxDisambigChecked {
		return d.e.style.maxDisambig
	}
	seenMacros := map[string]bool{}
	var scan func(n *node, depth int) int
	scan = func(n *node, depth int) int {
		if n == nil || depth > 24 {
			return 0
		}
		total := 0
		if (n.name == "if" || n.name == "else-if") && n.has("disambiguate") {
			total++
		}
		if n.name == "text" && n.attr("macro") != "" {
			m := n.attr("macro")
			if !seenMacros[m] {
				seenMacros[m] = true
				total += scan(d.e.style.macros[m], depth+1)
				delete(seenMacros, m)
			}
		}
		for _, k := range n.kids {
			total += scan(k, depth+1)
		}
		return total
	}
	res := scan(d.e.style.citation, 0)
	d.e.style.maxDisambig = res
	d.e.style.maxDisambigChecked = true
	return res
}

func (d *disambiguator) compute(clusters [][]citeItem) {
	d.cfg = map[string]*ambigConfig{}
	d.firstNote = map[string]int{}
	if d.e.style == nil || d.e.style.citation == nil || len(clusters) == 0 {
		return
	}
	citeNode := d.e.style.citation
	d.addNames = citeNode.attr("disambiguate-add-names") == "true"
	d.addGivens = citeNode.attr("disambiguate-add-givenname") == "true"
	d.addSuffix = citeNode.attr("disambiguate-add-year-suffix") == "true"
	d.maxDisambigCond = d.countDisambigConds()
	d.hasDisambigCond = d.maxDisambigCond > 0
	d.rule = citeNode.attr("givenname-disambiguation-rule")
	if d.rule == "" {
		d.rule = "by-cite"
	}
	d.computing = true
	d.clusters = clusters
	defer func() { d.computing = false }()

	seen := map[string]bool{}
	var order []string
	for ciIdx, cluster := range clusters {
		for _, ci := range cluster {
			if d.e.items[ci.id] == nil {
				continue
			}
			if d.firstNote[ci.id] == 0 {
				d.firstNote[ci.id] = ciIdx + 1
			}
			if !seen[ci.id] {
				seen[ci.id] = true
				order = append(order, ci.id)
			}
		}
	}
	if len(order) < 2 || (!d.addNames && !d.addGivens && !d.addSuffix && !d.hasDisambigCond) {
		return
	}
	d.ids = order
	d.hasInitializeWith = d.styleHasInitializeWith()

	if d.addGivens && d.rule != "by-cite" {
		d.expandGivensByRuleFast(order)
	}

	groups := map[string][]string{}
	var groupOrder []string
	if len(order) >= 32 {
		_ = d.e.usesYearSuffixVariable()
		rendered := make([]string, len(order))
		workers := runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8
		}
		chunk := (len(order) + workers - 1) / workers
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			lo := w * chunk
			if lo >= len(order) {
				break
			}
			hi := lo + chunk
			if hi > len(order) {
				hi = len(order)
			}
			wg.Add(1)
			go func(lo, hi int) {
				defer wg.Done()
				for i := lo; i < hi; i++ {
					rendered[i] = d.renderText(order[i])
				}
			}(lo, hi)
		}
		wg.Wait()
		for i, id := range order {
			key := rendered[i]
			if _, ok := groups[key]; !ok {
				groupOrder = append(groupOrder, key)
			}
			groups[key] = append(groups[key], id)
		}
	} else {
		for _, id := range order {
			key := d.renderText(id)
			if _, ok := groups[key]; !ok {
				groupOrder = append(groupOrder, key)
			}
			groups[key] = append(groups[key], id)
		}
	}
	for _, key := range groupOrder {
		members := groups[key]
		if len(members) < 2 {
			continue
		}
		d.solveCollisionGroup(members)
	}
}

func (d *disambiguator) snapshotMap(ids []string) map[string]*ambigConfig {
	out := make(map[string]*ambigConfig, len(ids))
	for _, id := range ids {
		out[id] = d.config(id).clone()
	}
	return out
}

func (d *disambiguator) restoreMap(snap map[string]*ambigConfig) {
	for id, cfg := range snap {
		d.cfg[id] = cfg.clone()
	}
}

func (d *disambiguator) distinctGroups(ids []string) (map[string][]string, []string) {
	byText := map[string][]string{}
	var order []string
	for _, id := range ids {
		t := d.renderText(id)
		if _, ok := byText[t]; !ok {
			order = append(order, t)
		}
		byText[t] = append(byText[t], id)
	}
	return byText, order
}

func (d *disambiguator) solveCollisionGroup(ids []string) {
	if len(ids) < 2 {
		return
	}
	if d.tryExpandNamesAndGivens(ids) {
		return
	}
	if d.addSuffix {
		sorted := d.sortForSuffix(ids)
		for i, id := range sorted {
			d.config(id).suffix = i + 1
		}
		if d.hasDisambigCond {
			byText, order := d.distinctGroups(ids)
			for _, t := range order {
				if sub := byText[t]; len(sub) >= 2 && len(sub) < len(ids) {
					d.tryDisambigCond(sub)
				}
			}
		}
		return
	}
	if d.hasDisambigCond {
		d.tryDisambigCond(ids)
	}
}

func (d *disambiguator) tryExpandNamesAndGivens(ids []string) bool {
	if !d.addNames && !d.addGivens {
		return false
	}
	maxNames := 0
	for _, id := range ids {
		if m := d.maxNamesOf(id); m > maxNames {
			maxNames = m
		}
	}
	if maxNames == 0 {
		return false
	}
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	maxGiven := givenFull
	if strings.HasSuffix(d.rule, "-with-initials") {
		maxGiven = givenInitials
	}

	startK := 1
	endK := maxNames
	if !d.addNames {
		startK = maxNames
	} else {
		curMin := d.config(ids[0]).extraNames
		if curMin > startK {
			startK = curMin
		}
	}

	for k := startK; k <= endK; k++ {
		if d.addNames && k > d.config(ids[0]).extraNames {
			snap := d.snapshotMap(ids)
			for _, id := range ids {
				if d.config(id).extraNames < k {
					d.config(id).extraNames = k
				}
			}
			byText, order := d.distinctGroups(ids)
			if len(byText) > 1 {
				for _, t := range order {
					if sub := byText[t]; len(sub) >= 2 {
						d.solveCollisionGroup(sub)
					}
				}
				return true
			}
			d.restoreMap(snap)
		}

		if d.addGivens && d.rule == "by-cite" {
			posLimit := k
			if !d.addNames {
				posLimit = maxNames
			}
			if primary && posLimit > 1 {
				posLimit = 1
			}
			for pos := 0; pos < posLimit; pos++ {
				for lvl := givenInitials; lvl <= maxGiven; lvl++ {
					snap := d.snapshotMap(ids)
					if d.addNames {
						for _, id := range ids {
							if d.config(id).extraNames < k {
								d.config(id).extraNames = k
							}
						}
					}
					anySet := false
					for _, id := range ids {
						list := d.nameList(id)
						if pos < len(list) && list[pos].given != "" {
							gk := givenKey(list[pos], pos, d.rule)
							if d.config(id).givens[gk] < lvl {
								d.config(id).givens[gk] = lvl
								anySet = true
							}
						}
					}
					if !anySet {
						d.restoreMap(snap)
						continue
					}
					byText, order := d.distinctGroups(ids)
					if len(byText) > 1 {
						for _, t := range order {
							if sub := byText[t]; len(sub) >= 2 {
								d.solveCollisionGroup(sub)
							}
						}
						return true
					}
					d.restoreMap(snap)
				}
			}
		}
	}
	return false
}

func (d *disambiguator) tryDisambigCond(ids []string) {
	if len(ids) < 2 || d.maxDisambigCond <= 0 {
		return
	}
	curPass := d.config(ids[0]).disambigPass
	for pass := curPass + 1; pass <= d.maxDisambigCond; pass++ {
		snap := d.snapshotMap(ids)
		for _, id := range ids {
			d.config(id).disambigPass = pass
		}
		byText, order := d.distinctGroups(ids)
		if len(byText) > 1 {
			for _, t := range order {
				if sub := byText[t]; len(sub) >= 2 {
					d.tryDisambigCond(sub)
				}
			}
			return
		}
		d.restoreMap(snap)
	}
}

func (e *engine) usesYearSuffixVariable() bool {
	if e.style == nil {
		return false
	}
	if e.style.usesYearSuffixChecked {
		return e.style.usesYearSuffix
	}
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
	res := false
	for _, area := range []*node{e.style.citation, e.style.bibliography} {
		if scan(area, 0) {
			res = true
			break
		}
	}
	e.style.usesYearSuffix = res
	e.style.usesYearSuffixChecked = true
	return res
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
	if d.e.style == nil {
		return false
	}
	if d.e.style.hasInitWithChecked {
		return d.e.style.hasInitWith
	}
	res := false
	if d.e.style.root != nil && d.e.style.root.has("initialize-with") {
		res = true
	} else {
		var scan func(n *node, depth int) bool
		scan = func(n *node, depth int) bool {
			if n == nil || depth > 24 {
				return false
			}
			if n.has("initialize-with") {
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
			res = true
		}
	}
	d.e.style.hasInitWith = res
	d.e.style.hasInitWithChecked = true
	return res
}

type givenBucketKey struct {
	pos    int
	family string
	ndp    string
}

type givenItemCount struct {
	given string
	key   string
	count int
}

type givenBucket struct {
	items []givenItemCount
}

func (d *disambiguator) renderGivenCached(cache map[string][3]string, hasCache map[string][3]bool, given string, level int) string {
	if level == givenDefault {
		return ""
	}
	if h := hasCache[given]; h[level] {
		return cache[given][level]
	}
	var out string
	switch level {
	case givenFull:
		out = initializeWithStr(given, ".", true, true)
	case givenInitials:
		if !d.hasInitializeWith {
			out = given
		} else {
			out = initializeWithStr(given, ".", true, false)
		}
	}
	c := cache[given]
	c[level] = out
	cache[given] = c
	h := hasCache[given]
	h[level] = true
	hasCache[given] = h
	return out
}

func (d *disambiguator) expandGivensByRuleFast(ids []string) {
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	withInitials := strings.HasSuffix(d.rule, "-with-initials")
	maxLvl := givenFull
	if withInitials {
		maxLvl = givenInitials
	}

	rawBuckets := make(map[givenBucketKey]map[string]int, len(ids))
	nameLists := make([][]*nameValue, len(ids))
	for idx, id := range ids {
		list := d.nameList(id)
		nameLists[idx] = list
		limit := len(list)
		if primary && limit > 1 {
			limit = 1
		}
		for pos := 0; pos < limit; pos++ {
			nv := list[pos]
			if nv.given == "" {
				continue
			}
			bk := givenBucketKey{pos: pos, family: nv.family, ndp: nv.nonDroppingParticle}
			m := rawBuckets[bk]
			if m == nil {
				m = map[string]int{}
				rawBuckets[bk] = m
			}
			m[nv.given]++
		}
	}

	buckets := make([]givenBucket, 0, len(rawBuckets))
	for bk, m := range rawBuckets {
		if len(m) < 2 {
			continue
		}
		b := givenBucket{items: make([]givenItemCount, 0, len(m))}
		for g, cnt := range m {
			b.items = append(b.items, givenItemCount{given: g, key: bk.family + "\x00" + g, count: cnt})
		}
		buckets = append(buckets, b)
	}
	if len(buckets) == 0 {
		return
	}

	rCache := make(map[string][3]string, 64)
	rHas := make(map[string][3]bool, 64)

	ambigOf := func(levels map[string]int) int {
		total := 0
		for _, b := range buckets {
			byRender := make(map[string][2]int, len(b.items))
			for _, it := range b.items {
				rv := d.renderGivenCached(rCache, rHas, it.given, levels[it.key])
				st := byRender[rv]
				st[0] += it.count
				st[1] += it.count * it.count
				byRender[rv] = st
			}
			for _, st := range byRender {
				if st[0]*st[0] > st[1] {
					total += (st[0]*st[0] - st[1]) / 2
				}
			}
		}
		return total
	}

	cloneLevels := func(src map[string]int) map[string]int {
		dst := make(map[string]int, len(src))
		for k, v := range src {
			dst[k] = v
		}
		return dst
	}

	levels := map[string]int{}
	bestAmbig := ambigOf(levels)
	if bestAmbig == 0 {
		return
	}
	bestLevels := cloneLevels(levels)

	for round := 0; round < 4; round++ {
		changed := false
		next := cloneLevels(levels)
		for _, b := range buckets {
			byRender := make(map[string][]givenItemCount, len(b.items))
			for _, it := range b.items {
				rv := d.renderGivenCached(rCache, rHas, it.given, levels[it.key])
				byRender[rv] = append(byRender[rv], it)
			}
			for _, group := range byRender {
				if len(group) < 2 {
					continue
				}
				bumpable := 0
				for _, it := range group {
					if levels[it.key] < givenFull {
						bumpable++
					}
				}
				if bumpable < 2 {
					continue
				}
				for _, it := range group {
					lv := levels[it.key]
					if lv < givenFull {
						nl := lv + 1
						if nl > maxLvl {
							nl = maxLvl
						}
						if nl > next[it.key] {
							next[it.key] = nl
							changed = true
						}
					}
				}
			}
		}
		if !changed {
			break
		}
		levels = next
		cur := ambigOf(levels)
		if cur < bestAmbig {
			bestAmbig = cur
			bestLevels = cloneLevels(levels)
			if bestAmbig == 0 {
				break
			}
		}
	}
	levels = bestLevels

	keep := make(map[string]bool, len(levels))
	for _, b := range buckets {
		firstVal := ""
		diff := false
		for i, it := range b.items {
			rv := d.renderGivenCached(rCache, rHas, it.given, levels[it.key])
			if i == 0 {
				firstVal = rv
			} else if rv != firstVal {
				diff = true
				break
			}
		}
		if diff {
			for _, it := range b.items {
				keep[it.key] = true
			}
		}
	}
	for k := range levels {
		if !keep[k] || levels[k] == 0 {
			delete(levels, k)
		}
	}
	if len(levels) == 0 {
		return
	}

	for idx, id := range ids {
		list := nameLists[idx]
		limit := len(list)
		if primary && limit > 1 {
			limit = 1
		}
		var cfg *ambigConfig
		for pos := 0; pos < limit; pos++ {
			nv := list[pos]
			if nv.given == "" {
				continue
			}
			fk := nv.family + "\x00" + nv.given
			if lv := levels[fk]; lv > 0 {
				if cfg == nil {
					cfg = d.config(id)
				}
				if lv > cfg.givens[fk] {
					cfg.givens[fk] = lv
				}
			}
		}
	}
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
			key := givenKey(nv, i, d.rule)
			if v := cfg.givens[key]; v > levels[key] {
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
			key := givenKey(nv, i, d.rule)
			if lv := levels[key]; lv > cfg.givens[key] {
				cfg.givens[key] = lv
			}
		}
	}
}

func (d *disambiguator) expandGivensByRule(ids []string) {
	pairs := d.namePairs(ids)
	if len(pairs) == 0 {
		return
	}
	bestAmbig := d.givensAmbiguity(pairs)
	if bestAmbig == 0 {
		return
	}
	bestSnap := d.snapshotMap(ids)
	for round := 0; round < 4; round++ {
		changed := false
		for _, p := range pairs {
			if d.bumpGivens(p[0], p[1], d.rule) {
				changed = true
			}
		}
		if !changed {
			break
		}
		d.propagateGivens(ids)
		cur := d.givensAmbiguity(pairs)
		if cur < bestAmbig {
			bestAmbig = cur
			bestSnap = d.snapshotMap(ids)
			if bestAmbig == 0 {
				return
			}
		}
	}
	d.restoreMap(bestSnap)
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

func (d *disambiguator) resetStuckGivens(ids []string) {
	pairs := d.namePairs(ids)
	keep := map[string]bool{}
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	for _, p := range pairs {
		a := d.nameList(p[0])
		b := d.nameList(p[1])
		limit := len(a)
		if len(b) < limit {
			limit = len(b)
		}
		for i := 0; i < limit; i++ {
			if primary && i > 0 {
				break
			}
			if a[i].family != b[i].family || a[i].given == "" || b[i].given == "" || a[i].given == b[i].given {
				continue
			}
			if d.renderGivenLevel(p[0], a[i], i) != d.renderGivenLevel(p[1], b[i], i) {
				keep[p[0]+"\x00"+givenKey(a[i], i, d.rule)] = true
				keep[p[1]+"\x00"+givenKey(b[i], i, d.rule)] = true
			}
		}
	}
	for _, id := range ids {
		cfg := d.config(id)
		for k := range cfg.givens {
			if !keep[id+"\x00"+k] {
				delete(cfg.givens, k)
			}
		}
	}
}

func (d *disambiguator) namePairs(ids []string) [][2]string {
	var out [][2]string
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			a := d.nameList(ids[i])
			b := d.nameList(ids[j])
			if len(a) == 0 || len(b) == 0 {
				continue
			}
			if primary {
				if a[0].family == b[0].family && a[0].nonDroppingParticle == b[0].nonDroppingParticle &&
					a[0].given != "" && b[0].given != "" && a[0].given != b[0].given {
					out = append(out, [2]string{ids[i], ids[j]})
				}
				continue
			}
			limit := len(a)
			if len(b) < limit {
				limit = len(b)
			}
			hasDiffGivenSameFamily := false
			for k := 0; k < limit; k++ {
				if a[k].family == b[k].family && a[k].nonDroppingParticle == b[k].nonDroppingParticle &&
					a[k].given != "" && b[k].given != "" && a[k].given != b[k].given {
					hasDiffGivenSameFamily = true
					break
				}
			}
			if hasDiffGivenSameFamily {
				out = append(out, [2]string{ids[i], ids[j]})
			}
		}
	}
	return out
}

func (d *disambiguator) renderGivenLevel(id string, nv *nameValue, index int) string {
	level := d.givenLevel(id, nv, index)
	switch level {
	case givenFull:
		return initializeWithStr(nv.given, ".", true, true)
	case givenInitials:
		if !d.hasInitializeWith {
			return nv.given
		}
		return initializeWithStr(nv.given, ".", true, false)
	}
	return ""
}

func (d *disambiguator) givensAmbiguity(pairs [][2]string) int {
	n := 0
	primary := d.rule == "primary-name" || d.rule == "primary-name-with-initials"
	for _, p := range pairs {
		a := d.nameList(p[0])
		b := d.nameList(p[1])
		limit := len(a)
		if len(b) < limit {
			limit = len(b)
		}
		for i := 0; i < limit; i++ {
			if primary && i > 0 {
				break
			}
			if a[i].family != b[i].family || a[i].nonDroppingParticle != b[i].nonDroppingParticle {
				continue
			}
			if a[i].given == "" || b[i].given == "" || a[i].given == b[i].given {
				continue
			}
			if d.renderGivenLevel(p[0], a[i], i) == d.renderGivenLevel(p[1], b[i], i) {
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
		if ga.given == gb.given {
			continue
		}
		ka := givenKey(ga, i, rule)
		kb := givenKey(gb, i, rule)
		la := d.config(a).givens[ka]
		lb := d.config(b).givens[kb]
		if d.renderGivenLevel(a, ga, i) != d.renderGivenLevel(b, gb, i) {
			continue
		}
		if la < givenFull && lb < givenFull {
			d.config(a).givens[ka] = la + 1
			d.config(b).givens[kb] = lb + 1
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

func (d *disambiguator) sortForSuffix(members []string) []string {
	if d.e.style.bibliography != nil {
		if s := d.e.style.bibliography.kid("sort"); s != nil {
			var items []*item
			for _, id := range members {
				it := d.e.items[id]
				if it == nil {
					continue
				}
				items = append(items, it)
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

func (c *ctx) disambigGiven(optNode *node, nv *nameValue, index int) (*rt, bool) {
	if c.noDisambig {
		return nil, false
	}
	if c.e == nil || c.e.disambig == nil {
		return nil, false
	}
	if c.it == nil || nv.given == "" {
		return nil, false
	}
	level := c.e.disambig.givenLevel(c.it.id, nv, index)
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

func (c *ctx) disambigHasGiven(nv *nameValue, index int) bool {
	if c.noDisambig {
		return false
	}
	if c.e == nil || c.e.disambig == nil || c.it == nil || nv.given == "" {
		return false
	}
	return c.e.disambig.givenLevel(c.it.id, nv, index) > givenDefault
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
