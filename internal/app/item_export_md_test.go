package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/reader"
)

func addExportMDAnnotation(t *testing.T, a *App, key, parentKey, typ, text, comment, sortIndex string) {
	t.Helper()
	err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     key,
		Version: 1,
		Data: reader.AnnotationData{
			ParentItem:          parentKey,
			AnnotationType:      typ,
			AnnotationText:      text,
			AnnotationComment:   comment,
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: sortIndex,
			AnnotationPosition:  `{"pageIndex":0,"rects":[[72,700,300,712]]}`,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func exportMDStubDir(a *App, dir string) {
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return []string{dir}, nil }
}

func exportMDFiles(t *testing.T, dir, ext string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ext) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func TestExportMDMenuItemOrder(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.rightClick("Arco de la niebla")
	openSubmenu(f.tt, "导出")
	texts := f.tt.Texts()
	assertMenuOrder(t, texts, []string{"导出条目…", "导出批注为 Markdown…", "用所选条目创建参考文献表…"})
}

func TestExportMDMenuItemHiddenWithoutPDF(t *testing.T) {
	f := newWP2BLibFixture(t)
	f.rightClick("Bajo la niebla")
	openSubmenu(f.tt, "导出")
	texts := f.tt.Texts()
	if slices.Contains(texts, "导出批注为 Markdown…") {
		t.Fatalf("item without PDF shows the export menu entry: %v", texts)
	}
	if !slices.Contains(texts, "导出条目…") {
		t.Fatalf("menu lacks 导出条目…: %v", texts)
	}
}

func TestExportMDWritesMarkdownWithAnnotations(t *testing.T) {
	f := newWP2BLibFixture(t)
	a := f.a
	addExportMDAnnotation(t, a, "ANNOTAAA", "ATTAAAAA", "highlight", "Texto marcado", "Comentario uno", "00000|000000|00100")
	addExportMDAnnotation(t, a, "ANNOTBBB", "ATTAAAAA", "note", "", "Comentario dos", "00000|000000|00200")
	dir := t.TempDir()
	exportMDStubDir(a, dir)
	f.rightClick("Arco de la niebla")
	if err := wp2bChoosePopover(f.tt, "导出", "导出批注为 Markdown…"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	wp2bWaitBG(a)

	files := exportMDFiles(t, dir, ".md")
	if len(files) != 1 {
		t.Fatalf("markdown files = %v", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{"Arco de la niebla", "1966", "Texto marcado", "Comentario uno", "Comentario dos"} {
		if !strings.Contains(body, want) {
			t.Fatalf("markdown lacks %q:\n%s", want, body)
		}
	}
	p := a.expMD.pending
	if p == nil {
		t.Fatal("no pending toast")
	}
	if p.annotations != 2 {
		t.Fatalf("annotation count = %d", p.annotations)
	}
	if p.dir != dir || p.path != files[0] {
		t.Fatalf("pending = %+v, want dir %q path %q", p, dir, files[0])
	}
}

func TestExportMDWritesImageAnnotation(t *testing.T) {
	f := newWP2BLibFixture(t)
	a := f.a
	addExportMDAnnotation(t, a, "ANNOTIMG", "ATTAAAAA", "image", "", "Figura escaneada", "00000|000000|00100")
	png := []byte("\x89PNG\r\n\x1a\nimagen")
	if err := a.st.SaveAnnotationImage(context.Background(), "ANNOTIMG", png); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exportMDStubDir(a, dir)
	f.rightClick("Arco de la niebla")
	if err := wp2bChoosePopover(f.tt, "导出", "导出批注为 Markdown…"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	wp2bWaitBG(a)

	img := filepath.Join(dir, "images", "ANNOTIMG.png")
	data, err := os.ReadFile(img)
	if err != nil {
		t.Fatalf("image not written: %v; files %v", err, exportMDFiles(t, dir, ".png"))
	}
	if string(data) != string(png) {
		t.Fatalf("image bytes = %q", data)
	}
	files := exportMDFiles(t, dir, ".md")
	if len(files) != 1 {
		t.Fatalf("markdown files = %v", files)
	}
	body, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "![](images/ANNOTIMG.png)") {
		t.Fatalf("markdown lacks the image link:\n%s", body)
	}
}

func TestExportMDWithoutAnnotationsWritesNothing(t *testing.T) {
	f := newWP2BLibFixture(t)
	a := f.a
	dir := t.TempDir()
	exportMDStubDir(a, dir)
	f.rightClick("Arco de la niebla")
	if err := wp2bChoosePopover(f.tt, "导出", "导出批注为 Markdown…"); err != nil {
		t.Fatalf("%v %v", err, f.tt.Texts())
	}
	wp2bWaitBG(a)

	if files := exportMDFiles(t, dir, ".md"); len(files) != 0 {
		t.Fatalf("markdown files = %v", files)
	}
	if a.expMD.pending != nil {
		t.Fatalf("pending toast = %+v", a.expMD.pending)
	}
	if a.status != "所选条目没有批注" {
		t.Fatalf("status = %q", a.status)
	}
}

func TestExportMDDirName(t *testing.T) {
	cases := map[string]string{
		"/Users/ana/Documents/笔记":    "Documents/笔记",
		"/private/tmp/gotero-ws/out": "gotero-ws/out",
		"salida":                     "salida",
	}
	for in, want := range cases {
		if got := exportMDDirName(in); got != want {
			t.Fatalf("exportMDDirName(%q) = %q, want %q", in, got, want)
		}
	}
}

func addExportMDPdf(t *testing.T, a *App, parentKey, title, filename string) string {
	t.Helper()
	data := connector.ItemData{
		ItemType:    "attachment",
		Title:       title,
		LinkMode:    "imported_file",
		ContentType: "application/pdf",
		Filename:    filename,
	}
	if parentKey != "" {
		data.ParentItem = parentKey
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{data})
	if err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	return saved[0].Key
}

func TestExportMDStandalonePDF(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	key := addExportMDPdf(t, a, "", "Suelto.pdf", "suelto.pdf")
	addExportMDAnnotation(t, a, "ANNOTSOLO", key, "highlight", "Cita suelta", "", "00000|000000|00100")
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("Suelto.pdf"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	openSubmenu(tt, "导出")
	if !slices.Contains(tt.Texts(), "导出批注为 Markdown…") {
		t.Fatalf("standalone PDF lacks the export entry: %v", tt.Texts())
	}
	dir := t.TempDir()
	exportMDStubDir(a, dir)
	if err := wp2bChoosePopover(tt, "导出批注为 Markdown…"); err != nil {
		t.Fatalf("%v %v", err, tt.Texts())
	}
	wp2bWaitBG(a)

	files := exportMDFiles(t, dir, ".md")
	if len(files) != 1 {
		t.Fatalf("markdown files = %v", files)
	}
	p := a.expMD.pending
	if p == nil || p.annotations != 1 {
		t.Fatalf("pending = %+v", p)
	}
}

func TestExportMDSameTitleKeepsBoth(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	first := wp2bAddBook(t, a, "Misma obra", "Autora", "2001")
	second := wp2bAddBook(t, a, "Misma obra", "Autora", "2001")
	firstAtt := addExportMDPdf(t, a, first.Key, "uno.pdf", "uno.pdf")
	secondAtt := addExportMDPdf(t, a, second.Key, "dos.pdf", "dos.pdf")
	addExportMDAnnotation(t, a, "ANNOTUNO", firstAtt, "highlight", "Primera cita", "", "00000|000000|00100")
	addExportMDAnnotation(t, a, "ANNOTDOS", secondAtt, "highlight", "Segunda cita", "", "00000|000000|00100")

	ids := []int64{savedItemID(t, a, first.Key), savedItemID(t, a, second.Key)}
	dir := t.TempDir()
	exportMDStubDir(a, dir)
	a.exportMDAnnotations(ids)
	wp2bWaitBG(a)

	var names []string
	for _, f := range exportMDFiles(t, dir, ".md") {
		names = append(names, filepath.Base(f))
	}
	want := []string{"Misma obra.md", "Misma obra (" + second.Key + ").md"}
	sort.Strings(names)
	sort.Strings(want)
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("markdown files = %v, want %v", names, want)
	}
	p := a.expMD.pending
	if p == nil || p.annotations != 2 {
		t.Fatalf("pending = %+v", p)
	}
}

func openSubmenu(tt *ui.Tester, label string) {
	tt.Frame()
	if slices.Contains(tt.Texts(), label) {
		_ = tt.Click(label)
		tt.Frame()
	}
}
