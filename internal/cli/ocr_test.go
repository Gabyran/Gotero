package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/control"
	"gotero/internal/ocr"
	"gotero/internal/ops"
	"gotero/internal/pdf"
	"gotero/internal/store"
)

type ocrTFake struct {
	t     *testing.T
	text  string
	calls int
}

func (f *ocrTFake) run(_ context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
	f.calls++
	if languages != nil {
		f.t.Errorf("languages = %v, want nil", languages)
	}
	b := img.Bounds()
	box := image.Rect(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/3, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/3+b.Dy()/120)
	return []ocr.Line{{Text: f.text, Bounds: box, Words: []ocr.Word{{Text: f.text, Bounds: box}}}}, nil
}

func ocrTUseFake(t *testing.T) *ocrTFake {
	t.Helper()
	f := &ocrTFake{t: t, text: "Gotero"}
	old := ocrRecognize
	ocrRecognize = f.run
	t.Cleanup(func() { ocrRecognize = old })
	return f
}

func ocrTNoGUI(t *testing.T) {
	t.Helper()
}

func ocrTEnv(t *testing.T, data string) (*env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	stdout := new(bytes.Buffer)
	stderr := new(bytes.Buffer)
	e := &env{
		DB:     filepath.Join(data, "gotero.db"),
		Stdout: stdout,
		Stderr: stderr,
		Ctx:    context.Background(),
	}
	return e, stdout, stderr
}

func ocrTRun(t *testing.T, e *env, args ...string) int {
	t.Helper()
	handled, code := run(append([]string{"ocr"}, args...), e)
	if !handled {
		t.Fatalf("ocr command not registered: %v", args)
	}
	return code
}

func ocrTFixture(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "reader", "testdata", "scanned.pdf")
}

func ocrTCopy(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func ocrTSeed(t *testing.T, data string) string {
	t.Helper()
	st, err := store.Open(filepath.Join(data, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	stmts := []string{
		`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`,
		`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(1, 'PARENT01', 1, 'book', 0, 1, '2024-01-01 00:00:00', '2024-01-01 00:00:00', '扫描本', 1)`,
		`INSERT INTO items(id, key, library, type, parent, version, added, modified, title, listable) VALUES(2, 'ATTACH01', 1, 'attachment', 1, 1, '2024-01-01 00:00:00', '2024-01-01 00:00:00', 'paper.pdf', 0)`,
		`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES(2, 1, 0, 'application/pdf', 'storage:paper.pdf')`,
	}
	for _, q := range stmts {
		if err := st.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	path := st.StoragePath("ATTACH01", "paper.pdf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	ocrTCopy(t, ocrTFixture(t), path)
	return path
}

func ocrTOpen(t *testing.T, data string) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(data, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func ocrTPDFText(t *testing.T, path string) string {
	t.Helper()
	doc, err := pdf.OpenFile(path, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := p.TextPage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tp.String()
}

func TestOCRFileOut(t *testing.T) {
	ocrTNoGUI(t)
	ocrTUseFake(t)
	src := ocrTFixture(t)
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.pdf")
	e, stdout, stderr := ocrTEnv(t, t.TempDir())
	if code := ocrTRun(t, e, src, "--out", out, "--json"); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	var printed struct {
		OCRPages int    `json:"ocrPages"`
		Written  string `json:"written"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &printed); err != nil {
		t.Fatalf("stdout %s: %v", stdout, err)
	}
	if printed.OCRPages != 1 || filepath.Clean(printed.Written) != filepath.Clean(out) {
		t.Fatalf("stdout %s", stdout)
	}
	if !strings.Contains(stderr.String(), "ocr 1/1\n") {
		t.Fatalf("stderr %s", stderr)
	}
	if !strings.Contains(ocrTPDFText(t, out), "Gotero") {
		t.Fatal("输出文件没有文字层")
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("原文件被改动")
	}
}

func TestOCRFileInPlace(t *testing.T) {
	ocrTNoGUI(t)
	ocrTUseFake(t)
	path := filepath.Join(t.TempDir(), "in.pdf")
	ocrTCopy(t, ocrTFixture(t), path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e, stdout, stderr := ocrTEnv(t, t.TempDir())
	if code := ocrTRun(t, e, path, "--in-place"); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if got := strings.TrimSpace(stdout.String()); got != "ocr=1 skipped=0 written="+path {
		t.Fatalf("stdout %q", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("文件没有替换")
	}
	if !strings.Contains(ocrTPDFText(t, path), "Gotero") {
		t.Fatal("替换后没有文字层")
	}
}

func TestOCRFileFlags(t *testing.T) {
	ocrTNoGUI(t)
	src := ocrTFixture(t)
	out := filepath.Join(t.TempDir(), "out.pdf")
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"neither", []string{src}},
		{"both", []string{src, "--out", out, "--in-place"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, stderr := ocrTEnv(t, t.TempDir())
			if code := ocrTRun(t, e, tc.args...); code != 2 {
				t.Fatalf("exit %d, stderr %s", code, stderr)
			}
			if !strings.Contains(stderr.String(), "usage:") {
				t.Fatalf("stderr %s", stderr)
			}
		})
	}
}

func TestOCRPages(t *testing.T) {
	ocrTNoGUI(t)
	src := ocrTFixture(t)
	t.Run("filter", func(t *testing.T) {
		fake := ocrTUseFake(t)
		out := filepath.Join(t.TempDir(), "out.pdf")
		e, stdout, stderr := ocrTEnv(t, t.TempDir())
		if code := ocrTRun(t, e, src, "--out", out, "--pages", "1,3-5"); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, stderr)
		}
		if fake.calls != 1 {
			t.Fatalf("recognize called %d times", fake.calls)
		}
		if !strings.Contains(stdout.String(), "ocr=1 skipped=0") {
			t.Fatalf("stdout %s", stdout)
		}
		if !strings.Contains(stderr.String(), "ocr 1/1\n") {
			t.Fatalf("stderr %s", stderr)
		}
	})
	t.Run("outside document", func(t *testing.T) {
		fake := ocrTUseFake(t)
		out := filepath.Join(t.TempDir(), "out.pdf")
		e, stdout, stderr := ocrTEnv(t, t.TempDir())
		if code := ocrTRun(t, e, src, "--out", out, "--pages", "2-3"); code != 0 {
			t.Fatalf("exit %d, stderr %s", code, stderr)
		}
		if fake.calls != 0 {
			t.Fatalf("recognize called %d times", fake.calls)
		}
		if got := strings.TrimSpace(stdout.String()); got != "ocr=0 skipped=0 written=" {
			t.Fatalf("stdout %q", got)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatalf("没有识别结果却写出了文件：%v", err)
		}
	})
	for _, bad := range []string{"0", "a", "3-1", "1,,2", "x-2", "-1"} {
		t.Run("bad "+bad, func(t *testing.T) {
			e, _, stderr := ocrTEnv(t, t.TempDir())
			if code := ocrTRun(t, e, src, "--out", filepath.Join(t.TempDir(), "o.pdf"), "--pages", bad); code != 2 {
				t.Fatalf("exit %d, stderr %s", code, stderr)
			}
			if !strings.Contains(stderr.String(), "usage:") {
				t.Fatalf("stderr %s", stderr)
			}
		})
	}
}

func TestOCRItemMode(t *testing.T) {
	ocrTNoGUI(t)
	ocrTUseFake(t)
	data := t.TempDir()
	path := ocrTSeed(t, data)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e, stdout, stderr := ocrTEnv(t, data)
	if code := ocrTRun(t, e, "PARENT01"); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if got := strings.TrimSpace(stdout.String()); got != "ocr=1 skipped=0 written="+path {
		t.Fatalf("stdout %q", got)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("附件文件没有替换")
	}
	if !strings.Contains(ocrTPDFText(t, path), "Gotero") {
		t.Fatal("附件文件没有文字层")
	}
	st := ocrTOpen(t, data)
	r, err := st.Query(`SELECT text FROM fulltext_doc WHERE item=2`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatal("全文索引没有写入")
	}
	if !strings.Contains(r.Str("text"), "Gotero") {
		t.Fatalf("全文索引内容 %q", r.Str("text"))
	}
	hits, err := st.Search("Gotero", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("搜索不到识别出的文本")
	}
}

func TestOCRItemModeUsage(t *testing.T) {
	ocrTNoGUI(t)
	data := t.TempDir()
	ocrTSeed(t, data)
	for _, args := range [][]string{
		{"PARENT01", "--out", filepath.Join(data, "x.pdf")},
		{"PARENT01", "--in-place"},
	} {
		e, _, stderr := ocrTEnv(t, data)
		if code := ocrTRun(t, e, args...); code != 2 {
			t.Fatalf("%v: exit %d, stderr %s", args, code, stderr)
		}
	}
}

func TestOCRItemModeControlIPC(t *testing.T) {
	fake := ocrTUseFake(t)
	oldOpsOCR := ops.OCRRecognize
	ops.OCRRecognize = fake.run
	t.Cleanup(func() { ops.OCRRecognize = oldOpsOCR })

	data := t.TempDir()
	path := ocrTSeed(t, data)
	st := ocrTOpen(t, data)

	var gotChanges []ops.ChangeSet
	srv, err := control.Start(control.Config{
		DataDir: data,
		Version: "0.1.0-test",
		Env: func() *ops.Env {
			return &ops.Env{
				Store:   st,
				DataDir: data,
				OnChange: func(cs ops.ChangeSet) {
					gotChanges = append(gotChanges, cs)
				},
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	e, stdout, stderr := ocrTEnv(t, data)
	e.DataDir = data
	if code := ocrTRun(t, e, "PARENT01"); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stdout.String(), "ocr=1 skipped=0 written="+path) {
		t.Fatalf("stdout %q", stdout.String())
	}
	if !strings.Contains(ocrTPDFText(t, path), "Gotero") {
		t.Fatal("附件文件没有文字层")
	}
	if len(gotChanges) == 0 || len(gotChanges[0].PDFRewrittenKeys) == 0 || gotChanges[0].PDFRewrittenKeys[0] != "ATTACH01" {
		t.Fatalf("expected PDFRewrittenKeys=[ATTACH01], got %+v", gotChanges)
	}
}

func TestOCRRepeatWritesNothing(t *testing.T) {
	ocrTNoGUI(t)
	fake := ocrTUseFake(t)
	path := filepath.Join(t.TempDir(), "in.pdf")
	ocrTCopy(t, ocrTFixture(t), path)
	e, stdout, stderr := ocrTEnv(t, t.TempDir())
	if code := ocrTRun(t, e, path, "--in-place"); code != 0 {
		t.Fatalf("first run exit %d, stderr %s", code, stderr)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 {
		t.Fatalf("first run recognize called %d times", fake.calls)
	}
	stdout.Reset()
	stderr.Reset()
	if code := ocrTRun(t, e, path, "--in-place", "--json"); code != 0 {
		t.Fatalf("second run exit %d, stderr %s", code, stderr)
	}
	if got := strings.TrimSpace(stdout.String()); !strings.Contains(got, `"written": ""`) || !strings.Contains(got, `"ocrPages": 0`) {
		t.Fatalf("second run stdout %s", got)
	}
	if fake.calls != 1 {
		t.Fatalf("second run recognize called %d times", fake.calls)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("第二次运行改动了文件")
	}
}

func TestOCRLangFlag(t *testing.T) {
	ocrTNoGUI(t)
	var gotLangs []string
	old := ocrRecognize
	ocrRecognize = func(_ context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
		gotLangs = append([]string(nil), languages...)
		b := img.Bounds()
		box := image.Rect(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/3, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/3+b.Dy()/120)
		return []ocr.Line{{Text: "Hola", Bounds: box, Words: []ocr.Word{{Text: "Hola", Bounds: box}}}}, nil
	}
	t.Cleanup(func() { ocrRecognize = old })

	src := ocrTFixture(t)
	out := filepath.Join(t.TempDir(), "lang.pdf")
	e, _, stderr := ocrTEnv(t, t.TempDir())
	if code := ocrTRun(t, e, src, "--out", out, "--lang", "zh-Hans, es-ES", "--fast", "--workers", "2"); code != 0 {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	if len(gotLangs) != 2 || gotLangs[0] != "zh-Hans" || gotLangs[1] != "es-ES" {
		t.Fatalf("languages = %v, want [zh-Hans es-ES]", gotLangs)
	}

	gotLangs = []string{"sentinel"}
	outAuto := filepath.Join(t.TempDir(), "auto.pdf")
	if code := ocrTRun(t, e, src, "--out", outAuto, "--lang", "auto"); code != 0 {
		t.Fatalf("auto exit %d, stderr %s", code, stderr)
	}
	if gotLangs != nil {
		t.Fatalf("auto languages = %v, want nil", gotLangs)
	}
}
