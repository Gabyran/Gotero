package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const (
	graphMaxRelated  = 50
	graphPairUpTo    = 20
	graphKindRelated = ""
	graphKindAuthor  = "author"
	graphKindTag     = "tag"
)

type graphShared struct {
	kind  string
	items []int64
}

func graphIDList(ids []int64) string {
	list := make([]string, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			list = append(list, fmt.Sprint(id))
		}
	}
	return strings.Join(list, ",")
}

func (a *App) graphSharedGroups(roots []int64) []graphShared {
	in := graphIDList(roots)
	if in == "" {
		return nil
	}
	var out []graphShared
	collect := func(kind, query string, name func(r *store.Rows) string) {
		r, err := a.st.Query(query)
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		at := map[string]int{}
		for r.Next() {
			key := name(r)
			if key == "" || key == "|" {
				continue
			}
			i, ok := at[key]
			if !ok {
				i = len(out)
				at[key] = i
				out = append(out, graphShared{kind: kind})
			}
			id, items := r.Int("item"), out[i].items
			if len(items) == 0 || items[len(items)-1] != id {
				out[i].items = append(items, id)
			}
		}
	}
	if a.graph.weakAuthors {
		collect(graphKindAuthor, `SELECT c.item AS item, c.last AS last, c.first AS first FROM creators c JOIN items i ON i.id=c.item
			WHERE i.deleted=0 AND i.listable=1 AND c.role='author'
			AND c.last_fold IN (SELECT last_fold FROM creators WHERE role='author' AND item IN (`+in+`))
			ORDER BY c.last_fold, c.first_fold, c.item`,
			func(r *store.Rows) string { return store.Fold(r.Str("last") + "|" + r.Str("first")) })
	}
	if a.graph.weakTags {
		collect(graphKindTag, `SELECT t.item AS item, t.name AS name FROM tags t JOIN items i ON i.id=t.item
			WHERE i.deleted=0 AND i.listable=1
			AND t.name IN (SELECT name FROM tags WHERE item IN (`+in+`))
			ORDER BY t.name, t.item`,
			func(r *store.Rows) string { return r.Str("name") })
	}
	return out
}

func (a *App) graphItems(ids []int64) map[int64]graphNode {
	out := make(map[int64]graphNode, len(ids))
	rows, err := a.st.Query(`SELECT id, type, title, date, creators_sort FROM items WHERE listable=1 AND deleted=0 AND id IN (` + graphIDList(ids) + `)`)
	if err != nil {
		a.setStatus(err.Error())
		return out
	}
	for rows.Next() {
		n := graphNode{ID: rows.Int("id"), Type: rows.Str("type"), Title: rows.Str("title"), Year: displayYear(rows.Str("date")), Who: rows.Str("creators_sort")}
		out[n.ID] = n
	}
	return out
}

func (a *App) graphDrawable(ids []int64) []int64 {
	items := a.graphItems(ids)
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := items[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func graphKeepLines(lines []graphEdge, nodes int) []graphEdge {
	if len(lines) <= graphMaxEdges {
		return lines
	}
	linked := make([]bool, nodes)
	var kept, rest []graphEdge
	for _, e := range lines {
		if linked[e.A] && linked[e.B] {
			rest = append(rest, e)
			continue
		}
		linked[e.A], linked[e.B] = true, true
		kept = append(kept, e)
	}
	return append(kept, rest[:graphMaxEdges-len(kept)]...)
}

func (a *App) graphManualLinks(roots []int64) map[int64][]int64 {
	out := map[int64][]int64{}
	for _, id := range roots {
		rel, err := a.st.RelatedItems(id)
		if err != nil {
			continue
		}
		rel = a.graphDrawable(rel)
		slices.Sort(rel)
		out[id] = rel
	}
	return out
}

func graphClosest(roots []int64, manual map[int64][]int64, shared []graphShared) []int64 {
	chosen := idSet(roots)
	linked, points := map[int64]bool{}, map[int64]int{}
	for _, rel := range manual {
		for _, id := range rel {
			if !chosen[id] {
				linked[id] = true
				points[id]++
			}
		}
	}
	for _, group := range shared {
		mine := 0
		for _, id := range group.items {
			if chosen[id] {
				mine++
			}
		}
		if mine == 0 {
			continue
		}
		for _, id := range group.items {
			if !chosen[id] {
				points[id] += mine
			}
		}
	}
	out := make([]int64, 0, len(points))
	for id := range points {
		out = append(out, id)
	}
	slices.SortFunc(out, func(x, y int64) int {
		if linked[x] != linked[y] {
			if linked[x] {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(points[y], points[x]), cmp.Compare(x, y))
	})
	return out[:min(len(out), graphMaxRelated)]
}

func graphSharedPairs(group graphShared, index map[int64]int, roots int, add func(x, y int, kind string)) bool {
	var mine, others []int
	for _, id := range group.items {
		switch i, ok := index[id]; {
		case ok && i < roots:
			mine = append(mine, i)
		case ok:
			others = append(others, i)
		}
	}
	chained := len(mine) > graphPairUpTo
	for m, i := range mine {
		rest := mine[m+1:]
		if chained {
			rest = rest[:min(1, len(rest))]
		}
		for _, j := range rest {
			add(i, j, group.kind)
		}
		for _, j := range others {
			add(i, j, group.kind)
		}
	}
	return !chained
}

func graphLineColor(kind string) s.Color {
	switch kind {
	case graphKindAuthor:
		return s.Palette.Accent.Alpha(0.45)
	case graphKindTag:
		return s.Palette.TextMuted.Alpha(0.8)
	}
	return s.Palette.Accent
}

func graphLineWidth(kind string) float32 {
	if kind == graphKindRelated {
		return 1.6
	}
	return 1.2
}

func graphKindToggle(on *ui.Signal[bool], label, kind string, changed func()) {
	ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		c := ui.Current()
		ui.Checkbox(on, label).Style(s.FontSize(11)).OnChange(changed)
		ui.Box().Style(s.Width(18), s.Height(8)).Draw(func(p *ui.Painter, r ui.Rect) {
			line := (&ui.Path{}).MoveTo(r.X, r.Y+r.H/2).LineTo(r.X+r.W, r.Y+r.H/2)
			if kind == graphKindTag {
				line.Dash(0, 4, 3)
			}
			p.StrokePath(line, 1.4, c.Theme().Resolve(graphLineColor(kind)))
		})
	})
}
