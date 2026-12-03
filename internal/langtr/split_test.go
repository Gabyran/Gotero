package langtr

import (
	"strings"
	"testing"
)

func TestSplitChunksRespectsParagraphs(t *testing.T) {
	text := "Primer párrafo.\n\nSegundo párrafo."
	chunks := splitChunks(text, 100)
	if len(chunks) != 2 {
		t.Fatalf("chunks = %d, want 2", len(chunks))
	}
	if chunks[0].text != "Primer párrafo." || chunks[0].para != true {
		t.Fatalf("first chunk = %+v", chunks[0])
	}
	if chunks[1].para != true {
		t.Fatalf("second chunk should start a paragraph: %+v", chunks[1])
	}
}

func TestSplitChunksSplitsLongParagraph(t *testing.T) {
	para := strings.Repeat("Una oración larga. ", 40)
	chunks := splitChunks(para, 100)
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want more than one", len(chunks))
	}
	for _, c := range chunks {
		if n := runeLen(c.text); n > 100 {
			t.Fatalf("chunk of %d runes exceeds the limit", n)
		}
	}
	if !chunks[0].para || chunks[1].para {
		t.Fatalf("paragraph flags wrong: %+v", chunks)
	}
	var joined strings.Builder
	for _, c := range chunks {
		joined.WriteString(strings.TrimSpace(c.text))
	}
	if strings.ReplaceAll(joined.String(), " ", "") != strings.ReplaceAll(strings.TrimSpace(para), " ", "") {
		t.Fatal("splitting lost text")
	}
}

func TestJoinChunksKeepsParagraphs(t *testing.T) {
	chunks := []chunk{{text: "a", para: true}, {text: "b", para: true}}
	if got := joinChunks(chunks, []string{"甲。", "乙。"}, "zh-CN"); got != "甲。\n乙。" {
		t.Fatalf("joined = %q", got)
	}
	chunks = []chunk{{text: "a", para: true}, {text: "b", para: false}}
	if got := joinChunks(chunks, []string{"Uno.", "dos."}, "es"); got != "Uno. dos." {
		t.Fatalf("joined = %q", got)
	}
	if got := joinChunks(chunks, []string{"一。", "二。"}, "zh-CN"); got != "一。二。" {
		t.Fatalf("joined = %q", got)
	}
}

func TestChunkRuneCutDoesNotSplitRunes(t *testing.T) {
	s := "中文段落"
	if got := runeCut(s, 2); got != len("中文") {
		t.Fatalf("runeCut = %d, want %d", got, len("中文"))
	}
	if got := runeCut(s, 99); got != len(s) {
		t.Fatalf("runeCut = %d, want %d", got, len(s))
	}
}
