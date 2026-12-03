package note

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
)

func TestLibraryNotesRoundTrip(t *testing.T) {
	dir := os.Getenv("GOTERO_DATA")
	if dir == "" {
		t.Skip("set GOTERO_DATA to a sandbox copy of the library")
	}
	st, err := store.OpenRO(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Skip("no gotero library:", err)
	}
	defer st.Close()
	r, err := st.Query(`SELECT item, html FROM notes ORDER BY item`)
	if err != nil {
		t.Fatal(err)
	}
	var total, lossless, citation, annotation, other int
	for r.Next() {
		total++
		stored := r.Str("html")
		n := Parse(stored)
		if n.ReadOnly {
			switch {
			case strings.Contains(stored, "data-annotation"):
				annotation++
			case strings.Contains(stored, "data-citation"):
				citation++
			default:
				other++
				if os.Getenv("GOTERO_NOTE_DEBUG") != "" {
					a, b := strings.Split(Canon(stored), "\n"), strings.Split(Canon(n.HTML(n.Text)), "\n")
					for i := 0; i < len(a) && i < len(b); i++ {
						if a[i] != b[i] {
							t.Logf("note %d line %d:\n  %q\n  %q", r.Int("item"), i, a[i], b[i])
							break
						}
					}
				}
			}
			continue
		}
		out := n.HTML(n.Text)
		again := Parse(out)
		if again.ReadOnly || again.HTML(again.Text) != out {
			t.Errorf("note %d does not reach a fixed point", r.Int("item"))
			continue
		}
		lossless++
	}
	t.Logf("笔记 %d 条：无损往返 %d，只读保护 %d（注释 %d，引注 %d，其他 %d）", total, lossless, annotation+citation+other, annotation, citation, other)
	if total > 0 && lossless == 0 {
		t.Fatal("no note round-trips")
	}
}
