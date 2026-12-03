package citekey

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/unicode/norm"
	"gotero/internal/connector"
)

var (
	yearRE  = regexp.MustCompile(`(?:^|\D)([12]\d{3})(?:\D|$)`)
	tagRE   = regexp.MustCompile(`<[^>]*>`)
	extraRE = regexp.MustCompile(`(?i)^\s*(citation key|bibtex)\s*:\s*(\S+)\s*$`)
)

var stopWords = map[string]bool{
	"a": true, "an": true, "the": true, "on": true, "of": true, "in": true,
	"for": true, "and": true, "to": true, "with": true, "from": true, "by": true, "at": true,
}

var compoundSurnames = map[string]bool{
	"欧阳": true, "司马": true, "诸葛": true, "上官": true, "司徒": true, "东方": true,
	"独孤": true, "南宫": true, "夏侯": true, "皇甫": true, "尉迟": true, "公孙": true,
	"慕容": true, "长孙": true, "宇文": true, "轩辕": true, "令狐": true, "钟离": true,
	"闾丘": true, "司空": true, "端木": true, "百里": true, "东郭": true, "西门": true,
	"呼延": true, "申屠": true, "太史": true, "淳于": true, "单于": true,
}

func Base(d connector.ItemData) string {
	author := authorKey(d.Creators)
	year := yearKey(d.Field("date"))
	title := titleKey(d.Title)
	if author == "" && year == "" && title == "" {
		return "item"
	}
	return author + year + title
}

func Unique(base string, taken map[string]bool) string {
	if !taken[strings.ToLower(base)] {
		return base
	}
	for r := 'a'; r <= 'z'; r++ {
		if c := base + string(r); !taken[strings.ToLower(c)] {
			return c
		}
	}
	for i := 0; i < 26*26; i++ {
		c := base + string(rune('a'+i/26)) + string(rune('a'+i%26))
		if !taken[strings.ToLower(c)] {
			return c
		}
	}
	for i := 0; ; i++ {
		if c := base + triple(i); !taken[strings.ToLower(c)] {
			return c
		}
	}
}

func triple(i int) string {
	b := []byte{'a', 'a', 'a'}
	for j := 2; j >= 0; j-- {
		b[j] = byte('a' + i%26)
		i /= 26
	}
	return string(b)
}

func FromExtra(extra string) string {
	for _, line := range strings.Split(extra, "\n") {
		if m := extraRE.FindStringSubmatch(line); m != nil {
			return m[2]
		}
	}
	return ""
}

func authorKey(creators []connector.Creator) string {
	if len(creators) == 0 {
		return "anon"
	}
	first := creators[0]
	for _, c := range creators {
		if c.CreatorType == "author" {
			first = c
			break
		}
	}
	return surnameKey(first)
}

func surnameKey(c connector.Creator) string {
	name := strings.TrimSpace(c.Name)
	single := name != ""
	if !single {
		name = strings.TrimSpace(c.LastName)
	}
	if name == "" {
		return latinFold(c.FirstName)
	}
	if containsHan(name) {
		if single || c.FirstName == "" {
			name = splitSurname(name)
		}
		return hanKey(name)
	}
	return latinFold(name)
}

func splitSurname(s string) string {
	rs := []rune(s)
	if len(rs) == 0 {
		return s
	}
	if len(rs) >= 2 && compoundSurnames[string(rs[:2])] {
		return string(rs[:2])
	}
	return string(rs[0])
}

func yearKey(date string) string {
	if m := yearRE.FindStringSubmatch(date); m != nil {
		return m[1]
	}
	return ""
}

func titleKey(title string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return ""
	}
	rs := []rune(t)
	if isHan(rs[0]) {
		n := 0
		for _, r := range rs {
			if n == 2 || !isHan(r) {
				break
			}
			n++
		}
		return hanKey(string(rs[:n]))
	}
	for _, w := range splitWords(tagRE.ReplaceAllString(t, " ")) {
		if stopWords[strings.ToLower(w)] {
			continue
		}
		if k := latinFold(w); k != "" {
			return k
		}
	}
	return ""
}

func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func hanKey(s string) string {
	return latinFold(strings.Join(pinyin.LazyPinyin(s, pinyin.NewArgs()), ""))
}

var latinSpecial = strings.NewReplacer(
	"ø", "o", "Ø", "o", "ß", "ss", "ẞ", "ss", "æ", "ae", "Æ", "ae",
	"œ", "oe", "Œ", "oe", "ł", "l", "Ł", "l", "đ", "d", "Đ", "d",
	"þ", "th", "Þ", "th", "ð", "d", "Ð", "d",
)

func latinFold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(latinSpecial.Replace(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = unicode.ToLower(r)
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func containsHan(s string) bool {
	for _, r := range s {
		if isHan(r) {
			return true
		}
	}
	return false
}
