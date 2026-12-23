package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func menuItemHasCheckmark(tt *ui.Tester, label string) bool {
	var target *ui.AccessInfo
	all := tt.AccessAll()
	for i := range all {
		n := &all[i]
		if (n.Role == ui.RoleMenuItem || n.Role == ui.RoleMenuItemCheckBox) && n.Name == label {
			target = n
		}
	}
	if target == nil {
		return false
	}
	return target.Checked || strings.Contains(target.Description, "✓")
}

func TestCollectionsColumnDisplaysAndSortsItemCollections(t *testing.T) {
	a, tt, _, _ := newCollHighlightFixture(t)
	ctx := context.Background()
	if err := a.st.PutObject(ctx, testLib, sync.TypeItem, &sync.Object{
		Key: "ITEMUNFL", Version: 1, Synced: true,
		Data: map[string]any{
			"itemType":     "book",
			"title":        "Sin clasificar",
			"date":         "1990",
			"dateAdded":    "2024-01-01 00:00:00",
			"dateModified": "2024-01-01 00:00:00",
		},
	}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	tt.Frame()

	if _, ok := columnByID("collections"); !ok {
		t.Fatalf("libColumnDefs missing collections column")
	}
	a.toggleColumn("collections")
	tt.Frame()

	if !tt.HasText("分类") {
		t.Fatalf("table missing 分类 column header: %v", tt.Texts())
	}
	if !tt.HasText("Novela, Poesía") {
		t.Fatalf("collections column missing 'Novela, Poesía': %v", tt.Texts())
	}
	if !tt.HasText("Ensayo") {
		t.Fatalf("collections column missing 'Ensayo': %v", tt.Texts())
	}

	a.lv().order.Set(ui.SortOrder{Column: "collections", Descending: false})
	tt.Frame()
	items := a.sig().items.Peek()
	if len(items) < 3 {
		t.Fatalf("items = %d, want >= 3", len(items))
	}
	if items[0].Title != "Breve ensayo" || items[1].Title != "Antología múltiple" {
		t.Fatalf("ascending sort by collections got [%s, %s, %s], want [Breve ensayo, Antología múltiple, Sin clasificar]",
			items[0].Title, items[1].Title, items[2].Title)
	}

	a.lv().order.Set(ui.SortOrder{Column: "collections", Descending: true})
	tt.Frame()
	items = a.sig().items.Peek()
	if items[0].Title != "Antología múltiple" || items[1].Title != "Breve ensayo" {
		t.Fatalf("descending sort by collections got [%s, %s, %s], want [Antología múltiple, Breve ensayo, Sin clasificar]",
			items[0].Title, items[1].Title, items[2].Title)
	}
}

func TestAddToCollectionSubmenuMarksCurrentMembersWithCheckmark(t *testing.T) {
	f := newWP2BLibFixture(t)
	if _, err := f.a.st.AddToCollection(f.coll["NOVELA01"], []int64{f.item["ITEMCCCC"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.st.AddToCollection(f.coll["POSGUE01"], []int64{f.item["ITEMAAAA"]}); err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()

	f.click("Cantos de la orilla")
	f.rightClick("Cantos de la orilla")
	openSubmenu(f.tt, "添加到分类")
	f.tt.Frame()
	if !menuItemHasCheckmark(f.tt, "Novela") {
		t.Fatalf("expected checkmark on Novela for Cantos de la orilla, texts=%v", f.tt.Texts())
	}
	if !menuItemHasCheckmark(f.tt, "Poesía") {
		t.Fatalf("expected checkmark on Poesía submenu for Cantos de la orilla, texts=%v", f.tt.Texts())
	}
	openSubmenu(f.tt, "Poesía")
	f.tt.Frame()
	if menuItemHasCheckmark(f.tt, "Posguerra") {
		t.Fatalf("did not expect checkmark on Posguerra for Cantos de la orilla")
	}

	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()

	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	openSubmenu(f.tt, "添加到分类")
	f.tt.Frame()
	if menuItemHasCheckmark(f.tt, "Novela") {
		t.Fatalf("did not expect checkmark on Novela for Arco de la niebla")
	}
	if !menuItemHasCheckmark(f.tt, "Poesía") {
		t.Fatalf("expected subtree checkmark on Poesía for Arco de la niebla (member of Posguerra)")
	}
	openSubmenu(f.tt, "Poesía")
	f.tt.Frame()
	if !menuItemHasCheckmark(f.tt, "Posguerra") {
		t.Fatalf("expected checkmark on Posguerra for Arco de la niebla")
	}
}

func TestAltHighlightsCollapsedAncestorCollectionInSidebar(t *testing.T) {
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
	put(sync.TypeCollection, "COLLPOSG", map[string]any{"name": "Posguerra", "parentCollection": "COLLPOES"})
	put(sync.TypeCollection, "COLLNOVL", map[string]any{"name": "Novela", "parentCollection": false})
	put(sync.TypeItem, "ITEMSUB1", map[string]any{
		"itemType":     "book",
		"title":        "Poema oculto",
		"date":         "1955",
		"collections":  []any{"COLLPOSG"},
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

	if err := tt.Click("Poema oculto"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	rectPoes, ok := tt.Find("Poesía")
	if !ok {
		t.Fatalf("missing Poesía: %v", tt.Texts())
	}
	rectNovl, ok := tt.Find("Novela")
	if !ok {
		t.Fatalf("missing Novela: %v", tt.Texts())
	}
	baseImg := tt.Image()

	tt.HoldModifiers(ui.Alt)
	altImg := tt.Image()
	if diff := countChangedPixelsInRect(baseImg, altImg, rectPoes, 1240, 780); diff == 0 {
		t.Fatalf("expected collapsed parent Poesía to highlight while Alt is held")
	}
	if diff := countChangedPixelsInRect(baseImg, altImg, rectNovl, 1240, 780); diff != 0 {
		t.Fatalf("expected unrelated Novela not to change, diff=%d", diff)
	}

	poesKey := fmt.Sprintf("coll:%d", colls["COLLPOES"])
	posgKey := fmt.Sprintf("coll:%d", colls["COLLPOSG"])
	a.lv().navOpen.Add(poesKey)
	tt.Frame()
	keys := a.collHighlightKeys()
	if !keys[posgKey] || keys[poesKey] {
		t.Fatalf("after expanding Poesía, highlight keys = %v, want only %s", keys, posgKey)
	}

	tt.HoldModifiers(0)
	if keys := a.collHighlightKeys(); len(keys) != 0 {
		t.Fatalf("expected highlight keys cleared after Alt release, got %v", keys)
	}
}
