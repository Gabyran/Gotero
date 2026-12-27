//go:build darwin

package wordint

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"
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

func TestZ11DylibFieldSetTextClearsPlaceholderBeforeRichPaste(t *testing.T) {
	type setTextCall struct {
		text   string
		rich   byte
		nilPtr bool
	}
	storedText := "{Citation}"
	var calls []setTextCall
	var dummyDoc int
	var dummyField int

	op := &dylibOpener{
		w: newWorker(),
		f: &dylibFuncs{
			clearError: func() {},
			getError:   func() *byte { return nil },
			setText: func(_ unsafe.Pointer, textPtr *byte, rich byte) uint16 {
				if textPtr == nil {
					calls = append(calls, setTextCall{rich: rich, nilPtr: true})
					return 1
				}
				txt := goString(textPtr)
				calls = append(calls, setTextCall{text: txt, rich: rich})
				if rich != 0 {
					storedText = txt + storedText
				} else {
					storedText = txt
				}
				return 0
			},
			getText: func(_ unsafe.Pointer, out **byte) uint16 {
				b := append([]byte(storedText), 0)
				*out = &b[0]
				return 0
			},
		},
	}
	doc := &dylibDocument{o: op, ptr: unsafe.Pointer(&dummyDoc)}
	field := doc.newField(unsafe.Pointer(&dummyField))

	rtf := `{\rtf {\i Smith}, 2020}`
	if err := field.SetText(rtf, true); err != nil {
		t.Fatalf("SetText rich: %v", err)
	}
	if storedText != rtf {
		t.Fatalf("storedText = %q, want %q (placeholder leaked when typing-replaces-selection is off)", storedText, rtf)
	}
	if len(calls) != 2 {
		t.Fatalf("setText calls = %+v, want 2 calls (clear then rich paste)", calls)
	}
	if calls[0].nilPtr || calls[0].text != "" || calls[0].rich != 0 {
		t.Fatalf("first call = %+v, want non-nil empty plain clear", calls[0])
	}
	if calls[1].nilPtr || calls[1].text != rtf || calls[1].rich != 1 {
		t.Fatalf("second call = %+v, want rich paste", calls[1])
	}

	if err := field.SetText("", false); err != nil {
		t.Fatalf("SetText empty plain: %v", err)
	}
	if calls[len(calls)-1].nilPtr {
		t.Fatal("SetText(\"\", false) passed nil C string pointer")
	}
	if storedText != "" {
		t.Fatalf("storedText after empty SetText = %q, want empty", storedText)
	}
}
