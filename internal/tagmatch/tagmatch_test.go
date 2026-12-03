package tagmatch

import (
	"slices"
	"testing"
)

func TestInitials(t *testing.T) {
	cases := map[string]string{
		"小说":            "xs",
		"魔幻现实主义":        "mhxszy",
		"拉美/魔幻现实主义":     "lmmhxszy",
		"Deep Learning": "dl",
		"novela":        "n",
		"小说 Novel":      "xsn",
		"COVID-19":      "c1",
		"":              "",
	}
	for in, want := range cases {
		if got := Initials(in); got != want {
			t.Fatalf("Initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRankByPinyinInitials(t *testing.T) {
	names := []string{"诗歌", "小说/拉美/魔幻现实主义", "小说/中国", "拉美文学", "散文"}
	got := Top("xs", names, 2)
	if len(got) < 2 || got[0] != "小说/中国" || got[1] != "小说/拉美/魔幻现实主义" {
		t.Fatalf("xs ranked %v", got)
	}
	got = Top("lm", names, 3)
	if len(got) == 0 || got[0] != "拉美文学" {
		t.Fatalf("lm ranked %v", got)
	}
	if !slices.Contains(got, "小说/拉美/魔幻现实主义") {
		t.Fatalf("segment initials missing: %v", got)
	}
	got = Top("mhx", names, 1)
	if len(got) != 1 || got[0] != "小说/拉美/魔幻现实主义" {
		t.Fatalf("mhx ranked %v", got)
	}
}

func TestRankPrefersExactAndPrefix(t *testing.T) {
	names := []string{"小说/中国", "小说", "旧小说", "xiaoshuo"}
	got := Rank("小说", names)
	if !slices.Equal(got, []string{"小说", "小说/中国", "旧小说"}) {
		t.Fatalf("chinese query ranked %v", got)
	}
	got = Rank("nov", []string{"novela", "novedad", "poesía"})
	if !slices.Equal(got, []string{"novela", "novedad"}) {
		t.Fatalf("latin prefix ranked %v", got)
	}
}

func TestRankCaseAndSpaces(t *testing.T) {
	names := []string{"Deep Learning", "深度学习", "Machine Learning"}
	got := Top("  DL ", names, 3)
	if !slices.Equal(got, []string{"Deep Learning"}) {
		t.Fatalf("dl ranked %v", got)
	}
	if got := Top("sdx", names, 2); !slices.Equal(got, []string{"深度学习"}) {
		t.Fatalf("sdx ranked %v", got)
	}
	if got := Top("nosuchthing", names, 3); len(got) != 0 {
		t.Fatalf("unexpected matches %v", got)
	}
}

func TestInitialsMatch(t *testing.T) {
	if !InitialsMatch("mhx", "魔幻现实主义") || !InitialsMatch("lm", "拉美文学") {
		t.Fatal("pinyin initials should match")
	}
	if InitialsMatch("nov", "novela") {
		t.Fatal("a latin prefix is not an initials match")
	}
	if InitialsMatch("", "小说") {
		t.Fatal("empty query matched")
	}
}

func TestRankSubsequence(t *testing.T) {
	got := Top("mhzy", []string{"魔幻现实主义", "诗歌"}, 2)
	if len(got) != 1 || got[0] != "魔幻现实主义" {
		t.Fatalf("subsequence ranked %v", got)
	}
}
