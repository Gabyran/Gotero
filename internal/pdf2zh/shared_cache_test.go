package pdf2zh

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"gotero/internal/pdf/geom"
)

func makeSingleLinePDF(t *testing.T, line string) []byte {
	t.Helper()
	stream := fmt.Sprintf("BT\n/F1 12 Tf\n72 720 Td\n(%s) Tj\nET", line)
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, 6)
	writeObj := func(num int, body string) {
		offs[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, `<< /Type /Catalog /Pages 2 0 R >>`)
	writeObj(2, `<< /Type /Pages /Kids [3 0 R] /Count 1 >>`)
	writeObj(3, `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>`)
	writeObj(4, `<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`)
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	xref := buf.Len()
	buf.WriteString("xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return buf.Bytes()
}

func TestSharedCacheBidirectionalAndLayoutReuse(t *testing.T) {
	dataDir := t.TempDir()
	inPath := filepath.Join(t.TempDir(), "paper.pdf")
	if err := os.WriteFile(inPath, makeSingleLinePDF(t, "Shared cache avoids duplicate token spending across reading modes."), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Pre-populate shared cache with slightly different whitespace (as if from immersive bilingual).
	sc := OpenSharedCache(dataDir)
	sc.PutTranslation("Shared  cache\navoids\u00ad duplicate token spending across reading modes.", "zh-CN", "共享缓存可避免在阅读模式间重复消耗额度。")
	sc.Save()

	var calls atomic.Int32
	outDir := t.TempDir()
	res, err := TranslatePDF(context.Background(), Options{
		InputPath: inPath,
		OutputDir: outDir,
		Engine:    EngineGo,
		Mode:      OutputMono,
		To:        "zh-CN",
		DataDir:   dataDir,
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			calls.Add(1)
			return "SHOULD NOT BE CALLED", nil
		},
	}, BabelDOCOptions{})
	if err != nil {
		t.Fatalf("TranslatePDF with shared cache hit failed: %v", err)
	}
	if res.MonoPath == "" {
		t.Fatal("expected mono output path")
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 translator calls on shared cache hit, got %d", calls.Load())
	}

	// 2. Verify fresh pdf2zh translation writes back to SharedCache & ExternalCachePut.
	inPath2 := filepath.Join(t.TempDir(), "paper2.pdf")
	if err := os.WriteFile(inPath2, makeSingleLinePDF(t, "Fresh paragraph translated during full PDF export."), 0o644); err != nil {
		t.Fatal(err)
	}
	var extPutGot string
	_, err = TranslatePDF(context.Background(), Options{
		InputPath: inPath2,
		OutputDir: outDir,
		Engine:    EngineGo,
		Mode:      OutputMono,
		To:        "zh-CN",
		DataDir:   dataDir,
		ExternalCachePut: func(text, to, translated string) {
			extPutGot = translated
		},
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			return "全文导出时新翻译的段落。", nil
		},
	}, BabelDOCOptions{})
	if err != nil {
		t.Fatalf("TranslatePDF write-back failed: %v", err)
	}
	if extPutGot != "全文导出时新翻译的段落。" {
		t.Fatalf("ExternalCachePut got %q", extPutGot)
	}
	sc2 := OpenSharedCache(dataDir)
	if got, ok := sc2.GetTranslation("Fresh paragraph translated during full PDF export.", "zh-CN"); !ok || got != "全文导出时新翻译的段落。" {
		t.Fatalf("SharedCache reload miss: ok=%v got=%q", ok, got)
	}

	// 3. Verify DetectPageLayouts reuses persisted layout cache even when ONNX is inactive.
	dc := openDiskCache(dataDir)
	ck := layoutCacheKey(inPath, 0)
	dc.PutLayout(ck, []LayoutBox{{Bounds: geom.Rect{X0: 10, Y0: 20, X1: 200, Y1: 80}, Conf: 0.9, Class: ClassIsolateFormula}})
	dc.Save()

	boxesByPage, ok, err := DetectPageLayouts(context.Background(), dataDir, inPath, []int{0})
	if err != nil || !ok || len(boxesByPage[0]) != 1 || boxesByPage[0][0].Class != ClassIsolateFormula {
		t.Fatalf("DetectPageLayouts cache hit = (%+v, %v, %v)", boxesByPage, ok, err)
	}
}
