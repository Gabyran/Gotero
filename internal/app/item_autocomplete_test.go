package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAutocompleteEnterKeepsTypedText(t *testing.T) {
	a, _ := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := newEditTester(t, a)

	click(t, tt, "添加标签")
	tt.Type("ens")
	tt.Frame()
	if a.ed.suggIdx != -1 {
		t.Fatalf("suggestion highlighted by default: %d", a.ed.suggIdx)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := a.sig().detail.Peek()
	if !slices.Contains(d.Tags, "ens") {
		t.Fatalf("tags = %v, want ens", d.Tags)
	}
	if slices.Contains(d.Tags, "ensayo") {
		t.Fatalf("suggestion replaced the typed text: %v", d.Tags)
	}
	if a.ed.key != "t:+" {
		t.Fatalf("edit did not continue on a new tag row: %q", a.ed.key)
	}
}

func TestAutocompleteDownThenEnterChooses(t *testing.T) {
	a, _ := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := newEditTester(t, a)

	click(t, tt, "添加标签")
	tt.Type("ens")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.ed.suggIdx != 0 {
		t.Fatalf("down left highlight at %d", a.ed.suggIdx)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	d := a.sig().detail.Peek()
	if !slices.Contains(d.Tags, "ensayo") {
		t.Fatalf("tags = %v, want ensayo", d.Tags)
	}
	if slices.Contains(d.Tags, "ens") {
		t.Fatalf("typed text saved instead of the suggestion: %v", d.Tags)
	}
}
