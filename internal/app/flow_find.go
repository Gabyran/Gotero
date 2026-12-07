//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
)

type flowHit struct {
	Chapter int
	Start   int
	End     int
	Block   int
}

func (r *flowReader) applyPendingFind() {
	r.searchMu.Lock()
	jump := r.findJump && len(r.hits) > 0
	if jump {
		r.findJump = false
	}
	r.searchMu.Unlock()
	if jump {
		r.gotoHit(0)
	}
}

func (r *flowReader) startFind(q string) {
	q = strings.TrimSpace(q)
	if q == "" {
		return
	}
	r.query = q
	r.findFirst = true
	r.runSearch()
}

func (r *flowReader) runSearch() {
	q := strings.TrimSpace(r.query)
	r.searchGen++
	gen := r.searchGen
	key := flowSearchKey{q: q, cs: r.matchCase, ww: r.wholeWords}
	r.searchMu.Lock()
	r.hits = nil
	r.hitIdx = 0
	r.searching = q != ""
	r.hitsVer++
	if q != "" {
		if len(r.searchCache) >= 8 {
			r.searchCache = map[flowSearchKey]map[int][]flowHit{}
		}
		if _, ok := r.searchCache[key]; !ok {
			r.searchCache[key] = map[int][]flowHit{}
		}
	}
	r.searchMu.Unlock()
	if q == "" {
		return
	}
	caseSensitive, whole := r.matchCase, r.wholeWords
	go func() {
		var hits []flowHit
		for i := 0; i < r.chapterCount(); i++ {
			if r.staleSearch(gen) {
				return
			}
			found, ok := r.cachedChapterHits(key, i)
			if !ok {
				ch := r.chapterAt(i)
				if ch != nil && ch.doc != nil {
					doc := ch.doc
					for _, rng := range doc.Find(q, caseSensitive, whole) {
						b := doc.BlockAt(rng.Start)
						if b < 0 || !rangeInsideBlock(doc, b, rng) {
							continue
						}
						found = append(found, flowHit{Chapter: i, Start: rng.Start, End: rng.End, Block: b})
					}
				}
				r.cacheChapterHits(key, i, found)
			}
			hits = append(hits, found...)
			r.searchMu.Lock()
			if gen != r.searchGen {
				r.searchMu.Unlock()
				return
			}
			r.hits = append([]flowHit(nil), hits...)
			r.hitsVer++
			if r.findFirst && len(hits) > 0 {
				r.findFirst = false
				r.findJump = true
			}
			r.searchMu.Unlock()
			r.releaseSearchChapter(i)
			r.wake()
		}
		r.searchMu.Lock()
		if gen == r.searchGen {
			r.searching = false
			r.findFirst = false
		}
		r.searchMu.Unlock()
		r.wake()
	}()
}

func (r *flowReader) releaseSearchChapter(i int) {
	if r.kind != flowEPUB || r.book == nil || len(r.spine) == 0 {
		return
	}
	if i == r.cur || abs(i-r.cur) <= 1 || i < 0 || i >= len(r.spine) {
		return
	}
	r.book.ReleaseDocument(r.spine[i])
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func rangeInsideBlock(doc *flowdoc.Doc, block int, rng flowdoc.Range) bool {
	if block < 0 || block >= len(doc.Blocks) {
		return false
	}
	blk := doc.Blocks[block]
	return rng.Start >= blk.Start && rng.End <= blk.End
}

func (r *flowReader) cachedChapterHits(key flowSearchKey, chapter int) ([]flowHit, bool) {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	if cache, ok := r.searchCache[key]; ok {
		if hits, ok := cache[chapter]; ok {
			return append([]flowHit(nil), hits...), true
		}
	}
	return nil, false
}

func (r *flowReader) cacheChapterHits(key flowSearchKey, chapter int, hits []flowHit) {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	cache, ok := r.searchCache[key]
	if !ok {
		return
	}
	cache[chapter] = append([]flowHit(nil), hits...)
}

func (r *flowReader) staleSearch(gen int) bool {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	return gen != r.searchGen
}

func (r *flowReader) hitCount() (int, int) {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	return len(r.hits), r.hitIdx
}

func (r *flowReader) searchDone() bool {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	return !r.searching
}

func (r *flowReader) hitList() []flowHit {
	r.searchMu.Lock()
	defer r.searchMu.Unlock()
	return append([]flowHit(nil), r.hits...)
}

func (r *flowReader) stepHit(dir int) {
	r.searchMu.Lock()
	n := len(r.hits)
	if n == 0 {
		r.searchMu.Unlock()
		return
	}
	idx := (r.hitIdx + dir + n) % n
	r.searchMu.Unlock()
	r.gotoHit(idx)
}

func (r *flowReader) gotoHit(idx int) {
	r.searchMu.Lock()
	if idx < 0 || idx >= len(r.hits) {
		r.searchMu.Unlock()
		return
	}
	h := r.hits[idx]
	r.hitIdx = idx
	r.hitsVer++
	r.searchMu.Unlock()
	if h.Chapter != r.cur {
		r.cur = h.Chapter
		r.marks = nil
		r.marksChapter = -1
	}
	r.applyPos(flowPos{Chapter: h.Chapter, Block: h.Block})
	r.saveState()
}

func (r *flowReader) hitLabel() string {
	if r.query == "" {
		return ""
	}
	r.searchMu.Lock()
	searching, n, idx := r.searching, len(r.hits), r.hitIdx
	r.searchMu.Unlock()
	if searching && n == 0 {
		return "搜索中…"
	}
	if n == 0 {
		return "没有找到"
	}
	return fmt.Sprintf("%d / %d", idx+1, n)
}

func (r *flowReader) findBar(c *ui.Context) {
	t := c.Theme()
	search := ui.SearchField(c, &r.query).Width(150).Placeholder("在全书里查找").Label("在全书里查找")
	if r.focusSearch {
		r.focusSearch = false
		search.Focus()
	}
	if search.Changed() {
		r.runSearch()
	}
	label := r.hitLabel()
	if label != "" {
		ui.Text(c, label).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted)
	}
	if _, total := r.hitCount(); total > 0 {
		if iconButton(c, "chevron-up", "上一个").Clicked() {
			r.stepHit(-1)
		}
		if iconButton(c, "chevron-down", "下一个").Clicked() {
			r.stepHit(1)
		}
	}
}

func (r *flowReader) findOptions(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(2, 4).Radius(4).Label("查找选项").Tooltip("查找选项")
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get("search")).FontSize(13).TextColor(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item("高亮所有").Checked(r.highlightAll).Chosen() {
			r.highlightAll = !r.highlightAll
			r.marksDirty = true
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
