//go:build mygo_v0_pending

package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/model"
)

const testOpenURLBase = "https://resolver.example.org/openurl"

func openURLTestJournal() *store.Detail {
	return &store.Detail{
		Row: store.Row{ID: 1, Type: "journalArticle", Title: "Un estudio de prueba", Date: "2019-05-01"},
		Fields: []model.Field{
			{Name: "publicationTitle", Value: "Revista de pruebas"},
			{Name: "volume", Value: "12"},
			{Name: "issue", Value: "3"},
			{Name: "pages", Value: "45-67"},
			{Name: "DOI", Value: "10.1000/xyz"},
			{Name: "ISSN", Value: "1234-5678"},
			{Name: "language", Value: "es"},
		},
		Creators: []model.Creator{
			{First: "Ana", Last: "Ruiz", Role: "author"},
			{First: "Luis", Last: "Soto", Role: "author"},
		},
	}
}

func TestOpenURLContextObject(t *testing.T) {
	want := "url_ver=Z39.88-2004" +
		"&ctx_ver=Z39.88-2004" +
		"&rfr_id=info%3Asid%2Fzotero.org%3A2" +
		"&rft_id=info%3Adoi%2F10.1000%2Fxyz" +
		"&rft_val_fmt=info%3Aofi%2Ffmt%3Akev%3Amtx%3Ajournal" +
		"&rft.genre=article" +
		"&rft.atitle=Un%20estudio%20de%20prueba" +
		"&rft.jtitle=Revista%20de%20pruebas" +
		"&rft.volume=12" +
		"&rft.issue=3" +
		"&rft.aufirst=Ana" +
		"&rft.aulast=Ruiz" +
		"&rft.au=Ana%20Ruiz" +
		"&rft.au=Luis%20Soto" +
		"&rft.date=2019-05-01" +
		"&rft.pages=45-67" +
		"&rft.spage=45" +
		"&rft.epage=67" +
		"&rft.issn=1234-5678" +
		"&rft.language=es"
	if got := openURLContextObject(openURLTestJournal()); got != want {
		t.Fatalf("context object\n got %s\nwant %s", got, want)
	}
}

func mustDetail(t *testing.T, a *App, key string) *store.Detail {
	t.Helper()
	d, err := a.st.Detail(savedItemID(t, a, key))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func putLocateItem(t *testing.T, f *libFixture) {
	t.Helper()
	data := map[string]any{
		"key": "LOCATE01", "itemType": "journalArticle", "title": "Estudio de prueba",
		"publicationTitle": "Revista de pruebas", "volume": "12", "issue": "3",
		"pages": "45-67", "date": "2019-05-01", "DOI": "10.1000/xyz",
		"creators": []any{map[string]any{"creatorType": "author", "lastName": "Ruiz", "firstName": "Ana"}},
	}
	if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: "LOCATE01", Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()
}

func TestLocateMenuItems(t *testing.T) {
	f := newLibFixture(t)
	putLocateItem(t, f)
	if err := f.a.st.SetPref(prefOpenURLResolver, testOpenURLBase); err != nil {
		t.Fatal(err)
	}
	var opened []string
	f.a.openURL = func(u string) error { opened = append(opened, u); return nil }
	f.click("Estudio de prueba")
	f.click("定位")
	f.tt.Frame()
	texts := f.tt.Texts()
	for _, want := range []string{"Google Scholar", "图书馆定位"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("locate menu lacks %q: %v", want, texts)
		}
	}
	if err := f.tt.Click("图书馆定位"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if len(opened) != 1 {
		t.Fatalf("opened %v", opened)
	}
	want := testOpenURLBase + "?" + openURLContextObject(mustDetail(t, f.a, "LOCATE01"))
	if opened[0] != want {
		t.Fatalf("opened\n%s\nwant\n%s", opened[0], want)
	}
	opened = nil
	f.click("定位")
	f.tt.Frame()
	if err := f.tt.Click("Google Scholar"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	if len(opened) != 1 || !strings.Contains(opened[0], "as_epq=Estudio%20de%20prueba") ||
		!strings.HasPrefix(opened[0], "https://scholar.google.com/scholar?") {
		t.Fatalf("opened %v", opened)
	}
}
