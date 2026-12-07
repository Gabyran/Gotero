package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"gotero/internal/importer"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func buildTestCAJBytes(t *testing.T, pageTexts []string, tocTitles []string) []byte {
	t.Helper()
	var body bytes.Buffer
	for i, txt := range pageTexts {
		fontObj := (i+1)*10 + 1
		contentObj := (i+1)*10 + 2
		pageObj := (i+1)*10 + 3
		stream := fmt.Sprintf("BT /F1 14 Tf 72 720 Td (%s) Tj ET", txt)
		fmt.Fprintf(&body, "%d 0 obj\r\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\r\nendobj\r\n", fontObj)
		fmt.Fprintf(&body, "%d 0 obj\r\n<< /Length %d >>\r\nstream\r\n%s\r\nendstream\r\nendobj\r\n", contentObj, len(stream), stream)
		fmt.Fprintf(&body, "%d 0 obj\r\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>\r\nendobj\r\n",
			pageObj, fontObj, contentObj)
	}

	const entrySize = 0x134
	tocEnd := 0x114 + len(tocTitles)*entrySize
	ptrOff := tocEnd
	pdfStart := ptrOff + 4
	buf := make([]byte, pdfStart)
	copy(buf[0:4], []byte("CAJ\x00"))
	binary.LittleEndian.PutUint32(buf[0x10:0x14], uint32(len(pageTexts)))
	binary.LittleEndian.PutUint32(buf[0x14:0x18], uint32(ptrOff))
	binary.LittleEndian.PutUint32(buf[0x110:0x114], uint32(len(tocTitles)))
	enc := simplifiedchinese.GB18030.NewEncoder()
	for i, title := range tocTitles {
		gb, err := enc.Bytes([]byte(title))
		if err != nil {
			t.Fatalf("encode GB18030: %v", err)
		}
		off := 0x114 + i*entrySize
		copy(buf[off:off+255], gb)
		copy(buf[off+280:off+291], []byte(fmt.Sprintf("%d", min(i+1, len(pageTexts)))))
		binary.LittleEndian.PutUint32(buf[off+304:off+308], 1)
	}
	binary.LittleEndian.PutUint32(buf[ptrOff:ptrOff+4], uint32(pdfStart))
	buf = append(buf, body.Bytes()...)
	return buf
}

func TestCAJAttachContentType(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"paper.caj", "thesis.nh", "legacy.kdh"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("CAJ\x00dummy"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := contentTypeOf(p); got != "application/caj" {
			t.Fatalf("contentTypeOf(%q) = %q, want application/caj", name, got)
		}
	}
}

func TestCAJOpenInNativeReaderAndProtectOriginal(t *testing.T) {
	a, _ := freshApp(t)
	t.Cleanup(a.closeAllTabs)

	cajBytes := buildTestCAJBytes(t, []string{"CNKI Reader Page 1", "CNKI Reader Page 2"}, []string{"第一章 引言", "第二章 实验"})
	book := addBook(t, a, "知网论文测试", "张三", "2024")
	attID, origPath := writeAttachment(t, a, book, "cnki_paper.caj", cajBytes, "application/caj")

	tt := newV1Tester(t, a.rootView, 1240, 900)
	tt.Frame()

	// Double-click / open CAJ directly in Gotero's native reader.
	a.openAttachment(attID, "application/caj")
	if !waitActivePage(tt, a, 20*time.Second) {
		t.Fatalf("CAJ page never rendered in native reader, status = %q", a.status)
	}

	r := a.activeReader()
	if r == nil {
		t.Fatalf("expected active nativeReader for CAJ attachment")
	}
	if r.pages != 2 {
		t.Fatalf("nativeReader pages = %d, want 2", r.pages)
	}
	if len(r.outline) != 2 || r.outline[0].Title != "第一章 引言" || r.outline[1].Title != "第二章 实验" {
		t.Fatalf("unexpected CAJ outlines in reader: %+v", r.outline)
	}

	// Verify in-place PDF mutation refuses to overwrite the original .caj file.
	err := r.rewritePageFile(func(ctx context.Context, ed pdfapi.Editor) ([]byte, error) {
		return []byte("%PDF-1.4 mutated"), nil
	})
	if err == nil || !strings.Contains(err.Error(), "转换为 PDF") {
		t.Fatalf("rewritePageFile on CAJ err = %v, want safe refusal mentioning 转换为 PDF", err)
	}

	// Verify original .caj bytes on disk are completely untouched.
	diskBytes, err := os.ReadFile(origPath)
	if err != nil {
		t.Fatalf("read original caj: %v", err)
	}
	if !bytes.Equal(diskBytes, cajBytes) {
		t.Fatalf("original .caj file was modified")
	}
}

func TestCAJConvertToPDFAndContextMenu(t *testing.T) {
	a, _ := freshApp(t)
	t.Cleanup(a.closeAllTabs)

	cajBytes := buildTestCAJBytes(t, []string{"Converted PDF Page 1", "Converted PDF Page 2"}, []string{"引言", "结论"})
	book := addBook(t, a, "知网待转换文献", "李四", "2025")
	bookID := savedItemID(t, a, book.Key)
	attID := attachTestFileWithMime(t, a, book.Key, "thesis.caj", cajBytes, "application/caj")
	origPath, err := a.filePathOf(attID)
	if err != nil {
		t.Fatal(err)
	}
	otherBook := addBook(t, a, "普通英文文献", "Smith", "2024")
	otherBookID := savedItemID(t, a, otherBook.Key)
	a.reload()

	tt := newV1Tester(t, a.mainTestView, 1240, 900)
	tt.Frame()

	// Verify menu visibility: shown for CAJ attachment and its parent item, hidden for non-CAJ item.
	if !a.showConvertCAJ([]int64{attID}) {
		t.Fatalf("showConvertCAJ(attID) = false, want true")
	}
	if !a.showConvertCAJ([]int64{bookID}) {
		t.Fatalf("showConvertCAJ(bookID) = false, want true")
	}
	if a.showConvertCAJ([]int64{otherBookID}) {
		t.Fatalf("showConvertCAJ(otherBookID) = true, want false")
	}
	if got := attachmentViewLabel("application/caj"); got != "查看 CAJ" {
		t.Fatalf("attachmentViewLabel(caj) = %q, want 查看 CAJ", got)
	}
	if got := previewKind("application/caj"); got != "pdf" {
		t.Fatalf("previewKind(caj) = %q, want pdf", got)
	}

	// Convert CAJ to sibling PDF attachment.
	saved, err := a.convertCAJAttachment(context.Background(), attID)
	if err != nil {
		t.Fatalf("convertCAJAttachment failed: %v", err)
	}
	if saved.Data.ContentType != "application/pdf" {
		t.Fatalf("converted ContentType = %q, want application/pdf", saved.Data.ContentType)
	}
	if saved.Data.Filename != "thesis.pdf" {
		t.Fatalf("converted Filename = %q, want thesis.pdf", saved.Data.Filename)
	}

	// Original .caj must still exist and remain untouched.
	origDisk, err := os.ReadFile(origPath)
	if err != nil || !bytes.Equal(origDisk, cajBytes) {
		t.Fatalf("original .caj file missing or altered (err=%v)", err)
	}

	// Converted PDF must open cleanly in nativeEngine with 2 pages and outlines.
	doc, dispose, err := a.wp2bOpenNativeDocument(saved.Key)
	if err != nil {
		t.Fatalf("openNativeDocument(converted PDF) failed: %v", err)
	}
	if doc == nil {
		t.Fatal("openNativeDocument returned nil")
	}
	defer func() {
		doc.Close()
		if dispose != nil {
			dispose()
		}
	}()
	if doc.PageCount() != 2 {
		t.Fatalf("converted PDF PageCount = %d, want 2", doc.PageCount())
	}
	outlines, err := doc.Outline(context.Background())
	if err != nil || len(outlines) != 2 || outlines[0].Title != "引言" || outlines[1].Title != "结论" {
		t.Fatalf("converted PDF outlines = %+v (err=%v)", outlines, err)
	}

	// Verify UI renders the item with attachments cleanly after reload.
	a.reload()
	stepFrames(tt, 4)
	if !tt.HasText("知网待转换文献") {
		t.Fatalf("expected library view to render 知网待转换文献")
	}
}

func TestCAJFullTextExtraction(t *testing.T) {
	cajBytes := buildTestCAJBytes(t, []string{"Fulltext Searchable CAJ"}, nil)
	src := importer.EngineFileTextSource(pdfengine.Engine{})
	text, pages, err := src(context.Background(), importer.TextRequest{
		Key:         "CAJFT001",
		ContentType: "application/caj",
		Filename:    "paper.caj",
		Data:        cajBytes,
	})
	if err != nil {
		t.Fatalf("EngineFileTextSource(CAJ) failed: %v", err)
	}
	if pages != 1 || !strings.Contains(text, "Fulltext Searchable CAJ") {
		t.Fatalf("got pages=%d text=%q", pages, text)
	}
}

// P1-4 regression: concurrent openNativeDocument on the same uncached CAJ file
// must not race on a shared temp file or produce corrupted cache.
func TestCAJConcurrentOpenNativeDocument(t *testing.T) {
	a, _ := freshApp(t)
	t.Cleanup(a.closeAllTabs)

	cajBytes := buildTestCAJBytes(t, []string{"Concurrent Page 1", "Concurrent Page 2"}, nil)
	book := addBook(t, a, "并发打开 CAJ 测试", "王五", "2025")
	attID := attachTestFileWithMime(t, a, book.Key, "concurrent.caj", cajBytes, "application/caj")
	key, err := a.st.ItemKey(attID)
	if err != nil {
		t.Fatalf("ItemKey: %v", err)
	}
	if probe, dispose, perr := a.openNativeDocument(key); perr != nil {
		t.Fatalf("openNativeDocument(CAJ): %v", perr)
	} else if probe != nil {
		probe.Close()
		if dispose != nil {
			dispose()
		}
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			doc, dispose, err := a.openNativeDocument(key)
			if err != nil {
				errs <- err
				return
			}
			defer func() {
				doc.Close()
				if dispose != nil {
					dispose()
				}
			}()
			if doc.PageCount() != 2 {
				errs <- fmt.Errorf("PageCount = %d, want 2", doc.PageCount())
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent openNativeDocument failed: %v", err)
	}
}

// P1-5 & P2-1 regression: parent item preview targets CAJ attachment, and
// AnnotationSources includes CAJ annotations for "从批注添加笔记".
func TestCAJParentPreviewAndAnnotationSources(t *testing.T) {
	a, _ := freshApp(t)
	t.Cleanup(a.closeAllTabs)

	cajBytes := buildTestCAJBytes(t, []string{"Preview Parent CAJ"}, nil)
	book := addBook(t, a, "父条目预览与批注测试", "赵六", "2025")
	bookID := savedItemID(t, a, book.Key)
	attID := attachTestFileWithMime(t, a, book.Key, "preview.caj", cajBytes, "application/caj")
	attKey, err := a.st.ItemKey(attID)
	if err != nil {
		t.Fatalf("ItemKey: %v", err)
	}

	// 1. Parent item previewTarget must pick the CAJ attachment and render page 0.
	detail, err := a.st.Detail(bookID)
	if err != nil {
		t.Fatalf("Detail(bookID): %v", err)
	}
	gotAtt, gotCT := a.previewTarget(detail)
	if gotAtt != attID || gotCT != "application/caj" {
		t.Fatalf("previewTarget(parent) = (%d, %q), want (%d, application/caj)", gotAtt, gotCT, attID)
	}
	if probe, dispose, perr := a.openNativeDocument(attKey); probe != nil || perr != nil {
		if probe != nil {
			probe.Close()
			if dispose != nil {
				dispose()
			}
		}
		img, pages, _, err := a.previewRender(attKey, previewKind(gotCT), 0)
		if err != nil || pages != 1 || img == nil {
			t.Fatalf("previewRender(CAJ) = (img=%v, pages=%d, err=%v)", img != nil, pages, err)
		}
	}

	// 2. Parent item AnnotationSources must include the CAJ attachment key.
	if err := a.st.SaveAnnotation(context.Background(), reader.Annotation{
		Key:     "CAJANN01",
		Library: reader.Library{Type: "user", ID: 1},
		Data: reader.AnnotationData{
			Key:                 "CAJANN01",
			ItemType:            "annotation",
			ParentItem:          attKey,
			AnnotationType:      "highlight",
			AnnotationText:      "CAJ 批注摘录",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00000",
			AnnotationPosition:  `{"pageIndex":0,"rects":[[0,0,10,10]]}`,
		},
	}); err != nil {
		t.Fatalf("SaveAnnotation: %v", err)
	}
	parentID, keys, err := a.st.AnnotationSources(bookID)
	if err != nil || parentID != bookID || len(keys) != 1 || keys[0] != attKey {
		t.Fatalf("AnnotationSources(bookID) = (%d, %v, %v), want (%d, [%s], nil)", parentID, keys, err, bookID, attKey)
	}
}

// P2-4 regression: converting a linked_file CAJ attachment preserves its real filename.
func TestCAJConvertLinkedFilePreservesFilename(t *testing.T) {
	a, _ := freshApp(t)
	t.Cleanup(a.closeAllTabs)

	cajBytes := buildTestCAJBytes(t, []string{"Linked CAJ Content"}, nil)
	srcPath := filepath.Join(t.TempDir(), "my_linked_thesis.caj")
	if err := os.WriteFile(srcPath, cajBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	book := addBook(t, a, "链接 CAJ 文献", "钱七", "2025")
	savedAtt, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: book.Key, name: "链接 CAJ 文献"}, srcPath, true)
	if err != nil {
		t.Fatalf("attachFile(linked): %v", err)
	}
	attID := savedItemID(t, a, savedAtt.Key)

	converted, err := a.convertCAJAttachment(context.Background(), attID)
	if err != nil {
		t.Fatalf("convertCAJAttachment(linked) failed: %v", err)
	}
	if converted.Data.Filename != "my_linked_thesis.pdf" {
		t.Fatalf("converted linked filename = %q, want my_linked_thesis.pdf", converted.Data.Filename)
	}
}
