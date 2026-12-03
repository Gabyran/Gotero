package translate

import (
	"context"
	"testing"
)

type fakeBridge struct {
	method string
	params any
	reply  func(method string, out any)
	err    error
}

func (f *fakeBridge) Call(ctx context.Context, method string, params any, out any) error {
	f.method = method
	f.params = params
	if f.err != nil {
		return f.err
	}
	if f.reply != nil {
		f.reply(method, out)
	}
	return nil
}

func TestDecodeText(t *testing.T) {
	if got := DecodeText([]byte("caf\xe9")); got != "café" {
		t.Fatalf("latin1 decode failed: %q", got)
	}
	if got := DecodeText([]byte("\ufeffhello")); got != "hello" {
		t.Fatalf("bom strip failed: %q", got)
	}
	if got := DecodeText([]byte("日本語")); got != "日本語" {
		t.Fatalf("utf8 decode failed: %q", got)
	}
}
