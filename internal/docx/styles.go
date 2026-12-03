package docx

import (
	"fmt"
	"strconv"
	"strings"
)

type tri uint8

const (
	triUnset tri = iota
	triYes
	triNo
)

func triOf(on, ok bool) tri {
	if !ok {
		return triUnset
	}
	if on {
		return triYes
	}
	return triNo
}

type runFmt struct {
	bold      tri
	italic    tri
	underline tri
	strike    tri
	smallCaps tri
	sup       tri
	sub       tri
	vanish    tri
	size      int
	color     string
	highlight string
}

func (r *runFmt) merge(o runFmt) {
	if o.bold != triUnset {
		r.bold = o.bold
	}
	if o.italic != triUnset {
		r.italic = o.italic
	}
	if o.underline != triUnset {
		r.underline = o.underline
	}
	if o.strike != triUnset {
		r.strike = o.strike
	}
	if o.smallCaps != triUnset {
		r.smallCaps = o.smallCaps
	}
	if o.sup != triUnset || o.sub != triUnset {
		r.sup = o.sup
		r.sub = o.sub
	}
	if o.vanish != triUnset {
		r.vanish = o.vanish
	}
	if o.size > 0 {
		r.size = o.size
	}
	if o.color != "" {
		r.color = o.color
	}
	if o.highlight != "" {
		r.highlight = o.highlight
	}
}

type paraFmt struct {
	style       string
	align       string
	left        int
	right       int
	first       int
	hanging     int
	hasLeft     bool
	hasFirst    bool
	hasHanging  bool
	numID       int
	numLevel    int
	hasNum      bool
	outline     int
	hasOutline  bool
	pageBreak   tri
	rtl         tri
	headingName string
}

func (p *paraFmt) merge(o paraFmt) {
	if o.style != "" {
		p.style = o.style
	}
	if o.align != "" {
		p.align = o.align
	}
	if o.hasLeft {
		p.left, p.hasLeft = o.left, true
	}
	if o.right != 0 {
		p.right = o.right
	}
	if o.hasFirst {
		p.first, p.hasFirst = o.first, true
	}
	if o.hasHanging {
		p.hanging, p.hasHanging = o.hanging, true
	}
	if o.hasNum {
		p.numID, p.numLevel, p.hasNum = o.numID, o.numLevel, true
	}
	if o.hasOutline {
		p.outline, p.hasOutline = o.outline, true
	}
	if o.pageBreak != triUnset {
		p.pageBreak = o.pageBreak
	}
	if o.rtl != triUnset {
		p.rtl = o.rtl
	}
	if o.headingName != "" {
		p.headingName = o.headingName
	}
}

type styleDef struct {
	id      string
	name    string
	typ     string
	basedOn string
	pFmt    paraFmt
	rFmt    runFmt
}

type styleSheet struct {
	defs    map[string]*styleDef
	order   []string
	docR    runFmt
	docP    paraFmt
	baseSz  int
	heading map[string]int
}

func newStyleSheet() *styleSheet {
	return &styleSheet{defs: map[string]*styleDef{}, baseSz: 22, heading: map[string]int{}}
}

func parseStyles(root *xnode) *styleSheet {
	ss := newStyleSheet()
	if root == nil {
		return ss
	}
	if dd := root.child("docDefaults"); dd != nil {
		if r := dd.child("rPrDefault"); r != nil {
			ss.docR = readRunFmt(r.child("rPr"))
		}
		if p := dd.child("pPrDefault"); p != nil {
			ss.docP = readParaFmt(p.child("pPr"))
		}
	}
	if ss.docR.size > 0 {
		ss.baseSz = ss.docR.size
	}
	for _, st := range root.all("style") {
		id := st.attrOr("styleId", "")
		if id == "" {
			continue
		}
		def := &styleDef{id: id, typ: st.attrOr("type", "paragraph")}
		if nm := st.child("name"); nm != nil {
			def.name = nm.val()
		}
		if bo := st.child("basedOn"); bo != nil {
			def.basedOn = bo.val()
		}
		def.pFmt = readParaFmt(st.child("pPr"))
		def.rFmt = readRunFmt(st.child("rPr"))
		if _, ok := ss.defs[id]; !ok {
			ss.order = append(ss.order, id)
		}
		ss.defs[id] = def
	}
	return ss
}

func (ss *styleSheet) chain(id string) []*styleDef {
	if id == "" || ss == nil {
		return nil
	}
	var out []*styleDef
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		def := ss.defs[id]
		if def == nil {
			break
		}
		out = append(out, def)
		id = def.basedOn
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (ss *styleSheet) para(id string) (paraFmt, runFmt) {
	p := ss.docP
	r := ss.docR
	for _, def := range ss.chain(id) {
		p.merge(def.pFmt)
		r.merge(def.rFmt)
		if def.name != "" && def.typ == "paragraph" {
			p.headingName = def.name
		}
	}
	return p, r
}

func (ss *styleSheet) char(id string) runFmt {
	r := runFmt{}
	for _, def := range ss.chain(id) {
		r.merge(def.rFmt)
	}
	return r
}

func (ss *styleSheet) defaultPara() string {
	if def := ss.defs["Normal"]; def != nil {
		return "Normal"
	}
	for _, id := range ss.order {
		if ss.defs[id].typ == "paragraph" && ss.defs[id].basedOn == "" {
			return id
		}
	}
	return ""
}

func readParaFmt(n *xnode) paraFmt {
	var p paraFmt
	if n == nil {
		return p
	}
	if st := n.child("pStyle"); st != nil {
		p.style = st.val()
	}
	if jc := n.child("jc"); jc != nil {
		switch strings.ToLower(jc.val()) {
		case "left", "start":
			p.align = "left"
		case "right", "end":
			p.align = "right"
		case "center":
			p.align = "center"
		case "both", "justify", "distribute":
			p.align = "justify"
		}
	}
	if ind := n.child("ind"); ind != nil {
		if v, ok := ind.attr("left"); ok {
			p.left, p.hasLeft = twips(v), true
		} else if v, ok := ind.attr("start"); ok {
			p.left, p.hasLeft = twips(v), true
		}
		if v, ok := ind.attr("right"); ok {
			p.right = twips(v)
		} else if v, ok := ind.attr("end"); ok {
			p.right = twips(v)
		}
		if v, ok := ind.attr("firstLine"); ok {
			p.first, p.hasFirst = twips(v), true
		}
		if v, ok := ind.attr("hanging"); ok {
			p.hanging, p.hasHanging = twips(v), true
		}
	}
	if np := n.child("numPr"); np != nil {
		if id := np.child("numId"); id != nil {
			p.numID, _ = strconv.Atoi(strings.TrimSpace(id.val()))
			p.hasNum = true
			if lv := np.child("ilvl"); lv != nil {
				p.numLevel, _ = strconv.Atoi(strings.TrimSpace(lv.val()))
			}
		}
	}
	if ol := n.child("outlineLvl"); ol != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(ol.val())); err == nil {
			p.outline, p.hasOutline = v, true
		}
	}
	if pb := n.child("pageBreakBefore"); pb != nil {
		on, ok := isOnOff(pb)
		p.pageBreak = triOf(on, ok)
	}
	if bidi := n.child("bidi"); bidi != nil {
		on, ok := isOnOff(bidi)
		p.rtl = triOf(on, ok)
	}
	return p
}

func readRunFmt(n *xnode) runFmt {
	var r runFmt
	if n == nil {
		return r
	}
	for _, tag := range []string{"b", "i", "u", "strike", "dstrike", "smallCaps", "vanish", "specVanish"} {
		el := n.child(tag)
		if el == nil {
			continue
		}
		on, ok := isOnOff(el)
		switch tag {
		case "b":
			r.bold = triOf(on, ok)
		case "i":
			r.italic = triOf(on, ok)
		case "u":
			v := strings.ToLower(strings.TrimSpace(el.val()))
			on = on && v != "none"
			r.underline = triOf(on, ok)
		case "strike", "dstrike":
			r.strike = triOf(on, ok)
		case "smallCaps":
			r.smallCaps = triOf(on, ok)
		case "vanish", "specVanish":
			if on {
				r.vanish = triYes
			} else {
				r.vanish = triNo
			}
		}
	}
	if va := n.child("vertAlign"); va != nil {
		switch strings.ToLower(strings.TrimSpace(va.val())) {
		case "superscript":
			r.sup = triYes
			r.sub = triNo
		case "subscript":
			r.sub = triYes
			r.sup = triNo
		case "baseline":
			r.sup = triNo
			r.sub = triNo
		}
	}
	if sz := n.child("sz"); sz != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(sz.val())); err == nil && v > 0 {
			r.size = v
		}
	}
	if c := n.child("color"); c != nil {
		v := strings.TrimSpace(c.val())
		if v != "" && !strings.EqualFold(v, "auto") {
			r.color = normalizeColor(v)
		}
	}
	if h := n.child("highlight"); h != nil {
		if c, ok := highlightColors[strings.ToLower(strings.TrimSpace(h.val()))]; ok {
			r.highlight = c
		}
	}
	return r
}

func twips(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0
	}
	return n
}

func normalizeColor(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "#")
	if len(v) != 6 {
		return ""
	}
	for _, c := range v {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return ""
		}
	}
	return "#" + strings.ToUpper(v)
}

var highlightColors = map[string]string{
	"yellow":      "#FFFF00",
	"green":       "#00FF00",
	"cyan":        "#00FFFF",
	"magenta":     "#FF00FF",
	"blue":        "#0000FF",
	"red":         "#FF0000",
	"darkblue":    "#000080",
	"darkcyan":    "#008080",
	"darkgreen":   "#008000",
	"darkmagenta": "#800080",
	"darkred":     "#800000",
	"darkyellow":  "#808000",
	"darkgray":    "#808080",
	"lightgray":   "#C0C0C0",
	"black":       "#000000",
	"white":       "#FFFFFF",
}

func (r runFmt) css(base int) string {
	var parts []string
	if r.bold == triYes {
		parts = append(parts, "font-weight:bold")
	}
	if r.italic == triYes {
		parts = append(parts, "font-style:italic")
	}
	var deco []string
	if r.underline == triYes {
		deco = append(deco, "underline")
	}
	if r.strike == triYes {
		deco = append(deco, "line-through")
	}
	if len(deco) > 0 {
		parts = append(parts, "text-decoration:"+strings.Join(deco, " "))
	}
	if r.smallCaps == triYes {
		parts = append(parts, "font-variant:small-caps")
	}
	if r.sup == triYes {
		parts = append(parts, "vertical-align:super")
	}
	if r.sub == triYes {
		parts = append(parts, "vertical-align:sub")
	}
	if r.size > 0 && base > 0 && r.size != base {
		ratio := float64(r.size) / float64(base)
		parts = append(parts, fmt.Sprintf("font-size:%.3fem", ratio))
	}
	if r.color != "" {
		parts = append(parts, "color:"+r.color)
	}
	if r.highlight != "" {
		parts = append(parts, "background-color:"+r.highlight)
	}
	return strings.Join(parts, ";")
}

func (p paraFmt) css(base int) string {
	var parts []string
	if p.align != "" {
		parts = append(parts, "text-align:"+p.align)
	}
	if p.hasLeft && p.left > 0 {
		parts = append(parts, fmt.Sprintf("margin-left:%.2fem", float64(p.left)/240))
	}
	if p.hasHanging && p.hanging > 0 {
		parts = append(parts, fmt.Sprintf("text-indent:-%.2fem", float64(p.hanging)/240))
	} else if p.hasFirst && p.first != 0 {
		parts = append(parts, fmt.Sprintf("text-indent:%.2fem", float64(p.first)/240))
	}
	if p.pageBreak == triYes {
		parts = append(parts, "break-before:page")
	}
	if p.rtl == triYes {
		parts = append(parts, "direction:rtl")
	}
	return strings.Join(parts, ";")
}

func headingLevelOf(ss *styleSheet, styleID string, p paraFmt) int {
	if p.hasOutline && p.outline >= 0 && p.outline <= 5 {
		return p.outline + 1
	}
	seen := map[string]bool{}
	for id := styleID; id != "" && !seen[id]; {
		seen[id] = true
		def := ss.defs[id]
		if def == nil {
			break
		}
		if lv := headingLevelName(def.name); lv > 0 {
			return lv
		}
		if lv := headingLevelName(def.id); lv > 0 {
			return lv
		}
		id = def.basedOn
	}
	return 0
}

func headingLevelName(name string) int {
	low := strings.ToLower(strings.TrimSpace(name))
	low = strings.ReplaceAll(low, " ", "")
	if low == "title" || low == "标题" {
		return 1
	}
	if low == "subtitle" || low == "副标题" {
		return 2
	}
	for _, prefix := range []string{"heading", "标题", "見出し", "encabezado"} {
		if strings.HasPrefix(low, prefix) {
			rest := strings.TrimPrefix(low, prefix)
			rest = strings.TrimLeft(rest, "-_")
			if v, err := strconv.Atoi(rest); err == nil && v >= 1 && v <= 9 {
				return v
			}
		}
	}
	return 0
}
