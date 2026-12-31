package pdf

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gotero/internal/pdf/text"
)

type guardTextPageFixture struct {
	PageIndex  int         `json:"pageIndex"`
	Raw        []text.Char `json:"raw"`
	Structured []text.Char `json:"structured"`
}

func guardSaveTextFixture(t testing.TB, path string, pages []guardTextPageFixture) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		t.Fatalf("gzip writer: %v", err)
	}
	enc := json.NewEncoder(gw)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(pages); err != nil {
		t.Fatalf("encode text fixture: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("close gzip: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func guardLoadTextFixture(t testing.TB, name string) []guardTextPageFixture {
	t.Helper()
	path := guardGoldenPath(name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing baseline text fixture %s: %v", path, err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("open gzip %s: %v", path, err)
	}
	defer gr.Close()
	var pages []guardTextPageFixture
	if err := json.NewDecoder(gr).Decode(&pages); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return pages
}

func guardLoadOrUpdateTextFixture(t testing.TB, name string, current []guardTextPageFixture) []guardTextPageFixture {
	t.Helper()
	if os.Getenv(guardUpdateEnv) == "1" {
		guardSaveTextFixture(t, guardGoldenPath(name), current)
		return current
	}
	return guardLoadTextFixture(t, name)
}

func guardCollectTextFixtures(t testing.TB, doc *Document) []guardTextPageFixture {
	t.Helper()
	out := make([]guardTextPageFixture, doc.NumPages())
	for i := 0; i < doc.NumPages(); i++ {
		p, err := doc.Page(i)
		if err != nil {
			t.Fatalf("page %d: %v", i, err)
		}
		raw, err := p.RawChars(context.Background())
		if err != nil {
			t.Fatalf("page %d RawChars: %v", i, err)
		}
		structured, err := p.Chars(context.Background())
		if err != nil {
			t.Fatalf("page %d Chars: %v", i, err)
		}
		out[i] = guardTextPageFixture{
			PageIndex:  i,
			Raw:        raw,
			Structured: structured,
		}
	}
	return out
}

func guardCharEqual(a, b text.Char) string {
	if a.C != b.C {
		return fmt.Sprintf("C got=%q want=%q", a.C, b.C)
	}
	if a.U != b.U {
		return fmt.Sprintf("U got=%q want=%q", a.U, b.U)
	}
	if a.Rect != b.Rect {
		return fmt.Sprintf("Rect got=%v want=%v", a.Rect, b.Rect)
	}
	if a.Quad != b.Quad {
		return fmt.Sprintf("Quad got=%v want=%v", a.Quad, b.Quad)
	}
	if a.FontSize != b.FontSize {
		return fmt.Sprintf("FontSize got=%g want=%g", a.FontSize, b.FontSize)
	}
	if a.FontName != b.FontName {
		return fmt.Sprintf("FontName got=%q want=%q", a.FontName, b.FontName)
	}
	if a.Bold != b.Bold {
		return fmt.Sprintf("Bold got=%v want=%v", a.Bold, b.Bold)
	}
	if a.Italic != b.Italic {
		return fmt.Sprintf("Italic got=%v want=%v", a.Italic, b.Italic)
	}
	if a.IsMonospace != b.IsMonospace {
		return fmt.Sprintf("IsMonospace got=%v want=%v", a.IsMonospace, b.IsMonospace)
	}
	if a.GlyphWidth != b.GlyphWidth {
		return fmt.Sprintf("GlyphWidth got=%g want=%g", a.GlyphWidth, b.GlyphWidth)
	}
	if a.Baseline != b.Baseline {
		return fmt.Sprintf("Baseline got=%g want=%g", a.Baseline, b.Baseline)
	}
	if a.Rotation != b.Rotation {
		return fmt.Sprintf("Rotation got=%d want=%d", a.Rotation, b.Rotation)
	}
	if a.Diagonal != b.Diagonal {
		return fmt.Sprintf("Diagonal got=%v want=%v", a.Diagonal, b.Diagonal)
	}
	if a.Invisible != b.Invisible {
		return fmt.Sprintf("Invisible got=%v want=%v", a.Invisible, b.Invisible)
	}
	if a.InlineRect != b.InlineRect {
		return fmt.Sprintf("InlineRect got=%v want=%v", a.InlineRect, b.InlineRect)
	}
	if a.Offset != b.Offset {
		return fmt.Sprintf("Offset got=%d want=%d", a.Offset, b.Offset)
	}
	if a.Sup != b.Sup {
		return fmt.Sprintf("Sup got=%v want=%v", a.Sup, b.Sup)
	}
	if a.Sub != b.Sub {
		return fmt.Sprintf("Sub got=%v want=%v", a.Sub, b.Sub)
	}
	if a.SpaceAfter != b.SpaceAfter {
		return fmt.Sprintf("SpaceAfter got=%v want=%v", a.SpaceAfter, b.SpaceAfter)
	}
	if a.WordBreakAfter != b.WordBreakAfter {
		return fmt.Sprintf("WordBreakAfter got=%v want=%v", a.WordBreakAfter, b.WordBreakAfter)
	}
	if a.LineBreakAfter != b.LineBreakAfter {
		return fmt.Sprintf("LineBreakAfter got=%v want=%v", a.LineBreakAfter, b.LineBreakAfter)
	}
	if a.ParagraphBreakAfter != b.ParagraphBreakAfter {
		return fmt.Sprintf("ParagraphBreakAfter got=%v want=%v", a.ParagraphBreakAfter, b.ParagraphBreakAfter)
	}
	if a.Ignorable != b.Ignorable {
		return fmt.Sprintf("Ignorable got=%v want=%v", a.Ignorable, b.Ignorable)
	}
	if a.Monospace != b.Monospace {
		return fmt.Sprintf("Monospace got=%v want=%v", a.Monospace, b.Monospace)
	}
	return ""
}

func guardAssertCharsEqual(t testing.TB, label string, got, want []text.Char) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: char count mismatch got=%d want=%d", label, len(got), len(want))
	}
	mismatches := 0
	for i := range want {
		if diff := guardCharEqual(got[i], want[i]); diff != "" {
			if mismatches < 10 {
				t.Errorf("%s[%d] (%q): %s", label, i, want[i].C, diff)
			}
			mismatches++
		}
	}
	if mismatches > 10 {
		t.Errorf("%s: total %d char field mismatches", label, mismatches)
	}
}

func guardJoinChars(chars []text.Char) string {
	var sb strings.Builder
	for _, c := range chars {
		sb.WriteString(c.C)
	}
	return sb.String()
}

func TestVectorGuardTextExact(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	first := guardCollectTextFixtures(t, doc)
	want := guardLoadOrUpdateTextFixture(t, "text_golden.json.gz", first)
	if len(first) != len(want) {
		t.Fatalf("page count got=%d want=%d", len(first), len(want))
	}
	for i := range want {
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_first_raw", i), first[i].Raw, want[i].Raw)
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_first_structured", i), first[i].Structured, want[i].Structured)
	}

	second := guardCollectTextFixtures(t, doc)
	for i := range want {
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_second_raw", i), second[i].Raw, want[i].Raw)
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_second_structured", i), second[i].Structured, want[i].Structured)
	}

	doc.PurgeCache()
	afterPurge := guardCollectTextFixtures(t, doc)
	for i := range want {
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_purge_raw", i), afterPurge[i].Raw, want[i].Raw)
		guardAssertCharsEqual(t, fmt.Sprintf("page%d_purge_structured", i), afterPurge[i].Structured, want[i].Structured)
	}
}

func TestVectorGuardTextScannerTraps(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	raw0, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	joined := guardJoinChars(raw0)

	if strings.Contains(joined, "COMMENT_FAKE") {
		t.Errorf("PDF comment text leaked into extracted chars: %q", joined)
	}
	for _, must := range []string{
		"GoteroVectorGuardSyntheticPage",
		"VectorScatterPlot2026",
		"Latencyms",
		"Op(BTETDocm)\\ok",
		"HEX",
		"BandA",
		"BandB",
		"BandC",
		"k1",
		"INVIS",
		"BLEND",
	} {
		if !strings.Contains(joined, must) {
			t.Errorf("missing expected substring %q in extracted text %q", must, joined)
		}
	}

	if got := strings.Count(joined, "VectorScatterPlot2026"); got != 2 {
		t.Errorf("nested plot title count = %d, want 2 (same form invoked twice)", got)
	}

	var plotV []text.Char
	for _, c := range raw0 {
		if c.C == "V" && c.FontName == "Helvetica-Bold" && c.FontSize < 4.0 {
			plotV = append(plotV, c)
		}
	}
	if len(plotV) != 2 {
		t.Fatalf("expected 2 plot title 'V' chars at different scales, got %d", len(plotV))
	}
	if plotV[0].FontSize == plotV[1].FontSize || plotV[0].Rect == plotV[1].Rect {
		t.Errorf("second form invocation did not transform text: first=%+v second=%+v", plotV[0], plotV[1])
	}

	var foundInvisible, foundRotated bool
	for _, c := range raw0 {
		if c.Invisible && c.C == "I" {
			foundInvisible = true
		}
		if c.Rotation == 90 && c.C == "L" {
			foundRotated = true
		}
	}
	if !foundInvisible {
		t.Error("expected invisible Tr=3 glyph to be preserved with Invisible=true")
	}
	if !foundRotated {
		t.Error("expected rotated axis label glyph with Rotation=90")
	}

	p2, err := doc.Page(2)
	if err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		raw2, err := p2.RawChars(context.Background())
		if err != nil {
			t.Fatalf("page 2 pass %d RawChars: %v", pass, err)
		}
		if len(raw2) != 0 {
			t.Errorf("page 2 (pure dots form) pass %d extracted %d chars, want 0", pass, len(raw2))
		}
	}
}

func TestVectorGuardTextCancelAndConcurrent(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	want := guardLoadTextFixture(t, "text_golden.json.gz")
	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}

	cctx := &guardCancelAfter{Context: context.Background(), left: 2}
	if _, err := p0.RawChars(cctx); err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected error during canceled RawChars: %v", err)
	}

	gotAfterCancel, err := p0.RawChars(context.Background())
	if err != nil {
		t.Fatalf("RawChars after cancel: %v", err)
	}
	guardAssertCharsEqual(t, "after_cancel_raw", gotAfterCancel, want[0].Raw)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			raw, err := p0.RawChars(context.Background())
			if err != nil {
				errs <- fmt.Errorf("worker %d RawChars: %w", id, err)
				return
			}
			if len(raw) != len(want[0].Raw) {
				errs <- fmt.Errorf("worker %d RawChars len=%d want=%d", id, len(raw), len(want[0].Raw))
				return
			}
			for j := range want[0].Raw {
				if diff := guardCharEqual(raw[j], want[0].Raw[j]); diff != "" {
					errs <- fmt.Errorf("worker %d RawChars[%d]: %s", id, j, diff)
					return
				}
			}
			st, err := p0.Chars(context.Background())
			if err != nil {
				errs <- fmt.Errorf("worker %d Chars: %w", id, err)
				return
			}
			if len(st) != len(want[0].Structured) {
				errs <- fmt.Errorf("worker %d Chars len=%d want=%d", id, len(st), len(want[0].Structured))
				return
			}
			for j := range want[0].Structured {
				if diff := guardCharEqual(st[j], want[0].Structured[j]); diff != "" {
					errs <- fmt.Errorf("worker %d Chars[%d]: %s", id, j, diff)
					return
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
