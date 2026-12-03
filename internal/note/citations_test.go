package note

import (
	"encoding/json"
	"testing"
)

func citationURIs(t *testing.T, n *Note) []string {
	t.Helper()
	raw, ok := unescapeURIComp(n.Attr(citationItemsKey))
	if !ok {
		t.Fatalf("undecodable data-citation-items")
	}
	var list []struct {
		URIs []string `json:"uris"`
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		t.Fatalf("citations %q: %v", raw, err)
	}
	var out []string
	for _, it := range list {
		out = append(out, it.URIs...)
	}
	return out
}

func TestAddCitationItem(t *testing.T) {
	const (
		first  = `{"uris":["http://zotero.org/users/1/items/AAAA"],"itemData":{"id":"http://zotero.org/users/1/items/AAAA","type":"book"}}`
		second = `{"uris":["http://zotero.org/users/1/items/BBBB"],"itemData":{"id":"http://zotero.org/users/1/items/BBBB","type":"book"}}`
	)
	n := Parse(`<div data-schema-version="9"><p>x</p></div>`)
	n.AddCitationItem(first)
	if got := citationURIs(t, n); len(got) != 1 || got[0] != "http://zotero.org/users/1/items/AAAA" {
		t.Fatalf("first item %v", got)
	}
	n.AddCitationItem(second)
	if got := citationURIs(t, n); len(got) != 2 || got[1] != "http://zotero.org/users/1/items/BBBB" {
		t.Fatalf("second item %v", got)
	}
	n.AddCitationItem(first)
	if got := citationURIs(t, n); len(got) != 2 {
		t.Fatalf("duplicate added %v", got)
	}
	n.AddCitationItem("")
	n.AddCitationItem("not json")
	n.AddCitationItem(`{"uris":[]}`)
	if got := citationURIs(t, n); len(got) != 2 {
		t.Fatalf("bad items changed the list %v", got)
	}
	again := Parse(n.HTML(n.Text))
	if again.ReadOnly {
		t.Fatal("note with citations reopened read-only")
	}
	if got := citationURIs(t, again); len(got) != 2 || got[0] != "http://zotero.org/users/1/items/AAAA" {
		t.Fatalf("round trip lost items %v", got)
	}
}
