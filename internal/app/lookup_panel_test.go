//go:build mygo_v0_pending

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/translate"
)

func lookupFixture(t *testing.T) (*libFixture, *fakeTranslator) {
	t.Helper()
	f := newLibFixture(t)
	fake := &fakeTranslator{found: map[string][]translate.Item{}}
	f.a.imp.translator = func(context.Context) (translate.Translator, func(), error) {
		return fake, func() {}, nil
	}
	return f, fake
}

func (f *libFixture) openLookup() {
	f.t.Helper()
	f.click("通过标识符添加条目")
	f.tt.Frame()
	if !f.a.look.open {
		f.t.Fatalf("lookup panel not open; texts %v", f.tt.Texts())
	}
	f.click("标识符")
	f.tt.Frame()
}

func (f *libFixture) itemTitles() []string {
	return f.query(`SELECT title AS v FROM items WHERE type NOT IN ('note', 'attachment') ORDER BY title`)
}

func TestLookupAddsOne(t *testing.T) {
	f, fake := lookupFixture(t)
	fake.found["10.5555/uno"] = []translate.Item{{"itemType": "book", "title": "Obra de consulta", "date": "1999"}}
	f.tt.Frame()
	f.openLookup()
	f.tt.Type("10.5555/uno")
	f.keys(ui.KeyEnter)
	f.a.settle()
	f.tt.Frame()
	if f.a.look.open || f.a.look.text != "" || f.a.look.busy {
		t.Fatalf("panel after success: %+v", f.a.look)
	}
	if titles := f.itemTitles(); !slices.Contains(titles, "Obra de consulta") {
		t.Fatalf("item not added: %v", titles)
	}
	if len(fake.lookups) != 1 || fake.lookups[0] != "10.5555/uno" {
		t.Fatalf("lookups %v", fake.lookups)
	}
}

func TestLookupAddsToSelectedCollection(t *testing.T) {
	f, fake := lookupFixture(t)
	fake.found["10.5555/coleccion"] = []translate.Item{{"itemType": "book", "title": "Consulta en colección"}}
	f.click("Poesía")
	f.tt.Frame()
	if f.a.cur.kind != "coll" || f.a.cur.name != "Poesía" {
		t.Fatalf("cur %+v", f.a.cur)
	}
	f.openLookup()
	f.tt.Type("10.5555/coleccion")
	f.keys(ui.KeyEnter)
	f.a.settle()
	f.tt.Frame()
	r, err := f.a.st.Query(`SELECT i.key AS v FROM items i WHERE i.title=?`, "Consulta en colección")
	if err != nil || !r.Next() {
		t.Fatalf("item not added: %v", err)
	}
	key := r.Str("v")
	if key == "" {
		t.Fatal("item has no key")
	}
	if !slices.Contains(f.collItems("POESIA01"), key) {
		t.Fatalf("item not in collection: %v", f.collItems("POESIA01"))
	}
	if slices.Contains(f.collItems("NOVELA01"), key) {
		t.Fatalf("item in another collection: %v", f.collItems("NOVELA01"))
	}
}
