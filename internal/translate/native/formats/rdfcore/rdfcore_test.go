package rdfcore

import (
	"strings"
	"testing"
)

func buildStore() *Store {
	store := NewStore()
	store.AddNamespace("dc", "http://purl.org/dc/elements/1.1/")
	store.AddNamespace("bib", "http://purl.org/net/biblio#")
	store.AddNamespace("foaf", "http://xmlns.com/foaf/0.1/")
	item := NewSym("#item_1")
	store.Add(item, NewSym(RDFNS+"type"), NewSym("http://purl.org/net/biblio#Article"))
	store.AddLiteral(item, "http://purl.org/dc/elements/1.1/title", `A & B <c> "d"`)
	seq := NewSym("#seq_1")
	store.NewContainerSeq(seq)
	store.Add(item, NewSym("http://purl.org/net/biblio#authors"), seq)
	person := store.NewBlank()
	store.Add(person, NewSym(RDFNS+"type"), NewSym("http://xmlns.com/foaf/0.1/Person"))
	store.AddLiteral(person, "http://xmlns.com/foaf/0.1/surname", "Smith")
	store.AddContainerElement(seq, person)
	return store
}

func TestSerialize(t *testing.T) {
	out := buildStore().SerializeXML()
	want := `<rdf:RDF
 xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
 xmlns:dc="http://purl.org/dc/elements/1.1/"
 xmlns:bib="http://purl.org/net/biblio#"
 xmlns:foaf="http://xmlns.com/foaf/0.1/">
    <bib:Article rdf:about="#item_1">
        <dc:title>A &amp; B &lt;c&gt; &quot;d&quot;</dc:title>
        <bib:authors rdf:resource="#seq_1"/>
    </bib:Article>
    <rdf:Seq rdf:about="#seq_1">
        <rdf:li>
           <foaf:Person><foaf:surname>Smith</foaf:surname></foaf:Person>
        </rdf:li>
    </rdf:Seq>
</rdf:RDF>
`
	if out != want {
		t.Fatalf("serialized output differs\n got:\n%s\nwant:\n%s", out, want)
	}
}

func TestParse(t *testing.T) {
	doc := `<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"
         xmlns:dc="http://purl.org/dc/elements/1.1/">
  <rdf:Description rdf:about="#item_1">
    <dc:title>Title</dc:title>
    <dc:subject rdf:resource="#tag_1"/>
    <dc:subject>plain tag</dc:subject>
    <dc:subject>
      <rdf:Description>
        <rdf:type rdf:resource="http://www.zotero.org/namespaces/export#AutomaticTag"/>
        <rdf:value>auto</rdf:value>
      </rdf:Description>
    </dc:subject>
  </rdf:Description>
</rdf:RDF>`
	store := NewStore()
	if err := store.ParseXML([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	item := NewSym("#item_1")
	if got := store.Targets(item, "http://purl.org/dc/elements/1.1/title"); len(got) != 1 || got[0].Text() != "Title" {
		t.Fatalf("title: %v", got)
	}
	subjects := store.Targets(item, "http://purl.org/dc/elements/1.1/subject")
	if len(subjects) != 3 {
		t.Fatalf("subjects: %v", subjects)
	}
	if subjects[0].Kind() != KindSymbol || subjects[1].Text() != "plain tag" || subjects[2].Kind() != KindBlank {
		t.Fatalf("subject order: %v", subjects)
	}
	if got := ResourceURI(store, subjects[2]); got != "auto" {
		t.Fatalf("automatic tag value: %q", got)
	}
}

func TestRoundtrip(t *testing.T) {
	original := buildStore()
	out := original.SerializeXML()
	parsed := NewStore()
	if err := parsed.ParseXML([]byte(out)); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Statements()) != len(original.Statements()) {
		t.Fatalf("statement count: got %d want %d", len(parsed.Statements()), len(original.Statements()))
	}
	if !strings.Contains(parsed.SerializeXML(), "Smith") {
		t.Fatalf("roundtrip lost data:\n%s", parsed.SerializeXML())
	}
}
