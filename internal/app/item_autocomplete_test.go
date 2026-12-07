//go:build mygo_v0_pending

package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAutocompleteEnterKeepsTypedText(t *testing.T) {
	a, _ := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)

	click(t, tt, "添加标签")
	tt.Type("ens")
	settle(tt, 3)
	if a.ed.suggIdx != -1 {
		t.Fatalf("suggestion highlighted by default: %d", a.ed.suggIdx)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if !slices.Contains(a.detail.Tags, "ens") {
		t.Fatalf("tags = %v, want ens", a.detail.Tags)
	}
	if slices.Contains(a.detail.Tags, "ensayo") {
		t.Fatalf("suggestion replaced the typed text: %v", a.detail.Tags)
	}
	if a.ed.key != "t:+" {
		t.Fatalf("edit did not continue on a new tag row: %q", a.ed.key)
	}
}

func TestAutocompleteDownThenEnterChooses(t *testing.T) {
	a, _ := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)

	click(t, tt, "添加标签")
	tt.Type("ens")
	settle(tt, 3)
	tt.Key(0, ui.KeyDown)
	settle(tt, 3)
	if a.ed.suggIdx != 0 {
		t.Fatalf("down left highlight at %d", a.ed.suggIdx)
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if !slices.Contains(a.detail.Tags, "ensayo") {
		t.Fatalf("tags = %v, want ensayo", a.detail.Tags)
	}
	if slices.Contains(a.detail.Tags, "ens") {
		t.Fatalf("typed text saved instead of the suggestion: %v", a.detail.Tags)
	}
}

func fieldCreator(a *App, i int) string {
	if i < 0 || i >= len(a.detail.Creators) {
		return ""
	}
	return a.detail.Creators[i].Last
}
