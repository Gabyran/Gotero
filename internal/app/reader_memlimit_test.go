package app

import (
	"bytes"
	"context"
	"runtime/debug"
	"testing"

	"gotero/internal/pdfapi"
)

func TestReaderMemLimitRestoredOnOutOfOrderClose(t *testing.T) {
	orig := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(orig) })

	doc1, err := pdfapi.Demo{Pages: 2, Title: "One"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	doc2, err := pdfapi.Demo{Pages: 2, Title: "Two"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r1 := newNativeReader(doc1, nativeOptions{Key: "MEML0001", Title: "one.pdf", SkipFreeOS: true})
	r2 := newNativeReader(doc2, nativeOptions{Key: "MEML0002", Title: "two.pdf", SkipFreeOS: true})

	if got := debug.SetMemoryLimit(-1); got == orig {
		r1.close()
		r2.close()
		t.Fatalf("expected active reader to set memory limit, still %d", got)
	}

	r1.close()
	r2.close()

	if got := debug.SetMemoryLimit(-1); got != orig {
		t.Fatalf("memory limit after out-of-order close = %d, want original %d", got, orig)
	}
}
