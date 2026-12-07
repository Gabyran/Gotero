package app

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	gsync "gotero/internal/sync"
)

func scopeSuggestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	items := []struct {
		lib  gsync.Library
		key  string
		data map[string]any
	}{
		{editLib, "SCOPE0001", map[string]any{
			"itemType": "book", "title": "Órbita Azul", "publisher": "Éditions Azur",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Ondarre", "firstName": "Alfa"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		}},
		{editLib, "SCOPE0002", map[string]any{
			"itemType": "book", "title": "Órbita Verde", "publisher": "Éditions Boréal",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Ondarre", "firstName": "Beta"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		}},
		{gsync.Library{Type: gsync.GroupLibrary, ID: 2}, "SCOPE0003", map[string]any{
			"itemType": "book", "title": "Órbita Gris", "publisher": "Éditions Clandestines",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Ondarre", "firstName": "Gamma"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		}},
	}
	for _, it := range items {
		if err := st.PutObject(ctx, it.lib, gsync.TypeItem, &gsync.Object{Key: it.key, Version: 3, Synced: true, Data: it.data}); err != nil {
			t.Fatal(err)
		}
	}
	host, err := plugin.NewHost(filepath.Join(dir, "plugins.toml"), filepath.Join(dir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	t.Cleanup(func() { a.st.Close() })
	wp2bInitApp(a)
	return a
}

func TestEditSuggestLibraryScope(t *testing.T) {
	a := scopeSuggestApp(t)
	pickItem(t, a, "Órbita Azul")
	tt := newEditTester(t, a)

	click(t, tt, "编辑出版社")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("ed")
	tt.Frame()
	if got := suggTexts(a); !slices.Equal(got, []string{"Éditions Azur", "Éditions Boréal"}) {
		t.Fatalf("candidates = %v", got)
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("é")
	tt.Frame()
	if got := suggTexts(a); !slices.Equal(got, []string{"Éditions Azur", "Éditions Boréal"}) {
		t.Fatalf("accent candidates = %v", got)
	}

	click(t, tt, "编辑第 1 个创建者名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Bet")
	tt.Frame()
	if got := suggTexts(a); !slices.Equal(got, []string{"Beta"}) {
		t.Fatalf("first name candidates = %v", got)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Al")
	tt.Frame()
	if got := suggTexts(a); len(got) != 0 {
		t.Fatalf("own first name suggested = %v", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	click(t, tt, "编辑第 1 个创建者姓")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Ond")
	tt.Frame()
	if got := suggTexts(a); !slices.Equal(got, []string{"Ondarre, Beta"}) {
		t.Fatalf("creator candidates = %v", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.ed.key != "c:0:last" {
		t.Fatalf("escape closed the edit: %q", a.ed.key)
	}
	if !a.ed.suggClosed {
		t.Fatalf("escape left the popup open: %v", suggTexts(a))
	}
}
