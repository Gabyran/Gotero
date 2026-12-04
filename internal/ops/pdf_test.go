package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/ocr"
	"gotero/internal/pdf"
	"gotero/internal/store"
)

func pdfFixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "reader", "testdata", name)
	if _, err := os.Stat(path); err != nil {
		t.Skipf("fixture %s unavailable: %v", name, err)
	}
	return path
}

func pdfCopy(t *testing.T, src string) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), filepath.Base(src))
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dest
}

func useFakeOCR(t *testing.T) *int {
	t.Helper()
	calls := 0
	old := OCRRecognize
	OCRRecognize = func(_ context.Context, img *image.RGBA, _ []string) ([]ocr.Line, error) {
		calls++
		b := img.Bounds()
		box := image.Rect(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/3, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/3+b.Dy()/120)
		return []ocr.Line{{
			Text:   "Gotero",
			Bounds: box,
			Words:  []ocr.Word{{Text: "Gotero", Bounds: box}},
		}}, nil
	}
	t.Cleanup(func() { OCRRecognize = old })
	return &calls
}

func pdfPageCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	return doc.NumPages()
}

func TestPDFOCRFileMode(t *testing.T) {
	calls := useFakeOCR(t)
	src := pdfCopy(t, pdfFixture(t, "scanned.pdf"))
	out := filepath.Join(t.TempDir(), "ocr.pdf")

	st := newOpsStore(t)
	res, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`,"out":`+strconvQuote(out)+`}`)
	if err != nil {
		t.Fatalf("pdf.ocr: %v", err)
	}
	data := res.Data.(pdfOCROutput)
	if data.OCRPages != 1 || data.Written != out {
		t.Fatalf("unexpected OCR result: %+v", data)
	}
	if *calls == 0 {
		t.Fatal("recognizer was never called")
	}
	if !res.Changes.IsEmpty() {
		t.Fatalf("file mode must not create a ChangeSet: %+v", res.Changes)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("output missing: %v", err)
	}

	// Second run on the already-OCR'd file reports it as skipped.
	res, err = opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(out)+`,"inPlace":true}`)
	if err != nil {
		t.Fatalf("pdf.ocr inPlace: %v", err)
	}
	if got := res.Data.(pdfOCROutput); got.SkippedPages != 1 {
		t.Fatalf("expected the page to be skipped, got %+v", got)
	}
}

func TestPDFOCRValidation(t *testing.T) {
	useFakeOCR(t)
	st := newOpsStore(t)
	src := pdfFixture(t, "scanned.pdf")
	if _, err := opsRun(t, st, "pdf.ocr", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing target: %v", err)
	}
	if _, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing out/inPlace: %v", err)
	}
	if _, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`,"out":`+strconvQuote(filepath.Join(t.TempDir(), "x.pdf"))+`,"pages":[0]}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("0-based page: %v", err)
	}
	if _, err := opsRun(t, st, "pdf.ocr", `{"key":"MISSING1"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing key: %v", err)
	}
}

func TestPDFOCRItemModeRewritesAttachment(t *testing.T) {
	useFakeOCR(t)
	st := newOpsStore(t)
	parentID := opsPutItem(t, st, "BOOK0009", "book", "Escaneado", nil)
	src := pdfCopy(t, pdfFixture(t, "scanned.pdf"))
	attID := opsAddAttachment(t, st, "ATT0009X", parentID, src)

	res, err := opsRun(t, st, "pdf.ocr", `{"key":"ATT0009X"}`)
	if err != nil {
		t.Fatalf("pdf.ocr item: %v", err)
	}
	data := res.Data.(pdfOCROutput)
	if data.AttachmentKey != "ATT0009X" || data.OCRPages != 1 {
		t.Fatalf("unexpected: %+v", data)
	}
	if len(res.Changes.PDFRewrittenKeys) != 1 || res.Changes.PDFRewrittenKeys[0] != "ATT0009X" {
		t.Fatalf("PDFRewrittenKeys = %v", res.Changes.PDFRewrittenKeys)
	}
	if len(res.Changes.ItemKeys) != 1 || res.Changes.ItemKeys[0] != "ATT0009X" {
		t.Fatalf("ItemKeys = %v", res.Changes.ItemKeys)
	}
	// The rewritten PDF must keep its page count and gain a text layer.
	path, err := st.AttachmentLocalPath(attID)
	if err != nil {
		t.Fatal(err)
	}
	if got := pdfPageCount(t, path); got != 1 {
		t.Fatalf("page count after OCR = %d", got)
	}
	full, ok, err := pdfText(t, path)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || !bytes.Contains([]byte(full), []byte("Gotero")) {
		t.Fatalf("expected OCR text layer in the rewritten PDF, got %q", full)
	}
	has, err := st.HasFullText(attID)
	if err != nil {
		t.Fatal(err)
	}
	if !has {
		t.Fatal("full-text index was not updated for the attachment")
	}
}

// pdfText extracts the raw text of the first page.
func pdfText(t *testing.T, path string) (string, bool, error) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		return "", false, err
	}
	defer doc.Close()
	page, err := doc.Page(0)
	if err != nil {
		return "", false, err
	}
	tp, err := page.TextPage(context.Background())
	if err != nil {
		return "", false, err
	}
	var b bytes.Buffer
	for _, c := range tp.Chars {
		if c.Ignorable {
			continue
		}
		b.WriteString(c.Text)
	}
	return b.String(), b.Len() > 0, nil
}

func TestPDFOutlineShowAndApply(t *testing.T) {
	st := newOpsStore(t)
	src := pdfCopy(t, pdfFixture(t, "en.pdf"))

	res, err := opsRun(t, st, "pdf.outline.show", `{"path":`+strconvQuote(src)+`}`)
	if err != nil {
		t.Fatalf("pdf.outline.show: %v", err)
	}
	items := res.Data.(map[string]any)["items"].([]outlineItemJSON)
	for _, it := range items {
		if it.Page < 1 {
			t.Fatalf("pages must be 1-based: %+v", it)
		}
	}

	apply := map[string]any{"path": src, "inPlace": true, "items": []map[string]any{
		{"title": "第一章", "page": 1, "depth": 0},
		{"title": "1.1 背景", "page": 2, "depth": 1},
	}}
	raw, err := json.Marshal(apply)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := opsRun(t, st, "pdf.outline.apply", string(raw)); err != nil {
		t.Fatalf("pdf.outline.apply: %v", err)
	}

	res, err = opsRun(t, st, "pdf.outline.show", `{"path":`+strconvQuote(src)+`}`)
	if err != nil {
		t.Fatalf("pdf.outline.show after apply: %v", err)
	}
	got := res.Data.(map[string]any)["items"].([]outlineItemJSON)
	if len(got) != 2 || got[0].Title != "第一章" || got[0].Page != 1 || got[1].Depth != 1 || got[1].Page != 2 {
		t.Fatalf("outline did not round-trip: %+v", got)
	}
}

func TestPDFOutlineApplyValidation(t *testing.T) {
	st := newOpsStore(t)
	src := pdfFixture(t, "en.pdf")
	out := filepath.Join(t.TempDir(), "o.pdf")
	cases := []struct {
		name string
		raw  string
		want error
	}{
		{"missing items", `{"path":` + strconvQuote(src) + `,"out":` + strconvQuote(out) + `}`, ErrInvalidInput},
		{"0 page", `{"path":` + strconvQuote(src) + `,"out":` + strconvQuote(out) + `,"items":[{"title":"a","page":0}]}`, ErrInvalidInput},
		{"empty title", `{"path":` + strconvQuote(src) + `,"out":` + strconvQuote(out) + `,"items":[{"title":"","page":1}]}`, ErrInvalidInput},
		{"negative depth", `{"path":` + strconvQuote(src) + `,"out":` + strconvQuote(out) + `,"items":[{"title":"a","page":1,"depth":-1}]}`, ErrInvalidInput},
		{"no dest", `{"path":` + strconvQuote(src) + `,"items":[{"title":"a","page":1}]}`, ErrInvalidInput},
	}
	for _, tc := range cases {
		if _, err := opsRun(t, st, "pdf.outline.apply", tc.raw); !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

func TestPDFOutlineDetectAndTOC(t *testing.T) {
	st := newOpsStore(t)
	src := pdfFixture(t, "en.pdf")

	res, err := opsRun(t, st, "pdf.outline.detect", `{"path":`+strconvQuote(src)+`}`)
	if err != nil {
		t.Fatalf("pdf.outline.detect: %v", err)
	}
	for _, it := range res.Data.(map[string]any)["items"].([]outlineItemJSON) {
		if it.Page < 1 {
			t.Fatalf("detect pages must be 1-based: %+v", it)
		}
	}

	raw := map[string]any{
		"path":  src,
		"lines": []string{"1 Introduction ........ 1", "2 Methods ........ 3"},
	}
	b, _ := json.Marshal(raw)
	res, err = opsRun(t, st, "pdf.outline.toc", string(b))
	if err != nil {
		t.Fatalf("pdf.outline.toc: %v", err)
	}
	data := res.Data.(map[string]any)
	if items := data["items"].([]outlineItemJSON); len(items) == 0 {
		t.Fatalf("expected parsed TOC items, got %+v", data)
	}
	if _, ok := data["offset"]; !ok {
		t.Fatalf("offset missing from %+v", data)
	}
	if _, err := opsRun(t, st, "pdf.outline.toc", `{"path":`+strconvQuote(src)+`}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("missing lines: %v", err)
	}
}

func TestPDFOutlineItemModeChanges(t *testing.T) {
	st := newOpsStore(t)
	parentID := opsPutItem(t, st, "BOOK0010", "book", "Con índice", nil)
	src := pdfCopy(t, pdfFixture(t, "en.pdf"))
	opsAddAttachment(t, st, "ATT0010X", parentID, src)

	raw := `{"key":"ATT0010X","items":[{"title":"Capítulo","page":2,"depth":0}]}`
	res, err := opsRun(t, st, "pdf.outline.apply", raw)
	if err != nil {
		t.Fatalf("pdf.outline.apply item: %v", err)
	}
	if len(res.Changes.PDFRewrittenKeys) != 1 || res.Changes.PDFRewrittenKeys[0] != "ATT0010X" {
		t.Fatalf("PDFRewrittenKeys = %v", res.Changes.PDFRewrittenKeys)
	}
	if len(res.Changes.ItemKeys) != 1 || res.Changes.ItemKeys[0] != "ATT0010X" {
		t.Fatalf("ItemKeys = %v", res.Changes.ItemKeys)
	}

	show, err := opsRun(t, st, "pdf.outline.show", `{"key":"ATT0010X"}`)
	if err != nil {
		t.Fatalf("pdf.outline.show item: %v", err)
	}
	items := show.Data.(map[string]any)["items"].([]outlineItemJSON)
	if len(items) != 1 || items[0].Title != "Capítulo" || items[0].Page != 2 {
		t.Fatalf("outline not written to the item attachment: %+v", items)
	}

	// Item mode rejects explicit out/inPlace. The parent key resolves to the
	// single PDF attachment, so PDFRewrittenKeys carries the attachment while
	// ItemKeys echoes the requested item key.
	if _, err := opsRun(t, st, "pdf.outline.apply", `{"key":"ATT0010X","inPlace":true,"items":[{"title":"a","page":1}]}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out for item mode: %v", err)
	}
}

func TestPDFTargetRequiresSingleSource(t *testing.T) {
	st := newOpsStore(t)
	src := pdfFixture(t, "en.pdf")
	if _, err := opsRun(t, st, "pdf.outline.show", `{"path":`+strconvQuote(src)+`,"key":"X"}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("both key and path: %v", err)
	}
	if _, err := opsRun(t, st, "pdf.outline.show", `{"path":`+strconvQuote(filepath.Join(t.TempDir(), "nope.pdf"))+`}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing path: %v", err)
	}
}

var _ = store.Stmt{}

func TestPDFOutlineApplyViaParentItemKey(t *testing.T) {
	st := newOpsStore(t)
	parentID := opsPutItem(t, st, "BOOK0011", "book", "Libro con un solo PDF", nil)
	src := pdfCopy(t, pdfFixture(t, "en.pdf"))
	opsAddAttachment(t, st, "ATT0011X", parentID, src)

	res, err := opsRun(t, st, "pdf.outline.apply", `{"key":"BOOK0011","items":[{"title":"Uno","page":1,"depth":0}]}`)
	if err != nil {
		t.Fatalf("pdf.outline.apply via parent: %v", err)
	}
	if len(res.Changes.PDFRewrittenKeys) != 1 || res.Changes.PDFRewrittenKeys[0] != "ATT0011X" {
		t.Fatalf("PDFRewrittenKeys = %v, want the attachment key", res.Changes.PDFRewrittenKeys)
	}
	if len(res.Changes.ItemKeys) != 1 || res.Changes.ItemKeys[0] != "BOOK0011" {
		t.Fatalf("ItemKeys = %v, want the requested key", res.Changes.ItemKeys)
	}
	if got := res.Data.(map[string]any)["attachmentKey"]; got != "ATT0011X" {
		t.Fatalf("attachmentKey = %v", got)
	}

	// A parent without any PDF attachment is a not-found, not a silent no-op.
	opsPutItem(t, st, "BOOK0012", "book", "Sin PDF", nil)
	if _, err := opsRun(t, st, "pdf.outline.show", `{"key":"BOOK0012"}`); !errors.Is(err, ErrNotFound) {
		t.Fatalf("item without PDF: %v", err)
	}
}

func TestPDFOCROptionsForwarding(t *testing.T) {
	var gotLangs []string
	old := OCRRecognize
	OCRRecognize = func(_ context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		gotLangs = append([]string(nil), languages...)
		b := img.Bounds()
		box := image.Rect(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/3, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/3+b.Dy()/120)
		return []ocr.Line{{Text: "Hola", Bounds: box, Words: []ocr.Word{{Text: "Hola", Bounds: box}}}}, nil
	}
	t.Cleanup(func() { OCRRecognize = old })

	st := newOpsStore(t)
	_ = st.SetPref("ocr.languages", "zh-Hans,en-US")
	src := pdfCopy(t, pdfFixture(t, "scanned.pdf"))
	out1 := filepath.Join(t.TempDir(), "pref.pdf")
	if _, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`,"out":`+strconvQuote(out1)+`}`); err != nil {
		t.Fatalf("pdf.ocr pref fallback: %v", err)
	}
	if len(gotLangs) != 2 || gotLangs[0] != "zh-Hans" || gotLangs[1] != "en-US" {
		t.Fatalf("pref languages = %v, want [zh-Hans en-US]", gotLangs)
	}

	gotLangs = nil
	out2 := filepath.Join(t.TempDir(), "explicit.pdf")
	if _, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`,"out":`+strconvQuote(out2)+`,"languages":["es-ES"],"engine":"auto","fast":true,"workers":2}`); err != nil {
		t.Fatalf("pdf.ocr explicit options: %v", err)
	}
	if len(gotLangs) != 1 || gotLangs[0] != "es-ES" {
		t.Fatalf("explicit languages = %v, want [es-ES]", gotLangs)
	}

	if _, err := opsRun(t, st, "pdf.ocr", `{"path":`+strconvQuote(src)+`,"out":`+strconvQuote(out2)+`,"engine":"bogus"}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad engine err = %v, want ErrInvalidInput", err)
	}
}
