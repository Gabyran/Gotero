package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/internal/wordint"
)

const (
	wordDlgSearchDelay = 150 * time.Millisecond
	wordDlgResultLimit = 30
	wordDlgScanLimit   = 400
)

type wordCiteRow struct {
	id        int64
	title     string
	creators  string
	year      string
	container string
}

type wordCiteResult struct {
	items []wordint.CitationDialogItem
	ok    bool
}

type wordCiteDialog struct {
	a   *App
	win *mygo.Window

	items  []wordint.CitationDialogItem
	active int
	rev    *ui.Signal[int]

	input  *ui.Signal[string]
	rows   *ui.Signal[[]wordCiteRow]
	sel    *ui.Signal[int64]
	list   *ui.ListElement[wordCiteRow, int64]
	recent int64
	seq    atomic.Int64

	tabPages      map[int64]string
	suggestSel    *ui.Signal[bool]
	manualLocator map[int]bool

	editLabel    *ui.Signal[string]
	editLocator  *ui.Signal[string]
	editPrefix   *ui.Signal[string]
	editSuffix   *ui.Signal[string]
	editSuppress *ui.Signal[bool]

	done chan wordCiteResult
	once sync.Once
}

func newWordCiteDialog(a *App, items []wordint.CitationDialogItem) *wordCiteDialog {
	d := &wordCiteDialog{
		a:             a,
		items:         append([]wordint.CitationDialogItem(nil), items...),
		rev:           ui.NewSignal(0),
		input:         ui.NewSignal(""),
		rows:          ui.NewSignalFunc([]wordCiteRow(nil), slices.Equal[[]wordCiteRow]),
		sel:           ui.NewSignal[int64](0),
		suggestSel:    ui.NewSignal(false),
		manualLocator: map[int]bool{},
		editLabel:     ui.NewSignal(""),
		editLocator:   ui.NewSignal(""),
		editPrefix:    ui.NewSignal(""),
		editSuffix:    ui.NewSignal(""),
		editSuppress:  ui.NewSignal(false),
		done:          make(chan wordCiteResult, 1),
	}
	for i, it := range d.items {
		if strings.TrimSpace(it.Locator) != "" {
			d.manualLocator[i] = true
		}
	}
	d.active = len(d.items) - 1
	return d
}

func (d *wordCiteDialog) setRows(rows []wordCiteRow) {
	var first int64
	if len(rows) > 0 {
		first = rows[0].id
	}
	d.sel.Set(first)
	d.rows.Set(rows)
}

var wordDlgLocatorTypes = []struct{ id, title string }{
	{"page", "页"},
	{"chapter", "章"},
	{"section", "节"},
	{"volume", "卷"},
}

var wordDlgLocatorAbbrs = map[string]string{"page": "p.", "chapter": "chap.", "section": "sec.", "volume": "vol."}

func WordDlgLocatorTitles() []string {
	out := make([]string, 0, len(wordDlgLocatorTypes))
	for _, l := range wordDlgLocatorTypes {
		out = append(out, l.title)
	}
	return out
}

func WordDlgLocatorTitle(id string) string {
	for _, l := range wordDlgLocatorTypes {
		if l.id == id {
			return l.title
		}
	}
	return wordDlgLocatorTypes[0].title
}

func WordDlgLocatorFromTitle(title string) string {
	for _, l := range wordDlgLocatorTypes {
		if l.title == title {
			return l.id
		}
	}
	return wordDlgLocatorTypes[0].id
}

func WordDlgBubbleText(it wordint.CitationDialogItem) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(it.Creators))
	if y := strings.TrimSpace(it.Year); y != "" {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		b.WriteString(y)
	}
	if loc := strings.TrimSpace(it.Locator); loc != "" {
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		if abbr := wordDlgLocatorAbbr(it.Label); abbr != "" {
			b.WriteString(abbr)
			b.WriteString(" ")
		}
		b.WriteString(loc)
	}
	return b.String()
}

func wordDlgLocatorAbbr(label string) string {
	if label == "" {
		label = "page"
	}
	return wordDlgLocatorAbbrs[label]
}

func WordDlgAddItem(items []wordint.CitationDialogItem, add wordint.CitationDialogItem) ([]wordint.CitationDialogItem, int, bool) {
	for i, it := range items {
		if it.Ref == add.Ref && it.ItemID == add.ItemID && it.Locator == add.Locator && it.Label == add.Label &&
			it.Prefix == add.Prefix && it.Suffix == add.Suffix && it.SuppressAuthor == add.SuppressAuthor {
			return items, i, false
		}
	}
	return append(items, add), len(items), true
}

func WordDlgMergeCiteRows(base, add []wordCiteRow, limit int) []wordCiteRow {
	out := make([]wordCiteRow, 0, len(base)+len(add))
	seen := map[int64]bool{}
	for _, list := range [][]wordCiteRow{base, add} {
		for _, r := range list {
			if seen[r.id] {
				continue
			}
			seen[r.id] = true
			out = append(out, r)
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func WordDlgCiteYear(date string) string {
	date = strings.TrimSpace(date)
	if len(date) < 4 {
		return ""
	}
	for _, c := range date[:4] {
		if c < '0' || c > '9' {
			return ""
		}
	}
	if date[:4] == "0000" {
		return ""
	}
	return date[:4]
}

func WordDlgCiteSubtitle(r wordCiteRow) string {
	parts := make([]string, 0, 3)
	for _, v := range []string{r.creators, r.year, r.container} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " · ")
}

func wordCiteContainer(d *store.Detail) string {
	for _, name := range []string{"publicationTitle", "bookTitle", "proceedingsTitle", "websiteTitle", "publisher"} {
		for _, f := range d.Fields {
			if f.Name == name {
				if v := strings.TrimSpace(f.Value); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func (a *App) wordCiteRows(ids []int64, limit int) []wordCiteRow {
	if len(ids) > wordDlgScanLimit {
		ids = ids[:wordDlgScanLimit]
	}
	rows, err := a.st.RowsByIDs(ids, "title", false)
	if err != nil {
		return nil
	}
	out := make([]wordCiteRow, 0, len(rows))
	for _, r := range rows {
		switch r.Type {
		case "note", "attachment", "annotation":
			continue
		}
		row := wordCiteRow{id: r.ID, title: r.Title, year: WordDlgCiteYear(r.Date)}
		if d, err := a.st.Detail(r.ID); err == nil {
			if d.ParentTitle != "" {
				continue
			}
			row.creators = creatorSummary(d.Creators)
			row.container = wordCiteContainer(d)
		}
		out = append(out, row)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return WordDlgMergeCiteRows(nil, out, limit)
}

func (a *App) wordCiteSearch(q string) []wordCiteRow {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	res, err := a.st.Find(store.QuickConditions(store.ModeTitleCreatorYear, q), store.FindOptions{})
	if err != nil || len(res.Top) == 0 {
		return nil
	}
	return a.wordCiteRows(res.Top, wordDlgResultLimit)
}

func (a *App) wordCiteRecent(id int64) []wordCiteRow {
	if id == 0 {
		return nil
	}
	return a.wordCiteRows([]int64{id}, 1)
}

func (a *App) wordReaderTabIsPDF(key string) bool {
	if a.st == nil || key == "" {
		return false
	}
	att, err := a.st.Attachment(context.Background(), key)
	if err != nil {
		return false
	}
	return att.ViewType() == "pdf"
}

func (a *App) wordReaderTabPage(tab *readerTab) (string, bool) {
	if tab == nil || tab.kind != tabReader {
		return "", false
	}
	if tab.r != nil {
		page := tab.r.currentPage()
		if tab.r.layout == nil {
			switch {
			case tab.r.openPage > 0:
				page = tab.r.openPage
			case tab.r.pending != nil && tab.r.pending.page > 0:
				page = tab.r.pending.page
			case tab.page > 0:
				page = tab.page
			}
		}
		return tab.r.pageLabel(page), true
	}
	if tab.flow != nil {
		return "", false
	}
	if tab.att == 0 && tab.key == "" {
		return "", false
	}
	key := tab.key
	if key == "" && a.st != nil && tab.att > 0 {
		key, _ = a.st.ItemKey(tab.att)
	}
	if !a.wordReaderTabIsPDF(key) {
		return "", false
	}
	if tab.page > 0 {
		return strconv.Itoa(tab.page + 1), true
	}
	if key != "" && a.st != nil {
		if raw, err := a.st.ViewState(context.Background(), key); err == nil && len(raw) > 0 {
			var sv struct {
				PageIndex *int `json:"pageIndex"`
			}
			if json.Unmarshal(raw, &sv) == nil && sv.PageIndex != nil && *sv.PageIndex >= 0 {
				return strconv.Itoa(*sv.PageIndex + 1), true
			}
		}
	}
	return "", false
}

func (a *App) wordReaderTabPages() map[int64]string {
	type candidate struct {
		page  string
		isCur bool
		used  int64
	}
	all := a.allTabs()
	if len(all) == 0 {
		return map[int64]string{}
	}
	var activeCur *readerTab
	if act := a.activeApp(); act != nil {
		activeCur = act.tabs().cur
	}
	best := map[int64]candidate{}
	record := func(itemID int64, cand candidate) {
		if itemID == 0 || cand.page == "" {
			return
		}
		prev, ok := best[itemID]
		if !ok || (cand.isCur && !prev.isCur) || (cand.isCur == prev.isCur && cand.used > prev.used) {
			best[itemID] = cand
		}
	}
	for _, tab := range all {
		page, ok := a.wordReaderTabPage(tab)
		if !ok || page == "" {
			continue
		}
		cand := candidate{page: page, isCur: tab == activeCur, used: tab.used}
		attID := tab.att
		var parentID int64
		if a.st != nil {
			if attID > 0 {
				if r, err := a.st.Query(`SELECT parent FROM items WHERE id=?`, attID); err == nil && r.Next() {
					parentID = r.Int("parent")
				}
			} else if tab.key != "" {
				if r, err := a.st.Query(`SELECT id, parent FROM items WHERE key=?`, tab.key); err == nil && r.Next() {
					attID = r.Int("id")
					parentID = r.Int("parent")
				}
			}
		}
		record(attID, cand)
		record(parentID, cand)
	}
	out := make(map[int64]string, len(best))
	for id, cand := range best {
		out[id] = cand.page
	}
	return out
}

func (d *wordCiteDialog) suggestedPage(itemID int64) string {
	if itemID == 0 || d.a == nil {
		return ""
	}
	if d.tabPages != nil {
		return d.tabPages[itemID]
	}
	return d.a.wordReaderTabPages()[itemID]
}

func (d *wordCiteDialog) suggestion() (int, string, bool) {
	if d.active < 0 || d.active >= len(d.items) {
		return 0, "", false
	}
	if d.manualLocator[d.active] {
		return 0, "", false
	}
	it := d.items[d.active]
	if strings.TrimSpace(it.Locator) != "" {
		return 0, "", false
	}
	page := d.suggestedPage(it.ItemID)
	if page == "" {
		return 0, "", false
	}
	return d.active, page, true
}

func (d *wordCiteDialog) acceptSuggestion() bool {
	idx, page, ok := d.suggestion()
	if !ok {
		return false
	}
	d.items[idx].Label = wordDlgLocatorTypes[0].id
	d.items[idx].Locator = page
	d.suggestSel.Set(false)
	if rows := d.rows.Peek(); len(rows) > 0 && d.sel.Peek() == 0 {
		d.sel.Set(rows[0].id)
	}
	if idx == d.active {
		d.editLabel.Set(tr(WordDlgLocatorTitle(wordDlgLocatorTypes[0].id)))
		d.editLocator.Set(page)
	}
	bumpRev(d.rev)
	return true
}

func (a *App) wordCiteRun(ctx context.Context, req wordint.CitationDialogRequest) ([]wordint.CitationDialogItem, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	d := newWordCiteDialog(a, req.Items)
	a.runOnMain(func() {
		act := a.activeApp()
		if act == nil {
			act = a
		}
		d.recent = act.sig().selID.Peek()
		d.tabPages = act.wordReaderTabPages()
	})
	if len(d.items) == 0 {
		d.setRows(a.wordCiteRecent(d.recent))
	}
	d.win = a.wordDlgWindow(tr("插入引文"), 640, 400, d.view)
	d.win.OnClosed(func() { d.settle(wordCiteResult{}, false) })
	a.wordDlgShow(d.win)
	select {
	case r := <-d.done:
		return r.items, r.ok, nil
	case <-ctx.Done():
		d.win.Close()
		return nil, false, ctx.Err()
	}
}

func (d *wordCiteDialog) settle(r wordCiteResult, closeWin bool) {
	first := false
	d.once.Do(func() {
		first = true
		d.done <- r
	})
	if first && closeWin && d.win != nil {
		d.win.Close()
	}
}

func (d *wordCiteDialog) post(f func()) {
	if d.win != nil {
		d.win.Update(f)
		return
	}
	d.a.onUI(f)
}

func (d *wordCiteDialog) reload(delay bool) {
	seq := d.seq.Add(1)
	q := strings.TrimSpace(d.input.Peek())
	if q != "" {
		d.suggestSel.Set(false)
	}
	recent := d.recent
	a := d.a
	a.bg(func() {
		if delay {
			time.Sleep(wordDlgSearchDelay)
		}
		if d.seq.Load() != seq {
			return
		}
		var rows []wordCiteRow
		if q == "" {
			rows = a.wordCiteRecent(recent)
		} else {
			rows = a.wordCiteSearch(q)
		}
		d.post(func() {
			if d.seq.Load() != seq {
				return
			}
			d.setRows(rows)
		})
	})
}

func (d *wordCiteDialog) enter() {
	if strings.TrimSpace(d.input.Peek()) != "" {
		d.addSel()
		return
	}
	if len(d.items) > 0 {
		d.settle(wordCiteResult{items: append([]wordint.CitationDialogItem(nil), d.items...), ok: true}, true)
	}
}

func (d *wordCiteDialog) selIndex() int {
	id := d.sel.Peek()
	for i, r := range d.rows.Peek() {
		if r.id == id {
			return i
		}
	}
	return -1
}

func (d *wordCiteDialog) addSel() {
	i := d.selIndex()
	if i < 0 {
		return
	}
	r := d.rows.Peek()[i]
	it := wordint.CitationDialogItem{ItemID: r.id, Title: r.title, Creators: r.creators, Year: r.year, Container: r.container}
	items, index, added := WordDlgAddItem(d.items, it)
	d.items = items
	d.active = index
	if added {
		delete(d.manualLocator, index)
	}
	d.suggestSel.Set(false)
	bumpRev(d.rev)
	d.input.Set("")
	d.reload(false)
}

func (d *wordCiteDialog) move(delta int) {
	rows := d.rows.Peek()
	if len(rows) == 0 {
		return
	}
	i := min(max(d.selIndex()+delta, 0), len(rows)-1)
	d.sel.Set(rows[i].id)
	if d.list != nil {
		d.list.ScrollTo(i, 0)
	}
}

func (d *wordCiteDialog) backspace() {
	if strings.TrimSpace(d.input.Peek()) != "" || len(d.items) == 0 {
		return
	}
	d.items = d.items[:len(d.items)-1]
	delete(d.manualLocator, len(d.items))
	if d.active >= len(d.items) {
		d.active = len(d.items) - 1
	}
	d.suggestSel.Set(false)
	bumpRev(d.rev)
}

func (d *wordCiteDialog) textKey(k ui.TextKey) bool {
	switch k.Key {
	case ui.KeyEnter:
		if k.Mods != 0 {
			return false
		}
		if strings.TrimSpace(k.Text()) != "" {
			d.addSel()
			k.SetText("")
			return true
		}
		if d.suggestSel.Peek() && d.acceptSuggestion() {
			return true
		}
		d.enter()
		return true
	case ui.KeyUp:
		if k.Mods == 0 {
			if d.suggestSel.Peek() {
				return true
			}
			if strings.TrimSpace(d.input.Peek()) == "" && d.selIndex() == 0 {
				if _, _, ok := d.suggestion(); ok {
					d.suggestSel.Set(true)
					d.sel.Set(0)
					return true
				}
			}
			d.move(-1)
			return true
		}
	case ui.KeyDown:
		if k.Mods == 0 {
			if strings.TrimSpace(d.input.Peek()) == "" {
				if _, _, ok := d.suggestion(); ok {
					if !d.suggestSel.Peek() {
						d.suggestSel.Set(true)
						d.sel.Set(0)
						return true
					}
					if rows := d.rows.Peek(); len(rows) > 0 {
						d.suggestSel.Set(false)
						d.sel.Set(rows[0].id)
						if d.list != nil {
							d.list.ScrollTo(0, 0)
						}
						return true
					}
					return true
				}
			}
			d.move(1)
			return true
		}
	case ui.KeyBackspace:
		if k.Mods == 0 && k.Text() == "" {
			d.backspace()
			return true
		}
	}
	return false
}

func (d *wordCiteDialog) cancel() {
	d.settle(wordCiteResult{}, true)
}

func (d *wordCiteDialog) openEdit(i int) {
	if i < 0 || i >= len(d.items) {
		return
	}
	it := d.items[i]
	d.active = i
	d.editLabel.Set(tr(WordDlgLocatorTitle(it.Label)))
	d.editLocator.Set(it.Locator)
	d.editPrefix.Set(it.Prefix)
	d.editSuffix.Set(it.Suffix)
	d.editSuppress.Set(it.SuppressAuthor)
	bumpRev(d.rev)
}

func (d *wordCiteDialog) editItem(i int, f func(it *wordint.CitationDialogItem)) {
	if i < 0 || i >= len(d.items) {
		return
	}
	f(&d.items[i])
	bumpRev(d.rev)
}

func (d *wordCiteDialog) view() {
	c := ui.Current()
	ui.Shortcut(0, ui.KeyEscape, d.cancel)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(spaceSection, spaceInset, spaceInset, spaceInset)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				if c.Theme().Dark {
					return s.Of()
				}
				return s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.06)})
			})).Children(func() {
			d.viewTop()
			d.viewSuggestion()
			d.viewRows()
			d.viewFoot()
		})
	})
}

func (d *wordCiteDialog) viewTop() {
	ui.Row().Style(s.Wrap(true), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spacePair, spaceInset), s.NoShrink(true)).Children(func() {
		ui.Icon(icons.Get("quote")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		var input ui.Element
		refocus := func() { input.Focus() }
		ui.For(func() []int {
			d.rev.Get()
			out := make([]int, len(d.items))
			for i := range out {
				out[i] = i
			}
			return out
		}, func(i int) int { return i }, func(i int) { d.viewBubble(i, refocus) })
		in := ui.TextInputBase(d.input).
			Placeholder(func() string {
				d.rev.Get()
				if len(d.items) > 0 {
					return tr("再搜一篇...")
				}
				return tr("搜索文库...")
			}).
			OnTextKey(d.textKey).
			OnChange(func() { d.reload(true) })
		input = in.Label(tr("插入引文")).AutoFocus()
		input.Style(s.FontSize(14), s.Grow(1), s.MinWidth(120), s.TextColor(s.Palette.Text))
	})
	wordDlgRule()
}

func (d *wordCiteDialog) viewSuggestion() {
	type state struct {
		show bool
		page string
	}
	ui.DynamicOn(func() state {
		d.rev.Get()
		if strings.TrimSpace(d.input.Get()) != "" {
			return state{}
		}
		_, page, ok := d.suggestion()
		return state{show: ok, page: page}
	}, func(st state) {
		if !st.show {
			return
		}
		c := ui.Current()
		label := "p. " + st.page
		row := ui.Row().Label(label).OnClick(func() { d.acceptSuggestion() }).
			Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
				s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if d.suggestSel.Get() {
						return s.Background(wordDlgRowSel)
					}
					return s.Of(s.Background(margin(c.Theme()).AccentSoft), s.Hover(s.Background(wordDlgRowSel)))
				}))
		row.Children(func() {
			ui.Icon(icons.Get("book-open")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			ui.Text(tr("当前阅读页")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			wordDlgPill(label, s.Dynamic(func() s.Attr {
				return s.Background(margin(c.Theme()).AccentSoft)
			}), s.TextColor(s.Palette.Accent))
			ui.Spacer()
			ui.Show(func() bool { return d.suggestSel.Get() }, func() {
				wordDlgKeycap("↵")
			})
			ui.Show(func() bool { return !d.suggestSel.Get() }, func() {
				ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					wordDlgKeycap("↓")
					wordDlgKeycap("↵")
					ui.Text(tr("采纳页码")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		})
		wordDlgRule()
	})
}

func (d *wordCiteDialog) bubbleText(i int) string {
	d.rev.Get()
	if i >= len(d.items) {
		return ""
	}
	return WordDlgBubbleText(d.items[i])
}

func (d *wordCiteDialog) viewBubble(i int, refocus func()) {
	c := ui.Current()
	open := ui.NewSignal(false)
	text := func() string { return d.bubbleText(i) }
	isActive := func() bool {
		d.rev.Get()
		return i == d.active
	}
	b := ui.ButtonBase().Label(text).OnClick(func() {
		d.openEdit(i)
		open.Set(true)
	}).Style(s.Height(26), s.NoShrink(true), s.Padding(0, spaceGroup), s.Radius(13), s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			m := margin(c.Theme())
			if isActive() {
				return s.Background(m.AccentSoft)
			}
			return s.Background(m.FillStrong)
		}))
	b.Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true), s.Dynamic(func() s.Attr {
			if isActive() {
				return s.TextColor(s.Palette.Accent)
			}
			return s.TextColor(s.Palette.Text)
		}))
	})
	marginPopover(b, open, func() { d.viewEdit(i) })
	shown := false
	ui.Watch(open.Get, func(on, _ bool) {
		if !on && shown {
			c.After(0, refocus)
		}
		shown = on
	})
}

func (d *wordCiteDialog) viewEdit(i int) {
	titles := WordDlgLocatorTitles()
	shownTitles := make([]string, len(titles))
	for idx, raw := range titles {
		shownTitles[idx] = tr(raw)
	}
	ui.Watch(d.editLabel.Get, func(v, _ string) {
		for idx, label := range shownTitles {
			if label != v || i >= len(d.items) || tr(WordDlgLocatorTitle(d.items[i].Label)) == v {
				continue
			}
			d.editItem(i, func(it *wordint.CitationDialogItem) { it.Label = WordDlgLocatorFromTitle(titles[idx]) })
		}
	})
	ui.Column().Style(s.Width(272), s.Padding(spacePair), s.Gap(spaceGroup)).Children(func() {
		wordCiteEditRow(tr("页码类型"), func() {
			marginSelect(d.editLabel, shownTitles).Label(tr("页码类型")).Style(s.FontSize(12), s.Grow(1))
		})
		wordCiteEditRow(tr("页码"), func() {
			wordCiteEditInput(d.editLocator, tr("页码"), func() {
				d.manualLocator[i] = true
				d.editItem(i, func(it *wordint.CitationDialogItem) {
					it.Locator = d.editLocator.Peek()
					if strings.TrimSpace(it.Locator) != "" && it.Label == "" {
						it.Label = wordDlgLocatorTypes[0].id
					}
				})
			})
		})
		ui.DynamicOn(func() string {
			d.rev.Get()
			if i < 0 || i >= len(d.items) || d.manualLocator[i] || strings.TrimSpace(d.items[i].Locator) != "" {
				return ""
			}
			return d.suggestedPage(d.items[i].ItemID)
		}, func(page string) {
			if page == "" {
				return
			}
			c := ui.Current()
			wordCiteEditRow(tr("建议页码"), func() {
				ui.ButtonBase().Label("p. " + page).OnClick(func() {
					d.editLabel.Set(tr(WordDlgLocatorTitle(wordDlgLocatorTypes[0].id)))
					d.editLocator.Set(page)
					d.editItem(i, func(it *wordint.CitationDialogItem) {
						it.Label = wordDlgLocatorTypes[0].id
						it.Locator = page
					})
				}).Style(s.Cursor(s.CursorPointer)).Children(func() {
					wordDlgPill("p. "+page, s.Dynamic(func() s.Attr {
						return s.Background(margin(c.Theme()).AccentSoft)
					}), s.TextColor(s.Palette.Accent))
				})
			})
		})
		wordCiteEditRow(tr("前缀"), func() {
			wordCiteEditInput(d.editPrefix, tr("前缀"), func() {
				d.editItem(i, func(it *wordint.CitationDialogItem) { it.Prefix = d.editPrefix.Peek() })
			})
		})
		wordCiteEditRow(tr("后缀"), func() {
			wordCiteEditInput(d.editSuffix, tr("后缀"), func() {
				d.editItem(i, func(it *wordint.CitationDialogItem) { it.Suffix = d.editSuffix.Peek() })
			})
		})
		ui.Checkbox(d.editSuppress, tr("省略作者")).OnChange(func() {
			d.editItem(i, func(it *wordint.CitationDialogItem) { it.SuppressAuthor = d.editSuppress.Peek() })
		}).Style(s.FontSize(12))
	})
}

func wordCiteEditRow(label string, field func()) {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(60))
		field()
	})
}

func wordCiteEditInput(value *ui.Signal[string], label string, onChange func()) {
	ui.TextInputBase(value).OnChange(onChange).Label(label).Style(s.FontSize(12), s.Grow(1))
}

func (d *wordCiteDialog) viewRows() {
	type state struct{ rows, query bool }
	ui.DynamicOn(func() state {
		if len(d.rows.Get()) > 0 {
			return state{rows: true}
		}
		return state{query: strings.TrimSpace(d.input.Get()) != ""}
	}, func(st state) {
		if !st.rows {
			d.list = nil
			d.viewEmpty(st.query)
			return
		}
		ui.Column().Style(s.Grow(1), s.Overflow(s.Clip)).Children(func() {
			ui.Row().Style(s.Padding(spaceGroup, spaceInset, spaceTight, spaceInset)).Children(func() {
				ui.Text(func() string { return trf("文库 · %d 条", len(d.rows.Get())) }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			list := ui.List(d.rows, func(r wordCiteRow) int64 { return r.id }, func(r wordCiteRow, _ ui.ListRow) {
				c := ui.Current()
				ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Get("file-text")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
						ui.Text(r.title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
						if sub := WordDlgCiteSubtitle(r); sub != "" {
							ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
						}
					})
					if page := d.suggestedPage(r.id); page != "" {
						wordDlgPill("p. "+page, s.Dynamic(func() s.Attr {
							return s.Background(margin(c.Theme()).AccentSoft)
						}), s.TextColor(s.Palette.Accent))
					}
					ui.Show(func() bool { return d.sel.Get() == r.id }, func() { wordDlgKeycap("↵") })
				})
			})
			list.Element.KeepFocus().TabStop(false)
			d.list = list.Select(d.sel).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
				RowStyle(s.Radius(0)).RowLabel(func(r wordCiteRow) string { return r.title }).
				OnActivate(func(r wordCiteRow) {
					d.sel.Set(r.id)
					d.addSel()
				})
			d.list.Style(s.Grow(1))
		})
	})
}

func (d *wordCiteDialog) viewEmpty(query bool) {
	c := ui.Current()
	faint := s.TextColor(func() s.Color { return margin(c.Theme()).InkQuaternary })
	title := s.Of(s.Font(settingsTitleFont), s.FontSize(15), s.FontWeight(600), s.TextColor(s.Palette.Text))
	hint := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceSection), s.Gap(spaceGroup)).Children(func() {
		if query {
			ui.Icon(icons.Get("search-x")).Style(s.FontSize(24), faint)
			ui.Text(func() string { return trf("文库里没有「%s」", strings.TrimSpace(d.input.Get())) }).Style(title)
			ui.Text(tr("换个词试试。")).Style(hint)
			return
		}
		ui.Icon(icons.Get("search")).Style(s.FontSize(22), faint)
		ui.Text(tr("输入作者、标题或年份搜索文库")).Style(title)
		ui.Text(func() string {
			d.rev.Get()
			if len(d.items) > 0 {
				return tr("也可以直接回车插入已选引文")
			}
			return tr("支持按标题、作者和年份检索")
		}).Style(hint)
	})
}

func (d *wordCiteDialog) viewFoot() {
	wordDlgRule()
	hint := func(text string) {
		ui.Text(text).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	}
	ui.Row().Style(s.Height(36), s.NoShrink(true), s.Padding(0, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			wordDlgKeycap("↵")
			hint(tr("选中"))
		})
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			wordDlgKeycap("↵")
			wordDlgKeycap("↵")
			hint(tr("插入到 Word"))
		})
		hint(tr("点引文加页码"))
		ui.Spacer()
		ui.ButtonBase().Label(tr("取消")).OnClick(d.cancel).
			Style(s.Cursor(s.CursorPointer), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			wordDlgKeycap("esc")
			hint(tr("取消"))
		})
	})
}
