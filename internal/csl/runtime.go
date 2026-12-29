package csl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/text/collate"
)

const processorVersion = "1.4.61"

type engine struct {
	styleName            string
	style                *style
	loc                  *localeSet
	layouts              map[string]*areaLayouts
	formatName           string
	items                map[string]*item
	order                []string
	renderIDs            []string
	citationNumbers      map[string]int
	yearSuffix           map[string]string
	sortCite             *citeItem
	strictNoNames        bool
	numberWithinCitation bool
	parseNames           bool
	previewEmptyError    bool
	disambig             *disambiguator
	coll                 *collate.Collator
	wrapURLAndDOI        bool
	linkCitations        bool
	seqIndex             map[string]int
	seqGen               int
	itemGen              int
}

func (e *engine) outFormat() *outFormat {
	if e.linkCitations && e.formatName == "rtf" {
		return formatRTFLinked
	}
	return formatByName(e.formatName)
}

func newEngine(styleXML, lang string, locales map[string]string, formatName string, forceLocale bool, uppercaseSubtitles bool) (*engine, error) {
	st, err := newStyle([]byte(styleXML))
	if err != nil {
		return nil, err
	}
	loc, err := newLocaleSet(st, lang, locales, forceLocale)
	if err != nil {
		return nil, err
	}
	if st.uppercaseSubtitles || uppercaseSubtitles {
		st.uppercaseSubtitles = true
	}
	e := &engine{
		style:           st,
		loc:             loc,
		formatName:      formatName,
		items:           map[string]*item{},
		citationNumbers: map[string]int{},
		yearSuffix:      map[string]string{},
	}
	e.prepareLayouts(locales)
	e.disambig = newDisambiguator(e)
	return e, nil
}

func (e *engine) registerClusters(clusters [][]citeItem) {
	if e.disambig == nil {
		return
	}
	e.disambig.compute(clusters)
}

func (e *engine) setFormat(name string) {
	e.formatName = name
}

func (e *engine) putItem(id string, raw map[string]any) {
	e.itemGen++
	it := newItem(raw, e.parseNames)
	it.id = id
	it.layoutLang = e.layoutLang(it)
	if _, exists := e.items[id]; !exists {
		e.order = append(e.order, id)
	}
	e.items[id] = it
}

func (e *engine) sortUsesCitationNumber(sortNode *node) bool {
	var scan func(n *node, depth int) bool
	scan = func(n *node, depth int) bool {
		if n == nil || depth > 24 {
			return false
		}
		if n.attr("variable") == "citation-number" {
			return true
		}
		if m := n.attr("macro"); m != "" && e.style != nil {
			if scan(e.style.macros[m], depth+1) {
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
	return scan(sortNode, 0)
}

func (e *engine) updateItems(ids []string) {
	e.itemGen++
	e.renderIDs = nil
	e.citationNumbers = map[string]int{}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, ok := e.items[id]; !ok {
			continue
		}
		if _, ok := e.citationNumbers[id]; !ok {
			e.citationNumbers[id] = len(e.citationNumbers) + 1
		}
		e.renderIDs = append(e.renderIDs, id)
	}
	if e.disambig != nil {
		var cluster []citeItem
		seen := map[string]bool{}
		for _, id := range e.renderIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			cluster = append(cluster, citeItem{id: id})
		}
		if len(cluster) > 0 {
			e.registerClusters([][]citeItem{cluster})
		}
	}
	if e.style != nil && e.style.bibliography != nil {
		if s := e.style.bibliography.kid("sort"); s != nil && !e.sortUsesCitationNumber(s) {
			sorted := e.sortItems(e.renderItems(), "bibliography", s)
			for i, it := range sorted {
				e.citationNumbers[it.id] = i + 1
			}
		}
	}
}

type Runtime struct {
	panicHook func()
	mu        sync.Mutex
	engines   map[string]*engine
	stores    map[string]map[string]map[string]any
}

func New() *Runtime {
	return &Runtime{
		engines: map[string]*engine{},
		stores:  map[string]map[string]map[string]any{},
	}
}

func checkFormat(format string) (string, error) {
	switch format {
	case "html", "text", "rtf":
		return format, nil
	}
	return "", errors.New("unsupported output format: " + format)
}

func requestString(request map[string]any, key string) string {
	if v, ok := request[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func stringList(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		if s, ok := v.(string); ok {
			return []string{s}
		}
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
			continue
		}
		out = append(out, jsonString(x))
	}
	return out
}

func (r *Runtime) Call(ctx context.Context, request map[string]any) (out json.RawMessage, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			out = nil
			err = fmt.Errorf("csl: internal error: %v", rec)
		}
	}()
	if r.panicHook != nil {
		r.panicHook()
	}
	if request == nil {
		return nil, errors.New("missing op")
	}
	op, _ := request["op"].(string)
	if op == "" {
		return nil, errors.New("missing op")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	switch op {
	case "ping":
		return json.Marshal(map[string]any{
			"processorVersion": processorVersion,
			"engines":          len(r.engines),
		})
	case "acquire":
		return r.acquire(request)
	case "free":
		handle := requestString(request, "handle")
		if handle == "" {
			return nil, errors.New("missing handle")
		}
		if _, ok := r.engines[handle]; !ok {
			return nil, errors.New("engine not acquired: " + handle)
		}
		delete(r.engines, handle)
		delete(r.stores, handle)
		return json.Marshal(map[string]any{"ok": true})
	}

	handle := requestString(request, "handle")
	e, ok := r.engines[handle]
	if !ok {
		return nil, errors.New("engine not acquired: " + handle)
	}
	switch op {
	case "put":
		store := r.store(handle)
		if items, ok := request["items"].([]any); ok {
			for _, raw := range items {
				m, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				id := jsonString(m["id"])
				if id == "" {
					continue
				}
				store[id] = m
				e.putItem(id, m)
			}
		}
		return json.Marshal(map[string]any{"ok": true, "count": len(store)})
	case "warm":
		format, err := checkFormat(requestString(request, "format"))
		if err != nil {
			return nil, err
		}
		e.setFormat(format)
		e.updateItems(stringList(request["ids"]))
		return json.Marshal(map[string]any{"ok": true})
	case "bibliography":
		return r.bibliography(e, request)
	case "bibliography_both":
		return r.bibliographyBoth(e, request)
	case "citation":
		return r.citation(e, request)
	case "renderDocument":
		return r.renderDocument(e, request)
	}
	return nil, errors.New("unknown op: " + op)
}

func (r *Runtime) store(handle string) map[string]map[string]any {
	store, ok := r.stores[handle]
	if !ok {
		store = map[string]map[string]any{}
		r.stores[handle] = store
	}
	return store
}

func (r *Runtime) acquire(request map[string]any) (json.RawMessage, error) {
	handle := requestString(request, "handle")
	if handle == "" {
		return nil, errors.New("missing handle")
	}
	format, err := checkFormat(requestString(request, "format"))
	if err != nil {
		return nil, err
	}
	if e, ok := r.engines[handle]; ok {
		e.setFormat(format)
		e.wrapURLAndDOI = true
		e.renderIDs = nil
		return json.Marshal(map[string]any{
			"created":         false,
			"styleClass":      e.style.class,
			"hasBibliography": e.style.hasBibliography,
		})
	}
	locales := map[string]string{}
	if m, ok := request["locales"].(map[string]any); ok {
		for k, v := range m {
			if s, ok := v.(string); ok {
				locales[k] = s
			}
		}
	}
	opts, _ := request["opts"].(map[string]any)
	uppercaseSubtitles := false
	forceLocale := false
	if opts != nil {
		if v, ok := opts["uppercaseSubtitles"].(bool); ok {
			uppercaseSubtitles = v
		}
		if v, ok := opts["forceLocale"].(bool); ok {
			forceLocale = v
		}
	}
	e, err := newEngine(requestString(request, "styleXML"), requestString(request, "locale"), locales, format, forceLocale, uppercaseSubtitles)
	if err != nil {
		return nil, err
	}
	e.wrapURLAndDOI = true
	r.engines[handle] = e
	r.stores[handle] = map[string]map[string]any{}
	return json.Marshal(map[string]any{
		"created":         true,
		"styleClass":      e.style.class,
		"hasBibliography": e.style.hasBibliography,
	})
}

func citeItems(v any) []citeItem {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []citeItem
	for _, raw := range arr {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ci := citeItem{id: jsonString(m["id"])}
		if ci.id == "" {
			continue
		}
		if s := jsonString(m["locator"]); s != "" {
			ci.locator = s
		}
		if s := jsonString(m["label"]); s != "" {
			ci.label = s
		}
		if s := jsonString(m["prefix"]); s != "" {
			ci.prefix = s
		}
		if s := jsonString(m["suffix"]); s != "" {
			ci.suffix = s
		}
		if b, ok := m["suppress-author"].(bool); ok {
			ci.suppressAuthor = b
		}
		if b, ok := m["author-only"].(bool); ok {
			ci.authorOnly = b
		}
		out = append(out, ci)
	}
	return out
}

func (r *Runtime) bibliography(e *engine, request map[string]any) (json.RawMessage, error) {
	format, err := checkFormat(requestString(request, "format"))
	if err != nil {
		return nil, err
	}
	e.setFormat(format)
	ids := stringList(request["ids"])
	e.updateItems(ids)
	asCitationList, _ := request["asCitationList"].(bool)
	if !asCitationList {
		if bib := e.makeBibliography(); bib != nil {
			f := formatByName(format)
			var out string
			switch f.name {
			case "html":
				out = inlineCSSHTML(bib.params, bib.params.BibStart+joinStrings(bib.entries, "")+bib.params.BibEnd)
			case "text":
				out = bib.params.BibStart + joinStrings(bib.entries, "") + bib.params.BibEnd
			default:
				style := rtfBibStyle(bib.params)
				preamble := style
				out = bib.params.BibStart + preamble + joinStrings(bib.entries, "\\\r\n") + "\\\r\n" + bib.params.BibEnd
			}
			return json.Marshal(map[string]any{
				"kind":   "bibliography",
				"format": format,
				"out":    out,
				"params": bib.params,
			})
		}
	}
	return json.Marshal(map[string]any{
		"kind":   "citations",
		"format": format,
		"out":    e.citationList(ids),
	})
}

func (r *Runtime) bibliographyBoth(e *engine, request map[string]any) (json.RawMessage, error) {
	ids := stringList(request["ids"])
	e.setFormat("html")
	e.updateItems(ids)
	asCitationList, _ := request["asCitationList"].(bool)
	if !asCitationList {
		if bib := e.makeBibliographyDual(); bib != nil {
			htmlOut := inlineCSSHTML(bib.htmlParams, bib.htmlParams.BibStart+strings.Join(bib.htmlEntries, "")+bib.htmlParams.BibEnd)
			textOut := bib.textParams.BibStart + strings.Join(bib.textEntries, "") + bib.textParams.BibEnd
			return json.Marshal(map[string]any{
				"kind": "bibliography",
				"html": htmlOut,
				"text": textOut,
			})
		}
	}
	e.setFormat("html")
	htmlOut := e.citationList(ids)
	e.setFormat("text")
	textOut := e.citationList(ids)
	return json.Marshal(map[string]any{
		"kind": "citations",
		"html": htmlOut,
		"text": textOut,
	})
}

func joinStrings(parts []string, sep string) string {
	return strings.Join(parts, sep)
}

func rtfBibStyle(p *bibParams) string {
	indent := 0
	firstLineIndent := 0
	lineSpacing := 240 * p.LineSpacing
	entrySpacing := 240 * p.EntrySpacing
	var tabStops []int
	if p.HangingIndent {
		indent = 720
		firstLineIndent = -720
	} else if s, ok := p.SecondFieldAlign.(string); ok && s != "" {
		alignAt := 24 + p.MaxOffset*120
		firstLineIndent = -alignAt
		if s == "margin" {
			tabStops = []int{0}
		} else {
			indent = alignAt
			tabStops = []int{alignAt}
		}
	}
	out := ""
	if len(tabStops) > 0 {
		for _, t := range tabStops {
			out += "\\tx" + itoa(t) + " "
		}
	}
	out += "\\li" + itoa(indent) + " \\fi" + itoa(firstLineIndent) + " \\sl" + itoa(lineSpacing) + " \\slmult1 \\sa" + itoa(entrySpacing) + " "
	return out
}

func (r *Runtime) citation(e *engine, request map[string]any) (json.RawMessage, error) {
	format, err := checkFormat(requestString(request, "format"))
	if err != nil {
		return nil, err
	}
	e.setFormat(format)
	items := citeItems(request["citationItems"])
	if len(items) > 0 {
		var ids []string
		for _, ci := range items {
			ids = append(ids, ci.id)
		}
		e.updateItems(ids)
	}
	cit := &citationCluster{items: items}
	if props, ok := request["properties"].(map[string]any); ok {
		cit.properties = props
		if n, ok := props["noteIndex"].(float64); ok {
			cit.noteIndex = int(n)
		}
	}
	return json.Marshal(map[string]any{"out": e.citationText(cit)})
}

func (r *Runtime) renderDocument(e *engine, request map[string]any) (json.RawMessage, error) {
	format, err := checkFormat(requestString(request, "format"))
	if err != nil {
		return nil, err
	}
	e.setFormat(format)
	linkCitations, _ := request["linkCitations"].(bool)
	e.linkCitations = linkCitations
	defer func() { e.linkCitations = false }()
	clusters := map[string]string{}
	var clustersList []*citationCluster
	if arr, ok := request["citations"].([]any); ok {
		for _, raw := range arr {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			cit := &citationCluster{id: jsonString(m["citationID"])}
			cit.items = citeItems(m["citationItems"])
			if props, ok := m["properties"].(map[string]any); ok {
				if n, ok := props["noteIndex"].(float64); ok {
					cit.noteIndex = int(n)
				}
			}
			clustersList = append(clustersList, cit)
		}
	}
	var allIDs []string
	for _, cit := range clustersList {
		for _, ci := range cit.items {
			allIDs = append(allIDs, ci.id)
		}
	}
	allIDs = append(allIDs, stringList(request["uncited"])...)
	e.updateItems(allIDs)
	if len(clustersList) > 0 {
		var groups [][]citeItem
		for _, cit := range clustersList {
			groups = append(groups, cit.items)
		}
		e.registerClusters(groups)
	}
	st := newDocState()
	for _, cit := range clustersList {
		clusters[cit.id] = e.citationTextWith(cit, st)
	}
	var entries []map[string]any
	var params any
	hasBib := false
	if b, ok := request["bibliography"].(bool); ok && b {
		if bib := e.makeBibliographyWith(st.linkedBookmark); bib != nil {
			for i, text := range bib.entries {
				id := ""
				if i < len(bib.params.EntryIDs) && len(bib.params.EntryIDs[i]) > 0 {
					id = bib.params.EntryIDs[i][0]
				}
				entries = append(entries, map[string]any{"id": id, "text": text})
			}
			cp := *bib.params
			cp.EntryIDs = nil
			params = &cp
			hasBib = true
		}
	}
	if entries == nil {
		entries = []map[string]any{}
	}
	return json.Marshal(map[string]any{
		"format":   format,
		"clusters": clusters,
		"entries":  entries,
		"params":   params,
		"hasBib":   hasBib,
	})
}
