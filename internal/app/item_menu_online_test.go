package app

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func TestItemMenuViewOnline(t *testing.T) {
	f := newWP2BLibFixture(t)
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := f.a.st.PutObject(context.Background(), wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ONLURL01", map[string]any{"itemType": "book", "title": "Con enlace", "url": "https://example.org/obra"})
	put("ONLDOI01", map[string]any{"itemType": "journalArticle", "title": "Con identificador", "DOI": "doi:10.1000/XYZ"})
	put("ONLATT01", map[string]any{"itemType": "attachment", "parentItem": "ONLURL01", "linkMode": "linked_url",
		"title": "Entrada web", "url": "https://example.org/entrada"})
	put("ONLNONE1", map[string]any{"itemType": "book", "title": "Sin enlace"})
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()
	var opened []string
	f.a.openURL = func(url string) error {
		opened = append(opened, url)
		return nil
	}
	cases := []struct{ title, want string }{
		{"Con enlace", "https://example.org/obra"},
		{"Con identificador", "https://doi.org/10.1000/XYZ"},
		{"Sin enlace", ""},
	}
	for _, c := range cases {
		f.click(c.title)
		f.rightClick(c.title)
		if !f.tt.HasText("在线查看") {
			t.Fatalf("menu missing 在线查看 for %q: %v", c.title, f.tt.Texts())
		}
		if c.want == "" {
			_ = f.tt.Click("在线查看")
			f.tt.Frame()
			if len(opened) != 0 {
				t.Fatalf("%q opened %v", c.title, opened)
			}
			f.tt.CloseMenu()
			continue
		}
		f.click("在线查看")
		f.tt.Frame()
		if len(opened) != 1 || opened[0] != c.want {
			t.Fatalf("%q opened %v, want %q", c.title, opened, c.want)
		}
		opened = nil
	}
	wp2bExpandParent(f.a, wp2bItemID(t, f.a.st, "ONLURL01"))
	f.tt.Frame()
	f.rightClick("Entrada web")
	if !f.tt.HasText("在线查看") {
		t.Fatalf("attachment menu missing 在线查看: %v", f.tt.Texts())
	}
	f.click("在线查看")
	f.tt.Frame()
	if len(opened) != 1 || opened[0] != "https://example.org/entrada" {
		t.Fatalf("attachment opened %v", opened)
	}
}
