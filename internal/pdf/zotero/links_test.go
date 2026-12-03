package zotero

import (
	"bytes"
	"fmt"
	"testing"

	"gotero/internal/pdf"
)

func linksPDFData() []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R /Names << /Dests << /Names [(chapter) [5 0 R /FitH 200]] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Annots [6 0 R 7 0 R 8 0 R 10 0 R 11 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Rotate 90 /Annots [9 0 R] >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 300 150 320] /A << /S /GoTo /D [4 0 R /XYZ 100 250 null] >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 250 150 270] /Dest (chapter) >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 200 150 220] /A << /S /URI /URI (https://example.org/page) >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [40 100 120 140] /A << /S /URI /URI (https://example.org/rotated) >> >>",
		"<< /Type /Annot /Subtype /Square /Rect [10 10 40 40] >>",
		"<< /Type /Annot /Subtype /Link /F 2 /Rect [200 200 240 220] /A << /S /URI /URI (https://example.org/hidden) >> >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func openLinksPDF(t *testing.T) *pdf.Document {
	t.Helper()
	doc, err := pdf.OpenBytes(linksPDFData(), pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func TestLinksGoToNamedAndURI(t *testing.T) {
	doc := openLinksPDF(t)
	links := Links(doc, 0)
	if len(links) != 3 {
		t.Fatalf("links = %d: %+v", len(links), links)
	}
	gotoLink := links[0]
	if got := gotoLink.Rect; got != [4]float64{50, 80, 150, 100} {
		t.Fatalf("goto rect = %v", got)
	}
	if gotoLink.URL != "" || gotoLink.Page != 1 {
		t.Fatalf("goto target = %+v", gotoLink)
	}
	if gotoLink.X != 100 || gotoLink.Y != 150 {
		t.Fatalf("goto point = %v %v", gotoLink.X, gotoLink.Y)
	}
	named := links[1]
	if got := named.Rect; got != [4]float64{50, 130, 150, 150} {
		t.Fatalf("named rect = %v", got)
	}
	if named.Page != 2 || named.X != 0 || named.Y != 200 {
		t.Fatalf("named target = %+v", named)
	}
	uri := links[2]
	if got := uri.Rect; got != [4]float64{50, 180, 150, 200} {
		t.Fatalf("uri rect = %v", got)
	}
	if uri.URL != "https://example.org/page" || uri.Page != -1 {
		t.Fatalf("uri target = %+v", uri)
	}
}
