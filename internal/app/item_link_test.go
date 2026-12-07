//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func putLinkItems(t *testing.T, f *libFixture) {
	t.Helper()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("LNKURL01", map[string]any{"itemType": "book", "title": "Con enlace", "url": "https://example.org/obra"})
	put("LNKDOI01", map[string]any{"itemType": "journalArticle", "title": "Con identificador", "DOI": "doi:10.1000/XYZ"})
	put("LNKDOI02", map[string]any{"itemType": "journalArticle", "title": "Con enlace de identificador", "DOI": "https://doi.org/10.1000/ABC"})
	put("LNKOTHR1", map[string]any{"itemType": "book", "title": "Con enlace no web", "url": "ftp://example.org/obra"})
	put("LNKNO001", map[string]any{"itemType": "book", "title": "Sin enlace"})
	f.a.refreshLibrary(0)
}

func openLinkInInfo(t *testing.T, f *libFixture, button string) []string {
	t.Helper()
	var opened []string
	f.a.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	f.click(button)
	f.tt.Frame()
	f.a.openURL = nil
	return opened
}

func TestInfoFieldLinkButtons(t *testing.T) {
	f := newLibFixture(t)
	putLinkItems(t, f)
	f.tt.Frame()
	cases := []struct {
		title, button, want string
	}{
		{"Con enlace", "在线查看 网址", "https://example.org/obra"},
		{"Con identificador", "在线查看 DOI", "https://doi.org/10.1000/XYZ"},
		{"Con enlace de identificador", "在线查看 DOI", "https://doi.org/10.1000/ABC"},
	}
	for _, c := range cases {
		f.click(c.title)
		f.tt.Frame()
		if _, ok := f.tt.Find(c.button); !ok {
			t.Fatalf("%q: no %q button: %v", c.title, c.button, f.tt.Texts())
		}
		opened := openLinkInInfo(t, f, c.button)
		if len(opened) != 1 || opened[0] != c.want {
			t.Fatalf("%q opened %v, want %q", c.title, opened, c.want)
		}
	}
}
