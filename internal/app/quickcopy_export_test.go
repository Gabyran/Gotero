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
	wp2bFakeTranslator
	text  string
	opts  []translate.ExportOptions
	items []translate.Item
}

func (f *exportFake) Export(ctx context.Context, items []translate.Item, opts translate.ExportOptions) (*translate.ExportResult, error) {
	f.items = append(f.items, items...)
	f.opts = append(f.opts, opts)
	return &translate.ExportResult{Data: []byte(f.text)}, nil
}

func builtinExportID(t *testing.T, a *App, label string) string {
	t.Helper()
	for _, f := range a.wp2bExportFormats() {
		if f.label == label {
			return f.id
		}
	}
	t.Fatalf("no builtin format %q", label)
	return ""
}

func quickCopyExportFixture(t *testing.T) (*App, *exportFake, int64, *[]cite.Content) {
	t.Helper()
	a, _ := wp2bFreshApp(t)
	wp2bInstallBundledStyles(t, a)
	book := wp2bAddBook(t, a, "Bajo la niebla", "Berrío", "1966")
	fake := &exportFake{text: "@book{berrio1966,\n\ttitle = {Bajo la niebla}\n}\n"}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) {
		return fake, func() {}, nil
	}
	clip := new([]cite.Content)
	a.imp.clip = func(c cite.Content) error {
		*clip = append(*clip, c)
		return nil
	}
	id := savedItemID(t, a, book.Key)
	a.sig().detail.Set(&store.Detail{Row: store.Row{ID: id}})
	return a, fake, id, clip
}

func TestQuickCopyCopiesExportFormatText(t *testing.T) {
	a, fake, _, clip := quickCopyExportFixture(t)
	bibtex := builtinExportID(t, a, "BibTeX")
	if err := wp2bSetQuickCopyFormat(a, quickCopyFormat{translator: bibtex, locale: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	if f := a.wp2bQuickCopyFormat(context.Background()); f.translator != bibtex {
		t.Fatalf("quick copy format %+v", f)
	}
	a.quickCopy(false)
	wp2bWaitBG(a)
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

func TestQuickCopyWritesTesterClipboardViaContext(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	wp2bInstallBundledStyles(t, a)
	book := wp2bAddBook(t, a, "Orillas de papel", "Casal", "1972")
	id := savedItemID(t, a, book.Key)
	a.sig().detail.Set(&store.Detail{Row: store.Row{ID: id}})
	a.imp.clip = nil
	a.imp.quote = func(ctx context.Context, items []map[string]any, citation bool) (*cite.Content, error) {
		return &cite.Content{Text: "Casal (1972)", HTML: "<i>Casal (1972)</i>"}, nil
	}
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.rememberClipContext()
	}, 320, 200)
	tt.Frame()
	a.quickCopy(true)
	wp2bSettle(a, tt, 2)
	if got := tt.Clipboard(); got != "Casal (1972)" {
		t.Fatalf("tester clipboard text = %q, want %q", got, "Casal (1972)")
	}
}
