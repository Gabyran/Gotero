package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func fileHash(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func importAttachApp(t *testing.T) *App {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.st.SetPref("autoRenameFiles", "false")
	return a
}

func writeTestFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func childAttachments(t *testing.T, st *store.Store, parent connector.Item) []connector.Item {
	t.Helper()
	kids, err := st.Children(context.Background(), 1, parent.Key)
	if err != nil {
		t.Fatal(err)
	}
	var out []connector.Item
	for _, k := range kids {
		if k.Data.ItemType == "attachment" {
			out = append(out, k)
		}
	}
	return out
}

func TestImportBibTeXAttachmentsAbsoluteAndRelative(t *testing.T) {
	dir := t.TempDir()
	pdf := writeTestFile(t, filepath.Join(dir, "paper.pdf"), "%PDF-1.4 relative")
	abs := writeTestFile(t, filepath.Join(dir, "linked", "abs.pdf"), "%PDF-1.4 absolute")
	bib := writeTestFile(t, filepath.Join(dir, "papers.bib"),
		"@article{rel,\n title = {Relative paper},\n file = {PDF:paper.pdf:application/pdf}\n}\n\n"+
			"@article{abs,\n title = {Absolute paper},\n file = {PDF:"+abs+":application/pdf}\n}\n")

	b := importAttachApp(t)
	out, err := b.importOneFile(bib, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.items != 2 || out.attach.Files != 2 || len(out.attach.Missing) != 0 || len(out.attach.Skipped) != 0 {
		t.Fatalf("import outcome %+v", out)
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "Relative paper"))
	if len(atts) != 1 {
		t.Fatalf("relative attachments %+v", atts)
	}
	if atts[0].Data.Title != "PDF" || atts[0].Data.LinkMode != "imported_file" {
		t.Fatalf("relative attachment %+v", atts[0].Data)
	}
	if got, want := fileHash(t, st.StoragePath(atts[0].Key, atts[0].Data.Filename)), fileHash(t, pdf); got != want {
		t.Fatalf("relative copy %s, want %s", got, want)
	}
	absAtts := childAttachments(t, st, itemByTitle(t, st, "Absolute paper"))
	if len(absAtts) != 1 {
		t.Fatalf("absolute attachments %+v", absAtts)
	}
	if got, want := fileHash(t, st.StoragePath(absAtts[0].Key, absAtts[0].Data.Filename)), fileHash(t, abs); got != want {
		t.Fatalf("absolute copy %s, want %s", got, want)
	}
}

func TestImportBibTeXSharedFileGetsOwnCopy(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "shared.pdf"), "%PDF-1.4 shared")
	bib := writeTestFile(t, filepath.Join(dir, "shared.bib"),
		"@article{one,\n title = {First},\n file = {PDF:shared.pdf:application/pdf}\n}\n\n"+
			"@article{two,\n title = {Second},\n file = {PDF:shared.pdf:application/pdf}\n}\n")
	b := importAttachApp(t)
	if _, err := b.importOneFile(bib, 1, 0); err != nil {
		t.Fatal(err)
	}
	st := reopen(t, b)
	first := childAttachments(t, st, itemByTitle(t, st, "First"))
	second := childAttachments(t, st, itemByTitle(t, st, "Second"))
	if len(first) != 1 || len(second) != 1 || first[0].Key == second[0].Key {
		t.Fatalf("shared file attachments %+v %+v", first, second)
	}
	if fileHash(t, st.StoragePath(first[0].Key, first[0].Data.Filename)) != fileHash(t, st.StoragePath(second[0].Key, second[0].Data.Filename)) {
		t.Fatal("two attachments of the same file differ")
	}
}

func TestImportRISAttachments(t *testing.T) {
	dir := t.TempDir()
	pdf := writeTestFile(t, filepath.Join(dir, "ris.pdf"), "%PDF-1.4 ris")
	writeTestFile(t, filepath.Join(dir, "PDF", "endnote.pdf"), "%PDF-1.4 endnote")
	ris := writeTestFile(t, filepath.Join(dir, "papers.ris"),
		"TY  - JOUR\nTI  - RIS paper\nL1  - "+pdf+"\nL1  - internal-pdf://endnote.pdf\nL2  - https://example.org/snapshot.html\nER  - \n")

	b := importAttachApp(t)
	out, err := b.importOneFile(ris, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.attach.Files != 2 || out.attach.Links != 1 {
		t.Fatalf("ris attachments %+v", out.attach)
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "RIS paper"))
	if len(atts) != 3 {
		t.Fatalf("ris attachment items %+v", atts)
	}
	var imported, links int
	for _, att := range atts {
		if att.Data.LinkMode == "linked_url" {
			links++
			if att.Data.URL != "https://example.org/snapshot.html" || att.Data.ContentType != "text/html" {
				t.Fatalf("linked attachment %+v", att.Data)
			}
			continue
		}
		imported++
		if att.Data.Filename != "ris.pdf" && att.Data.Filename != "endnote.pdf" {
			t.Fatalf("imported attachment %+v", att.Data)
		}
	}
	if imported != 2 || links != 1 {
		t.Fatalf("imported %d links %d", imported, links)
	}
}

func TestImportEndnoteXMLAttachment(t *testing.T) {
	dir := t.TempDir()
	src := writeTestFile(t, filepath.Join(dir, "library.Data", "PDF", "endnote paper.pdf"), "%PDF-1.4 endnote xml")
	xml := writeTestFile(t, filepath.Join(dir, "library.xml"),
		"<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<xml><records><record>\n"+
			"<ref-type name=\"Journal Article\">17</ref-type>\n"+
			"<contributors><authors><author>Doe, Jane</author></authors></contributors>\n"+
			"<titles><title>EndNote paper</title></titles>\n"+
			"<urls><pdf-urls><url>internal-pdf://endnote paper.pdf</url></pdf-urls></urls>\n"+
			"</record></records></xml>\n")

	b := importAttachApp(t)
	out, err := b.importOneFile(xml, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.attach.Files != 1 {
		t.Fatalf("endnote attachments %+v", out.attach)
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "EndNote paper"))
	if len(atts) != 1 {
		t.Fatalf("endnote attachment items %+v", atts)
	}
	if atts[0].Data.Title != "endnote paper" || atts[0].Data.ContentType != "application/pdf" {
		t.Fatalf("endnote attachment %+v", atts[0].Data)
	}
	if fileHash(t, st.StoragePath(atts[0].Key, atts[0].Data.Filename)) != fileHash(t, src) {
		t.Fatal("endnote attachment content differs")
	}
}

func TestImportAttachmentMissingFile(t *testing.T) {
	dir := t.TempDir()
	bib := writeTestFile(t, filepath.Join(dir, "missing.bib"),
		"@article{gone,\n title = {Missing file paper},\n file = {PDF:nowhere/gone.pdf:application/pdf}\n}\n")

	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.importPaths([]string{bib})
	a.imp.wg.Wait()

	if !strings.Contains(a.status, "已导入 1 个条目") {
		t.Fatalf("status %q", a.status)
	}
	if !strings.Contains(a.status, "1 个附件的文件没找到") || !strings.Contains(a.status, "gone.pdf") {
		t.Fatalf("status does not report the missing file: %q", a.status)
	}
	st := reopen(t, a)
	if atts := childAttachments(t, st, itemByTitle(t, st, "Missing file paper")); len(atts) != 0 {
		t.Fatalf("missing file still created %+v", atts)
	}
}

func TestImportAttachmentSymlinkSkipped(t *testing.T) {
	dir := t.TempDir()
	target := writeTestFile(t, filepath.Join(dir, "real.pdf"), "%PDF-1.4 real")
	if err := os.Symlink(target, filepath.Join(dir, "link.pdf")); err != nil {
		t.Skip("symlinks unavailable: " + err.Error())
	}
	bib := writeTestFile(t, filepath.Join(dir, "link.bib"),
		"@article{link,\n title = {Symlink paper},\n file = {PDF:link.pdf:application/pdf}\n}\n")
	b := importAttachApp(t)
	out, err := b.importOneFile(bib, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.attach.Files != 0 || len(out.attach.Skipped) != 1 || len(out.attach.Missing) != 0 {
		t.Fatalf("symlink attachment report %+v", out.attach)
	}
	st := reopen(t, b)
	if atts := childAttachments(t, st, itemByTitle(t, st, "Symlink paper")); len(atts) != 0 {
		t.Fatalf("symlink was imported: %+v", atts)
	}
}

func TestImportAttachmentCancelKeepsThingsConsistent(t *testing.T) {
	dir := t.TempDir()
	var entries []string
	for _, name := range []string{"one.pdf", "two.pdf", "three.pdf"} {
		writeTestFile(t, filepath.Join(dir, name), "%PDF-1.4 "+name)
		entries = append(entries, "@article{"+name+",\n title = {Paper "+name+"},\n file = {PDF:"+name+":application/pdf}\n}")
	}
	bib := writeTestFile(t, filepath.Join(dir, "many.bib"), strings.Join(entries, "\n\n")+"\n")

	b := importAttachApp(t)
	attachImportHook = func(done, total int) {
		if done == 1 {
			b.cancelImportAttachments()
		}
	}
	defer func() { attachImportHook = nil }()
	out, err := b.importOneFile(bib, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !out.attach.Canceled {
		t.Fatalf("attachment import was not canceled: %+v", out.attach)
	}
	if out.attach.Files != 1 {
		t.Fatalf("canceled after %d attachments, want 1", out.attach.Files)
	}
	st := reopen(t, b)
	items, err := st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	var regulars, attachments int
	for _, item := range items {
		switch item.Data.ItemType {
		case "attachment":
			attachments++
			if item.Data.ParentItem == "" {
				t.Fatalf("attachment without parent: %+v", item.Data)
			}
		case "note":
		default:
			regulars++
		}
	}
	if regulars != 3 || attachments != 1 {
		t.Fatalf("canceled import left %d items and %d attachments", regulars, attachments)
	}
	storage, err := os.ReadDir(filepath.Join(b.dir, "storage"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range storage {
		files, err := os.ReadDir(filepath.Join(b.dir, "storage", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f.Name(), ".part") {
				t.Fatalf("half copied file left: %s/%s", entry.Name(), f.Name())
			}
		}
	}
}

func TestImportCollectionsWithAttachments(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	colls, err := a.exportCollections(cid)
	if err != nil || len(colls) != 1 {
		t.Fatalf("collection tree %+v %v", colls, err)
	}
	base := t.TempDir()
	out := filepath.Join(base, "Roundtrip.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	if _, err := a.runExport(context.Background(), ids, colls, f, true, false, true, out); err != nil {
		t.Fatal(err)
	}
	dir, _ := exportBundle(out)

	b, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	result, err := b.importOneFile(filepath.Join(dir, "Roundtrip.rdf"), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.items != 2 || result.attach.Files != 1 {
		t.Fatalf("import outcome %+v", result)
	}
	b.refreshLibrary(0)
	outer, inner := int64(0), int64(0)
	for _, c := range b.sig().colls.Peek() {
		switch c.Name {
		case "Roundtrip":
			outer = c.ID
		case "Poesía":
			inner = c.ID
		}
	}
	if outer == 0 || inner == 0 || inner == outer {
		t.Fatalf("collections outer=%d inner=%d", outer, inner)
	}
	for _, c := range b.sig().colls.Peek() {
		if c.ID == inner && c.Parent != outer {
			t.Fatalf("Poesía parent %d, want %d", c.Parent, outer)
		}
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "A Study of Things"))
	if len(atts) != 1 {
		t.Fatalf("collection import lost the attachment: %+v", atts)
	}
}

func TestImportResultCarriesAttachments(t *testing.T) {
	svc := native.NewService(nil)
	data := []byte("@article{one,\n title = {Carried},\n file = {PDF:one.pdf:application/pdf}\n}\n")
	res, err := svc.Import(context.Background(), data, translate.ImportOptions{Filename: "carried.bib"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Attachments) != 1 {
		t.Fatalf("attachments %+v", res.Attachments)
	}
	att := res.Attachments[0]
	if att.ParentKey == "" || att.Path != "one.pdf" || att.MimeType != "application/pdf" {
		t.Fatalf("attachment %+v", att)
	}
	if len(res.Items) != 1 || res.Items[0]["key"] != att.ParentKey {
		t.Fatalf("attachment parent %q not in items %+v", att.ParentKey, res.Items)
	}
}

func TestImportClipboardAbsoluteAttachmentOnly(t *testing.T) {
	dir := t.TempDir()
	pdf := writeTestFile(t, filepath.Join(dir, "clip.pdf"), "%PDF-1.4 clipboard")
	a := importAttachApp(t)
	text := "@article{clip,\n title = {Clipboard paper},\n file = {PDF:" + pdf + ":application/pdf}\n}\n\n" +
		"@article{rel,\n title = {Clipboard relative},\n file = {PDF:local.pdf:application/pdf}\n}\n"
	if err := a.importText(text); err != nil {
		t.Fatal(err)
	}
	st := reopen(t, a)
	atts := childAttachments(t, st, itemByTitle(t, st, "Clipboard paper"))
	if len(atts) != 1 {
		t.Fatalf("clipboard attachments %+v", atts)
	}
	if fileHash(t, st.StoragePath(atts[0].Key, atts[0].Data.Filename)) != fileHash(t, pdf) {
		t.Fatal("clipboard attachment content differs")
	}
	if atts := childAttachments(t, st, itemByTitle(t, st, "Clipboard relative")); len(atts) != 0 {
		t.Fatalf("relative path from clipboard was imported: %+v", atts)
	}
	if !strings.Contains(a.status, "1 个附件跳过") {
		t.Fatalf("status %q", a.status)
	}
}

func TestImportAttachmentDirectorySkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "folder.pdf"), 0o755); err != nil {
		t.Fatal(err)
	}
	bib := writeTestFile(t, filepath.Join(dir, "folder.bib"),
		"@article{folder,\n title = {Folder paper},\n file = {PDF:folder.pdf:application/pdf}\n}\n")
	b := importAttachApp(t)
	out, err := b.importOneFile(bib, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.attach.Skipped) != 1 || out.attach.Files != 0 {
		t.Fatalf("folder attachment report %+v", out.attach)
	}
}

func TestImportAttachmentTooLargeSkipped(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.pdf")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxAttachBytes + 1); err != nil {
		f.Close()
		t.Skip("sparse files unavailable: " + err.Error())
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	bib := writeTestFile(t, filepath.Join(dir, "big.bib"),
		"@article{big,\n title = {Big paper},\n file = {PDF:big.pdf:application/pdf}\n}\n")
	b := importAttachApp(t)
	out, err := b.importOneFile(bib, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if out.attach.Files != 0 || len(out.attach.Skipped) != 1 || !strings.Contains(out.attach.Skipped[0], "2GB") {
		t.Fatalf("large attachment report %+v", out.attach)
	}
}

func TestEndnoteXMLBundleRoundTrip(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	srcAtts := childAttachments(t, a.st, itemByTitle(t, a.st, "A Study of Things"))
	if len(srcAtts) != 1 {
		t.Fatalf("export fixture attachments %+v", srcAtts)
	}
	base := t.TempDir()
	out := filepath.Join(base, "EndNote.xml")
	f := exportFormatByLabel(t, a, "Endnote XML")
	if _, err := a.runExport(context.Background(), ids, nil, f, false, false, true, out); err != nil {
		t.Fatal(err)
	}
	dir, _ := exportBundle(out)
	b, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	result, err := b.importOneFile(filepath.Join(dir, "EndNote.xml"), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.attach.Files != 1 {
		t.Fatalf("endnote bundle attachments %+v", result.attach)
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "A Study of Things"))
	if len(atts) != 1 {
		t.Fatalf("endnote bundle attachment items %+v", atts)
	}
	if fileHash(t, st.StoragePath(atts[0].Key, atts[0].Data.Filename)) != fileHash(t, a.st.StoragePath(srcAtts[0].Key, srcAtts[0].Data.Filename)) {
		t.Fatal("endnote bundle attachment content differs")
	}
}

func TestImportSummaryMentionsAttachments(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "done.pdf"), "%PDF-1.4 done")
	bib := writeTestFile(t, filepath.Join(dir, "done.bib"),
		"@article{done,\n title = {Summary paper},\n file = {PDF:done.pdf:application/pdf}\n}\n")
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.importPaths([]string{bib})
	a.imp.wg.Wait()
	if !strings.Contains(a.status, "已导入 1 个条目") || !strings.Contains(a.status, "带进来 1 个附件") {
		t.Fatalf("status %q", a.status)
	}
	if strings.Contains(a.status, "没找到") || strings.Contains(a.status, "跳过") {
		t.Fatalf("status mentions problems that did not happen: %q", a.status)
	}
}

func TestIsWindowsAbsPath(t *testing.T) {
	cases := map[string]bool{
		`C:\Users\me\a.pdf`:    true,
		`C:/Users/me/a.pdf`:    true,
		`d:\a.pdf`:             true,
		`\\server\share\a.pdf`: true,
		`//server/share/a.pdf`: true,
		`sub\dir\a.pdf`:        false,
		`sub/dir/a.pdf`:        false,
		`a.pdf`:                false,
		`name:with:colon.pdf`:  false,
		`\single\leading\a`:    false,
	}
	for in, want := range cases {
		if got := isWindowsAbsPath(in); got != want {
			t.Errorf("isWindowsAbsPath(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestFileURLPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{"file:///C:/Users/me/a.pdf", "C:/Users/me/a.pdf"},
		{"FILE:///C:/Users/me/a.pdf", "C:/Users/me/a.pdf"},
		{"file:///C:/My%20Docs/a.pdf", "C:/My Docs/a.pdf"},
		{"file://localhost/home/me/a.pdf", "/home/me/a.pdf"},
		{"file:///home/me/a.pdf", "/home/me/a.pdf"},
		{"file://server/share/a.pdf", "//server/share/a.pdf"},
		{"file:///D:/x/y.pdf", "D:/x/y.pdf"},
	}
	for _, c := range cases {
		got, ok := fileURLPath(c.in)
		if !ok || got != c.want {
			t.Errorf("fileURLPath(%q) = %q, %v, want %q", c.in, got, ok, c.want)
		}
	}
	if _, ok := fileURLPath("https://example.org/a.pdf"); ok {
		t.Error("http URL treated as file URL")
	}
}

func TestEndnoteBundleParts(t *testing.T) {
	cases := []struct {
		in   string
		base string
		tail string
		ok   bool
	}{
		{`C:\libs\EndNote\EndNote.Data\PDF\ZGGQQX7N\study.pdf`, "C:/libs/EndNote", "ZGGQQX7N/study.pdf", true},
		{"C:/libs/EndNote/EndNote.Data/PDF/ZGGQQX7N/study.pdf", "C:/libs/EndNote", "ZGGQQX7N/study.pdf", true},
		{`C:\libs\EndNote\EndNote.Data/PDF\ZGGQQX7N\study.pdf`, "C:/libs/EndNote", "ZGGQQX7N/study.pdf", true},
		{"/home/me/library.Data/PDF/a b.pdf", "/home/me", "a b.pdf", true},
		{"/home/me/library.Data/PDF/", "", "", false},
		{"/home/me/storage/ATTACH01/a.pdf", "", "", false},
	}
	for _, c := range cases {
		base, tail, ok := endnoteBundleParts(c.in)
		if ok != c.ok {
			t.Errorf("endnoteBundleParts(%q) ok = %v, want %v", c.in, ok, c.ok)
			continue
		}
		if !ok {
			continue
		}
		if base != c.base || tail != c.tail {
			t.Errorf("endnoteBundleParts(%q) = %q, %q, want %q, %q", c.in, base, tail, c.base, c.tail)
		}
	}
}

func TestDropBibTeXBringsAttachments(t *testing.T) {
	dir := t.TempDir()
	pdf := writeTestFile(t, filepath.Join(dir, "dropped.pdf"), "%PDF-1.4 dropped")
	bib := writeTestFile(t, filepath.Join(dir, "dropped.bib"),
		"@article{drop,\n title = {Dropped paper},\n file = {PDF:dropped.pdf:application/pdf}\n}\n")

	b := importAttachApp(t)
	b.dropFiles(dropTarget{lib: 1, name: libName}, []string{bib})
	b.imp.wg.Wait()
	if !strings.Contains(b.status, "带进来 1 个附件") {
		t.Fatalf("status %q", b.status)
	}
	st := reopen(t, b)
	atts := childAttachments(t, st, itemByTitle(t, st, "Dropped paper"))
	if len(atts) != 1 {
		t.Fatalf("dropped attachments %+v", atts)
	}
	if fileHash(t, st.StoragePath(atts[0].Key, atts[0].Data.Filename)) != fileHash(t, pdf) {
		t.Fatal("dropped attachment content differs")
	}
}

func TestAttachProgressHasCancelButton(t *testing.T) {
	a, _ := freshApp(t)
	setAttachProgress(2, 5, true)
	t.Cleanup(func() { setAttachProgress(0, 0, false) })
	tt := newV1Tester(t, a.statusbar, 900, 24)
	tt.Frame()
	if !tt.HasText("附件 2/5") {
		t.Fatalf("status bar = %v", tt.Texts())
	}
	if !tt.HasText("取消") {
		needsWP(t, "WP-3c", "barTextButton")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !strings.Contains(a.status, "现在没有在导入附件") {
		t.Fatalf("status = %q", a.status)
	}
}
