package rtfscan

import (
	"strings"
	"testing"
)

func parseOne(t *testing.T, content string) []Citation {
	t.Helper()
	out := ParseCitations(content)
	if len(out) == 0 {
		t.Fatalf("no citations in %q", content)
	}
	return out
}

func TestParseSingleCitation(t *testing.T) {
	citations := parseOne(t, `正文 \{Smith, 2009\} 结尾`)
	if len(citations) != 1 {
		t.Fatalf("citations = %d, want 1", len(citations))
	}
	c := citations[0]
	if len(c.Strings) != 1 {
		t.Fatalf("strings = %v", c.Strings)
	}
	if c.Strings[0] != "Smith, 2009" {
		t.Fatalf("citation string = %q", c.Strings[0])
	}
	if c.Data[0].Creators != "Smith" {
		t.Fatalf("creators = %q", c.Data[0].Creators)
	}
	if c.Data[0].Date != "2009" {
		t.Fatalf("date = %q", c.Data[0].Date)
	}
	if c.SuppressAuthor {
		t.Fatal("author unexpectedly suppressed")
	}
	if got := c.Start; got != strings.Index(`正文 \{Smith, 2009\} 结尾`, `\{`) {
		t.Fatalf("start = %d", got)
	}
	if want := c.Start + len(`\{Smith, 2009\}`); c.End != want {
		t.Fatalf("end = %d, want %d", c.End, want)
	}
}

func TestParseSuppressedCitation(t *testing.T) {
	citations := parseOne(t, `正文 Smith \{2009\} 结尾`)
	c := citations[0]
	if !c.SuppressAuthor {
		t.Fatal("author not suppressed")
	}
	if len(c.Strings) != 1 || c.Strings[0] != "Smith {2009}" {
		t.Fatalf("strings = %v", c.Strings)
	}
	if c.Data[0].Creators != "Smith" || c.Data[0].Date != "2009" {
		t.Fatalf("data = %+v", c.Data[0])
	}
	if !strings.HasPrefix(`正文 Smith \{2009\} 结尾`[c.Start:], `\{2009\}`) {
		t.Fatalf("start %d does not point at the year group", c.Start)
	}
}
