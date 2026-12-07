package app

import (
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type readerFindState struct {
	open          bool
	lastAutoQuery string
}

var (
	findStateMu sync.Mutex
	findStates  = map[*nativeReader]*readerFindState{}
)

func (r *nativeReader) findState() *readerFindState {
	findStateMu.Lock()
	defer findStateMu.Unlock()
	for k := range findStates {
		if k.closed {
			delete(findStates, k)
		}
	}
	st := findStates[r]
	if st == nil {
		st = &readerFindState{}
		findStates[r] = st
	}
	return st
}

func (r *nativeReader) isFindOpen() bool {
	st := r.findState()
	if !st.open && r.query != "" && r.query != st.lastAutoQuery {
		st.open = true
		st.lastAutoQuery = r.query
	}
	return st.open
}

func (r *nativeReader) setFindOpen(open bool) {
	st := r.findState()
	st.open = open
	st.lastAutoQuery = r.query
	if open {
		r.focusSearch = true
	} else {
		r.focusCanvas = true
	}
}

func (r *nativeReader) closeFindBar() {
	r.setFindOpen(false)
}

func (r *nativeReader) syncFindQuery() {
	st := r.findState()
	st.lastAutoQuery = r.query
}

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

var findStepLook = s.Of(s.Padding(4), s.Radius(5), readerHoverBg)

func (r *nativeReader) findBar() {
	sg := r.sig()
	noHits := func() bool {
		sg.rev.Get()
		return len(r.hits) == 0
	}
	step := func(key, icon, label string, dir int) {
		ui.ButtonBase().Key(key).Style(findStepLook).Label(label).Tooltip(label).Disabled(noHits).Children(func() {
			ui.Icon(icons.Get(icon)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		}).OnClick(r.do(func() { r.stepHit(dir) }))
	}
	ui.Show(func() bool {
		sg.rev.Get()
		return r.isFindOpen()
	}, func() {
		ui.Divider()
		ui.Row().Style(s.Height(38), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Background)).Label(tr("页内查找栏")).Children(func() {
			search := ui.SearchField(sg.query).Placeholder(tr("在文档中查找"))
			search.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape {
					r.closeFindBar()
					r.changed()
					return true
				}
				if k.Key == ui.KeyEnter && k.Mods&ui.Shift != 0 {
					r.stepHit(-1)
					r.changed()
					return true
				}
				return false
			})
			search.OnChange(func() {
				r.query = sg.query.Peek()
				r.syncFindQuery()
				r.runSearch()
				r.changed()
			})
			search.OnSubmit(r.do(func() { r.stepHit(1) }))
			r.focusSearch = false
			r.searchEl = search.Key("reader-find-input").Style(s.Width(220)).Label(tr("在文档中查找")).AutoFocus()
			ui.OnCleanup(func() { r.searchEl = ui.Element{} })
			ui.Show(func() bool { return strings.TrimSpace(sg.query.Get()) != "" }, func() {
				ui.Text(func() string {
					sg.rev.Get()
					if len(r.hits) > 0 {
						return trf("第 %d 处，共 %d 处", r.hitIdx+1, len(r.hits))
					}
					return tr("没找到")
				}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			step("find-prev", "chevron-up", tr("上一个"), -1)
			step("find-next", "chevron-down", tr("下一个"), 1)
			ui.Box().Style(s.Width(1), s.Height(16), s.Background(s.Palette.Border), s.Margin(0, 4))
			ui.Checkbox(bind(r, &r.highlightAll), tr("全部高亮")).Key("find-highlight-all").Style(s.FontSize(12))
			matchCase := bind(r, &r.matchCase)
			ui.Checkbox(matchCase, tr("区分大小写")).Key("find-match-case").Style(s.FontSize(12)).OnChange(func() {
				r.matchCase = matchCase.Peek()
				r.runSearch()
				r.changed()
			})
			wholeWords := bind(r, &r.wholeWords)
			ui.Checkbox(wholeWords, tr("整词")).Key("find-whole-words").Style(s.FontSize(12)).OnChange(func() {
				r.wholeWords = wholeWords.Peek()
				r.runSearch()
				r.changed()
			})
			ui.Spacer()
			ui.Button(tr("完成")).Key("find-done").OnClick(r.do(r.closeFindBar))
		})
	})
}
