//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func detailPaneTestApp(t *testing.T) *App {
	t.Helper()
	prev := i18n.Requested()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() {
		i18n.SetLocale(prev)
	})

	a, _ := freshApp(t)
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{
		Key:     "DPITEM01",
		Version: 5,
		Synced:  true,
		Data: map[string]any{
			"itemType":         "journalArticle",
			"title":            "Attention Is All You Need",
			"publicationTitle": "Nature Machine Intelligence",
			"date":             "2023",
			"DOI":              "10.1038/s42256-023-00101-x",
			"abstractNote":     "The dominant sequence transduction models rely on recurrent or convolutional architectures.",
			"creators": []any{
				map[string]any{"creatorType": "author", "lastName": "Vaswani", "firstName": "Ashish"},
				map[string]any{"creatorType": "author", "lastName": "Shazeer", "firstName": "Noam"},
			},
			"tags": []any{
				map[string]any{"tag": "#模型/Transformer"},
				map[string]any{"tag": "方法/基线"},
			},
			"dateAdded":    "2026-11-10 09:30:00",
			"dateModified": "2026-12-01 16:45:00",
		},
	}); err != nil {
		t.Fatal(err)
	}
	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	a.load()
	a.sideW = 195
	prevSplit := splitPct
	splitPct = 72
	t.Cleanup(func() {
		splitPct = prevSplit
	})
	return a
}

func TestDetailPaneMarginaliaLayoutAndEdit(t *testing.T) {
	a := detailPaneTestApp(t)
	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 4)

	if err := tt.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)

	allText := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"信息",
		"预览",
		"期刊文章 · 2023",
		"Attention Is All You Need",
		"Nature Machine Intelligence",
		"10.1038/s42256-023-00101-x",
	} {
		if !strings.Contains(allText, want) {
			t.Fatalf("detail pane missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Date y/m/d hint is hidden at rest, and appears on focus/hover.
	if _, ok := tt.Find("y"); ok {
		t.Fatalf("date y hint should be hidden at rest; texts=%v", tt.Texts())
	}
	if err := tt.Click("编辑日期"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, part := range []string{"y", "m", "d"} {
		if _, ok := tt.Find(part); !ok {
			t.Fatalf("date hint %q missing while editing date; texts=%v", part, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)

	// Clicking a section on the right vertical rail scrolls the detail pane to it.
	if err := tt.Click("跳到标签"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	scrolledY := a.pane.scroll.Y
	if scrolledY <= 0 {
		t.Fatalf("expected vertical rail click to scroll down, got scroll.Y=%v", scrolledY)
	}
	if err := tt.Click("跳到信息"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if a.pane.scroll.Y >= scrolledY || a.pane.scroll.Y > 8 {
		t.Fatalf("expected jump back to info near top, got scroll.Y=%v (was %v)", a.pane.scroll.Y, scrolledY)
	}

	// Title remains editable via click.
	if err := tt.Click("编辑条目标题"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.Focused("条目标题") || a.ed.key != "head" {
		t.Fatalf("title did not enter edit mode (key=%q)", a.ed.key)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Attention Is All You Need (Revised)")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := fieldText(a.detail, "title"); got != "Attention Is All You Need (Revised)" {
		t.Fatalf("edited title = %q, want %q", got, "Attention Is All You Need (Revised)")
	}
}

func TestDetailPaneReadOnlyMode(t *testing.T) {
	a := detailPaneTestApp(t)
	tt := ui.NewTester(a.rootView, 1400, 800)
	settle(tt, 4)

	if err := tt.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	a.cur.id = store.CollTrash
	settle(tt, 3)

	if _, ok := tt.Find("编辑条目标题"); ok {
		t.Fatal("read-only detail pane should not expose editable title button")
	}
	allText := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{
		"期刊文章 · 2023",
		"Attention Is All You Need",
		"Nature Machine Intelligence",
		"10.1038/s42256-023-00101-x",
	} {
		if !strings.Contains(allText, want) {
			t.Fatalf("read-only detail pane missing %q; texts=%v", want, tt.Texts())
		}
	}
}
