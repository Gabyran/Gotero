package app

import (
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
)

const flowDarkColorEPUB = `<p>Texto con <span style="color:%s">tinta</span> escrita por el autor.</p>`

func flowAuthorSpan(t *testing.T, r *flowReader, want string) (*flowChapter, int, int) {
	t.Helper()
	ch := r.chapterAt(0)
	for bi, b := range r.blocks() {
		for si, sp := range b.Spans {
			if sp.Color == want {
				return ch, bi, si
			}
		}
	}
	t.Fatalf("no span with author color %q in %d blocks", want, len(r.blocks()))
	return nil, 0, 0
}

func TestFlowDarkAuthorColorNearBlackFallsBack(t *testing.T) {
	store := newFlowTestStore()
	store.prefs[prefReaderDarkTheme] = "dark"
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: fmt.Sprintf(flowDarkColorEPUB, "#1a1a1a")}})
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	tt.SetDark(true)
	flowSettle(tt, 6)
	if !r.themeDark {
		t.Fatal("theme not dark")
	}
	ch, bi, si := flowAuthorSpan(t, r, "#1a1a1a")
	blocks := r.blocks()
	fg := r.pageForeground()
	got := r.spanSpec(ch, blocks[bi], blocks[bi].Spans[si], fg)
	if got.color != fg {
		t.Fatalf("near-black author color kept on dark page: got %+v want %+v (bg %+v)", got.color, fg, r.pageBackground())
	}
}

func TestFlowDarkAuthorColorRedKept(t *testing.T) {
	store := newFlowTestStore()
	store.prefs[prefReaderDarkTheme] = "dark"
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: fmt.Sprintf(flowDarkColorEPUB, "#ff0000")}})
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	tt.SetDark(true)
	flowSettle(tt, 6)
	if !r.themeDark {
		t.Fatal("theme not dark")
	}
	ch, bi, si := flowAuthorSpan(t, r, "#ff0000")
	blocks := r.blocks()
	fg := r.pageForeground()
	got := r.spanSpec(ch, blocks[bi], blocks[bi].Spans[si], fg)
	if got.color != s.RGB(255, 0, 0) {
		t.Fatalf("author red dropped on dark page: got %+v", got.color)
	}
}

func TestFlowLightAuthorColorNearBlackKept(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: fmt.Sprintf(flowDarkColorEPUB, "#1a1a1a")}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 6)
	if r.themeDark {
		t.Fatal("theme dark, want light")
	}
	ch, bi, si := flowAuthorSpan(t, r, "#1a1a1a")
	blocks := r.blocks()
	got := r.spanSpec(ch, blocks[bi], blocks[bi].Spans[si], s.RGB(0, 0, 0))
	if got.color != s.RGB(26, 26, 26) {
		t.Fatalf("light theme lost author color: got %+v want #1a1a1a", got.color)
	}
}
