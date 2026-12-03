package rtfscan

import (
	"strings"
	"testing"
)

type fakeRenderer struct {
	note bool
	bib  string
}

func (f *fakeRenderer) NoteStyle() bool { return f.note }

func (f *fakeRenderer) Citation(c Citation) (string, error) {
	return "(" + strings.Join(c.Strings, "; ") + ")", nil
}

func (f *fakeRenderer) Bibliography() (string, error) { return f.bib, nil }

func TestReplaceCitationsInText(t *testing.T) {
	content := `{\rtf1\ansi 前言 \{Smith, 2009\} 中间 \{Jones, 2005; Brown, 2010\} 结尾}`
	citations := ParseCitations(content)
	if len(citations) != 2 {
		t.Fatalf("citations = %d", len(citations))
	}
	out, err := ReplaceCitations(content, citations, &fakeRenderer{}, FormatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `\{Smith, 2009\}`) || strings.Contains(out, `\{Jones, 2005`) {
		t.Fatalf("raw citations left: %q", out)
	}
	if !strings.Contains(out, "(Smith, 2009)") {
		t.Fatalf("first citation not formatted: %q", out)
	}
	if !strings.Contains(out, "(Jones, 2005; Brown, 2010)") {
		t.Fatalf("second citation not formatted: %q", out)
	}
	if !strings.HasPrefix(out, `{\rtf1\ansi 前言 `) {
		t.Fatalf("surrounding text lost: %q", out)
	}
	encoded := Encode(out)
	decoded := Decode(encoded)
	if !strings.Contains(decoded, "(Smith, 2009)") {
		t.Fatalf("citation lost in encoded RTF: %q", decoded)
	}
}

func TestReplaceCitationsAddsBibliography(t *testing.T) {
	content := "{\\rtf1\\ansi\nSmith said something \\{Smith, 2009\\}.\n}"
	citations := ParseCitations(content)
	renderer := &fakeRenderer{bib: "{\\rtf \\li360 \\fi-360 张三. 书名. 2009.\\\r\n}"}
	out, err := ReplaceCitations(content, citations, renderer, FormatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "张三. 书名. 2009.") {
		t.Fatalf("bibliography missing: %q", out)
	}
	if strings.Count(out, `{\rtf`) != 1 {
		t.Fatalf("bibliography kept its own RTF header: %q", out)
	}
	if !strings.HasSuffix(out, "}\n}") && !strings.HasSuffix(out, "}") {
		t.Fatalf("document structure broken: %q", out)
	}
	decoded := Decode(Encode(out))
	if !strings.Contains(decoded, "Smith said something (Smith, 2009).") {
		t.Fatalf("body = %q", decoded)
	}
	if !strings.Contains(decoded, "张三. 书名. 2009.") {
		t.Fatalf("bibliography lost in encoded RTF: %q", decoded)
	}
	if strings.Index(decoded, "书名") < strings.Index(decoded, "(Smith, 2009)") {
		t.Fatalf("bibliography before the body: %q", decoded)
	}
}

func TestReplaceCitationsHonorsPlaceholder(t *testing.T) {
	content := "{\\rtf1\\ansi\nBody \\{Smith, 2009\\}\n\\{Bibliography\\}\n}"
	citations := ParseCitations(content)
	renderer := &fakeRenderer{bib: "{\\rtf Smith entry.\\\r\n}"}
	out, err := ReplaceCitations(content, citations, renderer, FormatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `\{Bibliography\}`) {
		t.Fatalf("placeholder left: %q", out)
	}
	if !strings.Contains(out, "Smith entry.") {
		t.Fatalf("bibliography missing: %q", out)
	}
}

func TestReplaceCitationsAsFootnotes(t *testing.T) {
	content := `{\rtf1\ansi 正文 \{Smith, 2009\}。}`
	citations := ParseCitations(content)
	renderer := &fakeRenderer{note: true}
	out, err := ReplaceCitations(content, citations, renderer, FormatOptions{DisplayAs: "endnotes"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `{\footnote\ftnalt `) {
		t.Fatalf("no endnote: %q", out)
	}
	if !strings.Contains(out, "(Smith, 2009)") {
		t.Fatalf("note text missing: %q", out)
	}
	out, err = ReplaceCitations(content, citations, renderer, FormatOptions{DisplayAs: "footnotes"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `{\footnote `) || strings.Contains(out, `\ftnalt`) {
		t.Fatalf("no footnote: %q", out)
	}
}

func TestReplaceCitationsKeepsUnparsedGroups(t *testing.T) {
	content := `{\rtf1\ansi 前言 \{不是引注\} 结尾}`
	citations := ParseCitations(content)
	if len(citations) != 1 {
		t.Fatalf("citations = %d", len(citations))
	}
	out, err := ReplaceCitations(content, citations, &fakeRenderer{}, FormatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `\{不是引注\}`) {
		t.Fatalf("unparsed group lost: %q", out)
	}
}
