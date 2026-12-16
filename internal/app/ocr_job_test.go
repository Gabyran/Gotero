package app

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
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

func ocrSetPrewarm(t *testing.T, fn func(ocr.Level)) {
	t.Helper()
	old := ocrPrewarmFn
	ocrPrewarmFn = fn
	t.Cleanup(func() { ocrPrewarmFn = old })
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
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	path := ocrTempPDF(t, name)
	book, err := a.st.CreateItem("book", 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetField(book, "title", "La ciudad letrada")
	att, err := a.st.AddAttachment(book, path, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	storedPath, err := a.ocrFilePath(att)
	if err == nil && storedPath != "" {
		path = storedPath
	}
	return a, path, att, key
}

func ocrAddPDF(t *testing.T, a *App, parentKey string, title, path string) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parentKey,
		Title:       title,
		LinkMode:    "linked_file",
		ContentType: "application/pdf",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.reload()
	id, err := a.st.ItemIDByKey(1, saved[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	return id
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
		drainV1UI(a)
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
	tt := newV1Tester(t, r.readingColumn, 1200, 900)
	tt.Frame()
	st := ocrReaderStateFor(r)
	if !st.checked || !st.scanned.Peek() {
		t.Fatalf("scanned detection checked=%v scanned=%v", st.checked, st.scanned.Peek())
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
	if st.scanned.Peek() {
		t.Fatal("reader still marked as scanned")
	}
	tt.Frame()
	if !tt.HasText("识别完成：1 页写入了文字") {
		t.Fatalf("strip = %v", tt.Texts())
	}
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	tt := newV1Tester(t, r.readingColumn, 1200, 900)
	tt.Frame()
	a.startOCR(att, key, path, nil)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("OCR did not start")
	}
	tt.Frame()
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
	tt.Frame()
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
	tt := newV1Tester(t, r.readingColumn, 1200, 900)
	tt.Frame()
	st := ocrReaderStateFor(r)
	if !st.checked || !st.scanned.Peek() {
		t.Fatalf("checked=%v scanned=%v", st.checked, st.scanned.Peek())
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
	tt.Frame()
	if !st.hintClosed.Peek() {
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
	tt := newV1Tester(t, r.readingColumn, 1200, 900)
	tt.Frame()
	st := ocrReaderStateFor(r)
	if !st.checked {
		t.Fatal("scanned check did not run")
	}
	if st.scanned.Peek() {
		t.Fatal("text PDF taken for a scan")
	}
	if tt.HasText(ocrHintMsg) {
		t.Fatal("hint shown for a text PDF")
	}
}

func TestOCRKeepsRunningAfterReaderCloses(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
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
	r.close()
	a.tabs().list = nil
	a.tabs().cur = nil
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
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	bookID, err := a.st.CreateItem("book", 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetField(bookID, "title", "Dos PDF")
	bookKey, err := a.st.ItemKey(bookID)
	if err != nil {
		t.Fatal(err)
	}
	scan := ocrTempPDF(t, "scanned.pdf")
	ocrAddPDF(t, a, bookKey, "Escaneado", scan)
	text := ocrTempPDF(t, "zh.pdf")
	ocrAddPDF(t, a, bookKey, "Con texto", text)
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		return ocrLines(), nil
	})
	a.openOCRDialog([]int64{bookID})
	d := &a.ocrDlg
	if !d.open || len(d.files) != 2 || !d.all || d.pages != 1 {
		t.Fatalf("dialog = %+v", d)
	}
	tt := newV1Tester(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.ocrDialog)
	}, 800, 600)
	tt.Frame()
	for _, want := range []string{"识别文字", ocrHelpMsg, ocrNoteMsg, "Escaneado", "Con texto", "全部页面（1 页）", "页面范围", "取消", "开始识别"} {
		if !tt.HasText(want) {
			t.Fatalf("dialog lacks %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Con texto"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d.sel != 1 || d.pages != 3 {
		t.Fatalf("selection = %d pages = %d", d.sel, d.pages)
	}
	if err := tt.Click("页面范围"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("页面范围"); err != nil {
		t.Fatal(err)
	}
	d.rangeSig.Set("9-11")
	d.rangeText = "9-11"
	tt.Frame()
	if !tt.HasText("页码范围不对（共 3 页）") {
		t.Fatalf("no range error: %v", tt.Texts())
	}
	if err := tt.Click("开始识别"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := a.ocrJobs[d.files[1].key]; ok {
		t.Fatal("started with an invalid range")
	}
	d.sel = 0
	d.selSig.Set(0)
	d.rangeText = "1"
	d.rangeSig.Set("1")
	bumpRev(d.rev)
	tt.Frame()
	if tt.HasText("页码范围不对（共 3 页）") {
		t.Fatal("range error not cleared")
	}
	if err := tt.Click("开始识别"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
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
	tt := newV1Tester(t, func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.ocrDialog)
	}, 800, 600)
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.ocrDlg.open {
		t.Fatal("dialog stayed open")
	}
}

func TestCanOCRAndPageChars(t *testing.T) {
	if !ocr.Available() {
		t.Skip("system OCR unavailable")
	}
	a, _, att, _ := ocrTestApp(t, "scanned.pdf")
	if !a.canOCR([]int64{att}) {
		t.Fatal("canOCR returned false for PDF attachment")
	}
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

func TestOCRResetBilingualModes(t *testing.T) {
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)
	tab := a.ocrTab(key)
	if tab == nil {
		t.Fatal("missing reader tab")
	}
	tab.bi = &biDoc{mode: biModeRead}
	modes := a.resetBilingualForPath(path)
	if tab.bi != nil {
		t.Fatal("biDoc was not cleared")
	}
	_ = r
	_ = modes
}

func TestOCRStartImmediatelyPopulatesTotalAndNeverShowsZeroZero(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })
	ocrSetPrewarm(t, func(ocr.Level) {})
	a, path, att, key := ocrTestApp(t, "scanned.pdf")
	r := ocrTestReader(t, a, att, key, path)

	release := make(chan struct{})
	started := make(chan struct{}, 1)
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return ocrLines(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})

	tt := newV1Tester(t, r.readingColumn, 1200, 900)
	tt.Frame()

	a.startOCR(att, key, path, nil)
	job := a.ocrJobs[key]
	if job == nil {
		t.Fatal("job not created")
	}
	if job.total != 1 {
		close(release)
		t.Fatalf("job.total immediately after startOCR(nil) = %d, want 1", job.total)
	}

	tt.Frame()
	if tt.HasText("0 / 0") || tt.HasText("正在识别文字，第 0 / 0 页") {
		close(release)
		t.Fatalf("strip must never show 0 / 0: %v", tt.Texts())
	}
	if !tt.HasText("正在准备识别，共 1 页…") {
		close(release)
		t.Fatalf("strip = %v, want 正在准备识别，共 1 页…", tt.Texts())
	}

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("OCR did not start")
	}
	close(release)
	ocrWait(t, a, key)

	a2, path2, att2, key2 := ocrTestApp(t, "scanned.pdf")
	r2 := ocrTestReader(t, a2, att2, key2, path2)
	release2 := make(chan struct{})
	ocrSetRecognize(t, func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		select {
		case <-release2:
			return ocrLines(), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	tt2 := newV1Tester(t, r2.readingColumn, 1200, 900)
	tt2.Frame()

	a2.startOCR(att2, key2, path2, []int{0, 0})
	job2 := a2.ocrJobs[key2]
	if job2 == nil || job2.total != 2 {
		close(release2)
		t.Fatalf("job2 = %+v, want total=2", job2)
	}
	tt2.Frame()
	if tt2.HasText("0 / 0") {
		close(release2)
		t.Fatalf("strip showed 0 / 0: %v", tt2.Texts())
	}
	if !tt2.HasText("正在准备识别，共 2 页…") {
		close(release2)
		t.Fatalf("strip = %v, want 正在准备识别，共 2 页…", tt2.Texts())
	}
	close(release2)
	ocrWait(t, a2, key2)

	a3, path3, att3, key3 := ocrTestApp(t, "scanned.pdf")
	r3 := ocrTestReader(t, a3, att3, key3, path3)
	a3.ocrJobs = map[string]*ocrJob{
		key3: {attID: att3, key: key3, path: path3, state: ocrRunning, done: 0, total: 0},
	}
	tt3 := newV1Tester(t, r3.readingColumn, 1200, 900)
	tt3.Frame()
	if tt3.HasText("0 / 0") {
		t.Fatalf("unknown total strip showed 0 / 0: %v", tt3.Texts())
	}
	if !tt3.HasText("正在准备识别…") {
		t.Fatalf("unknown total strip = %v, want 正在准备识别…", tt3.Texts())
	}

	a3.ocrJobs[key3].done = 1
	a3.ocrJobs[key3].total = 5
	bumpRev(a3.ocrRevSig())
	tt3.Frame()
	if !tt3.HasText("正在识别文字，第 1 / 5 页") {
		t.Fatalf("in-progress strip = %v, want 正在识别文字，第 1 / 5 页", tt3.Texts())
	}
}

func TestOCRPrewarmTriggeredOnScannedDetectionAndDialog(t *testing.T) {
	ocrSetAvailable(t, func() bool { return true })

	var calls []ocr.Level
	ocrSetPrewarm(t, func(level ocr.Level) {
		calls = append(calls, level)
	})

	aScan, pathScan, attScan, keyScan := ocrTestApp(t, "scanned.pdf")
	rScan := ocrTestReader(t, aScan, attScan, keyScan, pathScan)
	ttScan := newV1Tester(t, rScan.readingColumn, 1200, 900)
	ttScan.Frame()
	if len(calls) != 1 || calls[0] != ocr.LevelAccurate {
		t.Fatalf("prewarm calls after scanned PDF detection = %v, want [LevelAccurate]", calls)
	}

	calls = nil
	aText, pathText, attText, keyText := ocrTestApp(t, "zh.pdf")
	rText := ocrTestReader(t, aText, attText, keyText, pathText)
	ttText := newV1Tester(t, rText.readingColumn, 1200, 900)
	ttText.Frame()
	if len(calls) != 0 {
		t.Fatalf("prewarm called for text PDF: %v", calls)
	}

	aScan.openOCRDialog([]int64{attScan})
	if len(calls) != 1 || calls[0] != ocr.LevelAccurate {
		t.Fatalf("prewarm calls after openOCRDialog = %v, want [LevelAccurate]", calls)
	}

	calls = nil
	if err := aScan.ocrModelManager().SaveConfig(modelmgr.Config{Engine: ocr.EngineONNX}); err != nil {
		t.Fatal(err)
	}
	aScan.openOCRDialog([]int64{attScan})
	if len(calls) != 0 {
		t.Fatalf("prewarm should not run for ONNX engine: %v", calls)
	}
}
