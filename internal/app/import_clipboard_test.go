//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/translate"
)

type noTranslator struct{}

func (noTranslator) Import(context.Context, []byte, translate.ImportOptions) (*translate.ImportResult, error) {
	return nil, translate.ErrNoTranslator
}

func (noTranslator) Export(context.Context, []translate.Item, translate.ExportOptions) (*translate.ExportResult, error) {
	return nil, translate.ErrNoTranslator
}

func (noTranslator) Lookup(context.Context, string) (*translate.LookupResult, error) {
	return nil, translate.ErrNoTranslator
}

func TestClipboardImportAddsItems(t *testing.T) {
	a, fake := freshApp(t)
	fake.parsed = []translate.Item{{"itemType": "journalArticle", "title": "Article from clipboard"}}
	a.imp.clipText = func() string { return "@article{key,\n title={Article from clipboard}\n}" }
	a.importFromClipboard()
	a.imp.wg.Wait()
	if !strings.Contains(a.status, "已从剪贴板导入 1 个条目") || strings.Contains(a.status, "imported") {
		t.Fatalf("status %q", a.status)
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Data.Title != "Article from clipboard" {
		t.Fatalf("items %+v", items)
	}
}
