package app

import "testing"

func TestTurningOffBilingualRemovesItFromTheReader(t *testing.T) {
	a, att := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(att)
	wp3bSettle(tt, 6)
	if !testerHasExact(tt, "双语对照") {
		t.Fatalf("bilingual mode missing by default: %v", tt.Texts())
	}

	a.setBiEnabled(false)
	wp3bSettle(tt, 4)
	if testerHasExact(tt, "双语对照") {
		t.Fatalf("bilingual mode still offered after switching it off: %v", tt.Texts())
	}

	a.setBiEnabled(true)
	wp3bSettle(tt, 4)
	if !testerHasExact(tt, "双语对照") {
		t.Fatalf("bilingual mode missing after switching it back on: %v", tt.Texts())
	}
}
