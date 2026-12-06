package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/pdf2zh"
)

func makeCLITestPDF(t *testing.T) []byte {
	t.Helper()
	stream := "BT\n/F1 12 Tf\n72 720 Td\n(Neural machine translation improves scientific reading efficiency.) Tj\nET"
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

func TestCLIPDF2ZHStatusAndTranslate(t *testing.T) {
	dataDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	e := &env{
		DataDir: dataDir,
		Stdout:  &stdout,
		Stderr:  &stderr,
		Ctx:     context.Background(),
	}

	// 1. status --json
	handled, code := run([]string{"pdf2zh", "status", "--json"}, e)
	if !handled || code != 0 {
		t.Fatalf("pdf2zh status failed: handled=%v code=%d stderr=%s", handled, code, stderr.String())
	}
	var st pdf2zh.EnvStatus
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatalf("decode status json: %v (%s)", err, stdout.String())
	}
	if !st.GoEngineReady {
		t.Fatalf("expected GoEngineReady=true, got %+v", st)
	}

	// 2. translate --engine=go --mode=both --json
	inPDF := filepath.Join(dataDir, "sample.pdf")
	if err := os.WriteFile(inPDF, makeCLITestPDF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dataDir, "out")

	prevHook := pdf2zhTranslatorHook
	pdf2zhTranslatorHook = func(_ context.Context, text, _, _ string) (string, error) {
		return "神经机器翻译提升了科研阅读效率。", nil
	}
	t.Cleanup(func() { pdf2zhTranslatorHook = prevHook })

	stdout.Reset()
	stderr.Reset()
	handled, code = run([]string{"pdf2zh", "translate", inPDF, "--engine", "go", "--mode", "both", "--out", outDir, "--json"}, e)
	if !handled || code != 0 {
		t.Fatalf("pdf2zh translate failed: handled=%v code=%d stderr=%s", handled, code, stderr.String())
	}
	var res pdf2zh.Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("decode result json: %v (%s)", err, stdout.String())
	}
	if res.Engine != pdf2zh.EngineGo || res.MonoPath == "" || res.DualPath == "" {
		t.Fatalf("unexpected translate result: %+v", res)
	}
	if !strings.HasSuffix(res.DualPath, ".dual.pdf") || !strings.HasSuffix(res.MonoPath, ".mono.pdf") {
		t.Fatalf("unexpected output filenames: %+v", res)
	}
	if _, err := os.Stat(res.MonoPath); err != nil {
		t.Fatalf("mono pdf missing: %v", err)
	}
	if _, err := os.Stat(res.DualPath); err != nil {
		t.Fatalf("dual pdf missing: %v", err)
	}
}
