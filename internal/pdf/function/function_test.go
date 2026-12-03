package function

import (
	"math"
	"testing"

	"gotero/internal/pdf/cos"
)

func ps(t *testing.T, src string, domain, rng []float64, in []float64) []float64 {
	t.Helper()
	prog, err := compilePS([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	f := &psFunc{base: base{domain: domain, rng: rng}, prog: prog}
	out := make([]float64, f.Out())
	f.Eval(in, out)
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func doc(t *testing.T, body string) (*cos.Doc, cos.Object) {
	t.Helper()
	pdf := "%PDF-1.4\n1 0 obj\n" + body + "\nendobj\ntrailer\n<< /Root 2 0 R >>\n2 0 obj << /Type /Catalog /Pages 3 0 R >> endobj\n3 0 obj << /Type /Pages /Count 0 /Kids [] >> endobj\n%%EOF\n"
	d, err := cos.OpenBytes([]byte(pdf), cos.Options{})
	if err != nil {
		t.Fatal(err)
	}
	o, _ := d.Get(cos.Ref{Num: 1})
	return d, o
}
