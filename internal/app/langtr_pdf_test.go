//go:build mygo_v0_pending

package app

import (
	"bytes"
	"fmt"
	"testing"
)

var winAnsi = map[rune]byte{
	'á': 0xe1, 'é': 0xe9, 'í': 0xed, 'ó': 0xf3, 'ú': 0xfa, 'ü': 0xfc,
	'Á': 0xc1, 'É': 0xc9, 'Í': 0xcd, 'Ó': 0xd3, 'Ú': 0xda, 'Ü': 0xdc,
	'ñ': 0xf1, 'Ñ': 0xd1, '¿': 0xbf, '¡': 0xa1, '«': 0xab, '»': 0xbb,
	'—': 0x97, '’': 0x92, '“': 0x93, '”': 0x94,
}

func buildSpanishPDF(t *testing.T, lines []string) []byte {
	t.Helper()
	var content bytes.Buffer
	content.WriteString("BT\n/F1 13 Tf\n")
	y := 720
	for _, ln := range lines {
		fmt.Fprintf(&content, "1 0 0 1 72 %d Tm\n", y)
		enc := make([]byte, 0, len(ln))
		for _, r := range ln {
			b, ok := winAnsi[r]
			if !ok {
				b = byte(r)
			}
			if b == '(' || b == ')' || b == '\\' {
				enc = append(enc, '\\')
			}
			enc = append(enc, b)
		}
		content.WriteString("(")
		content.Write(enc)
		content.WriteString(") Tj\n")
		y -= 22
	}
	content.WriteString("ET\n")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, o := range objs {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return buf.Bytes()
}
