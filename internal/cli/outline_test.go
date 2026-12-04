package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/control"
	"gotero/internal/ops"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/store"
)

func outlineTPDF(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "en.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func outlineTNewEnv(t *testing.T) (*env, string) {
	t.Helper()
	dir := t.TempDir()
	return &env{
		DataDir: dir,
		DB:      filepath.Join(dir, "gotero.db"),
		Stdout:  &bytes.Buffer{},
		Stderr:  &bytes.Buffer{},
		Ctx:     context.Background(),
	}, dir
}

type outlineTResult struct {
	code int
	out  string
	err  string
}

func outlineTRun(t *testing.T, e *env, args ...string) outlineTResult {
	t.Helper()
	e.Stdout = &bytes.Buffer{}
	e.Stderr = &bytes.Buffer{}
	handled, code := run(append([]string{"outline"}, args...), e)
	if !handled {
		t.Fatalf("command not handled: %v", args)
	}
	return outlineTResult{
		code: code,
		out:  e.Stdout.(*bytes.Buffer).String(),
		err:  e.Stderr.(*bytes.Buffer).String(),
	}
}

func outlineTWrite(t *testing.T, path string, data []byte) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func outlineTItemsJSON(t *testing.T, items []outlineJSONItem) []byte {
	t.Helper()
	data, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func outlineTDecode(t *testing.T, text string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), v); err != nil {
		t.Fatalf("decode %q: %v", text, err)
	}
}

func outlineTLibrary(t *testing.T, e *env) (string, string) {
	t.Helper()
	st, err := store.Open(e.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	book, err := st.SaveItems(e.Ctx, 1, []connector.ItemData{{ItemType: "book", Title: "测试条目"}})
	if err != nil {
		t.Fatal(err)
	}
	att, err := st.SaveItems(e.Ctx, 1, []connector.ItemData{{
		ItemType:    "attachment",
		Title:       "paper.pdf",
		ParentItem:  book[0].Key,
		LinkMode:    "imported_file",
		ContentType: "application/pdf",
		Filename:    "paper.pdf",
	}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.ItemIDByKey(1, att[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	path, err := st.AttachmentStoragePath(id)
	if err != nil {
		t.Fatal(err)
	}
	outlineTWrite(t, path, outlineTPDF(t))
	return book[0].Key, path
}

func TestOutlineApplyShowRoundTrip(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	base := outlineTWrite(t, filepath.Join(dir, "in.pdf"), outlineTPDF(t))
	want := []outlineJSONItem{
		{Title: "第一章 引言", Page: 1, Depth: 0},
		{Title: "1.1 背景", Page: 2, Depth: 1},
		{Title: "第二章 Method", Page: 4, Depth: 0},
	}
	from := outlineTWrite(t, filepath.Join(dir, "outline.json"), outlineTItemsJSON(t, want))
	out := filepath.Join(dir, "out.pdf")

	res := outlineTRun(t, e, "apply", base, "--from", from, "--out", out, "--json")
	if res.code != 0 {
		t.Fatalf("apply exit %d: %s", res.code, res.err)
	}
	var written outlineWrittenJSON
	outlineTDecode(t, res.out, &written)
	if written.Written != out {
		t.Fatalf("written = %q, want %q", written.Written, out)
	}

	res = outlineTRun(t, e, "show", out, "--json")
	if res.code != 0 {
		t.Fatalf("show exit %d: %s", res.code, res.err)
	}
	var got []outlineJSONItem
	outlineTDecode(t, res.out, &got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("show = %+v, want %+v", got, want)
	}

	res = outlineTRun(t, e, "show", out)
	if res.code != 0 {
		t.Fatalf("show text exit %d: %s", res.code, res.err)
	}
	wantText := "第一章 引言\t1\n  1.1 背景\t2\n第二章 Method\t4\n"
	if res.out != wantText {
		t.Fatalf("show text = %q, want %q", res.out, wantText)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	internal, err := doc.Outline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(internal) != len(want) || internal[0].Page != 0 || internal[1].Page != 1 || internal[2].Page != 3 {
		t.Fatalf("internal outline = %+v", internal)
	}
}

func TestOutlineTOCOffset(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	base := outlineTWrite(t, filepath.Join(dir, "in.pdf"), outlineTPDF(t))
	lines := outlineTWrite(t, filepath.Join(dir, "toc.txt"), []byte("第一章 引言 ........ 1\n1.1 背景 ........ 2\n"))

	res := outlineTRun(t, e, "toc", base, "--lines", lines, "--offset", "2", "--json")
	if res.code != 0 {
		t.Fatalf("toc exit %d: %s", res.code, res.err)
	}
	var got outlineTOCJSON
	outlineTDecode(t, res.out, &got)
	if got.Offset != 2 {
		t.Fatalf("offset = %d, want 2", got.Offset)
	}
	if len(got.Items) != 2 {
		t.Fatalf("items = %+v", got.Items)
	}
	if got.Items[0].Page != 3 || got.Items[1].Page != 4 {
		t.Fatalf("pages = %+v", got.Items)
	}

	res = outlineTRun(t, e, "toc", base, "--lines", lines, "--offset", "2")
	if res.code != 0 {
		t.Fatalf("toc text exit %d: %s", res.code, res.err)
	}
	textLines := strings.Split(strings.TrimSpace(res.out), "\n")
	if textLines[0] != "offset=2" {
		t.Fatalf("first line %q", textLines[0])
	}
	if len(textLines) != 3 || !strings.HasSuffix(textLines[1], "\t3") || !strings.HasSuffix(textLines[2], "\t4") {
		t.Fatalf("text output %q", res.out)
	}
}

func TestOutlineApplyInvalidPage(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	data := outlineTPDF(t)
	base := outlineTWrite(t, filepath.Join(dir, "in.pdf"), data)
	from := outlineTWrite(t, filepath.Join(dir, "bad.json"), []byte(`[{"title":"零页","page":0,"depth":0}]`))
	out := filepath.Join(dir, "out.pdf")

	res := outlineTRun(t, e, "apply", base, "--from", from, "--out", out)
	if res.code != 1 {
		t.Fatalf("exit %d, want 1: %s", res.code, res.err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("out file should not exist: %v", err)
	}
	after, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, data) {
		t.Fatal("source PDF changed")
	}
}

func TestOutlineUsage(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	base := outlineTWrite(t, filepath.Join(dir, "in.pdf"), outlineTPDF(t))
	from := filepath.Join(dir, "outline.json")
	outlineTWrite(t, from, []byte(`[]`))

	cases := [][]string{
		{"show"},
		{"bogus", base},
		{"toc", base},
		{"apply", base, "--from", from},
		{"apply", base, "--from", from, "--out", filepath.Join(dir, "out.pdf"), "--in-place"},
	}
	for _, args := range cases {
		res := outlineTRun(t, e, args...)
		if res.code != 2 {
			t.Fatalf("%v exit %d, want 2: %s", args, res.code, res.err)
		}
		if !strings.Contains(res.err, "usage:") {
			t.Fatalf("%v stderr %q", args, res.err)
		}
	}
}

func TestOutlineApplyItemMode(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	parent, pdfPath := outlineTLibrary(t, e)
	want := []outlineJSONItem{
		{Title: "第一章 引言", Page: 1, Depth: 0},
		{Title: "1.1 背景", Page: 3, Depth: 1},
	}
	from := outlineTWrite(t, filepath.Join(dir, "outline.json"), outlineTItemsJSON(t, want))

	res := outlineTRun(t, e, "apply", parent, "--from", from, "--json")
	if res.code != 0 {
		t.Fatalf("apply exit %d: %s", res.code, res.err)
	}
	var written outlineWrittenJSON
	outlineTDecode(t, res.out, &written)
	if written.Written != pdfPath {
		t.Fatalf("written = %q, want %q", written.Written, pdfPath)
	}
	if _, err := os.Stat(pdfPath); err != nil {
		t.Fatal(err)
	}

	res = outlineTRun(t, e, "show", parent, "--json")
	if res.code != 0 {
		t.Fatalf("show exit %d: %s", res.code, res.err)
	}
	var got []outlineJSONItem
	outlineTDecode(t, res.out, &got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("show = %+v, want %+v", got, want)
	}

	flag := outlineTRun(t, e, "apply", parent, "--from", from, "--out", filepath.Join(dir, "x.pdf"))
	if flag.code != 2 {
		t.Fatalf("item mode with --out exit %d, want 2: %s", flag.code, flag.err)
	}
}

func TestOutlineApplyItemModeControlIPC(t *testing.T) {
	e, dir := outlineTNewEnv(t)
	parent, pdfPath := outlineTLibrary(t, e)
	st, err := store.Open(e.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	var gotChanges []ops.ChangeSet
	srv, err := control.Start(control.Config{
		DataDir: dir,
		Version: "0.1.0-test",
		Env: func() *ops.Env {
			return &ops.Env{
				Store:   st,
				DataDir: dir,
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

	want := []outlineJSONItem{
		{Title: "第一章 引言", Page: 1, Depth: 0},
		{Title: "1.1 背景", Page: 2, Depth: 1},
	}
	from := outlineTWrite(t, filepath.Join(dir, "outline.json"), outlineTItemsJSON(t, want))
	res := outlineTRun(t, e, "apply", parent, "--from", from, "--json")
	if res.code != 0 {
		t.Fatalf("apply exit %d, want 0: %s", res.code, res.err)
	}
	var written outlineWrittenJSON
	outlineTDecode(t, res.out, &written)
	if written.Written != pdfPath {
		t.Fatalf("written = %q, want %q", written.Written, pdfPath)
	}
	if len(gotChanges) == 0 || len(gotChanges[0].PDFRewrittenKeys) == 0 {
		t.Fatalf("expected PDFRewrittenKeys in ChangeSet, got %+v", gotChanges)
	}

	res = outlineTRun(t, e, "show", parent, "--json")
	if res.code != 0 {
		t.Fatalf("show exit %d: %s", res.code, res.err)
	}
	var got []outlineJSONItem
	outlineTDecode(t, res.out, &got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("show = %+v, want %+v", got, want)
	}
}
