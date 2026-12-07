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

	s "github.com/egoist/mygo/style"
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
	a := newV1App(t)
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }

	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(func() {
					a.settingsPDF2ZHLayoutCard()
					a.settingsPDF2ZHExportCard()
				})
			})
		})
	}, 820, 1400)
	tt.Frame()

	for _, want := range []string{
		"版面与公式识别",
		"DocLayout-YOLO ONNX",
		"下载模型（71.8 MB）",
		"导出原版排版 PDF", "默认输出", "双语版式", "自动挂回条目附件", "导出时翻译表格文字",
	} {
		if !tt.HasText(want) {
			t.Errorf("unified bilingual settings missing text %q in %v", want, tt.Texts())
		}
	}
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

	prev := i18n.Current()
	i18n.SetLocale(i18n.EnUS)
	bumpRev(a.sig().langRev)
	t.Cleanup(func() { i18n.SetLocale(prev) })
	tt.Frame()
	for _, want := range []string{"Layout & Formula Recognition", "Download Model (71.8 MB)", "Export Layout-Preserving PDF"} {
		if !tt.HasText(want) {
			t.Errorf("unified bilingual settings (en-US) missing text %q in %v", want, tt.Texts())
		}
	}
}

func TestPDF2ZHDialogAndAutoAttachFlow(t *testing.T) {
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a.pdf2zhJobs = map[string]*pdf2zhJob{}
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }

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

	a.openPDF2ZHDialog([]int64{itemID})
	if !a.pdf2zhDlg.open || len(a.pdf2zhDlg.files) != 1 {
		t.Fatalf("openPDF2ZHDialog did not open pdf2zhDialog: open=%v files=%d", a.pdf2zhDlg.open, len(a.pdf2zhDlg.files))
	}

	tt := newV1Tester(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.pdf2zhDialog)
	}, 640, 560)
	tt.Frame()
	for _, want := range []string{"PDF 全文翻译", "下载模型", "输出", "开始翻译"} {
		if !tt.HasText(want) {
			t.Errorf("pdf2zhDialog missing text %q in %v", want, tt.Texts())
		}
	}

	prevHook := pdf2zhTranslateHook
	pdf2zhTranslateHook = func(_ context.Context, text, _, _ string) (string, error) {
		return "Gotero 开箱即用的 PDF 全文翻译。", nil
	}
	t.Cleanup(func() { pdf2zhTranslateHook = prevHook })

	f := a.pdf2zhDlg.files[0]
	a.startPDF2ZH(attID, itemID, f.key, f.path, pdf2zh.EngineGo, pdf2zh.OutputDual, pdf2zh.DualSideBySide, "")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainV1UI(a)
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

	stripTT := newV1Tester(t, func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			a.pdf2zhStripForKey(f.key)
		})
	}, 640, 80)
	stripTT.Frame()
	if !stripTT.HasText("打开译文") {
		t.Fatalf("strip missing 打开译文 button: %v", stripTT.Texts())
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

	sc := pdf2zh.OpenSharedCache(a.dir)
	if got, ok := sc.GetTranslation("Layout preserving PDF translation works out of the box in Gotero.", a.pdf2zhTarget()); !ok || got != "Gotero 开箱即用的 PDF 全文翻译。" {
		t.Fatalf("expected shared cache write-back after PDF export, got ok=%v text=%q", ok, got)
	}
}

func TestSettingsPDF2ZHScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_PDF2ZH_SHOTS") == "" {
		t.Skip("set GOTERO_PDF2ZH_SHOTS=1 to write PDF2ZH verification screenshots")
	}
	a := newV1App(t)
	mgr := pdf2zh.NewEnvManager(t.TempDir())
	a.pdf2zhSet.envMgrFn = func() *pdf2zh.EnvManager { return mgr }

	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(8)).Children(func() {
					a.settingsPDF2ZHLayoutCard()
					a.settingsPDF2ZHExportCard()
				})
			})
		})
	}, 860, 1460)
	tt.Frame()
	f, err := os.Create(filepath.Join(outDir, "bilingual_unified_settings_light.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
