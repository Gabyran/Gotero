package zschema

import "testing"

func TestSchema(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Version < 40 {
		t.Errorf("schema version %d", s.Version)
	}
	if len(s.ItemTypes) < 30 {
		t.Errorf("item types %d", len(s.ItemTypes))
	}
	fields := s.Fields("journalArticle")
	if len(fields) == 0 || fields[0] != "title" {
		t.Errorf("journalArticle fields start %v", fields[:3])
	}
	if got := s.CSLType("journalArticle"); got != "article-journal" {
		t.Errorf("csl type %q", got)
	}
	if got := s.CSLType("bookSection"); got != "chapter" {
		t.Errorf("csl type %q", got)
	}
	if got := s.CSLField("publicationTitle"); got != "container-title" {
		t.Errorf("csl field %q", got)
	}
	if got := s.CSLField("date"); got != "issued" {
		t.Errorf("csl date %q", got)
	}
	if got := s.PrimaryCreatorType("journalArticle"); got != "author" {
		t.Errorf("primary creator %q", got)
	}
	if got := s.PrimaryCreatorType("film"); got != "director" {
		t.Errorf("film director %q", got)
	}
	if r := s.FieldRank("book", "title"); r != 0 {
		t.Errorf("title rank %d", r)
	}
}
