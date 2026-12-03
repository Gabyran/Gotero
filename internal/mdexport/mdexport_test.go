package mdexport

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/reader"
)

func testAnnotation(key, typ, text, comment, color, page, sortIndex string, tags ...string) reader.Annotation {
	a := reader.Annotation{Key: key}
	a.Data.Key = key
	a.Data.AnnotationType = typ
	a.Data.AnnotationText = text
	a.Data.AnnotationComment = comment
	a.Data.AnnotationColor = color
	a.Data.AnnotationPageLabel = page
	a.Data.AnnotationSortIndex = sortIndex
	for _, tag := range tags {
		a.Data.Tags = append(a.Data.Tags, reader.Tag{Tag: tag})
	}
	return a
}

func TestRenderQuotesFrontmatterTitleAsYAML(t *testing.T) {
	meta := Meta{Title: `试作: "引号" 与 # 标记`, ItemKey: "ITEM0001"}
	out := Render(meta, nil)

	lines := strings.Split(out, "\n")
	if len(lines) < 3 || lines[0] != "---" {
		t.Fatalf("missing frontmatter start:\n%s", out)
	}
	titleLine := ""
	for _, line := range lines[1:] {
		if line == "---" {
			break
		}
		if strings.HasPrefix(line, "title: ") {
			titleLine = line
			break
		}
	}
	if titleLine == "" {
		t.Fatalf("no title field:\n%s", out)
	}
	if !strings.HasPrefix(titleLine, `title: "`) || !strings.HasSuffix(titleLine, `"`) {
		t.Fatalf("title not double quoted: %s", titleLine)
	}
	if !strings.Contains(titleLine, `\"引号\"`) {
		t.Fatalf("inner quotes not escaped: %s", titleLine)
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(titleLine, `title: "`), `"`)
	inner = strings.ReplaceAll(inner, `\"`, "")
	if strings.Contains(inner, `"`) {
		t.Fatalf("unescaped quote remains: %s", titleLine)
	}
	if !strings.Contains(out, "\n---\n# 试作") {
		t.Fatalf("heading or frontmatter close missing:\n%s", out)
	}
}

func TestRenderOrdersAnnotationsAndMarksPageChanges(t *testing.T) {
	anns := []reader.Annotation{
		testAnnotation("C", typHighlight, "第三", "", "", "2", "3"),
		testAnnotation("B", typHighlight, "第二", "", "", "1", "2"),
		testAnnotation("A", typUnderline, "第一", "", "", "1", "2"),
		testAnnotation("D", typNote, "", "第四", "", "3", "4"),
	}
	out := Render(Meta{Title: "顺序测试"}, anns)

	pos := func(s string) int {
		i := strings.Index(out, s)
		if i < 0 {
			t.Fatalf("missing %q in output:\n%s", s, out)
		}
		return i
	}
	if !(pos("第一") < pos("第二") && pos("第二") < pos("第三") && pos("第三") < pos("第四")) {
		t.Fatalf("annotations not in reading order:\n%s", out)
	}
	if n := strings.Count(out, "## 第 1 页"); n != 1 {
		t.Fatalf("page 1 heading count = %d:\n%s", n, out)
	}
	if n := strings.Count(out, "## 第 2 页"); n != 1 {
		t.Fatalf("page 2 heading count = %d:\n%s", n, out)
	}
	if n := strings.Count(out, "## 第 3 页"); n != 1 {
		t.Fatalf("page 3 heading count = %d:\n%s", n, out)
	}
}

func TestExportWritesHighlightCommentAndImage(t *testing.T) {
	dir := t.TempDir()
	meta := Meta{Title: "导出测试文献", Creators: []string{"作者甲"}, Year: "2024", ItemKey: "ITEM0002"}
	anns := []reader.Annotation{
		testAnnotation("TXT0001", typHighlight, "被引用的句子\n第二行", "我的评论", "#ffd400", "5", "1", "重要 概念", "待办"),
		testAnnotation("IMG0001", typImage, "", "图示说明", "", "5", "2"),
	}
	var requested []string
	img := func(key string) ([]byte, error) {
		requested = append(requested, key)
		return []byte("PNGDATA"), nil
	}

	mdPath, err := Export(dir, meta, anns, img)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatal(err)
	}
	md := string(data)
	for _, want := range []string{
		"> 🟡 被引用的句子",
		"> 第二行",
		"我的评论",
		"#重要_概念 #待办",
		"![](images/IMG0001.png)",
		"图示说明",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	if len(requested) != 1 || requested[0] != "IMG0001" {
		t.Fatalf("image source calls = %v", requested)
	}
	pngPath := filepath.Join(dir, "images", "IMG0001.png")
	png, err := os.ReadFile(pngPath)
	if err != nil {
		t.Fatalf("image not written: %v", err)
	}
	if string(png) != "PNGDATA" {
		t.Fatalf("image content = %q", png)
	}
}

func TestExportSanitizesFileNameAndSurvivesImageFailure(t *testing.T) {
	dir := t.TempDir()
	meta := Meta{Title: `报告/摘要: 2024? "草稿" <v1>|*`, ItemKey: "ITEM0003"}
	anns := []reader.Annotation{
		testAnnotation("IMG0002", typImage, "", "", "", "2", "1"),
	}
	img := func(string) ([]byte, error) {
		return nil, errors.New("取图失败")
	}

	mdPath, err := Export(dir, meta, anns, img)
	if err != nil {
		t.Fatalf("export failed on image error: %v", err)
	}
	if filepath.Dir(mdPath) != dir {
		t.Fatalf("markdown path = %s", mdPath)
	}
	base := filepath.Base(mdPath)
	for _, bad := range []string{"/", `\`, ":", "*", "?", `"`, "<", ">", "|"} {
		if strings.Contains(base, bad) {
			t.Fatalf("filename %q still contains %q", base, bad)
		}
	}
	if _, err := os.Stat(mdPath); err != nil {
		t.Fatalf("markdown not written: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "images", "IMG0002.png")); !os.IsNotExist(err) {
		t.Fatalf("failed image should be skipped, stat err = %v", err)
	}
}

func TestFileNameHonorsFileStem(t *testing.T) {
	meta := Meta{Title: "Misma obra", ItemKey: "ITEM0004"}
	if got := FileName(meta); got != "Misma obra" {
		t.Fatalf("FileName = %q", got)
	}
	meta.FileStem = "Misma obra (ITEM0005)"
	if got := FileName(meta); got != "Misma obra (ITEM0005)" {
		t.Fatalf("FileName with stem = %q", got)
	}
}

func TestRenderKeepsColorsWithoutCustomNames(t *testing.T) {
	meta := Meta{Title: "Obra", ItemKey: "ITEM0006"}
	anns := []reader.Annotation{
		testAnnotation("HLT00001", typHighlight, "una cita", "", "#ffd400", "1", "00001"),
		testAnnotation("HLT00002", typHighlight, "otra cita", "", "#123456", "1", "00002"),
	}
	plain := Render(meta, anns)
	if !strings.Contains(plain, "> 🟡 una cita") {
		t.Fatalf("the default emoji is missing:\n%s", plain)
	}
	if strings.Contains(plain, "「") {
		t.Fatalf("a name shows without one being set:\n%s", plain)
	}
	named := Render(meta, anns)
	meta.ColorNames = map[string]string{"#ffd400": "重点", "#123456": "方法"}
	if got := Render(meta, anns); got == named {
		t.Fatalf("custom names change nothing:\n%s", got)
	}
	out := Render(meta, anns)
	if !strings.Contains(out, "> 🟡「重点」 una cita") {
		t.Fatalf("the custom name is missing:\n%s", out)
	}
	if !strings.Contains(out, "> 「方法」 otra cita") {
		t.Fatalf("the name of a color outside the defaults is missing:\n%s", out)
	}
	meta.ColorNames = map[string]string{"#ffd400": "  "}
	if got := Render(meta, anns); got != plain {
		t.Fatalf("a blank name changes the output:\n%s", got)
	}
}
