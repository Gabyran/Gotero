package jrank

import (
	"regexp"
	"strconv"
	"strings"
)

type Kind int

const (
	KindFlag Kind = iota
	KindValue
	KindQuartile
	KindTier
	KindWarn
)

type Spec struct {
	Key     string
	Label   string
	Name    string
	Kind    Kind
	Default bool
	Short   bool
	Follow  bool
}

func (s Spec) Title() string {
	if s.Name != "" {
		return s.Name
	}
	return s.Label
}

var officialSpecs = []Spec{
	{Key: "sciif", Label: "IF", Name: "影响因子", Kind: KindValue, Default: true},
	{Key: "sciif5", Label: "5年 IF", Name: "5 年影响因子", Kind: KindValue, Default: true},
	{Key: "jci", Label: "JCI", Name: "JCI", Kind: KindValue, Default: true},
	{Key: "sci", Label: "JCR", Name: "JCR 分区", Kind: KindQuartile, Default: true, Short: true},
	{Key: "ssci", Label: "SSCI", Name: "SSCI 分区", Kind: KindQuartile, Default: true, Short: true},
	{Key: "sciUp", Label: "中科院", Name: "中科院分区", Kind: KindTier, Default: true, Short: true},
	{Key: "sciBase", Label: "中科院基础版", Name: "中科院基础版", Kind: KindTier, Default: false, Short: true},
	{Key: "sciwarn", Label: "中科院预警", Name: "中科院预警", Kind: KindWarn, Default: true},
	{Key: "ccf", Label: "CCF", Name: "CCF 推荐等级", Kind: KindValue, Default: true, Short: true},
	{Key: "cssci", Label: "CSSCI", Name: "CSSCI", Kind: KindFlag, Default: true, Short: true},
	{Key: "pku", Label: "北大核心", Name: "北大核心", Kind: KindFlag, Default: true, Short: true},
	{Key: "cscd", Label: "CSCD", Name: "CSCD", Kind: KindFlag, Default: false, Short: true},
	{Key: "zhongguokejihexin", Label: "科技核心", Name: "科技核心", Kind: KindFlag, Default: false, Short: true},
	{Key: "ami", Label: "AMI", Name: "AMI", Kind: KindValue, Default: true, Short: true},
	{Key: "ahci", Label: "A&HCI", Name: "A&HCI", Kind: KindFlag, Default: true, Short: true},
	{Key: "esci", Label: "ESCI", Name: "ESCI", Kind: KindFlag, Default: true, Short: true},
	{Key: "eii", Label: "EI", Name: "EI", Kind: KindFlag, Default: false, Short: true},
	{Key: "ajg", Label: "ABS", Name: "ABS", Kind: KindValue, Default: false, Short: true},
	{Key: "fms", Label: "FMS", Name: "FMS", Kind: KindValue, Default: false, Short: true},
	{Key: "utd24", Label: "UTD24", Name: "UTD24", Kind: KindFlag, Default: false},
	{Key: "ft50", Label: "FT50", Name: "FT50", Kind: KindFlag, Default: false},
	{Key: keyCustom, Label: "自定义数据集", Kind: KindFlag, Default: true, Short: true},
}

var schoolSpecs = []Spec{
	{Key: "swufe", Label: "西南财经", Kind: KindValue, Follow: true},
	{Key: "cufe", Label: "中央财经", Kind: KindValue, Follow: true},
	{Key: "uibe", Label: "对外经贸", Kind: KindValue, Follow: true},
	{Key: "sdufe", Label: "山东财经", Kind: KindValue, Follow: true},
	{Key: "xdu", Label: "西电", Kind: KindValue, Follow: true},
	{Key: "swjtu", Label: "西南交大", Kind: KindValue, Follow: true},
	{Key: "ruc", Label: "人大", Kind: KindValue, Follow: true},
	{Key: "xmu", Label: "厦大", Kind: KindValue, Follow: true},
	{Key: "sjtu", Label: "上交", Kind: KindValue, Follow: true},
	{Key: "fdu", Label: "复旦", Kind: KindValue, Follow: true},
	{Key: "hhu", Label: "河海", Kind: KindValue, Follow: true},
	{Key: "scu", Label: "川大", Kind: KindValue, Follow: true},
	{Key: "cqu", Label: "重大", Kind: KindValue, Follow: true},
	{Key: "nju", Label: "南大", Kind: KindValue, Follow: true},
	{Key: "xju", Label: "新疆大学", Kind: KindValue, Follow: true},
	{Key: "cug", Label: "地大", Kind: KindValue, Follow: true},
	{Key: "cju", Label: "长江大学", Kind: KindValue, Follow: true},
	{Key: "zju", Label: "浙大", Kind: KindValue, Follow: true},
	{Key: "cpu", Label: "中国药科", Kind: KindValue, Follow: true},
}

func Specs() []Spec {
	return append([]Spec(nil), officialSpecs...)
}

func specByKey(key string) (Spec, bool) {
	for _, s := range officialSpecs {
		if s.Key == key {
			return s, true
		}
	}
	for _, s := range schoolSpecs {
		if s.Key == key {
			return s, true
		}
	}
	return Spec{}, false
}

type Selection map[string]bool

func DefaultFields() string {
	var keys []string
	for _, s := range officialSpecs {
		if s.Default {
			keys = append(keys, s.Key)
		}
	}
	return strings.Join(keys, ",")
}

func ParseSelection(pref string) Selection {
	sel := Selection{}
	seen := false
	for _, k := range strings.Split(pref, ",") {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		if _, ok := specByKey(k); !ok {
			continue
		}
		seen = true
		sel[k] = true
	}
	if !seen {
		for _, k := range strings.Split(DefaultFields(), ",") {
			sel[k] = true
		}
	}
	return sel
}

func (s Selection) On(key string) bool {
	for _, k := range strings.Split(s.String(), ",") {
		if k == key {
			return true
		}
	}
	return false
}

func (s Selection) String() string {
	var keys []string
	for _, sp := range Specs() {
		if s[sp.Key] {
			keys = append(keys, sp.Key)
		}
	}
	return strings.Join(keys, ",")
}

var (
	reQuartile = regexp.MustCompile(`(?i)q\s*([1-4])`)
	reTier     = regexp.MustCompile(`([1-4])\s*区`)
	reNumber   = regexp.MustCompile(`\d+(?:\.\d+)?`)
	reCCF      = regexp.MustCompile(`(?i)^ccf[\s-]*`)
)

func quartile(v string) (int, bool) {
	m := reQuartile.FindStringSubmatch(v)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

func tier(v string) (int, bool) {
	m := reTier.FindStringSubmatch(v)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	return n, true
}

func isTop(v string) bool {
	if strings.Contains(v, "非") || strings.Contains(v, "否") {
		return false
	}
	return strings.Contains(strings.ToLower(v), "top") || v == "是"
}

func casValue(r Rank) string {
	if v := r.Official["sciUp"]; v != "" {
		return v
	}
	return r.Official["sciBase"]
}

func casBadge(v string) Badge {
	n, ok := tier(v)
	if !ok {
		text := "中科院 " + clip(v)
		return Badge{Text: text, Short: text}
	}
	text := "中科院 " + strconv.Itoa(n) + "区"
	b := Badge{Text: text, Short: text}
	if n == 1 {
		b.Tone = ToneTop
	}
	return b
}

func jcrBadge(label, v string, short bool) Badge {
	if n, ok := quartile(v); ok {
		q := "Q" + strconv.Itoa(n)
		b := Badge{Text: label + " " + q}
		if short {
			b.Short = q
		}
		if n == 1 {
			b.Tone = ToneTop
		}
		return b
	}
	b := Badge{Text: label + " " + clip(v)}
	if short {
		b.Short = clip(v)
	}
	return b
}

func ccfBadge(v string) Badge {
	v = strings.TrimSpace(reCCF.ReplaceAllString(v, ""))
	text := "CCF " + clip(v)
	b := Badge{Text: text, Short: text}
	if strings.EqualFold(v, "A") {
		b.Tone = ToneTop
	}
	return b
}

func flagText(key, label, v string) string {
	switch key {
	case "cssci":
		if strings.Contains(v, "扩展") {
			return "CSSCI 扩展版"
		}
		return "CSSCI"
	case "cscd":
		switch {
		case strings.Contains(v, "扩展"):
			return "CSCD 扩展库"
		case strings.Contains(v, "核心"):
			return "CSCD 核心库"
		}
		return "CSCD"
	case "ahci":
		return "A&HCI"
	case "esci":
		return "ESCI"
	case "eii":
		return "EI"
	}
	return label
}

func valueText(label, v string) string {
	return label + " " + clip(v)
}
