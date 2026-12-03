package citekey

import (
	"regexp"
	"strings"
	"testing"

	"gotero/internal/connector"
)

func item(title, date string, creators ...connector.Creator) connector.ItemData {
	d := connector.ItemData{Title: title, Creators: creators}
	if date != "" {
		d.Extra = map[string]any{"date": date}
	}
	return d
}

func author(last, first string) connector.Creator {
	return connector.Creator{CreatorType: "author", FirstName: first, LastName: last}
}

func TestBaseExamples(t *testing.T) {
	cases := []struct {
		name string
		data connector.ItemData
		want string
	}{
		{"english", item("The Deep Learning", "2020", author("Smith", "John")), "smith2020deep"},
		{"chinese", item("深度学习综述", "2021-03-01", author("张三", "")), "zhang2021shendu"},
		{"compound", item("醉翁亭记", "1045", author("欧阳修", "")), "ouyang1045zuiweng"},
		{"accent", item("Análisis", "1999", author("García", "Ana")), "garcia1999analisis"},
		{"no author", item("A Report", "2001"), "anon2001report"},
		{"nameless creator", item("", "", connector.Creator{CreatorType: "author"}), "item"},
	}
	for _, c := range cases {
		if got := Base(c.data); got != c.want {
			t.Errorf("%s: Base() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBaseAuthor(t *testing.T) {
	cases := []struct {
		name     string
		creators []connector.Creator
		want     string
	}{
		{"first author", []connector.Creator{
			{CreatorType: "editor", LastName: "Ondarre", FirstName: "Eva"},
			author("Smith", "John"),
		}, "smith"},
		{"fallback first creator", []connector.Creator{
			{CreatorType: "editor", LastName: "Ondarre"},
		}, "ondarre"},
		{"single field name", []connector.Creator{
			{CreatorType: "author", Name: "张三"},
		}, "zhang"},
		{"last name only chinese", []connector.Creator{author("张", "")}, "zhang"},
		{"last and first chinese", []connector.Creator{author("张", "三")}, "zhang"},
		{"compound split", []connector.Creator{author("欧阳", "修")}, "ouyang"},
		{"compound single field", []connector.Creator{
			{CreatorType: "author", Name: "司马相如"},
		}, "sima"},
		{"only first name", []connector.Creator{
			{CreatorType: "author", FirstName: "José"},
		}, "jose"},
	}
	for _, c := range cases {
		got := Base(item("", "", c.creators...))
		if c.want == "" {
			if got != "" {
				t.Errorf("%s: Base() = %q, want empty", c.name, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s: Base() = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBaseDate(t *testing.T) {
	cases := []struct {
		date string
		want string
	}{
		{"2020-03-01", "2020"},
		{"March 2020", "2020"},
		{"c. 1850", "1850"},
		{"2999", "2999"},
		{"12345", ""},
		{"999", ""},
		{"3000", ""},
		{"", ""},
	}
	for _, c := range cases {
		got := Base(item("", c.date, author("Smith", "")))
		if got != "smith"+c.want {
			t.Errorf("date %q: Base() = %q, want %q", c.date, got, "smith"+c.want)
		}
	}
}

func TestBaseTitle(t *testing.T) {
	cases := []struct {
		title string
		want  string
	}{
		{"<i>The</i> Deep Learning", "deep"},
		{"The of and", ""},
		{"Über die Natur", "uber"},
		{"深度", "shendu"},
		{"深度 Learning", "shendu"},
		{"", ""},
		{"<b></b>", ""},
	}
	for _, c := range cases {
		got := Base(item(c.title, "", author("Smith", "")))
		if got != "smith"+c.want {
			t.Errorf("title %q: Base() = %q, want %q", c.title, got, "smith"+c.want)
		}
	}
}

func TestBaseCharset(t *testing.T) {
	ok := regexp.MustCompile(`^[a-z0-9]+$`)
	cases := []connector.ItemData{
		item("深度学习综述", "2021-03-01", author("张三", "")),
		item("<i>Deep</i> Learning", "2020", author("García", "Ana")),
		item("Étude Nº 5", "1999", author("Øregaard", "")),
	}
	for _, d := range cases {
		if got := Base(d); !ok.MatchString(got) {
			t.Errorf("Base(%q) = %q, not [a-z0-9]", d.Title, got)
		}
	}
}

func TestUnique(t *testing.T) {
	if got := Unique("smith2020", map[string]bool{}); got != "smith2020" {
		t.Errorf("free key = %q", got)
	}
	taken := map[string]bool{"smith2020": true}
	if got := Unique("smith2020", taken); got != "smith2020a" {
		t.Errorf("first suffix = %q", got)
	}
	taken["smith2020a"] = true
	if got := Unique("smith2020", taken); got != "smith2020b" {
		t.Errorf("second suffix = %q", got)
	}
	full := map[string]bool{"smith2020": true}
	for r := 'a'; r <= 'z'; r++ {
		full["smith2020"+string(r)] = true
	}
	if got := Unique("smith2020", full); got != "smith2020aa" {
		t.Errorf("double suffix = %q", got)
	}
	full["smith2020aa"] = true
	if got := Unique("smith2020", full); got != "smith2020ab" {
		t.Errorf("double suffix increment = %q", got)
	}
	before := len(full)
	Unique("smith2020", full)
	if len(full) != before {
		t.Errorf("Unique modified taken: %d -> %d", before, len(full))
	}
}

func TestFromExtra(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		want  string
	}{
		{"citation key", "Citation Key: Smith2020", "Smith2020"},
		{"bibtex lower", "  bibtex : smith_2020 \n", "smith_2020"},
		{"upper", "CITATION KEY: ABC", "ABC"},
		{"first match wins", "foo: bar\nBibTeX: one\ncitation key: two", "one"},
		{"no match", "foo: bar\nnote: baz", ""},
		{"empty", "", ""},
		{"bad separator", "citation key=Smith2020", ""},
		{"empty value", "citation key:  ", ""},
	}
	for _, c := range cases {
		if got := FromExtra(c.extra); got != c.want {
			t.Errorf("%s: FromExtra(%q) = %q, want %q", c.name, c.extra, got, c.want)
		}
	}
}

func TestFromExtraLines(t *testing.T) {
	extra := strings.Join([]string{
		"tex.ids: a,b",
		"citation key: first",
		"citation key: second",
	}, "\r\n")
	if got := FromExtra(extra); got != "first" {
		t.Errorf("FromExtra CRLF = %q, want first", got)
	}
}

func TestLatinFoldSpecialLetters(t *testing.T) {
	cases := map[string]string{
		"Øregaard": "oregaard",
		"Straße":   "strasse",
		"Æsir":     "aesir",
		"Œuvre":    "oeuvre",
		"Łukasz":   "lukasz",
		"Đorđe":    "dorde",
		"Þór":      "thor",
		"García":   "garcia",
	}
	for in, want := range cases {
		if got := latinFold(in); got != want {
			t.Errorf("latinFold(%q) = %q, 想要 %q", in, got, want)
		}
	}
}
