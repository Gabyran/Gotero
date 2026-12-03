package docx

import (
	"fmt"
	"strconv"
	"strings"
)

type numLevel struct {
	start  int
	format string
	text   string
	suffix string
	isLgl  bool
	pStyle string
	pFmt   paraFmt
}

type abstractNum struct {
	levels       map[int]numLevel
	numStyleLink string
}

type numDef struct {
	abstractID int
	overrides  map[int]int
}

type numbering struct {
	abstracts map[int]*abstractNum
	nums      map[int]*numDef
}

func newNumbering() *numbering {
	return &numbering{abstracts: map[int]*abstractNum{}, nums: map[int]*numDef{}}
}

func parseNumbering(root *xnode) *numbering {
	n := newNumbering()
	if root == nil {
		return n
	}
	for _, an := range root.all("abstractNum") {
		id, err := strconv.Atoi(strings.TrimSpace(an.attrOr("abstractNumId", "")))
		if err != nil {
			continue
		}
		def := &abstractNum{levels: map[int]numLevel{}}
		if l := an.child("numStyleLink"); l != nil {
			def.numStyleLink = l.val()
		}
		for _, lv := range an.all("lvl") {
			ilvl, err := strconv.Atoi(strings.TrimSpace(lv.attrOr("ilvl", "0")))
			if err != nil {
				continue
			}
			level := numLevel{start: 1, format: "decimal", suffix: "tab"}
			if v := lv.child("start"); v != nil {
				if x, err := strconv.Atoi(strings.TrimSpace(v.val())); err == nil && x > 0 {
					level.start = x
				}
			}
			if v := lv.child("numFmt"); v != nil {
				level.format = strings.TrimSpace(v.val())
			}
			if v := lv.child("lvlText"); v != nil {
				level.text = v.val()
			}
			if v := lv.child("suff"); v != nil {
				level.suffix = strings.TrimSpace(v.val())
			}
			if v := lv.child("isLgl"); v != nil {
				if on, ok := isOnOff(v); ok && on {
					level.isLgl = true
				}
			}
			if v := lv.child("pStyle"); v != nil {
				level.pStyle = v.val()
			}
			level.pFmt = readParaFmt(lv.child("pPr"))
			def.levels[ilvl] = level
		}
		n.abstracts[id] = def
	}
	for _, num := range root.all("num") {
		id, err := strconv.Atoi(strings.TrimSpace(num.attrOr("numId", "")))
		if err != nil {
			continue
		}
		def := &numDef{overrides: map[int]int{}}
		if a := num.child("abstractNumId"); a != nil {
			def.abstractID, _ = strconv.Atoi(strings.TrimSpace(a.val()))
		}
		for _, ov := range num.all("lvlOverride") {
			lv, err := strconv.Atoi(strings.TrimSpace(ov.attrOr("ilvl", "")))
			if err != nil {
				continue
			}
			if so := ov.child("startOverride"); so != nil {
				if v, err := strconv.Atoi(strings.TrimSpace(so.val())); err == nil && v > 0 {
					def.overrides[lv] = v
				}
			}
		}
		n.nums[id] = def
	}
	return n
}

type numberer struct {
	n        *numbering
	ss       *styleSheet
	counters map[int][]int
	started  map[int]bool
}

func newNumberer(n *numbering, ss *styleSheet) *numberer {
	return &numberer{n: n, ss: ss, counters: map[int][]int{}, started: map[int]bool{}}
}

type markerInfo struct {
	kind  string
	typ   string
	value int
	text  string
	pFmt  paraFmt
}

func (m markerInfo) empty() bool {
	return m.kind == ""
}

func (nr *numberer) level(numID, ilvl int) (numLevel, *abstractNum, bool) {
	def := nr.n.nums[numID]
	if def == nil {
		return numLevel{}, nil, false
	}
	abs := nr.n.abstracts[def.abstractID]
	guard := 0
	for abs != nil && abs.numStyleLink != "" && guard < 8 {
		guard++
		link := abs.numStyleLink
		next := -1
		if st := nr.ss.defs[link]; st != nil {
			if st.pFmt.hasNum {
				next = st.pFmt.numID
			}
		}
		if next < 0 {
			break
		}
		nd := nr.n.nums[next]
		if nd == nil {
			break
		}
		def = nd
		abs = nr.n.abstracts[nd.abstractID]
	}
	if abs == nil {
		return numLevel{}, nil, false
	}
	lv, ok := abs.levels[ilvl]
	if !ok {
		lv, ok = abs.levels[0]
	}
	if !ok {
		return numLevel{}, abs, false
	}
	if v, ok := def.overrides[ilvl]; ok {
		lv.start = v
	}
	return lv, abs, true
}

func (nr *numberer) marker(numID, ilvl int) markerInfo {
	if numID <= 0 {
		return markerInfo{}
	}
	lv, abs, ok := nr.level(numID, ilvl)
	if !ok {
		return markerInfo{}
	}
	if strings.EqualFold(lv.format, "bullet") {
		return markerInfo{kind: "bullet", text: lv.text, pFmt: lv.pFmt}
	}
	c, ok := nr.counters[numID]
	if !ok || !nr.started[numID] {
		c = make([]int, 9)
		for i := range c {
			c[i] = nr.startOf(abs, i) - 1
		}
		nr.counters[numID] = c
		nr.started[numID] = true
	}
	if ilvl < 0 {
		ilvl = 0
	}
	for len(c) <= ilvl {
		c = append(c, 0)
	}
	c[ilvl]++
	if c[ilvl] < lv.start {
		c[ilvl] = lv.start
	}
	for k := ilvl + 1; k < len(c); k++ {
		c[k] = nr.startOf(abs, k) - 1
	}
	nr.counters[numID] = c
	if strings.EqualFold(lv.format, "none") {
		return markerInfo{kind: "plain", pFmt: lv.pFmt}
	}
	text := nr.text(lv, abs, c, ilvl)
	if text == "" {
		return markerInfo{kind: "plain"}
	}
	if typ, ok := listType(lv.format, lv.text, ilvl, c[ilvl]); ok {
		return markerInfo{kind: "ol", typ: typ, value: c[ilvl], text: text, pFmt: lv.pFmt}
	}
	return markerInfo{kind: "literal", text: textWithSuffix(text, lv.suffix), pFmt: lv.pFmt}
}

func (nr *numberer) startOf(abs *abstractNum, ilvl int) int {
	if abs != nil {
		if lv, ok := abs.levels[ilvl]; ok && lv.start > 0 {
			return lv.start
		}
	}
	return 1
}

func (nr *numberer) text(lv numLevel, abs *abstractNum, c []int, ilvl int) string {
	tpl := lv.text
	if tpl == "" {
		tpl = fmt.Sprintf("%%%d.", ilvl+1)
	}
	var b strings.Builder
	for i := 0; i < len(tpl); i++ {
		ch := tpl[i]
		if ch == '%' && i+1 < len(tpl) && tpl[i+1] >= '1' && tpl[i+1] <= '9' {
			lvl := int(tpl[i+1] - '1')
			v := 0
			if lvl < len(c) {
				v = c[lvl]
			}
			format := "decimal"
			if lvl == ilvl {
				format = lv.format
			} else if abs != nil {
				if sub, ok := abs.levels[lvl]; ok && sub.format != "" {
					format = sub.format
				}
			}
			if lv.isLgl {
				format = "decimal"
			}
			b.WriteString(formatNumber(v, format))
			i++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func textWithSuffix(text, suffix string) string {
	switch strings.ToLower(suffix) {
	case "nothing", "none":
		return text
	case "space":
		return text + " "
	}
	return text + " "
}

func listType(format, text string, ilvl, value int) (string, bool) {
	if text != fmt.Sprintf("%%%d.", ilvl+1) {
		return "", false
	}
	switch strings.ToLower(format) {
	case "decimal", "decimalfullwidth", "decimalhalfwidth":
		return "1", true
	case "lowerletter", "loweralpha":
		return "a", true
	case "upperletter", "upperalpha":
		return "A", true
	case "lowerroman":
		return "i", true
	case "upperroman":
		return "I", true
	}
	return "", false
}

func formatNumber(v int, format string) string {
	if v <= 0 {
		return strconv.Itoa(v)
	}
	switch strings.ToLower(format) {
	case "decimal", "decimalhalfwidth", "decimalfullwidth":
		return strconv.Itoa(v)
	case "decimalzero":
		return fmt.Sprintf("%02d", v)
	case "lowerletter", "loweralpha":
		return strings.ToLower(alphaNum(v))
	case "upperletter", "upperalpha":
		return alphaNum(v)
	case "lowerroman":
		return strings.ToLower(romanNum(v))
	case "upperroman":
		return romanNum(v)
	case "chinesecounting", "chinesecountingthousand", "chinesecountingthousandtraditional", "japanesecounting", "taiwanesecounting", "koreancounting":
		return chineseNum(v)
	case "ideographtraditional", "ideographlegaltraditional":
		return ideographNum(v)
	case "none":
		return ""
	}
	return strconv.Itoa(v)
}

func alphaNum(n int) string {
	if n <= 0 {
		return strconv.Itoa(n)
	}
	var b strings.Builder
	for n > 0 {
		n--
		b.WriteByte(byte('A' + n%26))
		n /= 26
	}
	rs := []byte(b.String())
	for i, j := 0, len(rs)-1; i < j; i, j = i+1, j-1 {
		rs[i], rs[j] = rs[j], rs[i]
	}
	return string(rs)
}

func romanNum(n int) string {
	if n <= 0 || n > 3999 {
		return strconv.Itoa(n)
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"M", "CM", "D", "CD", "C", "XC", "L", "XL", "X", "IX", "V", "IV", "I"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

var chineseDigits = []string{"零", "一", "二", "三", "四", "五", "六", "七", "八", "九"}

func chineseNum(n int) string {
	if n <= 0 {
		return strconv.Itoa(n)
	}
	if n < 10 {
		return chineseDigits[n]
	}
	if n < 20 {
		if n == 10 {
			return "十"
		}
		return "十" + chineseDigits[n%10]
	}
	if n < 100 {
		s := chineseDigits[n/10] + "十"
		if n%10 > 0 {
			s += chineseDigits[n%10]
		}
		return s
	}
	if n < 1000 {
		s := chineseDigits[n/100] + "百"
		r := n % 100
		if r == 0 {
			return s
		}
		if r < 10 {
			return s + "零" + chineseDigits[r]
		}
		return s + chineseNum(r)
	}
	if n < 10000 {
		s := chineseDigits[n/1000] + "千"
		r := n % 1000
		if r == 0 {
			return s
		}
		if r < 100 {
			return s + "零" + chineseNum(r)
		}
		return s + chineseNum(r)
	}
	return strconv.Itoa(n)
}

var ideographs = []string{"甲", "乙", "丙", "丁", "戊", "己", "庚", "辛", "壬", "癸"}

func ideographNum(n int) string {
	if n <= 0 {
		return strconv.Itoa(n)
	}
	return ideographs[(n-1)%10]
}
