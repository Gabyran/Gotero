//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/cite"
	"gotero/internal/store"
	"gotero/internal/translate"
)

type exportFake struct {
	fakeTranslator
	text  string
	opts  []translate.ExportOptions
	items []translate.Item
}

func (f *exportFake) Export(ctx context.Context, items []translate.Item, opts translate.ExportOptions) (*translate.ExportResult, error) {
	f.items = append(f.items, items...)
	f.opts = append(f.opts, opts)
	return &translate.ExportResult{Data: []byte(f.text)}, nil
}

func builtinExportID(t *testing.T, label string) string {
	t.Helper()
	for _, f := range builtinFormats {
		if f.label == label {
			return f.id
		}
	}
	t.Fatalf("no builtin format %q", label)
	return ""
}

func quickCopyExportFixture(t *testing.T) (*App, *exportFake, int64, *[]cite.Content) {
	t.Helper()
	a, _ := freshApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	book := addBook(t, a, "Bajo la niebla", "Berrío", "1966")
	fake := &exportFake{text: "@book{berrio1966,\n\ttitle = {Bajo la niebla}\n}\n"}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) {
		return fake, func() {}, nil
	}
	clip := new([]cite.Content)
	a.imp.clip = func(c cite.Content) error {
		*clip = append(*clip, c)
		return nil
	}
	a.detail = &store.Detail{ID: savedItemID(t, a, book.Key)}
	return a, fake, a.detail.ID, clip
}

func TestQuickCopyCopiesExportFormatText(t *testing.T) {
	a, fake, _, clip := quickCopyExportFixture(t)
	bibtex := builtinExportID(t, "BibTeX")
	if err := a.setQuickCopyFormat(quickCopyFormat{translator: bibtex, locale: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	if f := a.quickCopyFormat(context.Background()); f.translator != bibtex {
		t.Fatalf("quick copy format %+v", f)
	}
	a.quickCopy(false)
	a.settle()
	if len(*clip) != 1 {
		t.Fatalf("clipboard %v status %q", *clip, a.status)
	}
	got := (*clip)[0]
	want := strings.TrimSpace(fake.text)
	if got.Text != want {
		t.Fatalf("clipboard %q, want export text %q", got.Text, want)
	}
	if got.HTML != "" {
		t.Fatalf("export text copied as html: %q", got.HTML)
	}
	if strings.Contains(got.Text, "(1966)") || strings.Contains(got.Text, "Berrío") {
		t.Fatalf("clipboard holds a bibliography instead of export text: %q", got.Text)
	}
	if len(fake.opts) != 1 || fake.opts[0].TranslatorID != bibtex {
		t.Fatalf("translator options %+v", fake.opts)
	}
	if v, ok := fake.opts[0].DisplayOptions["exportFileData"]; !ok || v != false {
		t.Fatalf("exportFileData %v", fake.opts[0].DisplayOptions)
	}
	if len(fake.items) != 1 || fake.items[0]["title"] != "Bajo la niebla" {
		t.Fatalf("exported items %+v", fake.items)
	}
	if !strings.HasPrefix(a.status, "已复制导出文本：") {
		t.Fatalf("status %q", a.status)
	}
}
