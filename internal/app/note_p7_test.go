package app

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/note"
	"gotero/internal/reader"
)

func p7WriteShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame for %s", name)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func p7NoteRichFixture(t *testing.T) (*App, int64, int64) {
	t.Helper()
	if newNoteHTML("<p>x</p>", nil) == "" {
		t.Skip("WP-3b: reader_notehtml/reader_annot_merge 还没迁")
	}
	a := emptyApp(t)
	book := putBook(t, a, "Attention Is All You Need", "Vaswani", "2017")
	parentID := savedItemID(t, a, book.Key)
	attID := attachTestFile(t, a, book.Key, "Attention Is All You Need.pdf", testPDFBytes(t))
	attKey, err := a.st.ItemKey(attID)
	if err != nil {
		t.Fatal(err)
	}
	addAnnotationItem(t, a, attKey, "Self-attention connects all positions with a constant number of sequentially executed operations.", "#ffd400", 1, "1")
	addAnnotationItem(t, a, attKey, "Multi-head attention allows the model to jointly attend to information.", "#2ea8e5", 2, "2")
	addAnnotationItem(t, a, attKey, "Scaled Dot-Product Attention", "#5fb236", 3, "3")

	cit, err := itemCitation(context.Background(), a.st, 1, book.Key, attKey, "http://zotero.org/users/local/gotero")
	if err != nil {
		t.Fatal(err)
	}
	annotPara := annotationParagraph(noteAnnotationOf(reader.Annotation{
		Key: "ANNQUOTE1",
		Data: reader.AnnotationData{
			Key:                 "ANNQUOTE1",
			AnnotationType:      "highlight",
			AnnotationText:      "Self-attention connects all positions with a constant number of sequentially executed operations.",
			AnnotationComment:   "比 RNN 少了顺序依赖，所以能整句并行",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "1",
			AnnotationPosition:  `{"pageIndex":0,"rects":[]}`,
		},
	}), cit)
	body := strings.Join([]string{
		"<h1>核心公式与实验复现要点</h1>",
		"<p>Scaled Dot-Product Attention 除以 √dk，防止 softmax 落进梯度很小的区域；对比 RAG 架构，可扩展上下文窗口。</p>",
		"<h2>复现要点</h2>",
		"<ul><li>base 模型 d_model = 512，8 个头</li><li>warmup 4000 步，之后按步数平方根衰减</li></ul>",
		annotPara,
		"<p>下一步：用 base 配置在 WMT14 英德上复跑一遍，记 BLEU。</p>",
	}, "\n")
	rawHTML := newNoteHTML(body, []string{citationItemJSON(*cit)})
	n := note.Parse(rawHTML)
	if n.ReadOnly {
		t.Fatalf("fixture note parsed read-only: %s", rawHTML)
	}
	noteID := saveChildNote(t, a, parentID, n.HTML(n.Text))
	a.load()
	a.expandItem(parentID)
	a.openChildNote(noteID)
	if d, err := a.st.Detail(parentID); err == nil {
		a.sig().detail.Set(d)
	}
	a.openNote(noteID)
	return a, parentID, noteID
}

func TestNoteEditorP7MarginaliaLayoutAndActions(t *testing.T) {
	a, parentID, noteID := p7NoteRichFixture(t)

	tt := newV1Tester(t, a.notePane, 420, 740)
	tt.SetScale(2)
	frames(tt, 3)

	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"上级条目", "Attention Is All You Need", "条目笔记", "3 条批注", "1 个附件", "字"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("note pane missing %q: %s", want, texts)
		}
	}
	if !strings.Contains(a.ned.doc.Text().String(), "核心公式与实验复现要点") {
		t.Fatalf("note document missing title text")
	}

	toolbarLabels := []string{"格式化文本", "加粗", "斜体", "下划线", "无序列表", "有序列表", "引用", "添加链接", "删除线", "上标", "下标", "清除格式"}
	minY, maxY := float32(math.MaxFloat32), float32(-1)
	for _, lbl := range toolbarLabels {
		el, ok := tt.Find(lbl)
		if !ok {
			t.Fatalf("toolbar missing control %q", lbl)
		}
		cy := el.Y + el.H/2
		if cy < minY {
			minY = cy
		}
		if cy > maxY {
			maxY = cy
		}
	}
	if maxY-minY > 4 {
		t.Fatalf("toolbar wrapped onto multiple lines: y span %.1f..%.1f", minY, maxY)
	}

	foundAnnotPara := false
	idx := 0
	for range a.ned.doc.Text().Paragraphs() {
		if off := noteAnnotCommentRuneOffset(a.ned, idx); off > 0 {
			foundAnnotPara = true
		}
		idx++
	}
	if !foundAnnotPara {
		t.Fatal("annotation quote + comment paragraph not detected for 朱批 styling")
	}

	if got := formatNoteCitationLabel("(Vaswani, 2017, p. 1)"); !strings.Contains(got, "第 1 页") {
		t.Fatalf("citation display %q lacks 第 1 页", got)
	}
	cites := citationAttachments(t, a.ned)
	if len(cites) == 0 || cites[0].Width < 200 {
		t.Fatalf("expected full-width annotation citation atom, got %+v", cites)
	}

	boxes := a.ned.doc.VisibleParagraphs()
	if len(boxes) < 2 || boxes[1].Top-boxes[0].Top-boxes[0].Height < 20 {
		t.Fatalf("expected meta-line gap below title paragraph: %+v", boxes)
	}
	edR, ok := tt.Find("笔记")
	if !ok {
		t.Fatal("editor rect not found")
	}
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "条目笔记") {
			r, found := tt.Find(txt)
			if !found {
				t.Fatalf("meta text %q rect not found", txt)
			}
			wantMinY := edR.Y + boxes[0].Top + boxes[0].Height
			if r.Y < wantMinY {
				t.Fatalf("meta line y=%.1f appears above title bottom %.1f", r.Y, wantMinY)
			}
			break
		}
	}

	p7WriteShot(t, tt, "p7-wp7-note-light.png")
	if img := tt.Image(); img != nil {
		b := img.Bounds()
		redPx := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if c.R > 150 && int(c.R) > int(c.G)+50 && int(c.R) > int(c.B)+50 {
					redPx++
				}
			}
		}
		if redPx < 20 {
			t.Fatalf("expected 朱批 comment red pixels in note screenshot, got %d", redPx)
		}
	}

	darkTT := newV1Tester(t, func() {
		ui.Current().SetTheme(ui.DarkTheme())
		a.notePane()
	}, 420, 740)
	darkTT.SetScale(2)
	frames(darkTT, 3)
	p7WriteShot(t, darkTT, "p7-wp7-note-dark.png")

	if err := tt.Click("上级条目"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if a.sig().selID.Peek() != parentID || a.focusKid != 0 {
		t.Fatalf("after clicking parent link: selID=%d focusKid=%d, want parent=%d", a.sig().selID.Peek(), a.focusKid, parentID)
	}

	stored, err := a.st.Note(noteID)
	if err != nil || !strings.Contains(stored.HTML, `data-schema-version="9"`) {
		t.Fatalf("stored note HTML corrupted: %v %+v", err, stored)
	}
}

func TestNotesHubP7SingleRowFiltersAndRows(t *testing.T) {
	a := hubFixture(t)
	if err := a.st.Exec(`UPDATE annotations SET comment='比 RNN 少了顺序依赖，所以能整句并行' WHERE text='时间与空间'`); err != nil {
		t.Fatal(err)
	}
	a.hubReload()

	tt := newV1Tester(t, a.notesHubView, 920, 700)
	tt.SetScale(2)
	frames(tt, 3)

	filterLabels := []string{"范围", "类型", "颜色", "标签", "时间"}
	minY, maxY := float32(math.MaxFloat32), float32(-1)
	for _, lbl := range filterLabels {
		el, ok := tt.Find(lbl)
		if !ok {
			t.Fatalf("hub filters missing %q", lbl)
		}
		cy := el.Y + el.H/2
		if cy < minY {
			minY = cy
		}
		if cy > maxY {
			maxY = cy
		}
	}
	if maxY-minY > 6 {
		t.Fatalf("hub filter row wrapped: y span %.1f..%.1f", minY, maxY)
	}

	if _, ok := tt.Find("搜索文字和批注"); !ok {
		t.Fatalf("hub missing search field: %v", tt.Texts())
	}
	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"比 RNN 少了顺序依赖，所以能整句并行", "高亮 · 第 12 页"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("hub missing %q: %s", want, texts)
		}
	}

	p7WriteShot(t, tt, "p7-wp7-hub-light.png")

	darkTT := newV1Tester(t, func() {
		ui.Current().SetTheme(ui.DarkTheme())
		a.notesHubView()
	}, 920, 700)
	darkTT.SetScale(2)
	frames(darkTT, 3)
	p7WriteShot(t, darkTT, "p7-wp7-hub-dark.png")
}

func TestNoteMenuP7FourItemsAndConfig(t *testing.T) {
	a, _ := noteTestApp(t)
	childID := itemIDByKey(t, a, "NOTE0001")
	standaloneID := itemIDByKey(t, a, "NOTE0002")

	var targetID int64
	view := func() {
		ui.Button("笔记上下文测试").Key("note-ctx-target").Style(s.Padding(12)).
			ContextMenu(func(m *ui.Menu) {
				a.itemMenu(m, targetID)
			})
	}
	tt := newV1Tester(t, view, 400, 300)

	targetID = childID
	frames(tt, 2)
	if err := tt.RightClick("笔记上下文测试"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	gotChild := tt.Menu()
	wantChild := []string{"打开笔记", "改变上级条目…", "生成条目报告…", "-", "移到回收站…"}
	if strings.Join(gotChild, "|") != strings.Join(wantChild, "|") {
		t.Fatalf("child note menu = %v, want %v", gotChild, wantChild)
	}

	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)
	a.setMenuItemHidden("生成条目报告…", true)
	if err := tt.RightClick("笔记上下文测试"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	gotHidden := tt.Menu()
	for _, it := range gotHidden {
		if it == "生成条目报告…" {
			t.Fatalf("hidden item still shown in note menu: %v", gotHidden)
		}
	}
	a.setMenuItemHidden("生成条目报告…", false)
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)

	targetID = standaloneID
	frames(tt, 2)
	if err := tt.RightClick("笔记上下文测试"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	gotStandalone := tt.Menu()
	wantStandalone := []string{"打开笔记", "添加到分类", "创建上级条目…", "生成条目报告…", "-", "移到回收站…"}
	if strings.Join(gotStandalone, "|") != strings.Join(wantStandalone, "|") {
		t.Fatalf("standalone note menu = %v, want %v", gotStandalone, wantStandalone)
	}
}

func TestNoteP7EnUSTranslationSmoke(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a, _, _ := p7NoteRichFixture(t)
	a.ned.modified = time.Now().UTC().Format("2006-01-02 15:04:05")
	tt := newV1Tester(t, a.notePane, 420, 740)
	frames(tt, 2)
	texts := strings.Join(tt.Texts(), " | ")
	for _, want := range []string{"Saved", "Item Note", "3 annotations", "1 attachments", "chars"} {
		if !strings.Contains(texts, want) {
			t.Fatalf("en-US note pane missing %q: %s", want, texts)
		}
	}

	if len(reader.DefaultAnnotColors) == 0 {
		t.Fatal("DefaultAnnotColors empty")
	}
}
