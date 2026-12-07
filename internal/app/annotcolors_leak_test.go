package app

import "testing"

func TestNativeColorPicksReleasedOnClose(t *testing.T) {
	r, _ := demoNative(t, 2)
	if p := nativeColorPickFor(r); p == nil {
		t.Fatal("nativeColorPickFor returned nil")
	}
	r.close()
	nativeColorPickMu.Lock()
	_, ok := nativeColorPicks[r]
	nativeColorPickMu.Unlock()
	if ok {
		t.Fatal("nativeColorPicks still holds the reader after close")
	}
}

func TestNativeColorPicksCloseTwiceNoPanic(t *testing.T) {
	r, _ := demoNative(t, 2)
	nativeColorPickFor(r)
	r.close()
	r.close()
}
