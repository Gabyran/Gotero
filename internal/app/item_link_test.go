package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
)

func putLinkItems(t *testing.T, f *wp2bLibFixture) {
	t.Helper()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := f.a.st.PutObject(context.Background(), wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("LNKURL01", map[string]any{"itemType": "book", "title": "Con enlace", "url": "https://example.org/obra"})
	put("LNKDOI01", map[string]any{"itemType": "journalArticle", "title": "Con identificador", "DOI": "doi:10.1000/XYZ"})
	put("LNKDOI02", map[string]any{"itemType": "journalArticle", "title": "Con enlace de identificador", "DOI": "https://doi.org/10.1000/ABC"})
	put("LNKOTHR1", map[string]any{"itemType": "book", "title": "Con enlace no web", "url": "ftp://example.org/obra"})
	put("LNKNO001", map[string]any{"itemType": "book", "title": "Sin enlace"})
	f.a.wp2bRefreshLibrary(0)
}

func openLinkInInfo(t *testing.T, f *wp2bLibFixture, button string) []string {
	t.Helper()
	var opened []string
	f.a.openURL = func(u string) error {
		opened = append(opened, u)
		return nil
	}
	if r, ok := f.tt.Find(button); ok && r.Y+r.H > 740 {
		f.tt.Scroll(ui.Point{X: r.X, Y: 400}, 0, r.Y-400)
		f.tt.Frame()
	}
	f.click(button)
	f.tt.Frame()
	f.a.openURL = nil
	return opened
}

func TestInfoFieldLinkButtons(t *testing.T) {
	f := newWP2BLibFixture(t)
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
