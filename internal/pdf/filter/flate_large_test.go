package filter

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"context"
	"errors"
	"os"
	"sync"
	"testing"
)

func wp1CompressZlib(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func wp1CompressRawFlate(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func wp1VectorPayload(size int) []byte {
	unit := []byte("q 1 0 0 1 1603.98 2816.1499 cm\n0 0 m\n4.19 0 8.22 1.67 11.18 4.63 c\n14.15 7.6 15.81 11.62 15.81 15.81 c\nh\nf\nQ\n")
	out := make([]byte, 0, size)
	for len(out) < size {
		rem := size - len(out)
		if rem >= len(unit) {
			out = append(out, unit...)
		} else {
			out = append(out, unit[:rem]...)
		}
	}
	return out
}

func TestWP1FlateLargeStreamExactCapAndLowAlloc(t *testing.T) {
	raw := wp1VectorPayload(16 << 20)
	comp := wp1CompressZlib(t, raw)

	out, err := Decode("FlateDecode", comp, DefaultParams(), 0)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if !bytes.Equal(out, raw) {
		t.Fatalf("decoded mismatch: len got %d want %d", len(out), len(raw))
	}
	if cap(out) != len(out) {
		t.Fatalf("large stream over-allocated capacity: cap=%d len=%d", cap(out), len(out))
	}

	br := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			got, derr := Decode("FlateDecode", comp, DefaultParams(), 0)
			if derr != nil || len(got) != len(raw) {
				b.Fatalf("decode failed: len=%d err=%v", len(got), derr)
			}
		}
	})
	maxBytes := int64(len(raw)) * 2
	if br.AllocedBytesPerOp() >= maxBytes {
		t.Fatalf("large flate alloc bytes/op = %d, want < %d (raw=%d)", br.AllocedBytesPerOp(), maxBytes, len(raw))
	}
}

func TestWP1FlateEdgeCases(t *testing.T) {
	small := []byte("0 0 m 10 20 l S")
	smallComp := wp1CompressZlib(t, small)
	gotSmall, err := Decode("FlateDecode", smallComp, DefaultParams(), 0)
	if err != nil || !bytes.Equal(gotSmall, small) {
		t.Fatalf("small decode: got %q err %v", gotSmall, err)
	}

	withWS := append([]byte("  \r\n\t"), smallComp...)
	gotWS, err := Decode("FlateDecode", withWS, DefaultParams(), 0)
	if err != nil || !bytes.Equal(gotWS, small) {
		t.Fatalf("leading ws decode: got %q err %v", gotWS, err)
	}

	rawDeflate := wp1CompressRawFlate(t, small)
	gotRaw, err := Decode("FlateDecode", rawDeflate, DefaultParams(), 0)
	if err != nil || !bytes.Equal(gotRaw, small) {
		t.Fatalf("raw deflate decode: got %q err %v", gotRaw, err)
	}

	large := wp1VectorPayload(6 << 20)
	largeComp := wp1CompressZlib(t, large)

	pHint := DefaultParams()
	pHint.Hint = len(large)
	gotHint, err := Decode("FlateDecode", largeComp, pHint, 0)
	if err != nil || !bytes.Equal(gotHint, large) {
		t.Fatalf("hinted decode mismatch: len=%d err=%v", len(gotHint), err)
	}

	for _, lim := range []int{100, 3 << 20} {
		limited, lerr := Decode("FlateDecode", largeComp, DefaultParams(), lim)
		if !errors.Is(lerr, ErrLimit) {
			t.Fatalf("limit=%d expected ErrLimit, got %v", lim, lerr)
		}
		if len(limited) != lim || !bytes.Equal(limited, large[:lim]) {
			t.Fatalf("limit=%d content mismatch: len=%d", lim, len(limited))
		}
	}

	ctx := &cancelLater{Context: context.Background(), left: 2}
	_, cerr := flateWithin(t, func() ([]byte, error) {
		return DecodeCtx(ctx, "FlateDecode", largeComp, DefaultParams(), 0)
	})
	if !errors.Is(cerr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cerr)
	}

	truncated := largeComp[:len(largeComp)-64]
	partial, perr := Decode("FlateDecode", truncated, DefaultParams(), 0)
	if perr != nil || len(partial) == 0 || !bytes.Equal(partial, large[:len(partial)]) {
		t.Fatalf("truncated recovery failed: len=%d err=%v", len(partial), perr)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := 0; k < 3; k++ {
				out, derr := Decode("FlateDecode", largeComp, DefaultParams(), 0)
				if derr != nil || !bytes.Equal(out, large) {
					t.Errorf("concurrent decode mismatch: len=%d err=%v", len(out), derr)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func BenchmarkWP1FlateLargeSynthetic(b *testing.B) {
	raw := wp1VectorPayload(16 << 20)
	comp := wp1CompressZlib(b, raw)
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := Decode("FlateDecode", comp, DefaultParams(), 0)
		if err != nil || len(out) != len(raw) {
			b.Fatalf("decode failed: len=%d err=%v", len(out), err)
		}
	}
}

func BenchmarkWP1FlateSample44MB(b *testing.B) {
	path := os.Getenv("GOTERO_VECTOR_SAMPLE")
	if path == "" {
		b.Skip("GOTERO_VECTOR_SAMPLE not set")
	}
	pdf, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var bestComp []byte
	var bestLen int
	pos := 0
	for {
		idx := bytes.Index(pdf[pos:], []byte("stream"))
		if idx < 0 {
			break
		}
		start := pos + idx + 6
		if start < len(pdf) && pdf[start] == '\r' {
			start++
		}
		if start < len(pdf) && pdf[start] == '\n' {
			start++
		}
		end := bytes.Index(pdf[start:], []byte("endstream"))
		if end < 0 {
			break
		}
		raw := bytes.TrimRight(pdf[start:start+end], "\r\n")
		pos = start + end + 9
		if len(raw) < 1<<20 {
			continue
		}
		dec, derr := Decode("FlateDecode", raw, DefaultParams(), 0)
		if derr != nil || len(dec) < 40<<20 || len(dec) > 50<<20 {
			continue
		}
		bestComp = append([]byte(nil), raw...)
		bestLen = len(dec)
		break
	}
	if len(bestComp) == 0 {
		b.Fatal("44MB flate stream not found in sample")
	}
	b.ReportAllocs()
	b.SetBytes(int64(bestLen))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, derr := Decode("FlateDecode", bestComp, DefaultParams(), 0)
		if derr != nil || len(out) != bestLen {
			b.Fatalf("decode failed: len=%d err=%v", len(out), derr)
		}
	}
}
