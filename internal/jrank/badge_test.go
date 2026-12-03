package jrank

import (
	"strings"
	"testing"
)

func texts(r Rank) string {
	var out []string
	for _, b := range Badges(r) {
		out = append(out, b.Text)
	}
	return strings.Join(out, "|")
}

func TestBadgesForSCIJournal(t *testing.T) {
	r := Rank{Official: map[string]string{
		"sciif": "48.5", "sciif5": "54.4", "sci": "Q1", "sciUp": "综合性期刊1区", "sciUpTop": "综合性期刊TOP",
		"sciBase": "综合性期刊2区", "zhongguokejihexin": "是", "swufe": "A+",
	}}
	if got := texts(r); got != "IF 48.5|5年 IF 54.4|JCR Q1|中科院 1区 Top|科技核心" {
		t.Fatalf("got %s", got)
	}
	if got := Short(r); got != "Q1 · 中科院 1区 Top" {
		t.Fatalf("short = %s", got)
	}
}

func TestBadgesWarnComesFirst(t *testing.T) {
	r := Rank{Official: map[string]string{"sciwarn": "中风险", "sci": "Q2", "sciUp": "医学3区"}}
	b := Badges(r)
	if b[0].Text != "中科院预警" || b[0].Tone != ToneWarn {
		t.Fatalf("got %+v", b[0])
	}
	if got := Short(r); got != "预警 · Q2 · 中科院 3区" {
		t.Fatalf("short = %s", got)
	}
}

func TestBadgesChineseCore(t *testing.T) {
	r := Rank{Official: map[string]string{"cssci": "CSSCI扩展版", "pku": "北大核心", "cscd": "核心库"}}
	if got := texts(r); got != "CSSCI 扩展版|北大核心|CSCD 核心库" {
		t.Fatalf("got %s", got)
	}
	if got := Short(r); got != "CSSCI 扩展版 · 北大核心" {
		t.Fatalf("short = %s", got)
	}
}

func TestBadgesCCFAndBaseEdition(t *testing.T) {
	r := Rank{Official: map[string]string{"ccf": "CCF-A"}}
	if b := Badges(r); b[0].Text != "CCF A" || b[0].Tone != ToneTop {
		t.Fatalf("got %+v", b)
	}
	r = Rank{Official: map[string]string{"sciBase": "工程技术2区", "sciUpTop": "工程技术TOP"}}
	if got := texts(r); got != "中科院 2区" {
		t.Fatalf("got %s", got)
	}
}

func TestSchoolListsOnlyWhenSelected(t *testing.T) {
	r := Rank{Official: map[string]string{"swufe": "A", "fdu": "一类"}, Selected: []string{"fdu"}}
	if got := texts(r); got != "复旦 一类" {
		t.Fatalf("got %s", got)
	}
}

func TestCustomBadges(t *testing.T) {
	r := Rank{Custom: []Custom{{Name: "校内", Level: "A"}}}
	if got := Short(r); got != "校内 A" {
		t.Fatalf("got %s", got)
	}
}

func TestImpactFactor(t *testing.T) {
	v, ok := ImpactFactor(Rank{Official: map[string]string{"sciif": "48.5"}})
	if !ok || v != 48.5 {
		t.Fatalf("v=%v ok=%v", v, ok)
	}
	if _, ok := ImpactFactor(Rank{Official: map[string]string{"sci": "Q1"}}); ok {
		t.Fatal("no IF should report false")
	}
	if v, ok := ImpactFactor(Rank{Official: map[string]string{"sciif": "<0.1"}}); !ok || v != 0.1 {
		t.Fatalf("v=%v ok=%v", v, ok)
	}
}

func TestScoreOrdering(t *testing.T) {
	top := Score(Rank{Official: map[string]string{"sciUp": "医学1区", "sciUpTop": "医学TOP"}})
	one := Score(Rank{Official: map[string]string{"sciUp": "医学1区"}})
	cssci := Score(Rank{Official: map[string]string{"cssci": "CSSCI"}})
	three := Score(Rank{Official: map[string]string{"sci": "Q3"}})
	other := Score(Rank{Official: map[string]string{"fms": "B"}})
	if !(top < one && one < cssci && cssci < three && three < other) {
		t.Fatalf("top=%d one=%d cssci=%d three=%d other=%d", top, one, cssci, three, other)
	}
	if Score(Rank{}) != 0 {
		t.Fatal("empty rank should score 0")
	}
}

func TestLongValuesAreClipped(t *testing.T) {
	r := Rank{Official: map[string]string{"sci": strings.Repeat("长", 80)}}
	if n := len([]rune(Badges(r)[0].Text)); n > maxValueRunes+6 {
		t.Fatalf("text has %d runes", n)
	}
}
