//go:build mygo_v0_pending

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

func suggestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	items := map[string]map[string]any{
		"BOOKS001": {
			"itemType": "book", "title": "Alfa", "publisher": "Cauce Editora", "place": "Costa Norte",
			"language": "es", "series": "Serie Uno",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Ondarre", "firstName": "Alfa"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
		"BOOKS002": {
			"itemType": "book", "title": "Beta", "publisher": "Cauce Menor", "place": "Costa Sur",
			"language":  "fr",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Ortiz", "firstName": "Beta"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
		"BOOKS003": {
			"itemType": "book", "title": "Delta", "language": "语言学",
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
		"ARTS0001": {
			"itemType": "journalArticle", "title": "Gamma", "publicationTitle": "Revista Austral",
			"language":  "语文",
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
	}
	for key, data := range items {
		if err := st.PutObject(ctx, editLib, gsync.TypeItem, &gsync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	host, err := plugin.NewHost(filepath.Join(dir, "plugins.toml"), filepath.Join(dir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	t.Cleanup(func() { a.st.Close() })
	a.load()
	return a
}

func suggTexts(a *App) []string {
	out := make([]string, 0, len(a.ed.suggList))
	for _, s := range a.ed.suggList {
		out = append(out, s.text)
	}
	return out
}

func TestEditSuggestFieldCandidates(t *testing.T) {
	a := suggestApp(t)
	pickItem(t, a, "Alfa")
	tt := editTester(a)

	click(t, tt, "编辑出版社")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Cau")
	settle(tt, 3)
	if got := suggTexts(a); !slices.Equal(got, []string{"Cauce Editora", "Cauce Menor"}) {
		t.Fatalf("candidates = %v", got)
	}
	if !tt.HasText("Cauce Menor") {
		t.Fatalf("popup not drawn: %v", tt.Texts())
	}
	if a.ed.suggIdx != -1 {
		t.Fatalf("highlighted by default: %d", a.ed.suggIdx)
	}

	tt.Key(0, ui.KeyDown)
	settle(tt, 3)
	if a.ed.suggIdx != 0 {
		t.Fatalf("down left highlight at %d", a.ed.suggIdx)
	}

	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	click(t, tt, "编辑地点")
	settle(tt, 3)
	if got := suggTexts(a); len(got) != 0 {
		t.Fatalf("old candidates kept: %v", got)
	}
}

func TestEditSuggestPublisherPickWritesField(t *testing.T) {
	a := suggestApp(t)
	pickItem(t, a, "Alfa")
	tt := editTester(a)

	click(t, tt, "编辑出版社")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Cauce M")
	settle(tt, 3)
	if got := suggTexts(a); !slices.Equal(got, []string{"Cauce Menor"}) {
		t.Fatalf("candidates = %v", got)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if a.ed.key != "" {
		t.Fatalf("still editing %q", a.ed.key)
	}
	if v := fieldText(a.detail, "publisher"); v != "Cauce Menor" {
		t.Fatalf("publisher = %q", v)
	}
	data, synced := itemData(t, a, "BOOKS001")
	if synced {
		t.Fatal("picked value not marked unsynced")
	}
	if data["publisher"] != "Cauce Menor" {
		t.Fatalf("stored publisher = %v", data["publisher"])
	}
}

func TestEditSuggestCreatorPickFillsBothNames(t *testing.T) {
	a := suggestApp(t)
	pickItem(t, a, "Alfa")
	tt := editTester(a)

	click(t, tt, "编辑第 1 个创建者姓")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Ort")
	settle(tt, 3)
	if got := suggTexts(a); !slices.Equal(got, []string{"Ortiz, Beta"}) {
		t.Fatalf("candidates = %v", got)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if c := a.detail.Creators[0]; c.Last != "Ortiz" || c.First != "Beta" {
		t.Fatalf("creator = %+v", c)
	}

	click(t, tt, "编辑第 1 个创建者名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Bet")
	settle(tt, 3)
	if got := suggTexts(a); len(got) != 0 {
		t.Fatalf("first name candidates = %v", got)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	if a.ed.key != "" {
		t.Fatalf("escape left the edit open: %q", a.ed.key)
	}
}

func TestEditSuggestKeepsTypedTextWithoutPick(t *testing.T) {
	a := suggestApp(t)
	pickItem(t, a, "Alfa")
	tt := editTester(a)

	click(t, tt, "编辑出版社")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Cauce")
	settle(tt, 3)
	if a.ed.suggIdx != -1 {
		t.Fatalf("highlighted by default: %d", a.ed.suggIdx)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if v := fieldText(a.detail, "publisher"); v != "Cauce" {
		t.Fatalf("typed text lost: publisher = %q", v)
	}
}

func TestEditSuggestIgnoresKeysWhileComposing(t *testing.T) {
	a := suggestApp(t)
	pickItem(t, a, "Gamma")
	tt := editTester(a)

	click(t, tt, "编辑语言")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("语")
	settle(tt, 3)
	tt.Compose("yu", 2)
	settle(tt, 2)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if a.ed.key != "f:language" {
		t.Fatalf("enter while composing committed the edit: %q", a.ed.key)
	}
	if v := fieldText(a.detail, "language"); v != "语文" {
		t.Fatalf("enter while composing saved %q", v)
	}
	tt.Compose("", 0)
	settle(tt, 2)
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
}
