package pdf

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"testing"
)

func TestDocumentPurgeCache(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, 6)
	writeObj := func(id int, body string) {
		offs[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	stream := "BT /F1 12 Tf 20 100 Td (Hello PurgeCache) Tj ET"
	writeObj(5, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream))
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 6\n0000000000 65535 f \n")
	for i := 1; i <= 5; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", xref)

	doc, err := OpenBytes(buf.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()

	page, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
	if err := page.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	doc.PurgeCache()
	if g, gb, imgs, ib := doc.cache.Stats(); g != 0 || gb != 0 || imgs != 0 || ib != 0 {
		t.Fatalf("cache not empty after PurgeCache: glyphs=%d(%dB) images=%d(%dB)", g, gb, imgs, ib)
	}
	// Document must remain fully re-renderable after PurgeCache.
	if err := page.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
		t.Fatalf("re-render after PurgeCache failed: %v", err)
	}
}
