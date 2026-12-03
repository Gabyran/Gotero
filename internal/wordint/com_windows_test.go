//go:build windows

package wordint

import (
	"errors"
	"runtime"
	"testing"
	"unicode/utf16"
	"unsafe"
)

func TestCOMLayout(t *testing.T) {
	size := unsafe.Sizeof(variant{})
	wantSize := uintptr(16)
	valOffset := uintptr(8)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize = 24
	}
	if size != wantSize {
		t.Fatalf("VARIANT 大小是 %d，应为 %d", size, wantSize)
	}
	if off := unsafe.Offsetof(variant{}.vt); off != 0 {
		t.Fatalf("vt 偏移是 %d", off)
	}
	if off := unsafe.Offsetof(variant{}.val); off != valOffset {
		t.Fatalf("联合体偏移是 %d，应为 %d", off, valOffset)
	}
	wantParams := uintptr(24)
	if unsafe.Sizeof(uintptr(0)) == 4 {
		wantParams = 16
	}
	if unsafe.Sizeof(dispParams{}) != wantParams {
		t.Fatalf("DISPPARAMS 大小是 %d，应为 %d", unsafe.Sizeof(dispParams{}), wantParams)
	}
}

func TestBSTRRoundTrip(t *testing.T) {
	for _, s := range []string{"", "abc", "中文和 English", "😀 emoji"} {
		p := bstrOf(s)
		if s == "" {
			if p != 0 {
				t.Fatalf("空字符串不该分配 BSTR")
			}
			continue
		}
		if p == 0 {
			t.Fatalf("%q 没有分配到 BSTR", s)
		}
		if got := goStringOfBstr(p); got != s {
			t.Fatalf("BSTR 往返后是 %q，应为 %q", got, s)
		}
		if n, _, _ := procSysStringLen.Call(p); int(n) != len(utf16.Encode([]rune(s))) {
			t.Fatalf("BSTR 长度是 %d，应为 %d", n, len(utf16.Encode([]rune(s))))
		}
		procSysFreeString.Call(p)
	}
}

func TestVariantPacking(t *testing.T) {
	if v := vInt(42); v.vt != vtI4 || v.number() != 42 {
		t.Fatalf("vInt 打包不对：%+v", v)
	}
	if v := vShort(35); v.vt != vtI2 || v.number() != 35 {
		t.Fatalf("vShort 打包不对：%+v", v)
	}
	if v := vBool(true); v.vt != vtBool || !v.boolean() {
		t.Fatalf("vBool(true) 打包不对：%+v", v)
	}
	if v := vBool(false); v.boolean() {
		t.Fatalf("vBool(false) 打包不对：%+v", v)
	}
	if v := vFloat(-720.5); v.vt != vtR8 || v.float() != -720.5 {
		t.Fatalf("vFloat 打包不对：%+v", v)
	}
	if v := vMissing(); v.vt != vtError || v.val != dispEParamNotFound {
		t.Fatalf("vMissing 打包不对：%+v", v)
	}
	if v := vString("中文"); v.vt != vtBstr || v.text() != "中文" {
		t.Fatalf("vString 打包不对：%+v", v)
	}
}

func TestVariantClears(t *testing.T) {
	v := vString("abc")
	if got := v.text(); got != "abc" {
		t.Fatalf("取文字得到 %q", got)
	}
	if v.vt != vtEmpty {
		t.Fatalf("取完文字后 vt 应当清空，实际 %d", v.vt)
	}
	n := vInt(7)
	if got := n.number(); got != 7 {
		t.Fatalf("取数字得到 %d", got)
	}
	if n.vt != vtEmpty {
		t.Fatalf("取完数字后 vt 应当清空，实际 %d", n.vt)
	}
}

func TestUintptrPointer(t *testing.T) {
	x := 42
	p := unsafe.Pointer(&x)
	if got := uintptrPointer(uintptr(p)); got != p {
		t.Fatal("uintptrPointer 没能还原指针")
	}
	if uintptrPointer(0) != nil {
		t.Fatal("0 应当还原成 nil")
	}
}

var procGetCurrentThreadID = modKernel32.NewProc("GetCurrentThreadId")

func TestCOMThreadStaysOnOneThread(t *testing.T) {
	thread, err := newCOMThread()
	if err != nil {
		t.Fatalf("起 COM 线程失败：%v", err)
	}
	var first, second uintptr
	if err := thread.do(func() error {
		first, _, _ = procGetCurrentThreadID.Call()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := thread.do(func() error {
		second, _, _ = procGetCurrentThreadID.Call()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if first == 0 || first != second {
		t.Fatalf("两次调用不在同一个系统线程上：%d %d", first, second)
	}
	if err := thread.do(func() error { return errors.New("boom") }); err == nil {
		t.Fatal("do 应当把错误传出来")
	}
	if err := thread.do(func() error { panic("panic") }); err == nil {
		t.Fatal("do 应当把 panic 转成错误")
	}
	out := make(chan error, 1)
	if err := thread.do(func() error { out <- nil; return nil }); err != nil {
		t.Fatal(err)
	}
	<-out
	runtime.KeepAlive(thread)
}

func TestComOpenErrorMapping(t *testing.T) {
	cases := []struct {
		hr   uint32
		want error
	}{
		{mkEUnavailable, ErrWordNotRunning},
		{eAccessDenied, ErrAutomationDenied},
		{regdbEClassNotRegistered, ErrWordNotInstalled},
	}
	for _, c := range cases {
		err := comOpenError(&comError{op: "test", hr: c.hr})
		if !errors.Is(err, c.want) {
			t.Fatalf("0x%08X 应当映射成 %v，实际 %v", c.hr, c.want, err)
		}
	}
	other := comOpenError(&comError{op: "test", hr: 0x80004005})
	if errors.Is(other, ErrWordNotRunning) || errors.Is(other, ErrAutomationDenied) {
		t.Fatalf("其他错误不该被瞎映射：%v", other)
	}
	if !errors.Is(comOpenError(errClosed), errClosed) {
		t.Fatal("非 COM 错误应当原样返回")
	}
}

func TestComAttachWithoutWord(t *testing.T) {
	app, err := comAttachAny(winProgIDs)
	if err == nil {
		app.release()
		t.Skip("这台机器上 Word 或 WPS 正在运行，跳过没装 Word 的情况")
	}
	if !errors.Is(err, ErrWordNotInstalled) && !errors.Is(err, ErrArchMismatch) && !errors.Is(err, ErrWordNotRunning) {
		t.Fatalf("没有 Word 时应当给出明确错误，实际 %v", err)
	}
}

func TestComAlertConstants(t *testing.T) {
	if DialogIconStop != 0 || DialogIconWarning != 1 || DialogIconCaution != 2 {
		t.Fatal("图标常量不对")
	}
	if DialogButtonsOK != 0 || DialogButtonsOKCancel != 1 || DialogButtonsYesNo != 2 || DialogButtonsYesNoCancel != 3 {
		t.Fatal("按钮常量不对")
	}
	if winProgIDs[0] != "Word.Application" {
		t.Fatalf("ProgID 列表第一个是 %q", winProgIDs[0])
	}
}
