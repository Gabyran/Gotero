package app

import (
	"slices"
	"testing"
)

func TestZ11WinPrefFallbackAndPaneOrderIsolation(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	if err := a.st.SetPref("custom.global.pref", "fromGlobal"); err != nil {
		t.Fatal(err)
	}
	if err := a.setWinPref("custom.host.pref", "fromHost"); err != nil {
		t.Fatal(err)
	}
	if got := a.st.Pref("custom.host.pref", ""); got != "fromHost" {
		t.Fatalf("host setWinPref should write global pref, got %q", got)
	}

	b := a.openMainWindow(newWindowOptions{})
	if got := b.winPref("custom.global.pref", "def"); got != "fromGlobal" {
		t.Fatalf("secondary winPref fallback = %q, want fromGlobal", got)
	}
	if err := b.setWinPref("custom.global.pref", "fromSecondary"); err != nil {
		t.Fatal(err)
	}
	if got := b.winPref("custom.global.pref", "def"); got != "fromSecondary" {
		t.Fatalf("secondary winPref override = %q, want fromSecondary", got)
	}
	if got := a.winPref("custom.global.pref", "def"); got != "fromGlobal" {
		t.Fatalf("host winPref changed after secondary override: %q", got)
	}
	if got := a.st.Pref("custom.global.pref", ""); got != "fromGlobal" {
		t.Fatalf("global pref changed after secondary override: %q", got)
	}

	defOrder := a.paneOrder()
	if len(defOrder) != 9 || defOrder[0] != secInfo {
		t.Fatalf("unexpected default paneOrder: %v", defOrder)
	}

	customOrder := []int{secTags, secNotes, secInfo, secTags, 999}
	b.setPaneOrder(customOrder)
	gotB := b.paneOrder()
	if len(gotB) != 9 || gotB[0] != secTags || gotB[1] != secNotes || gotB[2] != secInfo {
		t.Fatalf("secondary paneOrder = %v", gotB)
	}
	if !slices.Equal(a.paneOrder(), defOrder) {
		t.Fatalf("secondary setPaneOrder mutated host paneOrder: %v vs %v", a.paneOrder(), defOrder)
	}

	a.setPaneOrder([]int{secAttachments, secInfo})
	if gotA := a.paneOrder(); gotA[0] != secAttachments || gotA[1] != secInfo {
		t.Fatalf("host paneOrder = %v", gotA)
	}
}
