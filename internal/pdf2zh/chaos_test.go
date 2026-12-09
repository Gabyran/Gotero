package pdf2zh

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
)

func makeMultiPageAcademicPDF(t *testing.T, numPages int, inheritRotate int) []byte {
	t.Helper()
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	type objEntry struct {
		num  int
		body string
	}
	var objs []objEntry

	var kidRefs []string
	nextNum := 4
	for i := 0; i < numPages; i++ {
		pageNum := nextNum
		streamNum := nextNum + 1
		nextNum += 2
		kidRefs = append(kidRefs, fmt.Sprintf("%d 0 R", pageNum))

		var stream string
		if i%10 == 9 {

			stream = "q\n0.9 0.9 0.95 rg\n72 72 468 648 re f\nQ"
		} else {

			tmInit := "180 740 Td"
			if inheritRotate == 90 {
				tmInit = "0 1 -1 0 100 180 Tm"
			}
			stream = fmt.Sprintf(strings.Join([]string{
				"BT",
				"/F1 13 Tf",
				tmInit,
				"(Section %d: Scalable Attention Models) Tj",
				"/F1 10 Tf",
				"-120 -30 Td",
				"(Left column paragraph on page %d achieves BLEU = 27.3 and accuracy > 90.) Tj",
				"0 -14 Td",
				"(Transformer architectures rely on multi-head self-attention layers.) Tj",
				"260 14 Td",
				"(Right column paragraph on page %d discusses training stability at scale.) Tj",
				"0 -14 Td",
				"(We evaluate the proposed method across multiple academic benchmarks.) Tj",
				"ET",
			}, "\n"), i+1, i+1, i+1)
		}

		objs = append(objs,
			objEntry{pageNum, fmt.Sprintf(`<< /Type /Page /Parent 2 0 R /Contents %d 0 R >>`, streamNum)},
			objEntry{streamNum, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream)},
		)
	}

	pagesDict := fmt.Sprintf(`<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] /Rotate %d /Resources << /Font << /F1 3 0 R >> >> >>`,
		strings.Join(kidRefs, " "), numPages, inheritRotate)

	all := append([]objEntry{
		{1, `<< /Type /Catalog /Pages 2 0 R >>`},
		{2, pagesDict},
		{3, `<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`},
	}, objs...)

	offsets := make([]int, nextNum)
	for _, o := range all {
		offsets[o.num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", o.num, o.body)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", nextNum)
	for i := 1; i < nextNum; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", nextNum, xref)
	return buf.Bytes()
}

func TestContentStreamErasureAndNoHiddenEnglish(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "erase.pdf")
	if err := os.WriteFile(inPath, makeSampleAcademicPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := TranslatePDF(context.Background(), Options{
		InputPath: inPath,
		OutputDir: filepath.Join(tmp, "out"),
		Engine:    EngineGo,
		Mode:      OutputMono,
		To:        "zh-CN",
		Terms:     []TermEntry{{Src: "attention", Dst: "注意力机制"}},
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			if strings.Contains(text, "Attention Is All You Need") {
				return "注意力就是你所需要的全部", nil
			}
			return "中文译文内容，含 attention 术语验证。", nil
		},
	})
	if err != nil {
		t.Fatalf("TranslatePDF: %v", err)
	}

	monoDoc, err := pdf.OpenFile(res.MonoPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open mono: %v", err)
	}
	defer monoDoc.Close()

	ft, err := zotero.Fulltext(context.Background(), monoDoc, []int{0})
	if err != nil {
		t.Fatalf("fulltext: %v", err)
	}

	if !strings.Contains(ft.Text, "注意力就是你所需要的全部") {
		t.Fatalf("missing translated Chinese in fulltext: %q", ft.Text)
	}
	if !strings.Contains(ft.Text, "注意力机制") {
		t.Fatalf("termbase replacement did not take effect: %q", ft.Text)
	}

	if strings.Contains(ft.Text, "dominant sequence") {
		t.Fatalf("hidden English prose leaked into mono text layer: %q", ft.Text)
	}
}

func TestWordBoundaryInlineMathAndMangledPlaceholders(t *testing.T) {
	b := layoutBlock{Text: "Our model reaches BLEU = 27.3 and accuracy > 90 when x = 0.5 and αβγ hold."}
	protectInlineMath(&b)
	if strings.Contains(b.MaskedText, "BLE{v") || strings.Contains(b.MaskedText, "accurac{v") {
		t.Fatalf("word-boundary regression: sliced inside word -> %q", b.MaskedText)
	}
	if len(b.Placeholders) != 2 {
		t.Fatalf("expected exactly 2 placeholders (x = 0.5 and αβγ), got %d: %q", len(b.Placeholders), b.MaskedText)
	}

	mangled := "当 ｛ｖ０｝ 且 {V1} 成立时，附加 {v99}。"
	restored := restorePlaceholders(mangled, b.Placeholders)
	if !strings.Contains(restored, "x = 0.5") || !strings.Contains(restored, "αβγ") {
		t.Fatalf("failed to restore mangled placeholders: %q", restored)
	}
	if strings.Contains(restored, "{v99}") || strings.Contains(restored, "｛") {
		t.Fatalf("stray placeholder leaked: %q", restored)
	}
}

func TestChaosInheritedAttrsFlakyTranslatorAndStress40Pages(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "stress40.pdf")

	if err := os.WriteFile(inPath, makeMultiPageAcademicPDF(t, 40, 90), 0o644); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int64
	chaosTr := func(_ context.Context, text, _, _ string) (string, error) {
		n := calls.Add(1)
		if strings.Contains(text, "page 7") {
			return "", errors.New("simulated 429 rate limit")
		}
		if n%5 == 0 {
			return "", errors.New("transient 503")
		}
		return "压测译文：" + text, nil
	}

	start := time.Now()
	res, err := TranslatePDF(context.Background(), Options{
		InputPath:   inPath,
		OutputDir:   filepath.Join(tmp, "out"),
		Engine:      EngineGo,
		Mode:        OutputBoth,
		DualLayout:  DualAlternating,
		Concurrency: 8,
		To:          "zh-CN",
		Translator:  chaosTr,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("40-page chaos run should gracefully degrade, got error: %v", err)
	}
	if res.BlocksDone == 0 || res.BlocksFailed == 0 {
		t.Fatalf("expected both succeeded and gracefully degraded blocks, got done=%d failed=%d", res.BlocksDone, res.BlocksFailed)
	}
	t.Logf("40-page chaos stress run completed in %s (done=%d, degraded=%d)", elapsed, res.BlocksDone, res.BlocksFailed)

	monoDoc, err := pdf.OpenFile(res.MonoPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open 40-page mono: %v", err)
	}
	defer monoDoc.Close()
	if monoDoc.NumPages() != 40 {
		t.Fatalf("mono pages = %d, want 40", monoDoc.NumPages())
	}
	p0, _ := monoDoc.Page(0)
	img := image.NewRGBA(image.Rect(0, 0, 396, 306))
	if err := p0.Render(context.Background(), img, pdf.RenderOptions{Scale: 0.5}); err != nil {
		t.Fatalf("render rotated mono page 0: %v", err)
	}

	altDoc, err := pdf.OpenFile(res.DualPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open 80-page alternating dual: %v", err)
	}
	defer altDoc.Close()
	if altDoc.NumPages() != 80 {
		t.Fatalf("alternating dual pages = %d, want 80", altDoc.NumPages())
	}
	ap1, _ := altDoc.Page(1)
	if ap1.Rotate != 90 {
		t.Fatalf("alternating dual lost inherited Rotate: got %d, want 90", ap1.Rotate)
	}
}

func TestChaosMidFlightCancel(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "cancel.pdf")
	if err := os.WriteFile(inPath, makeMultiPageAcademicPDF(t, 12, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var hits atomic.Int32
	_, err := TranslatePDF(ctx, Options{
		InputPath:   inPath,
		OutputDir:   filepath.Join(tmp, "out"),
		Engine:      EngineGo,
		Mode:        OutputMono,
		Concurrency: 4,
		Translator: func(c context.Context, text, _, _ string) (string, error) {
			if hits.Add(1) >= 3 {
				cancel()
			}
			select {
			case <-c.Done():
				return "", c.Err()
			case <-time.After(10 * time.Millisecond):
				return "译文", nil
			}
		},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on mid-flight cancel, got: %v", err)
	}
}

func TestRuntimeDownloadZipExtractAndSHA256Guard(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fakeLib := []byte("fake-onnxruntime-shared-library-binary-content")
	fw, _ := zw.Create("onnxruntime/capi/libonnxruntime.1.20.1.dylib")
	_, _ = fw.Write(fakeLib)
	_ = zw.Close()

	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	sumHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	mgr := NewEnvManager(t.TempDir())

	badSpec := ortWheelSpec{
		SHA256:      strings.Repeat("0", 64),
		Bytes:       int64(len(zipBytes)),
		URLs:        []string{srv.URL + "/ort.whl"},
		LibFileHint: "libonnxruntime.1.20.1.dylib",
	}
	if _, err := mgr.downloadRuntimeFromSpec(context.Background(), badSpec, srv.Client(), nil); err == nil {
		t.Fatal("expected SHA-256 mismatch error")
	}

	goodSpec := ortWheelSpec{
		SHA256:      sumHex,
		Bytes:       int64(len(zipBytes)),
		URLs:        []string{srv.URL + "/ort.whl"},
		LibFileHint: "libonnxruntime.1.20.1.dylib",
	}
	gotPath, err := mgr.downloadRuntimeFromSpec(context.Background(), goodSpec, srv.Client(), nil)
	if err != nil {
		t.Fatalf("downloadRuntimeFromSpec failed: %v", err)
	}
	if !mgr.Status().RuntimeReady || mgr.Status().RuntimePath != gotPath {
		t.Fatalf("expected RuntimeReady=true at %s, got %+v", gotPath, mgr.Status())
	}
}

func TestBatchPackingAndDiskCache(t *testing.T) {
	texts := []string{
		"First academic paragraph.",
		"Second academic paragraph.",
		"Third academic paragraph.",
	}
	batches := packTextBatches(texts, 10, 2400)
	if len(batches) != 1 || len(batches[0].indices) != 3 {
		t.Fatalf("expected 1 batch of 3 items, got %+v", batches)
	}
	resp := "[[[0]]]\n第一段。\n\n[[[1]]]\n第二段。\n\n[[[2]]]\n第三段。"
	parts, ok := parseBatchTranslation(resp, 3)
	if !ok || parts[0] != "第一段。" || parts[1] != "第二段。" || parts[2] != "第三段。" {
		t.Fatalf("parseBatchTranslation = (%v, %v)", parts, ok)
	}
	if _, ok := parseBatchTranslation("malformed response without markers", 3); ok {
		t.Fatal("expected parseBatchTranslation to reject malformed batch")
	}

	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "cached.pdf")
	if err := os.WriteFile(inPath, makeSampleAcademicPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	tr := func(_ context.Context, text, _, _ string) (string, error) {
		calls.Add(1)
		if strings.Contains(text, "[[[0]]]") {

			locs := reBatchMarker.FindAllStringSubmatch(text, -1)
			var sb strings.Builder
			for i := range locs {
				fmt.Fprintf(&sb, "[[[%d]]]\n缓存测试译文第%d段。\n\n", i, i+1)
			}
			return sb.String(), nil
		}
		return "缓存测试译文。", nil
	}

	if _, err := TranslatePDF(context.Background(), Options{
		InputPath:  inPath,
		OutputDir:  filepath.Join(tmp, "out1"),
		DataDir:    tmp,
		Engine:     EngineGo,
		Mode:       OutputMono,
		To:         "zh-CN",
		Translator: tr,
	}); err != nil {
		t.Fatalf("cold run: %v", err)
	}
	coldCalls := calls.Load()
	if coldCalls == 0 {
		t.Fatal("expected cold run to call translator")
	}

	if _, err := TranslatePDF(context.Background(), Options{
		InputPath:  inPath,
		OutputDir:  filepath.Join(tmp, "out2"),
		DataDir:    tmp,
		Engine:     EngineGo,
		Mode:       OutputDual,
		To:         "zh-CN",
		Translator: tr,
	}); err != nil {
		t.Fatalf("warm run: %v", err)
	}
	if calls.Load() != coldCalls {
		t.Fatalf("warm run made %d extra translator calls, want 0", calls.Load()-coldCalls)
	}
}
