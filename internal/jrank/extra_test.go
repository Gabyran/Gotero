package jrank

import (
	"strings"
	"testing"
)

func TestExtraLinesEnglishJournal(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_sci.json"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(ExtraLines(r, false), "\n")
	want := []string{
		"JCR分区: Q1",
		"中科院分区升级版: 综合性期刊1区",
		"中科院分区基础版: 综合性期刊2区",
		"影响因子: 48.5",
		"5年影响因子: 54.4",
		"EI: 是",
		"A&HCI: 否",
		"CCF: A",
	}
	for i, w := range want {
		if !strings.HasPrefix(got, w) && !strings.Contains(got, w) {
			t.Fatalf("line %d = %q missing %q", i, got, w)
		}
	}
	head := strings.SplitN(got, "\n", 7)
	if head[0] != "JCR分区: Q1" || head[1] != "中科院分区升级版: 综合性期刊1区" || head[2] != "中科院分区基础版: 综合性期刊2区" ||
		head[3] != "影响因子: 48.5" || head[4] != "5年影响因子: 54.4" || head[5] != "EI: 是" {
		t.Fatalf("the first six lines must match the Green Frog order: %v", head)
	}
}

func TestExtraLinesChineseJournal(t *testing.T) {
	r, err := parse(readSample(t, "easyscholar_ahci.json"))
	if err != nil {
		t.Fatal(err)
	}
	lines := ExtraLines(r, true)
	got := strings.Join(lines, "\n")
	for _, want := range []string{"EI: 否", "中文核心期刊/北大核心: 是", "CSSCI/南大核心: 是", "CSCD: 是", "中国科技核心期刊: 是", "A&HCI: 是", "AMI: 一类"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in\n%s", want, got)
		}
	}
	if lines[0] != "EI: 否" {
		t.Fatalf("chinese block should start with EI: %v", lines)
	}
}

func TestMergeExtraKeepsOtherLines(t *testing.T) {
	old := "citation-key: smith2020\n影响因子: 1.2\nJCR分区: Q4\n自定义: 保留"
	got := MergeExtra(old, []string{"影响因子: 9.9", "JCR分区: Q1"})
	want := "影响因子: 9.9\nJCR分区: Q1\ncitation-key: smith2020\n自定义: 保留"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestMergeExtraIsIdempotent(t *testing.T) {
	lines := []string{"影响因子: 3.1", "JCR分区: Q2"}
	once := MergeExtra("citation-key: k", lines)
	twice := MergeExtra(once, lines)
	if once != twice {
		t.Fatalf("merge is not stable:\n%s\n%s", once, twice)
	}
}

func TestMergeExtraEmpty(t *testing.T) {
	if MergeExtra("a: b", nil) != "a: b" {
		t.Fatal("no lines should not touch extra")
	}
	if got := MergeExtra("", []string{"影响因子: 1"}); got != "影响因子: 1" {
		t.Fatalf("got %q", got)
	}
}

func TestIsChineseJournal(t *testing.T) {
	if !IsChineseJournal("外国文学研究") {
		t.Fatal("chinese title should be detected")
	}
	if IsChineseJournal("Revista de Filología Española") {
		t.Fatal("latin title is not chinese")
	}
}

func TestFreeExtraLines(t *testing.T) {
	got := strings.Join(FreeExtraLines(Free{Cited: 0.26, H: 22, DOAJ: true}), "\n")
	if got != "近两年篇均被引: 0.26\nh 指数: 22\nDOAJ: 是" {
		t.Fatalf("got %q", got)
	}
}
