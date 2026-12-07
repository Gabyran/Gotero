//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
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
	// Deep integration: pdf2zh is unified inside the "双语对照" plugin page.
	if _, exists := findBuiltinPlugin("pdf2zh"); exists {
		t.Fatal("pdf2zh should be merged into bilingual builtin plugin, not listed separately")
	}
	a.set.pane = panePlugins
	a.set.plug = builtinPluginKey("bilingual")

	tt := ui.NewTester(a.settingsView, 820, 1400)
	settle(tt, 2)

	for _, want := range []string{
		"双语对照",
		"怎么翻",
		"版面与公式识别",
		"DocLayout-YOLO ONNX",
		"下载模型（71.8 MB）",
		"导出原版排版 PDF", "默认输出", "双语版式", "自动挂回条目附件", "导出时翻译表格文字",
	} {
		if !tt.HasText(want) {
			t.Errorf("unified bilingual settings missing text %q in %v", want, tt.Texts())
		}
	}
	// Ensure no duplicate download prompt banner appears above the model settings card.
	if tt.HasText("建议下载 DocLayout-YOLO 版面与公式识别模型（71.8 MB）") {
		t.Errorf("unified bilingual settings should not render duplicate model prompt banner; got %v", tt.Texts())
	}
	dlButtons := 0
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.Contains(info.Name, "下载模型") {
			dlButtons++
		}
	}
	if dlButtons != 1 {
		t.Errorf("unified bilingual settings download button count = %d, want 1", dlButtons)
	}

	// Verify English i18n overlay renders translated strings cleanly.
	prev := i18n.Current()
	i18n.SetLocale(i18n.EnUS)
	t.Cleanup(func() { i18n.SetLocale(prev) })
	a.pdf2zhSet.engineChoice = ""
	a.pdf2zhSet.modeChoice = ""
	a.pdf2zhSet.layoutChoice = ""
	a.bi.fromChoice = ""
	a.bi.toChoice = ""
	settle(tt, 2)
	for _, want := range []string{"Layout & Formula Recognition", "Download Model (71.8 MB)", "Export Layout-Preserving PDF"} {
		if !tt.HasText(want) {
			t.Errorf("unified bilingual settings (en-US) missing text %q in %v", want, tt.Texts())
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

	// Verify reader toolbar exposes the "导出 PDF" button right next to 原版/阅读/双语
	// and clicking it opens pdf2zhDialog for the active PDF attachment.
	tab := &readerTab{att: attID, key: "TABKEY", title: "paper.pdf", r: &nativeReader{}}
	segTT := ui.NewTester(func(c *ui.Context) { a.biSegment(c, tab) }, 460, 60)
	segTT.Frame()
	if !segTT.HasText("导出 PDF") {
		t.Fatalf("reader toolbar missing 导出 PDF button: %v", segTT.Texts())
	}
	if err := segTT.Click("导出双语 PDF"); err != nil {
		t.Fatalf("click 导出双语 PDF: %v", err)
	}
	segTT.Frame()
	if !a.pdf2zhDlg.open || len(a.pdf2zhDlg.files) != 1 {
		t.Fatalf("toolbar export click did not open pdf2zhDialog: %+v", a.pdf2zhDlg)
	}

	// Render modal dialog via ui.NewTester (should prompt ONNX model download).
	tt := ui.NewTester(func(c *ui.Context) { a.pdf2zhDialog(c) }, 640, 560)
	settle(tt, 2)
	for _, want := range []string{"PDF 全文翻译", "下载模型", "输出", "开始翻译"} {
		if !tt.HasText(want) {
			t.Errorf("pdf2zhDialog missing text %q in %v", want, tt.Texts())
		}
	}

	// Run end-to-end pure-Go translation and verify:
	// 1. New dual PDF child attachment is added while original PDF stays intact.
	// 2. Translation is written back into bilingual store & shared cache.
	prevHook := pdf2zhTranslateHook
	pdf2zhTranslateHook = func(_ context.Context, text, _, _ string) (string, error) {
		return "Gotero 开箱即用的 PDF 全文翻译。", nil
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

	// Verify translation was persisted into shared cache for immersive bilingual reuse.
	sc := pdf2zh.OpenSharedCache(a.dir)
	if got, ok := sc.GetTranslation("Layout preserving PDF translation works out of the box in Gotero.", a.pdf2zhTarget()); !ok || got != "Gotero 开箱即用的 PDF 全文翻译。" {
		t.Fatalf("expected shared cache write-back after PDF export, got ok=%v text=%q", ok, got)
	}
}

func TestSettingsPDF2ZHScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_PDF2ZH_SHOTS") == "" {
		t.Skip("set GOTERO_PDF2ZH_SHOTS=1 to write PDF2ZH verification screenshots")
	}
	a := prefsTestApp(t)
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }
	a.set.pane = panePlugins
	a.set.plug = builtinPluginKey("bilingual")

	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, view func(*ui.Context), w, h int, dark bool) {
		tt := ui.NewTester(view, w, h)
		tt.SetDark(dark)
		settle(tt, 3)
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	save("bilingual_unified_settings_light.png", a.settingsView, 860, 1460, false)
	tab := &readerTab{att: 1, key: "TAB1", title: "Attention Is All You Need.pdf", r: &nativeReader{}}
	save("bilingual_toolbar_light.png", func(c *ui.Context) {
		ui.Row(c).Fill().Padding(10, 14).AlignItems(ui.Center).Background(c.Theme().Background).Children(func() {
			a.biSegment(c, tab)
		})
	}, 420, 64, false)
}
