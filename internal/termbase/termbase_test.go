package termbase

import (
	"strings"
	"testing"
)

func terms() []Term {
	return []Term{
		{ID: 1, Src: "realismo mágico", Dst: "魔幻现实主义", Pair: "es→zh"},
		{ID: 2, Src: "el realismo", Dst: "现实主义", Pair: "es→zh"},
		{ID: 3, Src: "El Dorado", Dst: "黄金国", Pair: ""},
		{ID: 4, Src: "hablábamos", Dst: "我们当时在说", Pair: "es→zh"},
	}
}

func TestFindIgnoresCase(t *testing.T) {
	text := "Estudiamos el REALISMO MÁGICO y también el Realismo Mágico."
	hits := Find(text, terms(), Options{})
	if len(hits) != 2 {
		t.Fatalf("命中 %d 次：%+v", len(hits), hits)
	}
	if hits[0].Term.ID != 1 || hits[1].Term.ID != 1 {
		t.Fatalf("命中了 %+v", hits)
	}
	rs := []rune(text)
	if string(rs[hits[0].Start:hits[0].End]) != "REALISMO MÁGICO" {
		t.Fatalf("第一处位置 %q", string(rs[hits[0].Start:hits[0].End]))
	}
}

func TestFindLongestWins(t *testing.T) {
	text := "El realismo mágico no es el realismo a secas."
	hits := Find(text, terms(), Options{})
	if len(hits) != 2 {
		t.Fatalf("命中 %d 次：%+v", len(hits), hits)
	}
	if hits[0].Term.ID != 1 {
		t.Fatalf("先命中了 %q", hits[0].Term.Src)
	}
	if hits[1].Term.ID != 2 {
		t.Fatalf("第二个命中了 %q", hits[1].Term.Src)
	}
	rs := []rune(text)
	if string(rs[hits[0].Start:hits[0].End]) != "realismo mágico" {
		t.Fatalf("第一处 %q", string(rs[hits[0].Start:hits[0].End]))
	}
	if string(rs[hits[1].Start:hits[1].End]) != "el realismo" {
		t.Fatalf("第二处 %q", string(rs[hits[1].Start:hits[1].End]))
	}
}

func TestFindAccentOption(t *testing.T) {
	text := "Ayer hablabamos de eso."
	if hits := Find(text, terms(), Options{}); len(hits) != 0 {
		t.Fatalf("默认应该区分重音，却命中了 %+v", hits)
	}
	hits := Find(text, terms(), Options{IgnoreAccent: true})
	if len(hits) != 1 || hits[0].Term.ID != 4 {
		t.Fatalf("忽略重音时命中 %+v", hits)
	}
	text = "Ayer HABLÁBAMOS de eso."
	if hits := Find(text, terms(), Options{}); len(hits) != 1 {
		t.Fatalf("大小写不该影响，命中 %+v", hits)
	}
}

func TestFindCollapsesWhitespace(t *testing.T) {
	text := "Ya sabes:  El   Dorado existe."
	hits := Find(text, terms(), Options{})
	if len(hits) != 1 || hits[0].Term.ID != 3 {
		t.Fatalf("命中 %+v", hits)
	}
	rs := []rune(text)
	if got := string(rs[hits[0].Start:hits[0].End]); got != "El   Dorado" {
		t.Fatalf("命中的片段 %q", got)
	}
}

func TestFindSkipsOverlaps(t *testing.T) {
	ts := []Term{{ID: 1, Src: "aaa", Dst: "A"}, {ID: 2, Src: "aa", Dst: "B"}}
	hits := Find("aaaa", ts, Options{})
	if len(hits) != 1 || hits[0].Term.ID != 1 {
		t.Fatalf("重叠时只留最长的一个：%+v", hits)
	}
}

func TestPlanReplacesAndRestores(t *testing.T) {
	text := "El realismo mágico y hablábamos de él."
	hits := Find(text, terms(), Options{})
	if len(hits) != 2 {
		t.Fatalf("命中 %+v", hits)
	}
	plan := NewPlan(text, hits)
	if strings.Contains(plan.Text, "realismo") || !strings.Contains(plan.Text, "⟦1⟧") {
		t.Fatalf("占位符文本 %q", plan.Text)
	}
	out, ok := plan.Restore("Then ⟦1⟧ and ⟦2⟧.")
	if !ok || out != "Then 魔幻现实主义 and 我们当时在说." {
		t.Fatalf("还原 %q %v", out, ok)
	}
	if _, ok := plan.Restore("Then nothing."); ok {
		t.Fatal("占位符全没了还说成功")
	}
}

func TestPlanWithoutHits(t *testing.T) {
	plan := NewPlan("nada", nil)
	if plan.Text != "nada" {
		t.Fatalf("文本 %q", plan.Text)
	}
	if _, ok := plan.Restore("nada"); ok {
		t.Fatal("没有占位符时不该说还原成功")
	}
}

func TestPairMatches(t *testing.T) {
	cases := []struct {
		pair, from, to string
		want           bool
	}{
		{"", "es", "zh-CN", true},
		{"es→zh", "es", "zh-CN", true},
		{"es->zh-CN", "es", "zh-CN", true},
		{"ES→ZH", "es", "zh-CN", true},
		{"es→zh", "es", "en", false},
		{"es", "es", "zh-CN", true},
		{"fr→zh", "es", "zh-CN", false},
		{"*→zh", "es", "zh-CN", true},
	}
	for _, c := range cases {
		if got := PairMatches(c.pair, c.from, c.to); got != c.want {
			t.Fatalf("PairMatches(%q,%q,%q) = %v, want %v", c.pair, c.from, c.to, got, c.want)
		}
	}
}

func TestCSVRoundTrip(t *testing.T) {
	data := CSV(terms())
	parsed, err := ParseCSV(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 4 {
		t.Fatalf("解析出 %d 条", len(parsed))
	}
	if parsed[0].Src != "realismo mágico" || parsed[0].Dst != "魔幻现实主义" || parsed[0].Pair != "es→zh" {
		t.Fatalf("第一条 %+v", parsed[0])
	}
}

func TestParseCSVWithoutHeader(t *testing.T) {
	list, err := ParseCSV([]byte("realismo mágico,魔幻现实主义\nEl Dorado,黄金国\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[1].Src != "El Dorado" {
		t.Fatalf("解析 %+v", list)
	}
	if _, err := ParseCSV([]byte("solo una columna\n")); err == nil {
		t.Fatal("只有原文也应该算失败")
	}
}

func TestFold(t *testing.T) {
	if got := Fold("  Realismo   MÁGICO ", false); got != "realismo mágico" {
		t.Fatalf("Fold = %q", got)
	}
	if got := Fold("Realismo MÁGICO", true); got != "realismo magico" {
		t.Fatalf("忽略重音 Fold = %q", got)
	}
}
