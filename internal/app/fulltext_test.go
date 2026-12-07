//go:build mygo_v0_pending

package app

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/importer"
)

func writeTestEPUB(t *testing.T, chapters ...string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var manifest, spine strings.Builder
	add := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	for i, body := range chapters {
		href := "text/c" + itoa(i+1) + ".xhtml"
		manifest.WriteString(`<item id="c` + itoa(i+1) + `" href="` + href + `" media-type="application/xhtml+xml"/>`)
		spine.WriteString(`<itemref idref="c` + itoa(i+1) + `"/>`)
		add("OEBPS/"+href, `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>`+body+`</p></body></html>`)
	}
	add("OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="id">x</dc:identifier><dc:title>样本</dc:title></metadata><manifest>`+manifest.String()+`</manifest><spine>`+spine.String()+`</spine></package>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "book.epub")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func waitApp(t *testing.T, a *App, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.settle()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("等待超时")
}

func searchHits(t *testing.T, a *App, q string) map[int64]bool {
	t.Helper()
	hits, err := a.st.Search(q, 20)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]bool{}
	for _, h := range hits {
		out[h.ID] = true
	}
	return out
}

func TestAttachFileExtractsFullTextAutomatically(t *testing.T) {
	a, _ := freshApp(t)
	var got []importer.TextRequest
	a.ft.src = func(ctx context.Context, req importer.TextRequest) (string, int, error) {
		got = append(got, req)
		return "雾港手记：陆怀川的一页。", 1, nil
	}
	book := addBook(t, a, "雾港手记", "陆", "2024")
	bookID := a.itemIDByKey(book.Key)
	if bookID == 0 {
		t.Fatal("book not saved")
	}
	att, err := a.attachFile(context.Background(), a.itemTarget(bookID), writeTestEPUB(t, "第一章"), false)
	if err != nil {
		t.Fatal(err)
	}
	attID := a.itemIDByKey(att.Key)
	if attID == 0 {
		t.Fatal("attachment not saved")
	}
	waitApp(t, a, func() bool { return searchHits(t, a, "陆怀川")[attID] })
	if len(got) != 1 || got[0].ContentType != "application/epub+zip" {
		t.Fatalf("source calls = %+v", got)
	}
}

func TestFullTextStoreSaveFileQueuesExtraction(t *testing.T) {
	a, _ := freshApp(t)
	a.ft.src = func(ctx context.Context, req importer.TextRequest) (string, int, error) {
		return "浏览器插件保存的快照正文。", 0, nil
	}
	book := addBook(t, a, "网页条目", "王", "2024")
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "attachment", ParentItem: book.Key, Title: "快照", ContentType: "text/html",
		LinkMode: "imported_url", Filename: "snap.html",
	}})
	if err != nil {
		t.Fatal(err)
	}
	st := fullTextStore{Store: a.st, app: a}
	if err := st.SaveFile(context.Background(), saved[0].Key, connector.File{
		Data: []byte(`<html><body><p>浏览器插件保存的快照正文。</p></body></html>`), ContentType: "text/html", Filename: "snap.html",
	}); err != nil {
		t.Fatal(err)
	}
	waitApp(t, a, func() bool { return len(searchHits(t, a, "快照正文")) > 0 })
}

func TestRebuildFulltextExtractsThenIndexes(t *testing.T) {
	a, _ := freshApp(t)
	a.ft.src = func(ctx context.Context, req importer.TextRequest) (string, int, error) {
		return "重建索引时的中文和 canción。", 1, nil
	}
	book := addBook(t, a, "重建", "李", "2024")
	bookID := a.itemIDByKey(book.Key)
	if bookID == 0 {
		t.Fatal("book not saved")
	}
	epubID, err := a.st.AddAttachment(bookID, writeTestEPUB(t, "一"), false)
	if err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snap.html")
	if err := os.WriteFile(snap, []byte(`<html><body><p>快照</p></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	snapID, err := a.st.AddAttachment(bookID, snap, false)
	if err != nil {
		t.Fatal(err)
	}
	a.rebuildFulltext()
	waitApp(t, a, func() bool { return !a.set.ftBusy })
	if a.set.ftErr != "" {
		t.Fatalf("err = %q", a.set.ftErr)
	}
	if a.set.ftDone != 2 || a.set.ftTotal != 2 {
		t.Fatalf("progress = %d/%d", a.set.ftDone, a.set.ftTotal)
	}
	if a.set.ftCancel != nil {
		t.Fatal("cancel not cleared")
	}
	waitApp(t, a, func() bool { return searchHits(t, a, "cancion")[epubID] })
	if hints := searchHits(t, a, "canción"); !hints[epubID] {
		t.Fatalf("带重音的西语搜不到：%v", hints)
	}
	if !searchHits(t, a, "中文")[snapID] {
		t.Fatalf("重建后搜不到中文：%v", searchHits(t, a, "中文"))
	}
	if a.set.ftCount == 0 {
		t.Fatalf("index count = %d", a.set.ftCount)
	}
}

func TestRebuildFulltextCancel(t *testing.T) {
	a, _ := freshApp(t)
	calls := 0
	a.ft.src = func(ctx context.Context, req importer.TextRequest) (string, int, error) {
		calls++
		if calls == 2 {
			a.set.ftCancel()
		}
		return "第 " + itoa(calls) + " 个附件", 1, nil
	}
	book := addBook(t, a, "取消", "赵", "2024")
	bookID := a.itemIDByKey(book.Key)
	if bookID == 0 {
		t.Fatal("book not saved")
	}
	for i := 0; i < 3; i++ {
		if _, err := a.st.AddAttachment(bookID, writeTestEPUB(t, "章"+itoa(i)), false); err != nil {
			t.Fatal(err)
		}
	}
	a.rebuildFulltext()
	waitApp(t, a, func() bool { return !a.set.ftBusy })
	if calls >= 3 {
		t.Fatalf("取消后还在抽取：calls=%d", calls)
	}
	if !strings.Contains(a.status, "取消") {
		t.Fatalf("status = %q", a.status)
	}
	if a.set.ftErr != "" {
		t.Fatalf("err = %q", a.set.ftErr)
	}
}
