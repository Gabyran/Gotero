package zotero

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

type OutlineItem struct {
	Title    string        `json:"title"`
	Items    []OutlineItem `json:"items"`
	Location *Location     `json:"location,omitempty"`
	URL      string        `json:"url,omitempty"`
}

type Location struct {
	Position DestPosition `json:"position"`
}

type DestPosition struct {
	PageIndex int        `json:"pageIndex"`
	Rect      [4]float64 `json:"rect"`
}

type destInfo struct {
	url, unsafeURL string
	hasURL         bool
	dest           cos.Object
	named          string
	isNamed        bool
}

type resolver struct {
	doc   *pdf.Document
	d     *cos.Doc
	pages map[cos.Ref]int
	dests map[string]cos.Array
}

func newResolver(doc *pdf.Document) *resolver {
	return &resolver{doc: doc, d: doc.COS()}
}

func (r *resolver) pageIndex(ref cos.Ref) (int, bool) {
	if r.pages == nil {
		r.pages = map[cos.Ref]int{}
		for i := 0; i < r.doc.NumPages(); i++ {
			if p, err := r.doc.Page(i); err == nil {
				if _, dup := r.pages[p.Ref]; !dup {
					r.pages[p.Ref] = i
				}
			}
		}
	}
	i, ok := r.pages[ref]
	return i, ok
}

func isNumber(o cos.Object) bool {
	switch v := o.(type) {
	case cos.Int:
		return true
	case cos.Real:
		return !math.IsNaN(float64(v))
	}
	return false
}

func validExplicitDest(o cos.Object) (cos.Array, bool) {
	a, ok := o.(cos.Array)
	if !ok || len(a) < 2 {
		return nil, false
	}
	switch p := a[0].(type) {
	case cos.Ref:
	case cos.Int:
	case cos.Real:
		if float64(p) != math.Trunc(float64(p)) {
			return nil, false
		}
	default:
		return nil, false
	}
	zoom, ok := a[1].(cos.Name)
	if !ok {
		return nil, false
	}
	n := len(a) - 2
	allowNull := true
	switch zoom {
	case "XYZ":
		if n < 2 || n > 3 {
			return nil, false
		}
	case "Fit", "FitB":
		return a, n == 0
	case "FitH", "FitBH", "FitV", "FitBV":
		if n > 1 {
			return nil, false
		}
	case "FitR":
		if n != 4 {
			return nil, false
		}
		allowNull = false
	default:
		return nil, false
	}
	for _, v := range a[2:] {
		if isNumber(v) {
			continue
		}
		if _, isNull := v.(cos.Null); (isNull || v == nil) && allowNull {
			continue
		}
		return nil, false
	}
	return a, true
}

func (r *resolver) fetchDest(o cos.Object) (cos.Array, bool) {
	o = r.d.Resolve(o)
	if dd, ok := o.(cos.Dict); ok {
		o = r.d.Resolve(dd["D"])
	}
	return validExplicitDest(o)
}

func (r *resolver) destinations() map[string]cos.Array {
	if r.dests != nil {
		return r.dests
	}
	r.dests = map[string]cos.Array{}
	cat := r.doc.Catalog()
	if names, ok := r.d.Resolve(cat["Names"]).(cos.Dict); ok {
		if root, ok := names["Dests"]; ok {
			treeAll(r.d, root, "Names", func(k, v cos.Object) {
				b, ok := rawString(k)
				if !ok {
					return
				}
				if a, ok := r.fetchDest(v); ok {
					r.dests[pdfString(b, true)] = a
				}
			})
		}
	}
	if dd, ok := r.d.Resolve(cat["Dests"]).(cos.Dict); ok {
		for k, v := range dd {
			key := pdfString([]byte(k), true)
			if _, ok := r.dests[key]; ok {
				continue
			}
			if a, ok := r.fetchDest(v); ok {
				r.dests[key] = a
			}
		}
	}
	return r.dests
}

var jsURLRe = regexp.MustCompile(`(?i)^\s*(app\.launchURL|window\.open|xfa\.host\.gotoURL)\((?:'|")([^'"]*)(?:'|")(?:,\s*(\w+)\)|\))`)

func jsonNumber(o cos.Object) string {
	switch v := o.(type) {
	case cos.Int:
		return strconv.FormatInt(int64(v), 10)
	case cos.Real:
		return jsNumber(float64(v))
	}
	return "null"
}

func destJSON(a cos.Array) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, v := range a {
		if i > 0 {
			b.WriteByte(',')
		}
		switch x := v.(type) {
		case cos.Ref:
			b.WriteString(`{"num":` + strconv.Itoa(int(x.Num)) + `,"gen":` + strconv.Itoa(int(x.Gen)) + `}`)
		case cos.Name:
			b.WriteString(`{"name":` + strconv.Quote(string(x)) + `}`)
		default:
			b.WriteString(jsonNumber(v))
		}
	}
	b.WriteByte(']')
	return b.String()
}

func (r *resolver) remoteDest(action cos.Dict) string {
	switch v := r.d.Resolve(action["D"]).(type) {
	case cos.Name:
		if v != "" {
			return pdfString([]byte(v), true)
		}
	case cos.String:
		if len(v) > 0 {
			return pdfString([]byte(v), true)
		}
	case cos.Array:
		if a, ok := validExplicitDest(v); ok {
			return destJSON(a)
		}
	}
	return ""
}

func (r *resolver) parseDest(dd cos.Dict) destInfo {
	var res destInfo
	d := r.d
	action := d.Resolve(dd["A"])
	if _, ok := action.(cos.Dict); !ok {
		if v, ok := dd["Dest"]; ok {
			action = d.Resolve(v)
		} else {
			action = d.Resolve(dd["AA"])
			if ad, ok := action.(cos.Dict); ok {
				if v, ok := ad["D"]; ok {
					action = d.Resolve(v)
				} else if v, ok := ad["U"]; ok {
					action = d.Resolve(v)
				}
			}
		}
	}
	var url string
	hasURL := false
	var dest cos.Object
	if ad, ok := action.(cos.Dict); ok {
		s, ok := d.Resolve(ad["S"]).(cos.Name)
		if !ok {
			return res
		}
		switch s {
		case "URI":
			switch u := d.Resolve(ad["URI"]).(type) {
			case cos.String:
				url, hasURL = latin1([]byte(u)), true
			case cos.Name:
				url, hasURL = "/"+string(u), true
			}
		case "GoTo":
			dest = d.Resolve(ad["D"])
		case "Launch", "GoToR":
			switch f := d.Resolve(ad["F"]).(type) {
			case cos.Dict:
				url, hasURL = fileSpecName(d, f), true
			case cos.String:
				url, hasURL = latin1([]byte(f)), true
			default:
				goto done
			}
			if rd := r.remoteDest(ad); rd != "" {
				base, _, _ := strings.Cut(url, "#")
				url = base + "#" + rd
			}
		case "JavaScript":
			var js []byte
			switch v := d.Resolve(ad["JS"]).(type) {
			case *cos.Stream:
				js, _ = d.StreamData(v)
			case cos.String:
				js = []byte(v)
			}
			if js != nil {
				if m := jsURLRe.FindStringSubmatch(pdfString(js, true)); m != nil && m[2] != "" {
					url, hasURL = m[2], true
				}
			}
		}
	} else if v, ok := dd["Dest"]; ok {
		dest = d.Resolve(v)
	}
done:
	if hasURL {
		res.unsafeURL, res.hasURL = url, true
	}
	switch v := dest.(type) {
	case cos.Name:
		res.named, res.isNamed = pdfString([]byte(v), true), true
	case cos.String:
		res.named, res.isNamed = pdfString([]byte(v), true), true
	case cos.Array:
		if a, ok := validExplicitDest(v); ok {
			res.dest = a
		}
	}
	return res
}

func fileSpecName(d *cos.Doc, f cos.Dict) string {
	for _, k := range []cos.Name{"UF", "F", "Unix", "Mac", "DOS"} {
		if v, ok := f[k]; ok {
			b, ok := rawString(d.Resolve(v))
			if !ok || len(b) == 0 {
				return ""
			}
			s := pdfString(b, true)
			s = strings.ReplaceAll(s, `\\`, `\`)
			s = strings.ReplaceAll(s, `\/`, `/`)
			return strings.ReplaceAll(s, `\`, `/`)
		}
	}
	return ""
}

func (r *resolver) resolve(info destInfo) (DestPosition, bool) {
	var arr cos.Array
	switch {
	case info.isNamed:
		if info.named == "" {
			return DestPosition{}, false
		}
		a, ok := r.destinations()[info.named]
		if !ok {
			return DestPosition{}, false
		}
		arr = a
	case info.dest != nil:
		arr = info.dest.(cos.Array)
	default:
		return DestPosition{}, false
	}
	var idx int
	switch p := arr[0].(type) {
	case cos.Ref:
		i, ok := r.pageIndex(p)
		if !ok {
			return DestPosition{}, false
		}
		idx = i
	case cos.Int:
		idx = int(p)
	case cos.Real:
		idx = int(p)
	}
	if idx < 0 || idx >= r.doc.NumPages() {
		return DestPosition{}, false
	}
	page, err := r.doc.Page(idx)
	if err != nil {
		return DestPosition{}, false
	}
	view := page.CropBox
	left, top := view.X0, view.Y1
	arg := func(i int, def float64) float64 {
		if i < len(arr) {
			if f, ok := num(r.d, arr[i]); ok && isNumber(arr[i]) {
				return f
			}
		}
		return def
	}
	var x, y float64
	switch arr[1].(cos.Name) {
	case "XYZ":
		x, y = arg(2, left), arg(3, top)
	case "Fit", "FitB":
		x, y = left, top
	case "FitH", "FitBH":
		x, y = left, arg(2, top)
	case "FitV", "FitBV":
		x, y = arg(2, left), top
	case "FitR":
		x, y = arg(2, left), arg(5, top)
	default:
		return DestPosition{}, false
	}
	x = math.Min(view.X1, math.Max(view.X0, x))
	y = math.Min(view.Y1, math.Max(view.Y0, y))
	return DestPosition{PageIndex: idx, Rect: [4]float64{x, y, x, y}}, true
}

var wsRun = regexp.MustCompile(`[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+`)

func Outline(doc *pdf.Document) []OutlineItem {
	r := newResolver(doc)
	d := r.d
	ol, ok := d.Resolve(doc.Catalog()["Outlines"]).(cos.Dict)
	if !ok {
		return []OutlineItem{}
	}
	first, ok := ol["First"].(cos.Ref)
	if !ok {
		return []OutlineItem{}
	}
	type node struct {
		item  OutlineItem
		kids  []int
		info  destInfo
		valid bool
	}
	var nodes []node
	root := node{}
	type qe struct {
		obj    cos.Ref
		parent int
	}
	nodes = append(nodes, root)
	processed := map[cos.Ref]bool{first: true}
	queue := []qe{{first, 0}}
	for len(queue) > 0 && len(nodes) < 1<<20 {
		e := queue[0]
		queue = queue[1:]
		od, ok := d.Resolve(e.obj).(cos.Dict)
		if !ok {
			continue
		}
		n := node{info: r.parseDest(od)}
		title := ""
		if b, ok := rawString(d.Resolve(od["Title"])); ok {
			title = pdfString(b, false)
		}
		n.item.Title = jsTrim(wsRun.ReplaceAllString(title, " "))
		idx := len(nodes)
		nodes = append(nodes, n)
		nodes[e.parent].kids = append(nodes[e.parent].kids, idx)
		if f, ok := od["First"].(cos.Ref); ok && !processed[f] {
			processed[f] = true
			queue = append(queue, qe{f, idx})
		}
		if nx, ok := od["Next"].(cos.Ref); ok && !processed[nx] {
			processed[nx] = true
			queue = append(queue, qe{nx, e.parent})
		}
	}
	var build func(i int, depth int) []OutlineItem
	build = func(i int, depth int) []OutlineItem {
		out := []OutlineItem{}
		for _, k := range nodes[i].kids {
			n := nodes[k]
			it := OutlineItem{Title: n.item.Title, Items: []OutlineItem{}}
			if n.info.isNamed && n.info.named != "" || n.info.dest != nil {
				if pos, ok := r.resolve(n.info); ok {
					it.Location = &Location{Position: pos}
				}
			} else if n.info.hasURL && n.info.unsafeURL != "" {
				it.URL = n.info.unsafeURL
			}
			if depth < 256 {
				it.Items = build(k, depth+1)
			}
			out = append(out, it)
		}
		return out
	}
	return build(0, 0)
}
