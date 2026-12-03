package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

func createBibTitles(items []map[string]any) []string {
	var out []string
	for _, it := range items {
		data, _ := it["data"].(map[string]any)
		title, _ := data["title"].(string)
		if title != "" {
			out = append(out, title)
		}
	}
	return out
}

func TestCreateBibSavesHTML(t *testing.T) {
	a, _ := freshApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	addBook(t, a, "Cuaderno de pruebas", "Ensayo", "1999")
	a.imp.bibQuote = func(ctx context.Context, items []map[string]any, styleID string, citation bool) (*cite.Content, error) {
		text := strings.Join(createBibTitles(items), "; ")
		return &cite.Content{Text: text, HTML: `<div class="csl-entry">` + text + `</div>`}, nil
	}
	path := filepath.Join(t.TempDir(), "bib.html")
	var saved mygo.SaveDialogOptions
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) {
		saved = o
		return path, nil
	}
	tt := ui.NewTester(a.view, 1240, 780)
	if err := tt.RightClick("Cuaderno de pruebas"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "用所选条目创建参考文献表…"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.Click("另存为 HTML"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	a.settle()
	if saved.DefaultPath != "引注.html" {
		t.Fatalf("default file name %q", saved.DefaultPath)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	for _, want := range []string{"<!DOCTYPE html>", "charset=\"utf-8\"", "csl-bib-body", "Cuaderno de pruebas"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("html lacks %q: %q", want, doc)
		}
	}
}
