package app

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

const quickSuggestLimit = 8

type quickCondBadge struct {
	Key     string
	Label   string
	Negated bool
}

type quickSuggestItem struct {
	Index       int
	Key         string
	Display     string
	Hint        string
	Insert      string
	ReplaceFrom int
	Complete    bool
}

var quickShortPrefixes = []string{
	"by:",
	"tag:",
	"year:",
	"journal:",
	"type:",
	"title:",
	"after:",
	"before:",
	"author:",
	"doi:",
	"isbn:",
	"collection:",
	"note:",
	"has:",
	"tags:",
}

var quickNaturalTemplates = []string{
	"creator is ",
	"title contains ",
	"tag is ",
	"item type is ",
	"date after ",
	"date before ",
	"added between ",
	"number of tags between ",
	"number of notes >= ",
	"number of attachments > ",
	"original date before ",
}

var quickHasValues = []string{
	"attachment",
	"pdf",
	"note",
	"annotation",
	"tag",
	"doi",
	"isbn",
	"url",
	"abstract",
	"ebook",
	"image",
}

func quickSyntaxTextRanges(q string) []ui.TextRange {
	if strings.TrimSpace(q) == "" {
		return nil
	}
	parsed := store.ParseQuickSearch(q)
	var out []ui.TextRange
	for _, tok := range parsed.Tokens {
		switch tok.Kind {
		case store.TokenCondition:
			if tok.Valid {
				out = append(out, ui.TextRange{
					Start:      tok.Start,
					End:        tok.End,
					Color:      s.Palette.Accent,
					Weight:     s.Medium,
					Background: s.Palette.Selection,
					Radius:     4,
					PaddingX:   2,
				})
			} else if strings.HasSuffix(tok.Raw, ":") {
				out = append(out, ui.TextRange{
					Start:  tok.Start,
					End:    tok.End,
					Color:  s.Palette.Accent,
					Weight: s.Medium,
				})
			}
		case store.TokenOperator, store.TokenParen:
			if parsed.HasSyntax {
				out = append(out, ui.TextRange{
					Start:  tok.Start,
					End:    tok.End,
					Color:  s.Palette.Accent,
					Weight: s.Semibold,
				})
			}
		}
	}
	return out
}

func quickFieldDisplayName(field string) string {
	switch field {
	case "creator":
		return tr("创作者")
	case "tag":
		return trCtx("z11search", "标签")
	case "title":
		return tr("标题")
	case "year":
		return tr("年份")
	case "itemType":
		return tr("条目类型")
	case "dateAdded":
		return tr("添加日期")
	case "dateModified":
		return tr("修改日期")
	case "collection":
		return trCtx("z11search", "分类")
	case "note", "childNote":
		return trCtx("z11search", "笔记")
	case "annotation", "annotationText", "annotationComment":
		return trCtx("z11search", "批注")
	case "has":
		return tr("有")
	case "numTags":
		return tr("标签数")
	case "numNotes":
		return tr("笔记数")
	case "numAttachments":
		return tr("附件数")
	case "numAnnotations":
		return tr("批注数")
	case "key":
		return tr("条目键")
	case "anyField", "field":
		return tr("任何字段")
	case "fulltextContent":
		return tr("附件内容")
	}
	return fieldName(field)
}

func quickCondBadgesFromText(q string) []quickCondBadge {
	if strings.TrimSpace(q) == "" {
		return nil
	}
	parsed := store.ParseQuickSearch(q)
	if !parsed.HasSyntax {
		return nil
	}
	var out []quickCondBadge
	for i, c := range parsed.Conditions {
		if !c.Valid {
			continue
		}
		name := quickFieldDisplayName(c.Field)
		neg := c.Negated || c.Operator == "isNot" || c.Operator == "doesNotContain"
		var lbl string
		switch {
		case c.Operator == "between":
			lbl = fmt.Sprintf("%s: %s–%s", name, c.Value, c.ValueEnd)
		case neg:
			lbl = fmt.Sprintf("%s ≠ %s", name, c.Value)
		case c.Operator == "isAfter":
			lbl = fmt.Sprintf("%s > %s", name, c.Value)
		case c.Operator == "isBefore":
			lbl = fmt.Sprintf("%s < %s", name, c.Value)
		case c.Operator == ">=" || c.Operator == "<=" || c.Operator == ">" || c.Operator == "<":
			lbl = fmt.Sprintf("%s %s %s", name, c.Operator, c.Value)
		default:
			lbl = fmt.Sprintf("%s: %s", name, c.Value)
		}
		out = append(out, quickCondBadge{
			Key:     fmt.Sprintf("%d:%d:%s", i, c.Start, lbl),
			Label:   lbl,
			Negated: neg,
		})
	}
	return out
}

func (a *App) quickSearchOverlay(anchor ui.Element) {
	sv := a.sv()
	openReactive := func() bool {
		if !sv.focused.Get() {
			return false
		}
		txt := sv.text.Get()
		if len(quickCondBadgesFromText(txt)) > 0 {
			return true
		}
		return len(sv.acItems.Get()) > 0 && !sv.acClosed.Get()
	}

	ui.Show(openReactive, func() {
		ui.AttachTo(anchor, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4}, func(panel ui.Element) {
			panel.Style(
				s.MinWidth(248), s.MaxWidth(360), s.Padding(spaceTight), s.Radius(8), s.Gap(spaceTight),
				s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.16)}),
			).Label(tr("搜索语法补全"))

			ui.Show(func() bool { return len(quickCondBadgesFromText(sv.text.Get())) > 0 }, func() {
				ui.Row().Key("qs.badges").
					Style(s.Width(s.Fill), s.Wrap(true), s.Gap(spaceTight), s.Padding(spaceHair, spaceTight), s.Align(s.Center)).
					Label(tr("语法条件")).
					Children(func() {
						ui.For(
							func() []quickCondBadge { return quickCondBadgesFromText(sv.text.Get()) },
							func(b quickCondBadge) string { return b.Key },
							func(b quickCondBadge) {
								ui.Row().
									Style(
										s.Padding(spaceHair, spaceGroup), s.Radius(999),
										s.Background(s.Palette.Selection),
										s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
									).
									Children(func() {
										ui.Text(b.Label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.Accent), s.SingleLine(true))
									})
							},
						)
					})
			})

			ui.Show(func() bool { return len(sv.acItems.Get()) > 0 && !sv.acClosed.Get() }, func() {
				ui.Column().Key("qs.ac.list").
					Style(s.Width(s.Fill), s.MaxHeight(220), s.Overflow(s.Scroll), s.Gap(spaceHair)).
					Children(func() {
						ui.For(
							sv.acItems,
							func(it quickSuggestItem) string { return it.Key },
							func(it quickSuggestItem) {
								sel := func() bool { return sv.acIdx.Get() == it.Index }
								ui.ButtonBase().Key("qs.ac."+it.Key).KeepFocus().
									Style(
										s.Direction(s.Horizontal), s.Width(s.Fill),
										s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(spaceGroup),
										s.Padding(spaceTight, spaceGroup), s.Radius(5),
										s.When(sel, s.Background(s.Palette.Accent)),
										s.When(func() bool { return !sel() }, s.Hover(s.Background(s.Palette.SurfaceHover))),
									).
									Label(it.Display).
									OnClick(func() {
										a.acceptQuickSuggestion(it, nil)
									}).
									Children(func() {
										ui.Text(it.Display).Style(
											s.FontSize(12), s.SingleLine(true), s.Shrink(1), s.MinWidth(0),
											s.When(sel, s.TextColor(s.Palette.AccentText)),
											s.When(func() bool { return !sel() }, s.TextColor(s.Palette.Text)),
										)
										if it.Hint != "" {
											ui.Text(it.Hint).Style(
												s.FontSize(11), s.SingleLine(true), s.NoShrink(true),
												s.When(sel, s.TextColor(s.Palette.AccentText)),
												s.When(func() bool { return !sel() }, s.TextColor(s.Palette.TextMuted)),
											)
										}
									})
							},
						)
					})
			})
		})
	})
}

func (a *App) onQuickTextKey(k ui.TextKey) bool {
	sv := a.sv()
	if sv.input != nil && sv.input.Composing() {
		switch k.Key {
		case ui.KeyEnter, ui.KeyUp, ui.KeyDown, ui.KeyTab, ui.KeyEscape:
			return true
		}
		return false
	}
	matches := a.srch.acList
	open := len(matches) > 0 && !a.srch.acClosed
	switch {
	case k.Key == ui.KeyEscape:
		if open {
			a.srch.acClosed = true
			a.srch.acIdx = -1
			sv.acClosed.Set(true)
			sv.acIdx.Set(-1)
			return true
		}
		return false
	case k.Key == ui.KeyDown && open:
		a.srch.acIdx = min(a.srch.acIdx+1, len(matches)-1)
		sv.acIdx.Set(a.srch.acIdx)
		return true
	case k.Key == ui.KeyUp && open:
		if a.srch.acIdx <= 0 {
			a.srch.acIdx = len(matches) - 1
		} else {
			a.srch.acIdx--
		}
		sv.acIdx.Set(a.srch.acIdx)
		return true
	case k.Key == ui.KeyTab && k.Mods == 0 && open:
		idx := a.srch.acIdx
		if idx < 0 || idx >= len(matches) {
			idx = 0
		}
		a.acceptQuickSuggestion(matches[idx], k.SetText)
		return true
	case k.Key == ui.KeyEnter && k.Mods == 0:
		if open && a.srch.acIdx >= 0 && a.srch.acIdx < len(matches) {
			a.acceptQuickSuggestion(matches[a.srch.acIdx], k.SetText)
			return true
		}
		a.runFilter()
		return true
	}
	return false
}

func (a *App) acceptQuickSuggestion(item quickSuggestItem, setTextFn func(string)) {
	sv := a.sv()
	curRunes := []rune(a.srch.text)
	from := min(max(item.ReplaceFrom, 0), len(curRunes))
	newText := string(curRunes[:from]) + item.Insert
	a.srch.text = newText
	a.srch.acLastQ = newText
	sv.text.Set(newText)
	if setTextFn != nil {
		setTextFn(newText)
	}
	if sv.input != nil && sv.input.Valid() {
		n := len([]rune(newText))
		sv.input.SetTextSelection(n, n)
	}
	if item.Complete {
		a.srch.acList = nil
		a.srch.acIdx = -1
		a.srch.acClosed = true
		sv.acItems.Set(nil)
		sv.acIdx.Set(-1)
		sv.acClosed.Set(true)
		a.runFilter()
		return
	}
	a.refreshQuickSuggestions(newText)
	a.runFilterSoon()
}

func (a *App) updateQuickSuggestions(q string) {
	sv := a.sv()
	if q != a.srch.acLastQ {
		a.srch.acLastQ = q
		a.srch.acIdx = -1
		a.srch.acClosed = false
		sv.acIdx.Set(-1)
		sv.acClosed.Set(false)
	}
	a.refreshQuickSuggestions(q)
}

func (a *App) refreshQuickSuggestions(q string) {
	sv := a.sv()
	items := a.computeQuickSuggestions(q)
	for i := range items {
		items[i].Index = i
		items[i].Key = fmt.Sprintf("%d:%s", i, items[i].Insert)
	}
	a.srch.acList = items
	if a.srch.acIdx >= len(items) {
		a.srch.acIdx = len(items) - 1
		sv.acIdx.Set(a.srch.acIdx)
	}
	sv.acItems.Set(slices.Clone(items))
}

func quickQuoteIfSpace(v string) string {
	for _, r := range v {
		if unicode.IsSpace(r) {
			return `"` + strings.ReplaceAll(v, `"`, `\"`) + `"`
		}
	}
	return v
}

func findClauseStartRune(runes []rune) int {
	start := 0
	for i := 0; i < len(runes); i++ {
		if runes[i] == '(' {
			start = i + 1
			continue
		}
		if unicode.IsSpace(runes[i]) {
			rest := strings.ToLower(string(runes[i+1:]))
			for _, kw := range []string{"and ", "or ", "not "} {
				if strings.HasPrefix(rest, kw) {
					start = i + 1 + len([]rune(kw))
				}
			}
		}
	}
	for start < len(runes) && unicode.IsSpace(runes[start]) {
		start++
	}
	return start
}

func (a *App) computeQuickSuggestions(q string) []quickSuggestItem {
	if q == "" {
		return nil
	}
	runes := []rune(q)
	clauseStart := findClauseStartRune(runes)
	clause := string(runes[clauseStart:])
	clauseLower := strings.ToLower(clause)

	if nlItems, ok := a.matchNaturalValueSuggestions(clauseStart, clause, clauseLower); ok {
		return trimQuickSuggestions(nlItems)
	}

	endsSpace := len(runes) > 0 && unicode.IsSpace(runes[len(runes)-1])
	if endsSpace {
		var out []quickSuggestItem
		if strings.TrimSpace(clauseLower) != "" {
			for _, tmpl := range quickNaturalTemplates {
				if strings.HasPrefix(tmpl, clauseLower) && tmpl != clauseLower {
					out = append(out, quickSuggestItem{
						Display:     strings.TrimSpace(tmpl),
						Hint:        tr("自然语言"),
						Insert:      tmpl,
						ReplaceFrom: clauseStart,
						Complete:    false,
					})
				}
			}
		}
		return trimQuickSuggestions(out)
	}

	tokStart := len(runes)
	for tokStart > 0 && !unicode.IsSpace(runes[tokStart-1]) && runes[tokStart-1] != '(' {
		tokStart--
	}
	tok := string(runes[tokStart:])
	if colon := strings.IndexByte(tok, ':'); colon > 0 {
		rawPrefix := tok[:colon+1]
		pref := strings.TrimPrefix(tok[:colon], "-")
		partial := strings.TrimPrefix(tok[colon+1:], `"`)
		partial = strings.TrimSuffix(partial, `"`)
		return trimQuickSuggestions(a.shortPrefixValueSuggestions(tokStart, rawPrefix, strings.ToLower(pref), partial))
	}

	var out []quickSuggestItem
	neg := ""
	tokClean := tok
	if strings.HasPrefix(tokClean, "-") && len(tokClean) > 1 {
		neg = "-"
		tokClean = tokClean[1:]
	}
	tokLower := strings.ToLower(tokClean)
	if tokLower != "" {
		for _, pref := range quickShortPrefixes {
			if strings.HasPrefix(pref, tokLower) && pref != tokLower {
				out = append(out, quickSuggestItem{
					Display:     neg + pref,
					Hint:        tr("条件前缀"),
					Insert:      neg + pref,
					ReplaceFrom: tokStart,
					Complete:    false,
				})
			}
		}
	}
	if neg == "" && strings.TrimSpace(clauseLower) != "" {
		for _, tmpl := range quickNaturalTemplates {
			if strings.HasPrefix(tmpl, clauseLower) && tmpl != clauseLower {
				out = append(out, quickSuggestItem{
					Display:     strings.TrimSpace(tmpl),
					Hint:        tr("自然语言"),
					Insert:      tmpl,
					ReplaceFrom: clauseStart,
					Complete:    false,
				})
			}
		}
	}
	return trimQuickSuggestions(out)
}

func (a *App) matchNaturalValueSuggestions(clauseStart int, clause, clauseLower string) ([]quickSuggestItem, bool) {
	type nlPattern struct {
		head string
		kind string
	}
	patterns := []nlPattern{
		{"creator is ", "creator"},
		{"author is ", "creator"},
		{"creator contains ", "creator"},
		{"tag is ", "tag"},
		{"tag contains ", "tag"},
		{"item type is ", "type"},
		{"type is ", "type"},
		{"collection is ", "collection"},
		{"collection contains ", "collection"},
	}
	for _, pt := range patterns {
		if !strings.HasPrefix(clauseLower, pt.head) {
			continue
		}
		headLen := len([]rune(pt.head))
		clauseRunes := []rune(clause)
		origHead := string(clauseRunes[:headLen])
		partial := strings.TrimSpace(strings.Trim(string(clauseRunes[headLen:]), `"`))
		items := a.shortPrefixValueSuggestions(clauseStart, origHead, pt.kind, partial)
		for i := range items {
			items[i].Display = strings.TrimSpace(origHead) + " " + strings.TrimPrefix(items[i].Display, origHead)
		}
		return items, true
	}
	return nil, false
}

func (a *App) shortPrefixValueSuggestions(replaceFrom int, rawPrefix, kind, partial string) []quickSuggestItem {
	fPart := store.Fold(strings.TrimSpace(partial))
	var out []quickSuggestItem
	switch kind {
	case "tag", "tags":
		for _, tg := range a.quickLibraryTags(fPart) {
			ft := store.Fold(tg)
			if fPart != "" && !strings.Contains(ft, fPart) {
				continue
			}
			qv := quickQuoteIfSpace(tg)
			out = append(out, quickSuggestItem{
				Display:     rawPrefix + qv,
				Hint:        tr("库内标签"),
				Insert:      rawPrefix + qv + " ",
				ReplaceFrom: replaceFrom,
				Complete:    true,
			})
		}
		sortPrefixFirst(out, rawPrefix, fPart)
	case "by", "author", "creator":
		for _, cr := range a.quickLibraryCreators(fPart) {
			fl := store.Fold(cr.Last)
			ff := store.Fold(strings.TrimSpace(cr.First + " " + cr.Last))
			if fPart != "" && !strings.Contains(fl, fPart) && !strings.Contains(ff, fPart) {
				continue
			}
			qv := quickQuoteIfSpace(cr.Last)
			hint := tr("库内作者")
			if cr.First != "" {
				hint = cr.First + " " + cr.Last
			}
			out = append(out, quickSuggestItem{
				Display:     rawPrefix + qv,
				Hint:        hint,
				Insert:      rawPrefix + qv + " ",
				ReplaceFrom: replaceFrom,
				Complete:    true,
			})
		}
		sortPrefixFirst(out, rawPrefix, fPart)
	case "type":
		if sc, err := zschema.Load(); err == nil {
			for _, tn := range sc.TypeNames() {
				if tn == "annotation" {
					continue
				}
				lbl := typeName(tn)
				if fPart != "" && !strings.Contains(store.Fold(tn), fPart) && !strings.Contains(store.Fold(lbl), fPart) {
					continue
				}
				out = append(out, quickSuggestItem{
					Display:     rawPrefix + tn,
					Hint:        lbl,
					Insert:      rawPrefix + tn + " ",
					ReplaceFrom: replaceFrom,
					Complete:    true,
				})
			}
			sortPrefixFirst(out, rawPrefix, fPart)
		}
	case "collection", "in":
		for _, c := range a.sig().colls.Peek() {
			if fPart != "" && !strings.Contains(store.Fold(c.Name), fPart) {
				continue
			}
			qv := quickQuoteIfSpace(c.Name)
			out = append(out, quickSuggestItem{
				Display:     rawPrefix + qv,
				Hint:        trCtx("z11search", "分类"),
				Insert:      rawPrefix + qv + " ",
				ReplaceFrom: replaceFrom,
				Complete:    true,
			})
		}
		sortPrefixFirst(out, rawPrefix, fPart)
	case "has":
		for _, hv := range quickHasValues {
			if fPart != "" && !strings.HasPrefix(hv, fPart) {
				continue
			}
			out = append(out, quickSuggestItem{
				Display:     rawPrefix + hv,
				Hint:        tr("有"),
				Insert:      rawPrefix + hv + " ",
				ReplaceFrom: replaceFrom,
				Complete:    true,
			})
		}
	case "journal", "publication", "venue":
		if a.st != nil && fPart != "" {
			if vals, err := a.st.FieldValuePrefix(1, "publicationTitle", partial, quickSuggestLimit); err == nil {
				for _, v := range vals {
					qv := quickQuoteIfSpace(v)
					out = append(out, quickSuggestItem{
						Display:     rawPrefix + qv,
						Hint:        fieldName("publicationTitle"),
						Insert:      rawPrefix + qv + " ",
						ReplaceFrom: replaceFrom,
						Complete:    true,
					})
				}
			}
		}
	}
	return out
}

func sortPrefixFirst(items []quickSuggestItem, rawPrefix, fPart string) {
	if fPart == "" {
		return
	}
	sort.SliceStable(items, func(i, j int) bool {
		vi := store.Fold(strings.Trim(strings.TrimPrefix(items[i].Display, rawPrefix), `"`))
		vj := store.Fold(strings.Trim(strings.TrimPrefix(items[j].Display, rawPrefix), `"`))
		pi := strings.HasPrefix(vi, fPart)
		pj := strings.HasPrefix(vj, fPart)
		if pi != pj {
			return pi
		}
		return vi < vj
	})
}

func trimQuickSuggestions(items []quickSuggestItem) []quickSuggestItem {
	if len(items) > quickSuggestLimit {
		return items[:quickSuggestLimit]
	}
	return items
}

func escapeSQLLike(str string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(str)
}

func (a *App) quickLibraryTags(fPart string) []string {
	if a == nil {
		return nil
	}
	if tgs := a.sig().tags.Peek(); len(tgs) > 0 {
		return tgs
	}
	if a.st == nil {
		return nil
	}
	var (
		r   *store.Rows
		err error
	)
	if fPart == "" {
		r, err = a.st.Query(`SELECT DISTINCT t.name AS name FROM tags t JOIN items i ON i.id = t.item WHERE t.name <> '' AND i.deleted = 0 ORDER BY t.name COLLATE NOCASE LIMIT 60`)
	} else {
		r, err = a.st.Query(`SELECT DISTINCT t.name AS name FROM tags t JOIN items i ON i.id = t.item WHERE t.name <> '' AND i.deleted = 0 ORDER BY t.name COLLATE NOCASE`)
	}
	if err != nil {
		return nil
	}
	var out []string
	for r.Next() {
		nm := r.Str("name")
		if fPart != "" && !strings.Contains(store.Fold(nm), fPart) {
			continue
		}
		out = append(out, nm)
	}
	return out
}

func (a *App) quickLibraryCreators(fPart string) []store.CreatorMatch {
	if a == nil || a.st == nil {
		return nil
	}
	var (
		r   *store.Rows
		err error
	)
	if fPart == "" {
		r, err = a.st.Query(`SELECT DISTINCT c.last AS last, c.first AS first FROM creators c JOIN items i ON i.id = c.item WHERE c.last <> '' AND i.deleted = 0 ORDER BY c.last_fold, c.first_fold LIMIT 60`)
	} else {
		esc := escapeSQLLike(fPart)
		subPat := "%" + esc + "%"
		prefPat := esc + "%"
		r, err = a.st.Query(`SELECT DISTINCT c.last AS last, c.first AS first
			FROM creators c JOIN items i ON i.id = c.item
			WHERE c.last <> '' AND i.deleted = 0
			  AND (
			    c.last_fold LIKE ? ESCAPE '\'
			    OR c.first_fold LIKE ? ESCAPE '\'
			    OR (c.first_fold || ' ' || c.last_fold) LIKE ? ESCAPE '\'
			    OR (c.last_fold || ' ' || c.first_fold) LIKE ? ESCAPE '\'
			    OR c.last LIKE ? ESCAPE '\'
			    OR c.first LIKE ? ESCAPE '\'
			  )
			ORDER BY (c.last_fold LIKE ? ESCAPE '\') DESC, c.last_fold, c.first_fold
			LIMIT 200`,
			subPat, subPat, subPat, subPat, subPat, subPat, prefPat)
	}
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []store.CreatorMatch
	for r.Next() {
		last := strings.TrimSpace(r.Str("last"))
		first := strings.TrimSpace(r.Str("first"))
		key := store.Fold(last)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, store.CreatorMatch{Last: last, First: first})
	}
	return out
}
