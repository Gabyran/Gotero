package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/pdf2zh"
)

func makeAppTestPDF(t *testing.T) []byte {
	t.Helper()
	stream := "BT\n/F1 12 Tf\n72 720 Td\n(Layout preserving PDF translation works out of the box in Gotero.) Tj\nET"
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

func TestSettingsPDF2ZHRenderAndBilingualI18n(t *testing.T) {
	a := prefsTestApp(t)
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }
	a.set.pane = panePlugins
	a.set.plug = builtinPluginKey("pdf2zh")

	tt := ui.NewTester(a.settingsView, 760, 760)
	settle(tt, 2)

	for _, want := range []string{
		"保版式翻译 PDF",
		"建议下载 DocLayout-YOLO 版面与公式识别模型（71.8 MB）",
		"下载模型",
		"DocLayout-YOLO ONNX",
		"导出与翻译", "目标语言", "默认输出", "双语版式", "并发数", "自动挂回条目附件",
	} {
		if !tt.HasText(want) {
			t.Errorf("settingsPDF2ZH missing text %q in %v", want, tt.Texts())
		}
	}

	// Verify English i18n overlay renders translated strings cleanly.
	prev := i18n.Current()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })
	a.pdf2zhSet.engineChoice = ""
	a.pdf2zhSet.modeChoice = ""
	a.pdf2zhSet.layoutChoice = ""
	a.pdf2zhSet.toChoice = ""
	settle(tt, 2)
	for _, want := range []string{"Download Model", "Export & Translation"} {
		if !tt.HasText(want) {
			t.Errorf("settingsPDF2ZH (en-US) missing text %q in %v", want, tt.Texts())
		}
	}
}

func TestPDF2ZHDialogAndAutoAttachFlow(t *testing.T) {
	a := prefsTestApp(t)
	a.pdf2zhJobs = map[string]*pdf2zhJob{}
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }

	// Seed a library item + original PDF attachment.
	itemID, err := a.st.CreateItem("journalArticle", 0)
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	srcPDF := filepath.Join(t.TempDir(), "paper.pdf")
	origBytes := makeAppTestPDF(t)
	if err := os.WriteFile(srcPDF, origBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	attID, err := a.st.AddAttachment(itemID, srcPDF, false)
	if err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}

	if !a.canPDF2ZH([]int64{itemID}) {
		t.Fatal("expected canPDF2ZH=true for item with PDF attachment")
	}

	// Open and render modal dialog via ui.NewTester (should prompt ONNX model download).
	a.openPDF2ZHDialog([]int64{itemID})
	if !a.pdf2zhDlg.open || len(a.pdf2zhDlg.files) != 1 {
		t.Fatalf("openPDF2ZHDialog state = %+v", a.pdf2zhDlg)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.pdf2zhDialog(c) }, 640, 560)
	settle(tt, 2)
	for _, want := range []string{"保版式翻译 PDF（pdf2zh）", "下载模型", "输出", "开始翻译"} {
		if !tt.HasText(want) {
			t.Errorf("pdf2zhDialog missing text %q in %v", want, tt.Texts())
		}
	}

	// Run end-to-end pure-Go translation and verify new child attachment is added
	// while original PDF stays intact.
	prevHook := pdf2zhTranslateHook
	pdf2zhTranslateHook = func(_ context.Context, text, _, _ string) (string, error) {
		return "Gotero 开箱即用的保版式 PDF 翻译。", nil
	}
	t.Cleanup(func() { pdf2zhTranslateHook = prevHook })

	f := a.pdf2zhDlg.files[0]
	a.startPDF2ZH(attID, itemID, f.key, f.path, pdf2zh.EngineGo, pdf2zh.OutputDual, pdf2zh.DualSideBySide, "")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		for _, fn := range q {
			fn()
		}
		job := a.pdf2zhJobs[f.key]
		if job != nil && job.state != pdf2zhRunning {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	job := a.pdf2zhJobs[f.key]
	if job == nil || job.state != pdf2zhFinished {
		t.Fatalf("pdf2zh job did not finish cleanly: %+v", job)
	}
	if job.attachedID == 0 {
		t.Fatalf("expected generated dual PDF to be attached to item %d", itemID)
	}

	d, err := a.st.Detail(itemID)
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if len(d.Attachments) != 2 {
		t.Fatalf("expected 2 attachments (original + translated dual), got %d", len(d.Attachments))
	}
	foundDual := false
	for _, att := range d.Attachments {
		if strings.Contains(strings.ToLower(att.Title), ".dual.pdf") {
			foundDual = true
		}
	}
	if !foundDual {
		t.Fatalf("expected translated .dual.pdf attachment in %+v", d.Attachments)
	}
}
