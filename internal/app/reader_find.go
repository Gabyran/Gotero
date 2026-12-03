package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func (r *nativeReader) pageHits(page int) []int {
	var out []int
	for i := range r.hits {
		if r.hits[i].Page != page {
			continue
		}
		if !r.highlightAll && i != r.hitIdx {
			continue
		}
		out = append(out, i)
	}
	return out
}

func (r *nativeReader) findOptions(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(2, 4).Radius(4).Label("查找选项").Tooltip("查找选项")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("search")).FontSize(13).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("高亮所有").Checked(r.highlightAll).Chosen() {
			r.highlightAll = !r.highlightAll
		}
		if m.Item("区分大小写").Checked(r.matchCase).Chosen() {
			r.matchCase = !r.matchCase
			r.runSearch()
		}
		if m.Item("整词").Checked(r.wholeWords).Chosen() {
			r.wholeWords = !r.wholeWords
			r.runSearch()
		}
	})
}
