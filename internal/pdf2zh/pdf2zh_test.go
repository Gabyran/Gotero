package pdf2zh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"gotero/internal/ocr/modelmgr"
	"gotero/internal/pdf"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/zotero"
)

// makeSampleAcademicPDF creates a clean, valid PDF with prose paragraphs, a math
// equation using Symbol font, and a page number so we can test end-to-end pure-Go
// layout preservation, formula protection, Mono output, and Dual outputs.
func makeSampleAcademicPDF(t *testing.T) []byte {
	t.Helper()
	// Build a minimal valid PDF 1.4 with two fonts (F1=Helvetica, F2=Symbol).
	stream := strings.Join([]string{
		"BT",
		"/F1 14 Tf",
		"72 720 Td",
		"(Attention Is All You Need) Tj",
		"/F1 10 Tf",
		"0 -28 Td",
		"(The dominant sequence transduction models are based on complex recurrent) Tj",
		"0 -13 Td",
		"(or convolutional neural networks that include an encoder and a decoder.) Tj",
		// Display math equation (centered, Symbol font + formula syntax)
		"/F2 11 Tf",
		"150 -40 Td",
		"(a + b = c) Tj",
		// Equation label
		"/F1 10 Tf",
		"280 0 Td",
		"((1)) Tj",
		// Second paragraph below equation
		"/F1 10 Tf",
		"-430 -40 Td",
		"(We propose a new simple network architecture based solely on attention.) Tj",
		// Bottom page number
		"/F1 9 Tf",
		"220 -550 Td",
		"(1) Tj",
		"ET",
	}, "\n")

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, 7)
	writeObj := func(num int, body string) {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, `<< /Type /Catalog /Pages 2 0 R >>`)
	writeObj(2, `<< /Type /Pages /Kids [3 0 R] /Count 1 >>`)
	writeObj(3, `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R /F2 5 0 R >> >> /Contents 6 0 R >>`)
	writeObj(4, `<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>`)
	writeObj(5, `<< /Type /Font /Subtype /Type1 /BaseFont /Symbol >>`)
	writeObj(6, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))

	xref := buf.Len()
	buf.WriteString("xref\n0 7\n")
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)
	return buf.Bytes()
}

func TestParsePageSpec(t *testing.T) {
	got, err := ParsePageSpec("", 5)
	if err != nil || !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4}) {
		t.Fatalf("empty spec = %v, %v", got, err)
	}
	got, err = ParsePageSpec("1,3-4,5-", 6)
	if err != nil || !reflect.DeepEqual(got, []int{0, 2, 3, 4, 5}) {
		t.Fatalf("mixed spec = %v, %v", got, err)
	}
	got, err = ParsePageSpec("-2", 5)
	if err != nil || !reflect.DeepEqual(got, []int{0, 1}) {
		t.Fatalf("prefix range = %v, %v", got, err)
	}
	if _, err := ParsePageSpec("4-2", 5); err == nil {
		t.Fatal("expected error for reversed range 4-2")
	}
	if _, err := ParsePageSpec("abc", 5); err == nil {
		t.Fatal("expected error for invalid page spec")
	}
}

func TestMathFontAndInlineProtection(t *testing.T) {
	if !isMathFont("ABCDEF+CMMI10") {
		t.Error("expected CMMI10 to be detected as math font")
	}
	if !isMathFont("Symbol") {
		t.Error("expected Symbol to be detected as math font")
	}
	if isMathFont("ABCDEF+NewCM10-Regular") {
		t.Error("NewCM10-Regular prose font must not be misclassified as math")
	}
	if isMathFont("Times-Roman") {
		t.Error("Times-Roman must not be misclassified as math")
	}

	b := layoutBlock{Text: "When x = 0.5 and αβγ holds, the loss drops."}
	protectInlineMath(&b)
	if len(b.Placeholders) != 2 {
		t.Fatalf("expected 2 inline math placeholders, got %d (%q)", len(b.Placeholders), b.MaskedText)
	}
	restored := restorePlaceholders("当 {v0} 且 { v1 } 成立时，损失下降。", b.Placeholders)
	if !strings.Contains(restored, "x = 0.5") || !strings.Contains(restored, "αβγ") {
		t.Fatalf("placeholder restoration failed: %q", restored)
	}
}

func TestGoEngineMonoAndDualPDFRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "attention.pdf")
	origBytes := makeSampleAcademicPDF(t)
	if err := os.WriteFile(inPath, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(tmp, "out")

	fakeTr := func(_ context.Context, text, _, _ string) (string, error) {
		switch {
		case strings.Contains(text, "Attention Is All You Need"):
			return "注意力机制就是你所需要的全部", nil
		case strings.Contains(text, "dominant sequence"):
			return "主流的序列转换模型基于复杂的循环神经网络或卷积神经网络，包含编码器和解码器。", nil
		case strings.Contains(text, "simple network architecture"):
			return "我们提出了一种仅基于注意力机制的全新简单网络架构。", nil
		default:
			return "译文：" + text, nil
		}
	}

	res, err := TranslatePDF(context.Background(), Options{
		InputPath:  inPath,
		OutputDir:  outDir,
		Engine:     EngineGo,
		Mode:       OutputBoth,
		DualLayout: DualSideBySide,
		To:         "zh-CN",
		Translator: fakeTr,
	})
	if err != nil {
		t.Fatalf("TranslatePDF(go, both) error: %v", err)
	}
	if res.Engine != EngineGo {
		t.Fatalf("engine = %q, want go", res.Engine)
	}
	if res.MonoPath == "" || res.DualPath == "" {
		t.Fatalf("expected both mono and dual paths, got %+v", res)
	}
	if res.BlocksDone < 3 {
		t.Fatalf("expected >=3 translated prose blocks, got %d", res.BlocksDone)
	}

	// Verify input file was never modified.
	afterOrig, err := os.ReadFile(inPath)
	if err != nil || !bytes.Equal(origBytes, afterOrig) {
		t.Fatal("original PDF was modified!")
	}

	// Verify Mono PDF opens cleanly, contains translated Chinese text, and renders cleanly.
	monoDoc, err := pdf.OpenFile(res.MonoPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open mono PDF: %v", err)
	}
	defer monoDoc.Close()
	if monoDoc.NumPages() != 1 {
		t.Fatalf("mono pages = %d, want 1", monoDoc.NumPages())
	}
	ft, err := zotero.Fulltext(context.Background(), monoDoc, []int{0})
	if err != nil {
		t.Fatalf("mono fulltext: %v", err)
	}
	if !strings.Contains(ft.Text, "注意力机制") {
		t.Fatalf("mono PDF missing translated Chinese text; got: %q", ft.Text)
	}
	// Render mono page to verify zero PDF content-stream errors.
	mp, _ := monoDoc.Page(0)
	mImg := image.NewRGBA(image.Rect(0, 0, 306, 396))
	if err := mp.Render(context.Background(), mImg, pdf.RenderOptions{Scale: 0.5}); err != nil {
		t.Fatalf("render mono PDF: %v", err)
	}

	// Verify Side-by-Side Dual PDF opens cleanly with 2x width and renders cleanly.
	dualDoc, err := pdf.OpenFile(res.DualPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open dual PDF: %v", err)
	}
	defer dualDoc.Close()
	if dualDoc.NumPages() != 1 {
		t.Fatalf("dual side-by-side pages = %d, want 1", dualDoc.NumPages())
	}
	dp, _ := dualDoc.Page(0)
	dw, dh := dp.Size()
	if dw < 1200 || dw > 1250 || dh < 780 || dh > 800 {
		t.Fatalf("dual side-by-side size = %.1fx%.1f, want ~1224x792", dw, dh)
	}
	dImg := image.NewRGBA(image.Rect(0, 0, 612, 396))
	if err := dp.Render(context.Background(), dImg, pdf.RenderOptions{Scale: 0.5}); err != nil {
		t.Fatalf("render side-by-side dual PDF: %v", err)
	}

	// Verify Alternating Dual PDF produces 2 pages (original + translated).
	altDir := filepath.Join(tmp, "out-alt")
	altRes, err := TranslatePDF(context.Background(), Options{
		InputPath:  inPath,
		OutputDir:  altDir,
		Engine:     EngineGo,
		Mode:       OutputDual,
		DualLayout: DualAlternating,
		To:         "zh-CN",
		Translator: fakeTr,
	})
	if err != nil {
		t.Fatalf("TranslatePDF(go, alternating) error: %v", err)
	}
	altDoc, err := pdf.OpenFile(altRes.DualPath, pdf.Options{})
	if err != nil {
		t.Fatalf("open alternating dual PDF: %v", err)
	}
	defer altDoc.Close()
	if altDoc.NumPages() != 2 {
		t.Fatalf("alternating dual pages = %d, want 2", altDoc.NumPages())
	}
}

func TestOpenAIBridgeAuthAndTranslation(t *testing.T) {
	bridge, err := startOpenAIBridge(nil, func(_ context.Context, text, _, _ string) (string, error) {
		return "中文:" + text, nil
	}, "en", "zh-CN")
	if err != nil {
		t.Fatalf("startOpenAIBridge: %v", err)
	}
	defer bridge.Close()

	// Unauthorized request must be rejected.
	reqBad, _ := http.NewRequest(http.MethodPost, bridge.baseURL+"/chat/completions", strings.NewReader(`{}`))
	reqBad.Header.Set("Authorization", "Bearer wrong-token")
	respBad, err := http.DefaultClient.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	respBad.Body.Close()
	if respBad.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d, want 401", respBad.StatusCode)
	}

	// Valid non-streaming request.
	payload := `{"model":"test","messages":[{"role":"system","content":"translate"},{"role":"user","content":"Source Text:\nHello World"}]}`
	req, _ := http.NewRequest(http.MethodPost, bridge.baseURL+"/chat/completions", strings.NewReader(payload))
	req.Header.Set("Authorization", "Bearer "+bridge.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Choices) != 1 || body.Choices[0].Message.Content != "中文:Hello World" {
		t.Fatalf("unexpected bridge response: %+v", body)
	}
}

func TestBabelDOCArgsProgressAndOutputCollection(t *testing.T) {
	args := buildBabelDOCArgs(Options{
		InputPath:          "/tmp/paper.pdf",
		Mode:               OutputDual,
		DualLayout:         DualAlternating,
		DualTranslateFirst: true,
		Pages:              "1-3",
		From:               "en",
		To:                 "zh-CN",
		Concurrency:        6,
		TranslateTables:    true,
		OCRMode:            "auto",
	}, "/tmp/out", "http://127.0.0.1:9999/v1", "tok", "gpt-4o-mini", "/tmp/glossary.csv")

	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--files /tmp/paper.pdf",
		"--output /tmp/out",
		"--lang-in en",
		"--lang-out zh",
		"--openai",
		"--no-mono",
		"--use-alternating-pages-dual",
		"--dual-translate-first",
		"--translate-table-text",
		"--ocr-mode auto",
		"--glossary-files /tmp/glossary.csv",
		"--pages 1-3",
		"--qps 6",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q; got: %s", want, joined)
		}
	}

	if d, tot, ok := parseBabelDOCProgress("Translating 12/40 pages"); !ok || d != 12 || tot != 40 {
		t.Errorf("parseBabelDOCProgress frac = (%d, %d, %v)", d, tot, ok)
	}
	if d, tot, ok := parseBabelDOCProgress("Layout analysis 75%"); !ok || d != 75 || tot != 100 {
		t.Errorf("parseBabelDOCProgress pct = (%d, %d, %v)", d, tot, ok)
	}

	tmp := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmp, "paper.no_watermark.zh.mono.pdf"), []byte("%PDF-1.4"), 0o644)
	_ = os.WriteFile(filepath.Join(tmp, "paper.no_watermark.zh.dual.pdf"), []byte("%PDF-1.4"), 0o644)
	mono, dual := findBabelDOCOutputs(tmp)
	if filepath.Base(mono) != "paper.no_watermark.zh.mono.pdf" || filepath.Base(dual) != "paper.no_watermark.zh.dual.pdf" {
		t.Fatalf("findBabelDOCOutputs = (%q, %q)", mono, dual)
	}
}

type fakeDocLayoutDetector struct {
	boxes []LayoutBox
}

func (f *fakeDocLayoutDetector) Detect(_ *image.RGBA, _, _ float64) ([]LayoutBox, error) {
	return f.boxes, nil
}
func (f *fakeDocLayoutDetector) Close() {}

func TestDocLayoutPreprocessDecodeAndModelMgr(t *testing.T) {
	// 1. Verify letterbox preprocessing produces [1,3,1024,1024] with 114/255 padding.
	img := image.NewRGBA(image.Rect(0, 0, 512, 1024))
	for y := 0; y < 1024; y++ {
		for x := 0; x < 512; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 255, G: 0, B: 128, A: 255})
		}
	}
	tensor, gain, padX, padY := preprocessDocLayout(img, 1024)
	if len(tensor) != 3*1024*1024 {
		t.Fatalf("tensor len = %d, want %d", len(tensor), 3*1024*1024)
	}
	if gain != 1.0 || padX != 256 || padY != 0 {
		t.Fatalf("letterbox params = (gain=%.2f, padX=%.1f, padY=%.1f), want (1.0, 256, 0)", gain, padX, padY)
	}
	// Left padded region should equal 114/255; center pixel should equal R=1.0, G=0.0.
	if diff := tensor[0] - float32(docLayoutPadColor); diff < -0.001 || diff > 0.001 {
		t.Fatalf("pad pixel = %f, want %f", tensor[0], docLayoutPadColor)
	}
	centerIdx := 512*1024 + 512
	if tensor[centerIdx] < 0.99 || tensor[1024*1024+centerIdx] > 0.01 {
		t.Fatalf("center RGB = (%f, %f), want (~1, ~0)", tensor[centerIdx], tensor[1024*1024+centerIdx])
	}

	// 2. Verify YOLOv10 [1,N,6] output decoding maps boxes accurately to PDF points.
	rawOut := []float32{
		// Detection 1: isolate_formula (class 8), conf 0.91
		356, 200, 656, 300, 0.91, 8,
		// Detection 2: low-confidence noise (filtered out)
		300, 100, 400, 200, 0.12, 1,
	}
	boxes := decodeDocLayoutOutput(rawOut, []int64{1, 2, 6}, 512, 1024, 612, 792, gain, padX, padY, 0.25)
	if len(boxes) != 1 || boxes[0].Class != ClassIsolateFormula {
		t.Fatalf("decoded boxes = %+v, want 1 isolate_formula box", boxes)
	}
	if !boxes[0].Class.Protected(false) {
		t.Fatal("isolate_formula must be protected")
	}

	// 3. Verify DocLayout-YOLO guidance protects overlapping blocks during pure-Go translation.
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "guided.pdf")
	if err := os.WriteFile(inPath, makeSampleAcademicPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	var seen []string
	res, err := TranslatePDF(context.Background(), Options{
		InputPath: inPath,
		OutputDir: filepath.Join(tmp, "out"),
		Engine:    EngineGo,
		Mode:      OutputMono,
		To:        "zh-CN",
		// Mark the top title/first paragraph region as Figure so DocLayout protects it.
		LayoutDetector: &fakeDocLayoutDetector{
			boxes: []LayoutBox{
				{Bounds: geom.Rect{X0: 0, Y0: 0, X1: 612, Y1: 140}, Conf: 0.95, Class: ClassFigure},
			},
		},
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			seen = append(seen, text)
			return "译文：" + text, nil
		},
	})
	if err != nil {
		t.Fatalf("TranslatePDF with LayoutDetector failed: %v", err)
	}
	if !res.UsedDocLayout {
		t.Fatal("expected res.UsedDocLayout=true")
	}
	for _, s := range seen {
		if strings.Contains(s, "Attention Is All You Need") || strings.Contains(s, "dominant sequence") {
			t.Errorf("DocLayout-protected figure block should not be translated, got: %q", s)
		}
	}

	// 4. Verify modelmgr download + SHA-256 verification + removal works for DocLayout-YOLO pack.
	fakeModel := []byte("fake-doclayout-yolo-onnx-model-bytes")
	sum := sha256.Sum256(fakeModel)
	sumHex := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(fakeModel)
	}))
	defer srv.Close()

	pack := DocLayoutPacks()[0]
	pack.Files[0].Bytes = int64(len(fakeModel))
	pack.Files[0].SHA256 = sumHex
	pack.Files[0].URLs = []string{srv.URL + "/doclayout.onnx"}

	mgr := NewEnvManager(t.TempDir())
	mgr.layoutMgr = modelmgr.NewWithPacks(mgr.ModelRoot(), []modelmgr.Pack{pack})
	st, err := mgr.DownloadLayoutModel(context.Background(), modelmgr.DownloadOptions{Client: srv.Client()})
	if err != nil {
		t.Fatalf("DownloadLayoutModel: %v", err)
	}
	if st.Status != modelmgr.StatusInstalled || st.Files[docLayoutFileName] == "" {
		t.Fatalf("unexpected pack state: %+v", st)
	}
	if !mgr.Status().LayoutModelReady {
		t.Fatal("expected LayoutModelReady=true after download")
	}
	if err := mgr.RemoveLayoutModel(); err != nil {
		t.Fatalf("RemoveLayoutModel: %v", err)
	}
	if mgr.Status().LayoutModelReady {
		t.Fatal("expected LayoutModelReady=false after removal")
	}
}

func TestRunBabelDOCWithFakeCLIAndBridge(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell script mock")
	}
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "paper.pdf")
	_ = os.WriteFile(inPath, makeSampleAcademicPDF(t), 0o644)

	// Fake babeldoc CLI that calls the ephemeral loopback OpenAI bridge and writes a dual PDF.
	fakeBin := filepath.Join(tmp, "babeldoc")
	script := `#!/bin/sh
OUT=""
URL=""
CFG=""
while [ $# -gt 0 ]; do
  case "$1" in
    --output) OUT="$2"; shift 2;;
    --openai-base-url) URL="$2"; shift 2;;
    --config) CFG="$2"; shift 2;;
    *) shift;;
  esac
done
KEY=$(sed -n 's/^openai-api-key = "\(.*\)"/\1/p' "$CFG")
echo "Translating 1/2 pages"
curl -sf -X POST "$URL/chat/completions" \
  -H "Authorization: Bearer $KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"test","messages":[{"role":"user","content":"Source Text:\nHello"}]}' >/dev/null || exit 11
echo "Translating 2/2 pages"
cp "` + inPath + `" "$OUT/paper.no_watermark.zh.dual.pdf"
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(tmp, "out")
	var calledBridge bool
	var progressHits int
	res, err := TranslatePDF(context.Background(), Options{
		InputPath: inPath,
		OutputDir: outDir,
		Engine:    EngineBabelDOC,
		Mode:      OutputDual,
		To:        "zh-CN",
		Terms:     []TermEntry{{Src: "Transformer", Dst: "变换器"}},
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			calledBridge = true
			return "你好:" + text, nil
		},
		Progress: func(p Progress) {
			if p.Total > 0 {
				progressHits++
			}
		},
	}, BabelDOCOptions{BinaryPath: fakeBin})
	if err != nil {
		t.Fatalf("TranslatePDF(babeldoc) failed: %v", err)
	}
	if res.Engine != EngineBabelDOC || res.DualPath == "" {
		t.Fatalf("unexpected babeldoc result: %+v", res)
	}
	if !calledBridge {
		t.Fatal("expected fake babeldoc to call ephemeral OpenAI bridge")
	}
	if progressHits == 0 {
		t.Fatal("expected parsed progress callbacks")
	}
}

func TestGoEngineFormulaProtectionAndVisualPixels(t *testing.T) {
	tmp := t.TempDir()
	inPath := filepath.Join(tmp, "formula.pdf")
	if err := os.WriteFile(inPath, makeSampleAcademicPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(tmp, "out")

	var seenMu sync.Mutex
	var seenInputs []string
	res, err := TranslatePDF(context.Background(), Options{
		InputPath: inPath,
		OutputDir: outDir,
		Engine:    EngineGo,
		Mode:      OutputMono,
		To:        "zh-CN",
		Translator: func(_ context.Context, text, _, _ string) (string, error) {
			seenMu.Lock()
			seenInputs = append(seenInputs, text)
			seenMu.Unlock()
			return "中文译文测试段落内容，用于验证保版式 PDF 排版渲染。", nil
		},
	})
	if err != nil {
		t.Fatalf("TranslatePDF: %v", err)
	}
	for _, s := range seenInputs {
		if strings.Contains(s, "a + b = c") {
			t.Errorf("display math equation should have been protected, but was sent to translator: %q", s)
		}
		if strings.TrimSpace(s) == "(1)" || strings.TrimSpace(s) == "1" {
			t.Errorf("equation/page number should have been protected, but was sent to translator: %q", s)
		}
	}

	// Render mono PDF and verify non-white ink pixels actually rendered on the page.
	doc, err := pdf.OpenFile(res.MonoPath, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	p, _ := doc.Page(0)
	img := image.NewRGBA(image.Rect(0, 0, 612, 792))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 255, 255, 255, 255
	}
	if err := p.Render(context.Background(), img, pdf.RenderOptions{Scale: 1.0}); err != nil {
		t.Fatalf("render mono PDF at 1x: %v", err)
	}
	darkPixels := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] < 120 && img.Pix[i+1] < 120 && img.Pix[i+2] < 120 {
			darkPixels++
		}
	}
	if darkPixels < 500 {
		t.Fatalf("expected rendered text ink pixels >= 500, got %d", darkPixels)
	}
}

