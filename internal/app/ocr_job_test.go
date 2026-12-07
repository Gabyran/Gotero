//go:build mygo_v0_pending

package app

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/ocr"
	"gotero/internal/pdf"
	"gotero/internal/pdf/pdfengine"
)

func ocrSetRecognize(t *testing.T, fn func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error)) {
	t.Helper()
	old := ocrRecognizeFn
	ocrRecognizeFn = fn
	t.Cleanup(func() { ocrRecognizeFn = old })
}

func ocrSetAvailable(t *testing.T, fn func() bool) {
	t.Helper()
	old := ocrAvailableFn
	ocrAvailableFn = fn
	t.Cleanup(func() { ocrAvailableFn = old })
}

func ocrTempPDF(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("..", "reader", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func ocrTestApp(t *testing.T, name string) (*App, string, int64, string) {
	t.Helper()
	a, _ := freshApp(t)
	path := ocrTempPDF(t, name)
	book := addBook(t, a, "La ciudad letrada", "Rama", "1984")
	att := addRelativeAttachment(t, a, book, "application/pdf", path)
	key, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	return a, path, att, key
}

func ocrAddPDF(t *testing.T, a *App, parent connector.Item, title, path string) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parent.Key,
		Title:       title,
		LinkMode:    "linked_file",
		ContentType: "application/pdf",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return savedItemID(t, a, saved[0].Key)
}

func ocrTestReader(t *testing.T, a *App, att int64, key, path string) *nativeReader {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, info.Size())
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         key,
		Title:       filepath.Base(path),
		Author:      "Gabi",
		Store:       a.st,
		ViewState:   a.st,
		LibraryID:   1,
		LibraryType: "user",
		SharedLimit: true,
		Notes:       a.st,
		App:         a,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
	})
	t.Cleanup(func() {
		r.close()
		f.Close()
	})
	r.dispose = func() { f.Close() }
	tab := &readerTab{att: att, key: key, title: filepath.Base(path), r: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab
	return r
}

func ocrWait(t *testing.T, a *App, key string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		a.settle()
		if j, ok := a.ocrJobs[key]; !ok || j.state != ocrRunning {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("OCR job did not finish")
}

func ocrPageText(t *testing.T, path string) string {
	t.Helper()
	doc, err := pdf.OpenFile(path, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	var b strings.Builder
	for i := 0; i < doc.NumPages(); i++ {
		p, err := doc.Page(i)
		if err != nil {
			t.Fatal(err)
		}
		tp, err := p.TextPage(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range tp.Chars {
			if !c.Ignorable {
				b.WriteString(c.Text)
			}
		}
	}
	return b.String()
}

func ocrLines() []ocr.Line {
	return []ocr.Line{{Text: "hola mundo", Bounds: image.Rect(10, 10, 120, 24)}}
}

func TestOCRReplacesFileAndReloadsReader(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return ocrLines(), nil
	})
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 2)
	if !r.ocrChecked || !r.ocrScanned {
		t.Fatalf("scanned detection checked=%v scanned=%v", r.ocrChecked, r.ocrScanned)
	}
	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)
	job, ok := a.ocrJobs[key]
	if !ok || job.state != ocrFinished {
		t.Fatalf("job = %+v", job)
	}
	if job.ocrPages != 1 || job.skipped != 0 || job.msg != "" {
		t.Fatalf("job = %+v", job)
	}
	if got := ocrPageText(t, path); !strings.Contains(got, "hola") {
		t.Fatalf("text layer = %q", got)
	}
	if r.ocrScanned {
		t.Fatal("reader still marked as scanned")
	}
	settle(tt, 3)
	if !tt.HasText("识别完成：1 页写入了文字") {
		t.Fatalf("strip = %v", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if _, ok := a.ocrJobs[key]; ok {
		t.Fatal("finished job not dismissed")
	}
	if tt.HasText("识别完成：1 页写入了文字") {
		t.Fatal("strip still shown")
	}
}

func TestOCRCancelLeavesFileUntouched(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 2)
	a.startOCR(att, key, path, nil)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("OCR did not start")
	}
	settle(tt, 2)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	ocrWait(t, a, key)
	job := a.ocrJobs[key]
	if job == nil || job.state != ocrFailed || job.msg != ocrFailMsg {
		t.Fatalf("job = %+v", job)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("cancel changed the file")
	}
	settle(tt, 2)
	if !tt.HasText(ocrFailMsg) || !tt.HasText("重试") {
		t.Fatalf("strip = %v", tt.Texts())
	}
}

func TestOCRFileChangedDuringRunIsNotWritten(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	ocrTestReader(t, a, att, key, path)
	changed := []byte("%PDF-1.4 cambiado")
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		if err := os.WriteFile(path, changed, 0o644); err != nil {
			return nil, err
		}
		return ocrLines(), nil
	})
	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)
	job := a.ocrJobs[key]
	if job == nil || job.state != ocrFailed || job.msg != ocrChangedMsg {
		t.Fatalf("job = %+v", job)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(changed) {
		t.Fatal("OCR wrote over a file changed during the run")
	}
}

func TestOCRNoRecognizedTextWritesNothing(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	ocrTestReader(t, a, att, key, path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return nil, nil
	})
	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)
	job := a.ocrJobs[key]
	if job == nil || job.state != ocrFinished || job.ocrPages != 0 {
		t.Fatalf("job = %+v", job)
	}
	if got := ocrDoneText(job); got != "没有需要识别的页面，都已经有文字了" {
		t.Fatalf("text = %q", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("file rewritten without OCR data")
	}
}

func TestParsePageRange(t *testing.T) {
	cases := []struct {
		in    string
		pages int
		want  []int
		bad   bool
	}{
		{"1,3-5", 10, []int{0, 2, 3, 4}, false},
		{" 1 , 3 - 5 ", 10, []int{0, 2, 3, 4}, false},
		{"7", 7, []int{6}, false},
		{"1-1", 3, []int{0}, false},
		{"", 10, nil, true},
		{"0", 10, nil, true},
		{"3-1", 10, nil, true},
		{"11", 10, nil, true},
		{"9-11", 10, nil, true},
		{"1,,2", 10, nil, true},
		{"a", 10, nil, true},
	}
	for _, c := range cases {
		got, err := parsePageRange(c.in, c.pages)
		if c.bad {
			if err == nil {
				t.Fatalf("parsePageRange(%q, %d) = %v, want error", c.in, c.pages, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("parsePageRange(%q, %d): %v", c.in, c.pages, err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("parsePageRange(%q, %d) = %v, want %v", c.in, c.pages, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("parsePageRange(%q, %d) = %v, want %v", c.in, c.pages, got, c.want)
			}
		}
	}
}

func TestOCRScannedDetectionAndHint(t *testing.T) {
	if !ocr.Available() {
		t.Skip("system OCR unavailable")
	}
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 3)
	if !r.ocrChecked || !r.ocrScanned {
		t.Fatalf("checked=%v scanned=%v", r.ocrChecked, r.ocrScanned)
	}
	if !tt.HasText(ocrHintMsg) || !tt.HasText("识别文字") {
		t.Fatalf("hint = %v", tt.Texts())
	}
	box, ok := tt.Find("文字识别")
	if !ok {
		t.Fatal("strip not found")
	}
	if box.H != 36 || box.W < 800 || box.Y > 100 {
		t.Fatalf("strip box = %+v", box)
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !r.ocrHintClosed {
		t.Fatal("hint not closed")
	}
	if got := a.st.Pref(ocrHintPrefPrefix+key, ""); got != "1" {
		t.Fatalf("pref = %q", got)
	}
	if tt.HasText(ocrHintMsg) {
		t.Fatal("hint still shown after close")
	}
}

func TestOCRTextPDFIsNotScanned(t *testing.T) {
	if !ocr.Available() {
		t.Skip("system OCR unavailable")
	}
	a, path, att, key := ocrTestApp(t, "zh.pdf")
	r := ocrTestReader(t, a, att, key, path)
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 3)
	if !r.ocrChecked {
		t.Fatal("scanned check did not run")
	}
	if r.ocrScanned {
		t.Fatal("text PDF taken for a scan")
	}
	if tt.HasText(ocrHintMsg) {
		t.Fatal("hint shown for a text PDF")
	}
}

func TestOCRKeepsRunningAfterReaderCloses(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	ocrTestReader(t, a, att, key, path)
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		return ocrLines(), nil
	})
	a.startOCR(att, key, path, nil)
	first := a.ocrJobs[key]
	a.startOCR(att, key, path, nil)
	if a.ocrJobs[key] != first {
		t.Fatal("second start replaced the running job")
	}
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("OCR did not start")
	}
	a.closeAllTabs()
	close(release)
	ocrWait(t, a, key)
	if _, ok := a.ocrJobs[key]; ok {
		t.Fatal("job kept after completing without a reader")
	}
	if !strings.Contains(a.status, "识别完成：1 页写入了文字") {
		t.Fatalf("status = %q", a.status)
	}
	if got := ocrPageText(t, path); !strings.Contains(got, "hola") {
		t.Fatalf("text layer = %q", got)
	}
	if has, err := a.st.HasFullText(att); err != nil || !has {
		t.Fatalf("fulltext_doc not populated after background OCR: has=%v err=%v", has, err)
	}
}
func TestOCRDialogListsPDFsAndValidatesRange(t *testing.T) {
	if !ocr.Available() {
		t.Skip("system OCR unavailable")
	}
	a, _ := freshApp(t)
	book := addBook(t, a, "Dos PDF", "Rama", "1984")
	scan := ocrTempPDF(t, "scanned.pdf")
	ocrAddPDF(t, a, book, "Escaneado", scan)
	text := ocrTempPDF(t, "zh.pdf")
	ocrAddPDF(t, a, book, "Con texto", text)
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return ocrLines(), nil
	})
	a.openOCRDialog([]int64{savedItemID(t, a, book.Key)})
	d := &a.ocrDlg
	if !d.open || len(d.files) != 2 || !d.all || d.pages != 1 {
		t.Fatalf("dialog = %+v", d)
	}
	tt := ui.NewTester(func(c *ui.Context) { a.ocrDialog(c) }, 800, 600)
	settle(tt, 2)
	for _, want := range []string{"识别文字", ocrHelpMsg, ocrNoteMsg, "Escaneado", "Con texto", "全部页面（1 页）", "页面范围", "取消", "开始识别"} {
		if !tt.HasText(want) {
			t.Fatalf("dialog lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Con texto"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if d.sel != 1 || d.pages != 3 {
		t.Fatalf("selection = %d pages = %d", d.sel, d.pages)
	}
	d.all, d.rangeText = false, "9-11"
	settle(tt, 2)
	if !tt.HasText("页码范围不对（共 3 页）") {
		t.Fatalf("no range error: %v", tt.Texts())
	}
	if err := tt.Click("开始识别"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if _, ok := a.ocrJobs[d.files[1].key]; ok {
		t.Fatal("started with an invalid range")
	}
	d.sel, d.rangeText = 0, "1"
	settle(tt, 2)
	if tt.HasText("页码范围不对（共 3 页）") {
		t.Fatal("range error not cleared")
	}
	if err := tt.Click("开始识别"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	job := a.ocrJobs[d.files[0].key]
	if job == nil || len(job.pages) != 1 || job.pages[0] != 0 {
		t.Fatalf("job = %+v", job)
	}
	if d.open {
		t.Fatal("dialog stayed open")
	}
	ocrWait(t, a, d.files[0].key)
	if !strings.Contains(ocrPageText(t, scan), "hola") {
		t.Fatal("dialog run did not write the text layer")
	}
}

func TestOCRDialogCancelCloses(t *testing.T) {
	a, _, att, _ := ocrTestApp(t, "scanned.pdf")
	a.openOCRDialog([]int64{att})
	tt := ui.NewTester(func(c *ui.Context) { a.ocrDialog(c) }, 800, 600)
	settle(tt, 2)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if a.ocrDlg.open {
		t.Fatal("dialog stayed open")
	}
}

func TestItemMenuOCR(t *testing.T) {
	if !ocr.Available() {
		t.Skip("system OCR unavailable")
	}
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	texts := f.tt.Texts()
	j := menuTextIndex(texts, "文字与翻译")
	openSubmenu(f.tt, "文字与翻译")
	if !f.tt.HasText("识别文字（OCR）…") {
		t.Fatalf("menu lacks OCR: %v", f.tt.Texts())
	}
	if j < 0 {
		t.Fatalf("menu lacks 文字与翻译: %v", texts)
	}
	f.click("识别文字（OCR）…")
	f.tt.Frame()
	f.tt.Frame()
	if !f.a.ocrDlg.open || len(f.a.ocrDlg.files) != 1 {
		t.Fatalf("dialog not opened: %+v", f.a.ocrDlg)
	}
	f.a.ocrDlg.open = false
	f.tt.Frame()
	f.click("Bajo la niebla")
	f.rightClick("Bajo la niebla")
	if f.tt.HasText("识别文字（OCR）…") {
		t.Fatalf("OCR shown without a PDF: %v", f.tt.Texts())
	}
}

func TestOCRPageCharsCountsRunes(t *testing.T) {
	cases := []struct {
		in   []string
		want int
	}{
		{[]string{"印章文字七个字"}, 7},
		{[]string{" a b\n", "中 文"}, 4},
		{nil, 0},
	}
	for _, c := range cases {
		if got := ocrPageChars(c.in); got != c.want {
			t.Fatalf("ocrPageChars(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestOCRResetsReadingModeAndReflowsNewText(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	_ = ocrTestReader(t, a, att, key, path)
	tab := a.ocrTab(key)
	if tab == nil {
		t.Fatal("missing reader tab")
	}
	// Open reading mode before OCR -> scanned PDF has no text yet.
	bi := a.biDocFor(tab)
	bi.setMode(biModeRead)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		bi.mu.Lock()
		failed := bi.failed
		bi.mu.Unlock()
		if failed == "notext" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	bi.mu.Lock()
	if bi.failed != "notext" {
		bi.mu.Unlock()
		t.Fatalf("pre-OCR failed = %q, want notext", bi.failed)
	}
	bi.mu.Unlock()

	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return []ocr.Line{
			{Text: "Poesía de soledad y poesía de comunión", Bounds: image.Rect(100, 100, 700, 140)},
		}, nil
	})
	a.startOCR(att, key, path, nil)
	ocrWait(t, a, key)

	if tab.bi == nil {
		t.Fatal("reading mode was not restored after OCR")
	}
	if tab.bi == bi {
		t.Fatal("stale pre-OCR biDoc was not replaced")
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tab.bi.mu.Lock()
		ready := tab.bi.ready
		blocks := len(tab.bi.res.Blocks)
		tab.bi.mu.Unlock()
		if ready && blocks > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	tab.bi.mu.Lock()
	defer tab.bi.mu.Unlock()
	t.Fatalf("post-OCR reflow did not succeed: ready=%v failed=%q blocks=%d", tab.bi.ready, tab.bi.failed, len(tab.bi.res.Blocks))
}
