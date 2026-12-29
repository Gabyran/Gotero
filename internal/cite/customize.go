package cite

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gotero/internal/csl"
)

const (
	NoAuthorLimit = 0

	mostAuthorsProbed  = 30
	showAllAuthorsFrom = 50
)

type StyleOptions struct {
	AuthorLimit     int
	AuthorsAfter    int
	UppercaseFamily bool
	ShortJournals   bool
	DOI             bool
	URL             bool
}

var insertableTypes = []string{
	"article-journal", "article-magazine", "article-newspaper", "article", "paper-conference",
	"chapter", "book", "thesis", "report", "dataset", "software",
}

func ReadStyleOptions(xmlText string) (StyleOptions, error) {
	probe, err := newStyleProbe(xmlText)
	if err != nil {
		return StyleOptions{}, err
	}
	return probe.options()
}

func CustomizeStyle(xmlText string, want StyleOptions) (string, error) {
	have, err := ReadStyleOptions(xmlText)
	if err != nil {
		return "", err
	}
	if want.UppercaseFamily != have.UppercaseFamily {
		if xmlText, err = withOwnBibliographyMacros(xmlText); err != nil {
			return "", err
		}
	}
	doc, err := newStyleSheet(xmlText)
	if err != nil {
		return "", err
	}
	areas := doc.customAreas()
	if len(areas) == 0 {
		return "", errors.New("cite: style has no layout")
	}
	nodes := doc.reachable(areas)
	if want.AuthorLimit != have.AuthorLimit || want.AuthorsAfter != have.AuthorsAfter {
		doc.limitAuthors(areas, nodes, want.AuthorLimit, want.AuthorsAfter)
	}
	if want.UppercaseFamily != have.UppercaseFamily {
		doc.uppercaseFamily(nodes, want.UppercaseFamily)
	}
	if want.ShortJournals != have.ShortJournals {
		doc.shortJournals(nodes, want.ShortJournals)
	}
	for _, field := range []struct {
		variable, prefix string
		add              bool
	}{
		{"DOI", ". https://doi.org/", want.DOI && !have.DOI},
		{"URL", ". ", want.URL && !have.URL},
	} {
		if !field.add {
			continue
		}
		types, err := typesWithout(xmlText, field.variable)
		if err != nil {
			return "", err
		}
		doc.appendVariable(areas[len(areas)-1], field.variable, field.prefix, types)
	}
	return doc.String(), nil
}

func StandaloneXML(style, parent *Style) (string, error) {
	if !style.IsDependent() {
		return style.XML, nil
	}
	if parent == nil {
		return "", fmt.Errorf("cite: dependent style %s requires parent %s", style.Title, style.Parent)
	}
	if style.DefaultLocale == "" {
		return parent.XML, nil
	}
	doc, err := newStyleSheet(parent.XML)
	if err != nil {
		return "", err
	}
	doc.setAttr(doc.root, "default-locale", style.DefaultLocale)
	return doc.String(), nil
}

func RenameStyle(xmlText, id, title string) (string, error) {
	doc, err := newStyleSheet(xmlText)
	if err != nil {
		return "", err
	}
	info := doc.root.kid("info")
	if info == nil || info.kid("id") == nil || info.kid("title") == nil {
		return "", errors.New("cite: style id or title missing")
	}
	doc.replaceBody(info.kid("id"), escapeXML(id))
	doc.replaceBody(info.kid("title"), escapeXML(title))
	for _, k := range info.kids {
		if k.name == "title-short" || k.name == "link" && k.attrs["rel"] == "self" {
			doc.remove(k)
		}
	}
	return doc.String(), nil
}

func (d *styleSheet) customAreas() []*xmlNode {
	bibliography, citation := d.root.kid("bibliography"), d.root.kid("citation")
	var areas []*xmlNode
	if citation != nil && (bibliography == nil || d.root.attrs["class"] == "note") {
		areas = append(areas, citation)
	}
	if bibliography != nil {
		areas = append(areas, bibliography)
	}
	return areas
}

func (d *styleSheet) macros() map[string]*xmlNode {
	out := map[string]*xmlNode{}
	for _, k := range d.root.kids {
		if k.name == "macro" {
			out[k.attrs["name"]] = k
		}
	}
	return out
}

func (d *styleSheet) reachable(areas []*xmlNode) []*xmlNode {
	macros := d.macros()
	seen := map[*xmlNode]bool{}
	var out []*xmlNode
	var visit func(n *xmlNode)
	visit = func(n *xmlNode) {
		if seen[n] {
			return
		}
		seen[n] = true
		out = append(out, n)
		if n.name == "text" {
			if macro := macros[n.attrs["macro"]]; macro != nil {
				visit(macro)
			}
		}
		for _, k := range n.kids {
			visit(k)
		}
	}
	for _, area := range areas {
		for _, k := range area.kids {
			if k.name == "layout" {
				visit(k)
			}
		}
	}
	return out
}

func withOwnBibliographyMacros(xmlText string) (string, error) {
	doc, err := newStyleSheet(xmlText)
	if err != nil {
		return "", err
	}
	bibliography, citation := doc.root.kid("bibliography"), doc.root.kid("citation")
	if bibliography == nil || citation == nil || doc.root.attrs["class"] == "note" {
		return xmlText, nil
	}
	forCitation := map[*xmlNode]bool{}
	for _, n := range doc.reachable([]*xmlNode{citation}) {
		forCitation[n] = true
	}
	nodes := doc.reachable([]*xmlNode{bibliography})
	var shared []*xmlNode
	own := map[string]string{}
	taken := doc.macros()
	for _, n := range nodes {
		if n.name != "macro" || !forCitation[n] {
			continue
		}
		name := n.attrs["name"] + "-bibliography"
		for taken[name] != nil {
			name += "-own"
		}
		own[n.attrs["name"]] = name
		taken[name] = n
		shared = append(shared, n)
	}
	if len(shared) == 0 {
		return xmlText, nil
	}
	copies := &styleSheet{text: xmlText, root: doc.root, tags: map[*xmlNode]string{}}
	for _, n := range nodes {
		if name := own[n.attrs["macro"]]; n.name == "text" && name != "" {
			target := doc
			if insideAny(n, shared) {
				target = copies
			}
			target.setAttr(n, "macro", name)
		}
	}
	var added strings.Builder
	for _, n := range shared {
		copies.setAttr(n, "name", own[n.attrs["name"]])
	}
	for _, n := range shared {
		added.WriteString("  " + copies.fragment(n) + "\n")
	}
	doc.edits = append(doc.edits, textEdit{bibliography.openFrom, bibliography.openFrom, strings.TrimLeft(added.String(), " ") + "  "})
	return doc.String(), nil
}

func insideAny(n *xmlNode, owners []*xmlNode) bool {
	for ; n != nil; n = n.parent {
		if slices.Contains(owners, n) {
			return true
		}
	}
	return false
}

func (d *styleSheet) fragment(n *xmlNode) string {
	part := &styleSheet{text: d.text[:n.closeTo], tags: map[*xmlNode]string{}}
	n.each(func(k *xmlNode) {
		if tag, ok := d.tags[k]; ok {
			part.tags[k] = tag
		}
	})
	return part.String()[n.openFrom:]
}

func (d *styleSheet) limitAuthors(areas, nodes []*xmlNode, limit, after int) {
	options := []string{"et-al-min", "et-al-use-first", "et-al-use-last"}
	for _, n := range nodes {
		if smallest, err := strconv.Atoi(n.attrs["et-al-min"]); err == nil && smallest < showAllAuthorsFrom {
			for _, option := range options {
				d.removeAttr(n, option)
			}
		}
	}
	for _, area := range areas {
		for _, option := range options {
			d.removeAttr(area, option)
		}
		switch {
		case limit != NoAuthorLimit:
			d.setAttr(area, "et-al-min", strconv.Itoa(limit+1))
			d.setAttr(area, "et-al-use-first", strconv.Itoa(after))
		case d.root.attrs["et-al-min"] != "":
			d.setAttr(area, "et-al-min", "1000")
			d.setAttr(area, "et-al-use-first", "1000")
		}
	}
}

func (d *styleSheet) uppercaseFamily(nodes []*xmlNode, on bool) {
	const upper = `<name-part name="family" text-case="uppercase"/>`
	for _, n := range nodes {
		switch {
		case n.name == "name" && n.attrs["form"] != "count":
			part := familyPart(n)
			switch {
			case part != nil && on:
				d.setAttr(part, "text-case", "uppercase")
			case part != nil && part.attrs["text-case"] == "uppercase":
				d.removeAttr(part, "text-case")
			case part == nil && on:
				d.prepend(n, upper)
			}
		case n.name == "names" && on && n.kid("name") == nil && !insideSubstitute(n):
			d.prepend(n, "<name>"+upper+"</name>")
		}
	}
}

func familyPart(n *xmlNode) *xmlNode {
	for _, k := range n.kids {
		if k.name == "name-part" && k.attrs["name"] == "family" {
			return k
		}
	}
	return nil
}

func insideSubstitute(n *xmlNode) bool {
	for n = n.parent; n != nil; n = n.parent {
		if n.name == "substitute" {
			return true
		}
	}
	return false
}

func (d *styleSheet) shortJournals(nodes []*xmlNode, on bool) {
	for _, n := range nodes {
		if n.name != "text" {
			continue
		}
		switch n.attrs["variable"] {
		case "container-title":
			if on {
				d.setAttr(n, "form", "short")
			} else {
				d.removeAttr(n, "form")
			}
		case "container-title-short":
			if !on {
				d.setAttr(n, "variable", "container-title")
			}
		}
	}
}

func (d *styleSheet) appendVariable(area *xmlNode, variable, prefix string, types []string) {
	content := fmt.Sprintf(`<choose><if type="%s" match="any"><text variable="%s" prefix="%s"/></if></choose>`,
		strings.Join(types, " "), variable, prefix)
	for _, k := range area.kids {
		if k.name == "layout" {
			d.append(k, content)
		}
	}
}

type styleProbe struct {
	engine          *Engine
	hasBibliography bool
}

func newStyleProbe(xmlText string) (*styleProbe, error) {
	style, err := ParseStyle(xmlText)
	if err != nil {
		return nil, err
	}
	engine, err := standaloneEngine(xmlText, "", nil)
	if err != nil {
		return nil, err
	}
	return &styleProbe{engine: engine, hasBibliography: style.HasBibliography}, nil
}

func standaloneEngine(xmlText, locale string, omitted []string) (*Engine, error) {
	style, err := ParseStyle(xmlText)
	if err != nil {
		return nil, err
	}
	if style.IsDependent() {
		return nil, fmt.Errorf("cite: dependent style %s requires parent %s", style.Title, style.Parent)
	}
	store := NewMemoryStyleStore()
	ctx := context.Background()
	if err := store.Put(ctx, style); err != nil {
		return nil, err
	}
	svc := NewService(NewStyleManager(store), EmbeddedLocales{}, csl.New())
	svc.OmitVariables = func(string) []string { return omitted }
	if strings.TrimSpace(locale) == "" {
		locale = style.DefaultLocale
	}
	if strings.TrimSpace(locale) == "" {
		locale = "en-US"
	}
	return svc.Acquire(ctx, style.ID, locale, "text")
}

func (p *styleProbe) render(item map[string]any) (string, error) {
	ctx := context.Background()
	id := item["id"].(string)
	if err := p.engine.Put(ctx, item); err != nil {
		return "", err
	}
	if !p.hasBibliography {
		return p.engine.Citation(ctx, []CitationItem{{ID: id}}, "text")
	}
	out, err := p.engine.Bibliography(ctx, []string{id}, "text")
	if err != nil {
		return "", err
	}
	return out.Output, nil
}

func probeItem(id, itemType string, authors int) map[string]any {
	names := make([]map[string]any, authors)
	for i := range names {
		names[i] = map[string]any{"family": probeFamily(i), "given": "Zed"}
	}
	return map[string]any{
		"id": id, "type": itemType, "title": "Probe title", "author": names,
		"container-title": "Longjournalname", "container-title-short": "Shrtjrnl",
		"volume": "3", "issue": "4", "page": "5-6", "publisher": "Press", "publisher-place": "Town",
		"issued":   map[string]any{"date-parts": [][]int{{2020, 1, 2}}},
		"accessed": map[string]any{"date-parts": [][]int{{2021, 1, 2}}},
	}
}

func probeFamily(i int) string {
	return "Qx" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + "vz"
}

func (p *styleProbe) options() (StyleOptions, error) {
	var out StyleOptions
	text, err := p.render(probeItem("journal", "article-journal", 1))
	if err != nil {
		return out, err
	}
	out.UppercaseFamily = strings.Contains(text, strings.ToUpper(probeFamily(0)))
	out.ShortJournals = strings.Contains(strings.ToLower(text), "shrtjrnl")
	if out.DOI, err = p.shows("article-journal", "DOI"); err != nil {
		return out, err
	}
	if out.URL, err = p.shows("article-journal", "URL"); err != nil {
		return out, err
	}
	for n := 2; n <= mostAuthorsProbed; n++ {
		text, err := p.render(probeItem("authors-"+strconv.Itoa(n), "article-journal", n))
		if err != nil {
			return out, err
		}
		shown := 0
		for i := range n {
			if strings.Contains(strings.ToLower(text), strings.ToLower(probeFamily(i))) {
				shown++
			}
		}
		if shown < n {
			out.AuthorLimit, out.AuthorsAfter = n-1, shown
			return out, nil
		}
	}
	return out, nil
}

func (p *styleProbe) shows(itemType, variable string) (bool, error) {
	item := probeItem(itemType+"-"+variable, itemType, 1)
	value := map[string]string{"DOI": "10.5555/probe", "URL": "https://probe.example/x"}[variable]
	item[variable] = value
	text, err := p.render(item)
	return strings.Contains(strings.ToLower(text), value), err
}

func typesWithout(xmlText, variable string) ([]string, error) {
	probe, err := newStyleProbe(xmlText)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, itemType := range insertableTypes {
		shown, err := probe.shows(itemType, variable)
		if err != nil {
			return nil, err
		}
		if !shown {
			out = append(out, itemType)
		}
	}
	return out, nil
}

func PreviewStyleWith(xmlText string, omitted []string) (PreviewResult, error) {
	engine, err := standaloneEngine(xmlText, "", omitted)
	if err != nil {
		return PreviewResult{}, err
	}
	return previewResult(engine, customizeSampleItems())
}

func customizeSampleItems() []map[string]any {
	names := func(pairs ...string) []map[string]any {
		var out []map[string]any
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, map[string]any{"family": pairs[i], "given": pairs[i+1]})
		}
		return out
	}
	year := func(y int) map[string]any { return map[string]any{"date-parts": [][]int{{y}}} }
	return []map[string]any{
		{
			"id": "sample-1", "type": "article-journal", "language": "en",
			"title":           "A Fast Learning Algorithm for Deep Belief Nets",
			"author":          names("Hinton", "Geoffrey E.", "Osindero", "Simon", "Teh", "Yee-Whye"),
			"container-title": "Neural Computation", "container-title-short": "Neural Comput.",
			"volume": "18", "issue": "7", "page": "1527-1554", "issued": year(2006),
			"DOI": "10.1162/neco.2006.18.7.1527", "URL": "https://doi.org/10.1162/neco.2006.18.7.1527",
		},
		{
			"id": "sample-2", "type": "paper-conference", "language": "en",
			"title": "Attention Is All You Need",
			"author": names("Vaswani", "Ashish", "Shazeer", "Noam", "Parmar", "Niki", "Uszkoreit", "Jakob",
				"Jones", "Llion", "Gomez", "Aidan N.", "Kaiser", "Łukasz", "Polosukhin", "Illia"),
			"container-title": "Advances in Neural Information Processing Systems", "container-title-short": "Adv. Neural Inf. Process. Syst.",
			"volume": "30", "page": "5998-6008", "issued": year(2017),
			"URL": "https://papers.nips.cc/paper/7181-attention-is-all-you-need",
		},
		{
			"id": "sample-3", "type": "article-journal", "language": "zh-CN",
			"title":           "卷积神经网络研究综述",
			"author":          names("周", "飞燕", "金", "林鹏", "董", "军"),
			"container-title": "计算机学报",
			"volume":          "40", "issue": "6", "page": "1229-1251", "issued": year(2017),
			"DOI": "10.11897/SP.J.1016.2017.01229",
		},
	}
}
