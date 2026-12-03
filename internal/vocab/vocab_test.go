package vocab

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func TestScheduleLadder(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 30, 0, 0, time.Local)
	if _, m, due := Schedule(-1, false, now); m != MasteryLearning || due != "2026-11-11" {
		t.Fatalf("不认识：掌握程度 %d，下次 %s", m, due)
	}
	want := []string{"2026-11-11", "2026-11-13", "2026-11-17", "2026-11-24", "2026-12-10", "2026-12-10"}
	step, mastery := -1, MasteryNew
	for i, w := range want {
		s, m, d := Schedule(step, true, now)
		if d != w {
			t.Fatalf("第 %d 次认识：下次 %s，想要 %s", i+1, d, w)
		}
		if m == MasteryKnown && i < len(want)-2 {
			t.Fatalf("第 %d 次就标成已掌握", i+1)
		}
		step, mastery = s, m
	}
	if step != 4 || mastery != MasteryKnown {
		t.Fatalf("走完阶梯：step %d，掌握程度 %d", step, mastery)
	}
	s, m, d := Schedule(4, false, now)
	if s != -1 || m != MasteryLearning || d != "2026-11-11" {
		t.Fatalf("忘了以后：step %d，掌握程度 %d，下次 %s", s, m, d)
	}
}

func TestMasteryNames(t *testing.T) {
	got := []string{MasteryName(MasteryNew), MasteryName(MasteryLearning), MasteryName(MasteryKnown)}
	if strings.Join(got, ",") != "新词,学习中,已掌握" {
		t.Fatalf("掌握程度名字 %v", got)
	}
}

func TestDue(t *testing.T) {
	now := time.Date(2026, 11, 10, 9, 30, 0, 0, time.Local)
	cases := []struct {
		due  string
		want bool
	}{
		{"", true},
		{"2026-11-10", true},
		{"2026-11-09", true},
		{"2026-11-11", false},
		{"2026-12-01", false},
	}
	for _, c := range cases {
		if got := Due(Entry{Due: c.due}, now); got != c.want {
			t.Fatalf("due %q = %v, want %v", c.due, got, c.want)
		}
	}
}

func TestSentenceCutsAroundSelection(t *testing.T) {
	text := "Primera frase. Hablábamos del realismo mágico en clase.\nOtra frase."
	start := runeIndex(text, "realismo")
	end := start + len([]rune("realismo mágico"))
	got := Sentence(text, start, end)
	if got != "Hablábamos del realismo mágico en clase." {
		t.Fatalf("上下文 %q", got)
	}
	if Sentence(text, 0, 0) != "Primera frase." {
		t.Fatalf("开头 %q", Sentence(text, 0, 0))
	}
	if got := Sentence("", 0, 5); got != "" {
		t.Fatalf("空文本 %q", got)
	}
	long := strings.Repeat("a", 400) + ". fin"
	if r := []rune(Sentence(long, 10, 20)); len(r) > 241 {
		t.Fatalf("太长了 %d", len(r))
	}
}

func sampleEntries() []Entry {
	return []Entry{
		{Term: "realismo mágico", Context: "Hablábamos del realismo mágico.", Translation: "魔幻现实主义", ItemTitle: "百年孤独", PosLabel: "第 12 页", Added: "2026-11-10 09:00:00", Mastery: MasteryLearning},
		{Term: "hablábamos", Lemma: "hablar", Context: "Hablábamos de eso.", Translation: "我们当时在说", ItemTitle: "雾中的拱门", PosLabel: "第二章", Added: "2026-11-09 20:00:00", Mastery: MasteryNew},
	}
}

func TestCSVExport(t *testing.T) {
	data := CSV(sampleEntries())
	rows, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("行数 %d", len(rows))
	}
	wantHead := []string{"词", "原形", "上下文", "译文", "条目", "位置", "加入时间", "掌握程度"}
	for i := range wantHead {
		if rows[0][i] != wantHead[i] {
			t.Fatalf("表头 %v", rows[0])
		}
	}
	if rows[1][0] != "realismo mágico" || rows[1][3] != "魔幻现实主义" || rows[1][7] != "学习中" {
		t.Fatalf("第一行 %v", rows[1])
	}
	if rows[2][1] != "hablar" {
		t.Fatalf("原形列 %v", rows[2])
	}
}

func TestTSVForAnki(t *testing.T) {
	data := string(TSV(sampleEntries()))
	lines := strings.Split(strings.TrimRight(data, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("行数 %d：%q", len(lines), data)
	}
	cols := strings.Split(lines[0], "\t")
	if len(cols) != 2 {
		t.Fatalf("列数 %d：%q", len(cols), lines[0])
	}
	if cols[0] != "realismo mágico<br>Hablábamos del realismo mágico." {
		t.Fatalf("正面 %q", cols[0])
	}
	if cols[1] != "魔幻现实主义" {
		t.Fatalf("背面 %q", cols[1])
	}
}

func TestTSVCleansTabsAndNewlines(t *testing.T) {
	data := string(TSV([]Entry{{Term: "a\tb", Context: "x\r\ny", Translation: "c\nd"}}))
	if strings.Count(data, "\n") != 1 || strings.Count(data, "\t") != 1 {
		t.Fatalf("没洗干净：%q", data)
	}
	if !strings.Contains(data, "a b") || !strings.Contains(data, "x y") {
		t.Fatalf("内容 %q", data)
	}
}
func runeIndex(s, sub string) int {
	i := strings.Index(s, sub)
	if i < 0 {
		return -1
	}
	return len([]rune(s[:i]))
}

func TestGuessLemma(t *testing.T) {
	cases := map[string]string{
		"hablábamos": "hablar",
		"hablaba":    "hablar",
		"hablaron":   "hablar",
		"hablabamos": "hablar",
		"realismo":   "",
		"El Dorado":  "",
	}
	for in, want := range cases {
		if got := GuessLemma(in); got != want {
			t.Fatalf("GuessLemma(%q) = %q, want %q", in, got, want)
		}
	}
}
