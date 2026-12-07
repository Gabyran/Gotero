//go:build mygo_v0_pending

package app

import (
	"testing"

	"gotero/internal/wordint"
)

func wordDlgTestRow(id int64, title string) wordCiteRow {
	return wordCiteRow{id: id, title: title, creators: "Liu", year: "2021", container: "ICCV"}
}

func wordDlgTestCite(creators, year, locator, label string) wordint.CitationDialogItem {
	return wordint.CitationDialogItem{Creators: creators, Year: year, Locator: locator, Label: label}
}

func TestWordDlgBubbleText(t *testing.T) {
	cases := []struct {
		name string
		item wordint.CitationDialogItem
		want string
	}{
		{"all", wordDlgTestCite("Vaswani et al.", "2017", "3", "page"), "Vaswani et al., 2017, p. 3"},
		{"no locator", wordDlgTestCite("Devlin et al.", "2019", "", "page"), "Devlin et al., 2019"},
		{"default page", wordDlgTestCite("Smith", "2020", "12", ""), "Smith, 2020, p. 12"},
		{"chapter", wordDlgTestCite("Smith", "2020", "2", "chapter"), "Smith, 2020, chap. 2"},
		{"volume", wordDlgTestCite("Smith", "2020", "4", "volume"), "Smith, 2020, vol. 4"},
		{"unknown label", wordDlgTestCite("Smith", "2020", "4", "figure"), "Smith, 2020, 4"},
		{"year only", wordDlgTestCite("", "2020", "", ""), "2020"},
		{"creators only", wordDlgTestCite("Smith", "", "", ""), "Smith"},
		{"empty", wordDlgTestCite("", "", "", ""), ""},
	}
	for _, c := range cases {
		if got := WordDlgBubbleText(c.item); got != c.want {
			t.Fatalf("%s: bubble = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWordDlgLocatorTitles(t *testing.T) {
	titles := WordDlgLocatorTitles()
	if len(titles) != 4 {
		t.Fatalf("titles = %v", titles)
	}
	if titles[0] != "页" || titles[3] != "卷" {
		t.Fatalf("titles = %v", titles)
	}
	for _, id := range []string{"page", "chapter", "section", "volume"} {
		if got := WordDlgLocatorFromTitle(WordDlgLocatorTitle(id)); got != id {
			t.Fatalf("%s roundtrip = %q", id, got)
		}
	}
	if got := WordDlgLocatorTitle(""); got != "页" {
		t.Fatalf("empty label = %q", got)
	}
	if got := WordDlgLocatorFromTitle("nope"); got != "page" {
		t.Fatalf("unknown title = %q", got)
	}
}

func TestWordDlgAddItem(t *testing.T) {
	items := []wordint.CitationDialogItem{{ItemID: 1, Title: "A"}}
	items, index, added := WordDlgAddItem(items, wordint.CitationDialogItem{ItemID: 2, Title: "B"})
	if !added || index != 1 || len(items) != 2 {
		t.Fatalf("add = %v, %d, %v", items, index, added)
	}
	same := []wordint.CitationDialogItem{{ItemID: 1, Locator: "3"}}
	same, index, added = WordDlgAddItem(same, wordint.CitationDialogItem{ItemID: 1, Locator: "3"})
	if added || index != 0 || len(same) != 1 {
		t.Fatalf("duplicate = %v, %d, %v", same, index, added)
	}
	other := []wordint.CitationDialogItem{{ItemID: 1, Locator: "3"}}
	other, index, added = WordDlgAddItem(other, wordint.CitationDialogItem{ItemID: 1, Locator: "4"})
	if !added || index != 1 || len(other) != 2 {
		t.Fatalf("other locator = %v, %d, %v", other, index, added)
	}
}

func TestWordDlgMergeCiteRows(t *testing.T) {
	base := []wordCiteRow{wordDlgTestRow(1, "A"), wordDlgTestRow(2, "B")}
	add := []wordCiteRow{wordDlgTestRow(2, "B2"), wordDlgTestRow(3, "C")}
	got := WordDlgMergeCiteRows(base, add, 0)
	if len(got) != 3 {
		t.Fatalf("merged = %v", got)
	}
	if got[1].title != "B" || got[2].id != 3 {
		t.Fatalf("merged = %v", got)
	}
	if got := WordDlgMergeCiteRows(base, add, 2); len(got) != 2 || got[0].id != 1 || got[1].id != 2 {
		t.Fatalf("capped = %v", got)
	}
	if got := WordDlgMergeCiteRows(nil, nil, 5); len(got) != 0 {
		t.Fatalf("empty = %v", got)
	}
}

func TestWordDlgNoteType(t *testing.T) {
	if got := WordDlgNoteType("note", 0); got != wordint.NoteFootnote {
		t.Fatalf("note default = %d", got)
	}
	if got := WordDlgNoteType("note", wordint.NoteEndnote); got != wordint.NoteEndnote {
		t.Fatalf("endnote = %d", got)
	}
	if got := WordDlgNoteType("note", wordint.NoteFootnote); got != wordint.NoteFootnote {
		t.Fatalf("footnote = %d", got)
	}
	if got := WordDlgNoteType("in-text", wordint.NoteEndnote); got != wordint.NoteNone {
		t.Fatalf("in-text = %d", got)
	}
	if got := WordDlgNoteType("", 0); got != wordint.NoteNone {
		t.Fatalf("no style = %d", got)
	}
}

func TestWordDlgStripRTF(t *testing.T) {
	cases := []struct{ in, want string }{
		{`{\rtf1\ansi [1] Liu Z, et al. {\i Swin} Transformer\par 2021}`, "[1] Liu Z, et al. Swin Transformer\n2021"},
		{`a \{b\} c`, "a {b} c"},
		{`\u8217?quoted`, "’quoted"},
		{`{\b Bold} plain`, "Bold plain"},
		{`{\rtf1\ansi{\fonttbl{\f0 Helvetica;}}{\colortbl;\red0;}[1] Foo}`, "[1] Foo"},
		{`{\*\generator Zotero}[1] Foo`, "[1] Foo"},
		{`{\*\bkmkstart GT_REF_123456789abc}{\field{\*\fldinst HYPERLINK \\l "GT_CITE_123456789abc" \\o "Back"}{\fldrslt [1]}}\tab Smith. Title. {\field{\*\fldinst HYPERLINK "https://doi.org/10.1000/1"}{\fldrslt https://doi.org/10.1000/1}}{\*\bkmkend GT_REF_123456789abc}`, "[1]Smith. Title. https://doi.org/10.1000/1"},
		{`\'e9tude`, "étude"},
		{"", ""},
		{`plain text`, "plain text"},
		{`trailing\`, "trailing"},
	}
	for _, c := range cases {
		if got := WordDlgStripRTF(c.in); got != c.want {
			t.Fatalf("strip %q = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWordDlgCiteYearSubtitle(t *testing.T) {
	if got := WordDlgCiteYear("2021-05-00 May 2021"); got != "2021" {
		t.Fatalf("year = %q", got)
	}
	if got := WordDlgCiteYear("May 2021"); got != "" {
		t.Fatalf("year = %q", got)
	}
	if got := WordDlgCiteYear("0000-00-00"); got != "" {
		t.Fatalf("zero year = %q", got)
	}
	if got := WordDlgCiteSubtitle(wordDlgTestRow(1, "A")); got != "Liu · 2021 · ICCV" {
		t.Fatalf("subtitle = %q", got)
	}
	if got := WordDlgCiteSubtitle(wordCiteRow{id: 1, title: "A"}); got != "" {
		t.Fatalf("empty subtitle = %q", got)
	}
}
