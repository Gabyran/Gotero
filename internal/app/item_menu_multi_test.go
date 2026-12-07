//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

func TestItemMenuMultiCopyCitationAndExport(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	var mu sync.Mutex
	var copied []string
	var asked []bool
	a.imp.quote = func(ctx context.Context, items []map[string]any, citation bool) (*cite.Content, error) {
		mu.Lock()
		defer mu.Unlock()
		copied = copied[:0]
		asked = append(asked, citation)
		parts := make([]string, 0, len(items))
		for _, it := range items {
			data, _ := it["data"].(map[string]any)
			title, _ := data["title"].(string)
			copied = append(copied, title)
			parts = append(parts, title)
		}
		text := strings.Join(parts, "; ")
		return &cite.Content{Text: text, HTML: text}, nil
	}
	var clipMu sync.Mutex
	var clip []string
	a.imp.clip = func(c cite.Content) error {
		clipMu.Lock()
		defer clipMu.Unlock()
		clip = append(clip, c.Text)
		return nil
	}
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.clickWith(ui.Shift, "Cantos de la orilla")
	if a.lib.chosen.Len() != 3 {
		t.Fatalf("shift select %d", a.lib.chosen.Len())
	}
	f.rightClick("Bajo la niebla")
	if err := choosePopover(f.tt, "复制引文"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	a.settle()
	mu.Lock()
	first := append([]string(nil), copied...)
	mu.Unlock()
	want := []string{"Arco de la niebla", "Bajo la niebla", "Cantos de la orilla"}
	if strings.Join(first, "|") != strings.Join(want, "|") {
		t.Fatalf("copied %v", first)
	}
	f.rightClick("Bajo la niebla")
	if err := choosePopover(f.tt, "复制参考文献"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	a.settle()
	mu.Lock()
	second := append([]string(nil), copied...)
	flags := append([]bool(nil), asked...)
	mu.Unlock()
	if len(flags) != 2 || flags[0] != true || flags[1] != false {
		t.Fatalf("citation flags %v", flags)
	}
	if strings.Join(second, "|") != strings.Join(want, "|") {
		t.Fatalf("copied %v", second)
	}
	clipMu.Lock()
	texts := append([]string(nil), clip...)
	clipMu.Unlock()
	if len(texts) != 2 {
		t.Fatalf("clipboard %v", texts)
	}
	for _, text := range texts {
		for _, title := range want {
			if !strings.Contains(text, title) {
				t.Fatalf("clipboard %q lacks %q", text, title)
			}
		}
	}
	f.rightClick("Bajo la niebla")
	if err := choosePopover(f.tt, "导出", "导出条目…"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	d := a.imp.exp
	if d == nil || len(d.ids) != 3 || d.name != "导出的条目" {
		t.Fatalf("export dialog %+v", d)
	}
	var exported []string
	for _, id := range d.ids {
		row, err := a.st.ItemRow(id)
		if err != nil {
			t.Fatal(err)
		}
		exported = append(exported, row.Title)
	}
	if strings.Join(exported, "|") != strings.Join(want, "|") {
		t.Fatalf("exported items %v", exported)
	}
	a.closeExport()
}
