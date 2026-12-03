//go:build darwin

package wordint

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDylibLoadAndSymbols(t *testing.T) {
	src := filepath.Join("assets", "libZoteroWordIntegration.dylib")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read dylib: %v", err)
	}
	dst := filepath.Join(t.TempDir(), "libZoteroWordIntegration.dylib")
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatalf("write dylib: %v", err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "-s", "-", "-f", dst).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v: %s", err, out)
	}

	op, err := NewDylibOpener(dst)
	if err != nil {
		t.Fatalf("NewDylibOpener: %v", err)
	}
	o, ok := op.(*dylibOpener)
	if !ok {
		t.Fatalf("NewDylibOpener returned %T", op)
	}
	if o.f.getError == nil || o.f.freeDocument == nil || o.f.equals == nil {
		t.Fatal("symbols not resolved")
	}

	err = o.w.do(func() error {
		o.f.clearError()
		if s := goString(o.f.getError()); s != "" {
			t.Errorf("unexpected error text %q", s)
		}
		o.f.clearError()
		return nil
	})
	if err != nil {
		t.Fatalf("clearError/getError: %v", err)
	}
}

func TestDylibLoadMissingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.dylib")
	if _, err := NewDylibOpener(path); err == nil {
		t.Fatal("expected error for missing dylib")
	}
}
