package app

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func newCollHighlightFixture(t *testing.T) (*App, *ui.Tester, map[string]int64, map[string]int64) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 10)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "COLLPOES", map[string]any{"name": "Poesía", "parentCollection": false})
	put(sync.TypeCollection, "COLLNOVL", map[string]any{"name": "Novela", "parentCollection": false})
	put(sync.TypeCollection, "COLLENSA", map[string]any{"name": "Ensayo", "parentCollection": false})
	put(sync.TypeItem, "ITEMMULT", map[string]any{
		"itemType":     "book",
		"title":        "Antología múltiple",
		"date":         "1972",
		"creators":     []any{map[string]any{"creatorType": "author", "lastName": "Alonso", "firstName": "A"}},
		"collections":  []any{"COLLPOES", "COLLNOVL"},
		"dateAdded":    "2024-01-01 00:00:00",
		"dateModified": "2024-01-01 00:00:00",
	})
	put(sync.TypeItem, "ITEMSING", map[string]any{
		"itemType":     "book",
		"title":        "Breve ensayo",
		"date":         "1980",
		"creators":     []any{map[string]any{"creatorType": "author", "lastName": "Borges", "firstName": "J"}},
		"collections":  []any{"COLLENSA"},
		"dateAdded":    "2024-01-01 00:00:00",
		"dateModified": "2024-01-01 00:00:00",
	})
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.load()
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	colls := map[string]int64{}
	r, err := st.Query(`SELECT id, key FROM collections`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		colls[r.Str("key")] = r.Int("id")
	}
	items := map[string]int64{}
	r, err = st.Query(`SELECT id, key FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		items[r.Str("key")] = r.Int("id")
	}
	return a, tt, colls, items
}

func countChangedPixelsInRect(a, b *image.RGBA, r ui.Rect, w, h float32) int {
	sx := float32(a.Bounds().Dx()) / w
	sy := float32(a.Bounds().Dy()) / h
	x0 := max(0, int((r.X-8)*sx))
	y0 := max(0, int((r.Y-4)*sy))
	x1 := min(a.Bounds().Dx(), int((r.X+r.W+8)*sx))
	y1 := min(a.Bounds().Dy(), int((r.Y+r.H+4)*sy))
	diff := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				diff++
			}
		}
	}
	return diff
}

func TestAltHighlightsAllBelongingCollectionsAndClearsOnRelease(t *testing.T) {
	_, tt, _, _ := newCollHighlightFixture(t)
	if err := tt.Click("Antología múltiple"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	rectPoes, ok := tt.Find("Poesía")
	if !ok {
		t.Fatalf("missing Poesía in sidebar: %v", tt.Texts())
	}
	rectNovl, ok := tt.Find("Novela")
	if !ok {
		t.Fatalf("missing Novela in sidebar: %v", tt.Texts())
	}
	rectEnsa, ok := tt.Find("Ensayo")
	if !ok {
		t.Fatalf("missing Ensayo in sidebar: %v", tt.Texts())
	}

	baseImg := tt.Image()

	tt.HoldModifiers(ui.Alt)
	altImg := tt.Image()
	if diff := countChangedPixelsInRect(baseImg, altImg, rectPoes, 1240, 780); diff == 0 {
		t.Fatalf("expected Poesía row to visually highlight while Alt is held")
	}
	if diff := countChangedPixelsInRect(baseImg, altImg, rectNovl, 1240, 780); diff == 0 {
		t.Fatalf("expected Novela row to visually highlight while Alt is held")
	}
	if diff := countChangedPixelsInRect(baseImg, altImg, rectEnsa, 1240, 780); diff != 0 {
		t.Fatalf("expected unrelated Ensayo row not to change while Alt is held, diff=%d", diff)
	}

	if err := tt.Click("Breve ensayo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	switchedImg := tt.Image()
	if diff := countChangedPixelsInRect(baseImg, switchedImg, rectPoes, 1240, 780); diff != 0 {
		t.Fatalf("expected Poesía row to unhighlight when switching to Breve ensayo, diff=%d", diff)
	}
	if diff := countChangedPixelsInRect(baseImg, switchedImg, rectEnsa, 1240, 780); diff == 0 {
		t.Fatalf("expected Ensayo row to highlight after switching to Breve ensayo while Alt is held")
	}

	tt.HoldModifiers(0)
	releasedImg := tt.Image()
	if diff := countChangedPixelsInRect(baseImg, releasedImg, rectEnsa, 1240, 780); diff != 0 {
		t.Fatalf("expected Ensayo row to restore after Alt release, diff=%d", diff)
	}

	tt.HoldModifiers(ui.Alt)
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectEnsa, 1240, 780); diff == 0 {
		t.Fatalf("expected Ensayo row to highlight when Alt held again")
	}
	tt.SetFocused(false)
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectEnsa, 1240, 780); diff != 0 {
		t.Fatalf("expected highlight to clear when window loses focus, diff=%d", diff)
	}
}

func TestSetCollectionHighlightMethodAndCodeAltEvents(t *testing.T) {
	a, tt, colls, _ := newCollHighlightFixture(t)
	if err := tt.Click("Antología múltiple"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	rectPoes, ok := tt.Find("Poesía")
	if !ok {
		t.Fatalf("missing Poesía")
	}
	rectNovl, ok := tt.Find("Novela")
	if !ok {
		t.Fatalf("missing Novela")
	}
	rectEnsa, ok := tt.Find("Ensayo")
	if !ok {
		t.Fatalf("missing Ensayo")
	}
	baseImg := tt.Image()

	a.setCollectionHighlight(true)
	tt.Frame()
	keys := a.collHighlightKeys()
	wantPoes := fmt.Sprintf("coll:%d", colls["COLLPOES"])
	wantNovl := fmt.Sprintf("coll:%d", colls["COLLNOVL"])
	wantEnsa := fmt.Sprintf("coll:%d", colls["COLLENSA"])
	if len(keys) != 2 || !keys[wantPoes] || !keys[wantNovl] || keys[wantEnsa] {
		t.Fatalf("unexpected highlight keys: %v", keys)
	}
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectPoes, 1240, 780); diff == 0 {
		t.Fatalf("expected Poesía highlight via setCollectionHighlight(true)")
	}
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectNovl, 1240, 780); diff == 0 {
		t.Fatalf("expected Novela highlight via setCollectionHighlight(true)")
	}

	a.setCollectionHighlight(false)
	tt.Frame()
	if keys := a.collHighlightKeys(); len(keys) != 0 {
		t.Fatalf("expected empty highlight keys after setCollectionHighlight(false), got %v", keys)
	}
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectPoes, 1240, 780); diff != 0 {
		t.Fatalf("expected Poesía restored after setCollectionHighlight(false), diff=%d", diff)
	}

	tt.CodeDown(ui.Alt, ui.CodeAltLeft)
	tt.Frame()
	if keys := a.collHighlightKeys(); !keys[wantPoes] || !keys[wantNovl] {
		t.Fatalf("expected highlight keys on CodeDown(Alt), got %v", keys)
	}
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectPoes, 1240, 780); diff == 0 {
		t.Fatalf("expected Poesía highlight on CodeDown(Alt)")
	}
	tt.CodeUp(0, ui.CodeAltLeft)
	tt.Frame()
	if keys := a.collHighlightKeys(); len(keys) != 0 {
		t.Fatalf("expected empty highlight keys after CodeUp(Alt), got %v", keys)
	}
	if diff := countChangedPixelsInRect(baseImg, tt.Image(), rectEnsa, 1240, 780); diff != 0 {
		t.Fatalf("expected Ensayo unchanged after CodeUp(Alt), diff=%d", diff)
	}
}
