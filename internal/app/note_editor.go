package app

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/icons"
	"gotero/internal/note"
	"gotero/internal/store"
	"gotero/model"
)

const noteSaveDelay = time.Second

const noteFontSize = 13.5

type noteEditorSignals struct {
	rev           *ui.Signal[int]
	dirty         *ui.Signal[bool]
	readOnly      *ui.Signal[bool]
	failed        *ui.Signal[string]
	spansVer      *ui.Signal[int]
	linkOpen      *ui.Signal[bool]
	linkURL       *ui.Signal[string]
	citeOpen      *ui.Signal[bool]
	mathOpen      *ui.Signal[bool]
	mathLatex     *ui.Signal[string]
	mathBlock     *ui.Signal[bool]
	mathEditing   *ui.Signal[bool]
	colorOpen     *ui.Signal[bool]
	itemLinkOpen  *ui.Signal[bool]
	itemLinkQuery *ui.Signal[string]
	findOpen      *ui.Signal[bool]
	findQuery     *ui.Signal[string]
	findCount     *ui.Signal[int]
	findIdx       *ui.Signal[int]
}

type noteEditor struct {
	id           int64
	parent       int64
	note         *note.Note
	doc          *richtext.Document
	saved        string
	seen         uint64
	dirty        bool
	due          time.Time
	focus        bool
	failed       string
	linkOpen     bool
	linkURL      string
	mathOpen     bool
	mathLatex    string
	mathBlock    bool
	mathPos      int
	skipAutoMath bool
	findOpen     bool
	findQuery    string
	findHits     []noteFindHit
	findIdx      int
	typing       bool
	viewOnly     bool
	rev          uint64
	dressed      uint64
	tried        map[*richtext.Attachment]bool

	lib          int
	fontSize     float32
	atomColor    s.Color
	citeColor    s.Color
	markColor    s.Color
	editorW      float32
	spansVer     int
	cites        *noteCitationActions
	citeAtom     *note.Atom
	citeOpen     bool
	parentTitle  string
	added        string
	modified     string
	parentAnnots int
	parentAtts   int

	el            ui.Element
	saveFn        func()
	onLink        func(url string)
	pickImageFn   func()
	searchItemsFn func(query string) []noteLinkCandidate
	cancelAt      func()
	sigs          *noteEditorSignals
}

func (e *noteEditor) sig() *noteEditorSignals {
	if e.sigs == nil {
		ro := false
		if e.note != nil {
			ro = e.note.ReadOnly
		}
		e.sigs = &noteEditorSignals{
			rev:           ui.NewSignal(0),
			dirty:         ui.NewSignal(e.dirty),
			readOnly:      ui.NewSignal(ro),
			failed:        ui.NewSignal(e.failed),
			spansVer:      ui.NewSignal(e.spansVer),
			linkOpen:      ui.NewSignal(e.linkOpen),
			linkURL:       ui.NewSignal(e.linkURL),
			citeOpen:      ui.NewSignal(e.citeOpen),
			mathOpen:      ui.NewSignal(e.mathOpen),
			mathLatex:     ui.NewSignal(e.mathLatex),
			mathBlock:     ui.NewSignal(e.mathBlock),
			mathEditing:   ui.NewSignal(false),
			colorOpen:     ui.NewSignal(false),
			itemLinkOpen:  ui.NewSignal(false),
			itemLinkQuery: ui.NewSignal(""),
			findOpen:      ui.NewSignal(e.findOpen),
			findQuery:     ui.NewSignal(e.findQuery),
			findCount:     ui.NewSignal(len(e.findHits)),
			findIdx:       ui.NewSignal(e.findIdx),
		}
	}
	return e.sigs
}

func (e *noteEditor) syncSignals() {
	if e == nil || e.sigs == nil {
		return
	}
	e.sigs.dirty.Set(e.dirty)
	if e.note != nil {
		e.sigs.readOnly.Set(e.note.ReadOnly)
	}
	e.sigs.failed.Set(e.failed)
	e.sigs.spansVer.Set(e.spansVer)
	e.sigs.linkOpen.Set(e.linkOpen)
	e.sigs.linkURL.Set(e.linkURL)
	e.sigs.citeOpen.Set(e.citeOpen)
	e.sigs.mathOpen.Set(e.mathOpen)
	e.sigs.mathLatex.Set(e.mathLatex)
	e.sigs.mathBlock.Set(e.mathBlock)
	bumpRev(e.sigs.rev)
}

func (e *noteEditor) focusEditor() {
	if e == nil {
		return
	}
	if e.el.Valid() {
		e.el.Focus()
		return
	}
	e.focus = true
}

func (e *noteEditor) closeLinkPopover() {
	if e == nil {
		return
	}
	e.linkOpen = false
	if e.sigs != nil {
		e.sigs.linkOpen.Set(false)
	}
}

func noteStyleOptions() []string {
	return []string{tr("正文"), tr("标题 1"), tr("标题 2"), tr("标题 3")}
}

func (a *App) noteID() int64 {
	if k, ok := a.kid[a.focusKid]; ok && k.Note {
		return k.ID
	}
	if d := a.sig().detail.Peek(); d != nil && d.Type == "note" && d.ID == a.sig().selID.Peek() {
		return d.ID
	}
	return 0
}

func (a *App) showNote() bool {
	id := a.noteID()
	if id == 0 {
		if a.ned != nil {
			a.flushNotePost(ui.Current())
			a.ned = nil
		}
		return false
	}
	if a.ned == nil || a.ned.id != id {
		a.openNotePost(id, ui.Current())
	}
	a.notePane()
	return true
}

func (a *App) openNoteLink(raw string) {
	u := strings.TrimSpace(raw)
	if u == "" {
		return
	}
	lower := strings.ToLower(u)
	if strings.HasPrefix(lower, "gotero://item/") {
		key := strings.Trim(u[len("gotero://item/"):], "/")
		if key != "" && a.st != nil {
			if id, err := a.resolveURIItemID("", key); err == nil && id != 0 {
				a.showItemInLibrary(id)
				return
			}
		}
	}
	if strings.HasPrefix(lower, "gotero://") || strings.HasPrefix(lower, "zotero://") {
		if err := a.HandleURI(u); err != nil {
			a.setStatus(err.Error())
		}
		return
	}
	a.openExternalURL(u)
}

func (a *App) openNote(id int64) {
	a.flushNote()
	e := loadNoteEditor(a.st, a.noteHub(), id)
	e.cites = a.noteCitationActions(e.lib)
	e.viewOnly = !a.canEdit()
	e.saveFn = a.saveNote
	e.onLink = a.openNoteLink
	e.pickImageFn = func() { a.pickNoteImage(e) }
	e.searchItemsFn = a.searchNoteLinkCandidates
	a.ned = e
}

func (a *App) openNotePost(id int64, c *ui.Context) {
	a.flushNotePost(c)
	e := loadNoteEditor(a.st, a.noteHub(), id)
	e.cites = a.noteCitationActions(e.lib)
	e.viewOnly = !a.canEdit()
	e.saveFn = a.saveNote
	e.onLink = a.openNoteLink
	e.pickImageFn = func() { a.pickNoteImage(e) }
	e.searchItemsFn = a.searchNoteLinkCandidates
	a.ned = e
}

func (a *App) flushNote() {
	if e := a.ned; e != nil && e.dirty {
		if e.cancelAt != nil {
			e.cancelAt()
			e.cancelAt = nil
		}
		a.saveNote()
	}
}

func (a *App) flushNotePost(c *ui.Context) {
	e := a.ned
	if e == nil || !e.dirty {
		return
	}
	if e.cancelAt != nil {
		e.cancelAt()
		e.cancelAt = nil
	}
	if err := e.saveQuietExternal(a.st, a.noteHub()); err != nil {
		if c != nil {
			msg := "笔记保存失败：" + err.Error()
			c.Post(func() {
				e.syncSignals()
				a.setStatus(msg)
			})
		}
		return
	}
	id, html := e.id, e.saved
	a.noteSavedModel(id, html)
	if c != nil {
		c.Post(func() {
			a.noteSavedNotify(id)
			a.syncNoteAcrossWindows(id, html)
		})
	}
}

func (e *noteEditor) syncFromHub(st *store.Store, hub *noteHub) bool {
	if e == nil || hub == nil || e.dirty {
		return false
	}
	html, rev, ok := hub.newer(e.id, e.rev, e)
	if !ok {
		return false
	}
	e.note = note.Parse(html)
	e.dressNoteAtoms(st)
	e.doc.SetText(e.note.Text)
	e.saved = html
	e.seen = ui.Untrack(e.doc.Version)
	e.rev = rev
	e.syncSignals()
	return true
}

func (a *App) syncNoteAcrossWindows(id int64, html string) {
	if a == nil || id == 0 {
		return
	}
	hub := a.noteHub()
	title := store.NoteTitle(html)
	a.eachWindow(func(w *App) {
		if w == nil || w.isWindowClosed() {
			return
		}
		w.syncUI(func() {
			if w.ned != nil && w.ned.id == id {
				w.ned.syncFromHub(w.st, hub)
			}
			if title != "" {
				changed := false
				for _, t := range w.tabs().list {
					if t != nil && t.kind == tabNote && t.item == id && t.title != title {
						t.title = title
						changed = true
					}
				}
				if changed {
					if w.tabs().cur != nil && w.tabs().cur.kind == tabNote && w.tabs().cur.item == id {
						w.setMainWindowTitle(title)
					}
					w.bumpTabs()
				}
			}
			if w != a {
				w.noteSavedModel(id, html)
				w.noteSavedNotify(id)
			}
		})
	})
}

func (e *noteEditor) saveExternal(st *store.Store, hub *noteHub) error {
	err := e.saveQuietExternal(st, hub)
	e.syncSignals()
	return err
}

func (e *noteEditor) saveQuietExternal(st *store.Store, hub *noteHub) error {
	if e.note.ReadOnly || e.viewOnly {
		e.dirty = false
		return nil
	}
	html := e.note.HTML(ui.Untrack(e.doc.Text))
	if html == e.saved {
		e.dirty = false
		return nil
	}
	savedHTML, _, err := st.SaveNoteWithExternalImages(e.id, html)
	if err != nil {
		if fallbackErr := st.SaveNote(e.id, html); fallbackErr != nil {
			e.failed = fallbackErr.Error()
			return fallbackErr
		}
		savedHTML = html
	}
	if savedHTML != html {
		e.note = note.Parse(savedHTML)
		e.dressNoteAtoms(st)
		e.doc.SetText(e.note.Text)
		e.seen = ui.Untrack(e.doc.Version)
	}
	e.dirty = false
	e.saved, e.failed = savedHTML, ""
	e.modified = time.Now().UTC().Format("2006-01-02 15:04:05")
	hub.saved(e.id, savedHTML, e)
	e.rev = hub.rev
	return nil
}

func (a *App) saveNote() {
	if a.ned == nil {
		return
	}
	if err := a.ned.saveExternal(a.st, a.noteHub()); err != nil {
		a.setStatus("笔记保存失败：" + err.Error())
		return
	}
	a.noteSaved(a.ned.id, a.ned.saved)
}

func (a *App) noteSavedModel(id int64, html string) {
	title := store.NoteTitle(html)
	if k, ok := a.kid[id]; ok {
		k.Title = title
		a.kid[id] = k
	}
	items := a.sig().items.Peek()
	for _, rows := range [][]store.Row{a.all, items} {
		for i := range rows {
			if rows[i].ID == id {
				rows[i].Title = title
				a.invalidateSortCache()
				a.invalidateLibCache()
			}
		}
	}
	if d := a.sig().detail.Peek(); d != nil {
		if d.ID == id {
			d.Title = title
		}
		for i := range d.Notes {
			if d.Notes[i].ID == id {
				d.Notes[i].Title, d.Notes[i].Text = title, model.StripHTML(html)
			}
		}
	}
}

func (a *App) noteSavedNotify(id int64) {
	items := a.sig().items.Peek()
	a.sig().items.Set(slices.Clone(items))
	if d := a.sig().detail.Peek(); d != nil {
		if a.bl.id == d.ID {
			a.bl.id = 0
			a.loadBacklinks(d.ID)
		}
		a.sig().detail.Set(d)
	}
	_ = id
}

func (a *App) noteSaved(id int64, html string) {
	a.noteSavedModel(id, html)
	a.noteSavedNotify(id)
	a.syncNoteAcrossWindows(id, html)
}

func (a *App) notePane() {
	c := ui.Current()
	e := a.ned
	if e == nil {
		return
	}
	e.saveFn = a.saveNote
	if e.parent != 0 {
		if d := a.sig().detail.Peek(); d != nil && d.ID == e.parent {
			if d.Title != "" {
				e.parentTitle = d.Title
			}
			e.parentAnnots = len(d.Annotations)
			e.parentAtts = len(d.Attachments)
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		a.noteHeader()
		ui.DynamicOn(func() float32 {
			a.sig().lookRev.Get()
			return a.noteEditorFontSize()
		}, func(sz float32) {
			e.fontSize = sz
			noteBody(themeSnap(c), e)
		})
	})
}

func (e *noteEditor) textSize() float32 {
	if e.fontSize > 0 {
		return e.fontSize
	}
	return noteFontSize
}

func noteRichTextTheme() *richtext.Theme {
	th := richtext.DefaultTheme()
	th.Text = s.Palette.Text
	th.Muted = s.Palette.TextMuted
	th.Link = s.Palette.Accent
	th.Caret = s.Palette.Accent
	th.Selection = s.Palette.Selection
	th.QuoteBar = marginStyle.Mark.Alpha(0.75)
	th.QuoteText = marginStyle.InkSecondary
	th.QuoteBarWidth = 3
	th.ParagraphSpacing = 0.55
	th.Headings = [6]richtext.HeadingStyle{
		{Size: 1.48, Weight: 600, Color: s.Palette.Text, Top: 0.1, Bottom: 0.25, LineHeight: 1.3},
		{Size: 1.15, Weight: 600, Color: s.Palette.Text, Top: 0.65, Bottom: 0.25, LineHeight: 1.35},
		{Size: 1.05, Weight: 600, Color: s.Palette.Text, Top: 0.5, Bottom: 0.2, LineHeight: 1.35},
		{Size: 1.0, Weight: 600, Color: s.Palette.Text, Top: 0.4, Bottom: 0.15, LineHeight: 1.35},
		{Size: 0.95, Weight: 600, Color: s.Palette.Text, Top: 0.35, Bottom: 0.15, LineHeight: 1.35},
		{Size: 0.9, Weight: 600, Color: s.Palette.Text, Top: 0.3, Bottom: 0.15, LineHeight: 1.35},
	}
	return th
}

func (e *noteEditor) onEditorChange(c *ui.Context) {
	es := e.sig()
	if e.skipAutoMath {
		e.skipAutoMath = false
	} else {
		e.convertTypedMath()
		e.convertTypedBlocks()
	}
	e.seen = e.doc.Version()
	if !e.note.ReadOnly && !e.viewOnly {
		e.dirty = true
		es.dirty.Set(true)
		e.due = c.Now().Add(noteSaveDelay)
		if e.cancelAt != nil {
			e.cancelAt()
		}
		e.cancelAt = c.After(noteSaveDelay, func() {
			e.cancelAt = nil
			if e.dirty && e.saveFn != nil {
				e.saveFn()
			}
		})
	}
	bumpRev(es.rev)
}

func noteBody(t *ui.Theme, e *noteEditor) {
	if e == nil {
		return
	}
	c := ui.Current()
	es := e.sig()
	size := e.textSize()
	e.atomColor = marginStyle.InkSecondary
	e.citeColor = s.Palette.Accent
	e.markColor = marginStyle.Mark

	ui.OnCleanup(func() {
		if e.cancelAt != nil {
			e.cancelAt()
			e.cancelAt = nil
		}
	})

	scroll := ui.NewScrollState()
	initialMetaTop := size*1.48*1.3 + 4
	if e.doc != nil {
		if boxes := e.doc.VisibleParagraphs(); len(boxes) > 0 && boxes[0].Index == 0 {
			initialMetaTop = boxes[0].Top + boxes[0].Height + 4
		}
	}
	metaTop := ui.NewSignal[float32](initialMetaTop)

	ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
		ui.Show(es.readOnly.Get, func() {
			msgFn := func() string {
				es.rev.Get()
				if e.note.Newer {
					return tr("此笔记是由更新版本的 Gotero 编辑的。请更新 Gotero 以进行修改。")
				}
				if f := es.failed.Get(); f != "" {
					return tr("无法打开笔记：") + f
				}
				return tr("此笔记含有 Gotero 暂不能完全保留的排版样式（如合并单元格或自定义边框等），默认以只读方式显示，不会改动原文。")
			}
			ui.Row().Style(
				s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
				s.Background(marginStyle.Margin), s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
			).Children(func() {
				ui.Icon(icons.Get("lock")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(msgFn).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
				if !e.note.Newer && e.failed == "" && !e.viewOnly {
					ui.ButtonBase().Key(fmt.Sprint("note-unlock-", e.id)).
						Style(
							s.Height(24), s.Padding(0, spaceGroup), s.Radius(5), s.Align(s.Center),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator), s.NoShrink(true),
							hoverFade(s.Background(marginStyle.Fill)),
						).
						Label(tr("转为可编辑")).
						Tooltip(tr("解锁此笔记以进行编辑（保留文本、标题、表格、颜色、列表与批注，仅简化不支持的样式）")).
						OnClick(func() {
							e.note.ReadOnly = false
							e.focus = true
							es.readOnly.Set(false)
							bumpRev(es.rev)
						}).
						Children(func() {
							ui.Text(tr("转为可编辑")).Style(s.FontSize(11.5), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
						})
				}
			})
		})
		ui.Show(func() bool { return !es.readOnly.Get() && !e.viewOnly }, func() {
			noteToolbar(t, e)
		})
		noteFindBar(e)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(spaceInset)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				var cardsLayer ui.Element
				cardsLayer = ui.Box().Ref(&cardsLayer).Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W > 40 && math.Abs(float64(r.W-e.editorW)) > 1.5 {
						e.editorW = r.W
						e.syncAnnotAtomWidths()
						c.Post(func() {
							e.spansVer++
							es.spansVer.Set(e.spansVer)
						})
					}
					if e.doc == nil {
						return
					}
					boxes := e.doc.VisibleParagraphs()
					if len(boxes) > 0 && boxes[0].Index == 0 {
						wantY := boxes[0].Top + boxes[0].Height + 4
						if math.Abs(float64(wantY-metaTop.Peek())) > 0.5 {
							c.Post(func() { metaTop.Set(wantY) })
						}
					}
					annotCards := noteAnnotCardParagraphs(e)
					callouts := noteCalloutParagraphs(e)
					th := c.Theme()
					fillCol := margin(th).Fill
					for _, bx := range boxes {
						if bx.Index < 0 || bx.Index >= len(annotCards) || !annotCards[bx.Index] {
							continue
						}
						card := ui.Rect{
							X: r.X - 12,
							Y: r.Y + bx.Top - 10,
							W: r.W + 24,
							H: bx.Height + 20,
						}
						p.Fill(card, fillCol, 8)
					}
					paintNoteCalloutCards(p, r, boxes, callouts, th.Dark)
				})
				ui.Effect(func() {
					scroll.Y()
					es.rev.Get()
					if cardsLayer.Valid() {
						cardsLayer.Repaint()
					}
				})
				showMeta := func() bool {
					es.rev.Get()
					return noteMetaString(e) != "" && !(es.failed.Get() != "" && es.readOnly.Get()) && metaTop.Get() >= 0
				}
				ui.Show(showMeta, func() {
					ui.Row().Style(
						s.Position(s.Absolute), s.Left(0), s.Right(0),
						s.Top(metaTop.Get),
					).PassThrough(true).Children(func() {
						ui.Text(func() string {
							es.rev.Get()
							return noteMetaString(e)
						}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
				})
				type noteEdKey struct {
					ro   bool
					dark bool
				}
				ui.DynamicOn(func() noteEdKey {
					return noteEdKey{ro: es.readOnly.Get() || e.viewOnly, dark: c.Theme().Dark}
				}, func(k noteEdKey) {
					ro, dark := k.ro, k.dark
					ed := richtext.EditorBase(e.doc, richtext.EditorOptions{
						Label:    tr("笔记"),
						FontSize: size,
						ReadOnly: ro,
						OnChange: func() { e.onEditorChange(c) },
						OnLink:   e.onLink,
						OnCommand: func(name string) bool {
							switch name {
							case "undo":
								e.skipAutoMath = e.doc.CanUndo()
							case "redo":
								e.skipAutoMath = e.doc.CanRedo()
							default:
								e.skipAutoMath = false
							}
							return false
						},
						OnKey: func(key ui.Key, mods ui.Modifiers) bool {
							if key == ui.KeyZ && mods&(ui.Cmd|ui.Ctrl) != 0 {
								if mods&ui.Shift != 0 {
									e.skipAutoMath = e.doc.CanRedo()
								} else {
									e.skipAutoMath = e.doc.CanUndo()
								}
							} else if key == ui.KeyY && mods&ui.Ctrl != 0 {
								e.skipAutoMath = e.doc.CanRedo()
							}
							return false
						},
						OnLinkCommand: e.openLink,
						TagStyle:      func(tag string) s.Attr { return noteTagStyle(tag, size, dark) },
						Spans: func(p int, pstyle richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
							return noteEditorSpans(e, size, p, pstyle, spans, dark)
						},
						SpansVersion: es.spansVer.Get,
						Space: func(p int) float32 {
							meta := noteMetaString(e) != ""
							return noteEditorSpace(meta, noteAnnotCardParagraphs(e), noteCalloutParagraphs(e), p)
						},
						Theme: noteRichTextTheme(),
					}).TrackScroll(scroll).Ref(&e.el).Style(s.Grow(1))
					ed.OnFocus(func(in bool) {
						e.typing = in && !ro
					})
					if !ro {
						ed.OnShortcut(ui.Cmd, ui.KeyK, e.openLink)
					}
					ed.OnShortcut(ui.Cmd, ui.KeyF, e.openFind)
					e.citationMenu(ed)
					e.mathMenu(ed, ro)
					if e.focus {
						e.focus = false
						ed.AutoFocus()
					}
				})
				var calloutLayer ui.Element
				calloutLayer = ui.Box().Ref(&calloutLayer).Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					if e.doc == nil {
						return
					}
					paintNoteCalloutAccents(p, r, e.doc.VisibleParagraphs(), noteCalloutParagraphs(e), c.Theme().Dark)
				})
				ui.Effect(func() {
					scroll.Y()
					es.rev.Get()
					if calloutLayer.Valid() {
						calloutLayer.Repaint()
					}
				})
			})
		})
		noteStatusBar(e)
	})
}

func noteMetaString(e *noteEditor) string {
	if e == nil {
		return ""
	}
	kind := tr("独立笔记")
	if e.parent != 0 {
		kind = tr("条目笔记")
	}
	parts := []string{kind}
	if d := shortDate(e.added); d != "" {
		parts = append(parts, trf("%s 建", d))
	}
	if age := noteAge(e.modified); age != "" {
		parts = append(parts, trf("%s改过", age))
	}
	return strings.Join(parts, " · ")
}

func noteAnnotCardParagraphs(e *noteEditor) []bool {
	if e == nil || e.doc == nil {
		return nil
	}
	var out []bool
	for _, para := range ui.Untrack(e.doc.Text).Paragraphs() {
		hasAnnot, hasCite := false, false
		for _, r := range para.Runs {
			if _, _, ok := note.ParseAnnotationTag(r.Attributes.Tag); ok {
				hasAnnot = true
			}
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomCitation {
				hasCite = true
			}
		}
		out = append(out, hasAnnot && hasCite)
	}
	return out
}

func noteEditorSpace(hasMeta bool, annotCards []bool, callouts []string, p int) float32 {
	var extra float32
	if p == 1 && hasMeta {
		extra += 24
	}
	if p >= 0 && p < len(annotCards) && annotCards[p] {
		extra += 12
	}
	if p > 0 && p-1 < len(annotCards) && annotCards[p-1] {
		extra += 14
	}
	if p >= 0 && p < len(callouts) && callouts[p] != "" {
		if p == 0 || callouts[p-1] != callouts[p] {
			extra += 24
		}
	}
	if p > 0 && p-1 < len(callouts) && callouts[p-1] != "" && (p >= len(callouts) || callouts[p] != callouts[p-1]) {
		extra += 10
	}
	return extra
}

func noteStatusBar(e *noteEditor) {
	es := e.sig()
	counts := ui.NewMemo(func() [3]int {
		es.rev.Get()
		a, at, w := noteEditorCounts(e)
		return [3]int{a, at, w}
	})
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		ui.Icon(icons.Get("highlighter")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return trf("%d 条批注", counts.Get()[0]) }).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Text("·").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.Icon(icons.Get("paperclip")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(func() string { return trf("%d 个附件", counts.Get()[1]) }).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Spacer()
		ui.Text(func() string { return trf("%d 字", counts.Get()[2]) }).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
}

func noteEditorCounts(e *noteEditor) (annots, atts, words int) {
	if e == nil || e.doc == nil {
		return 0, 0, 0
	}
	txt := ui.Untrack(e.doc.Text)
	for _, r := range txt.String() {
		if r != richtext.ObjectReplacement && !unicode.IsSpace(r) {
			words++
		}
	}
	for _, p := range txt.Paragraphs() {
		for _, r := range p.Runs {
			if _, _, ok := note.ParseAnnotationTag(r.Attributes.Tag); ok {
				annots++
			}
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomImage {
				atts++
			}
		}
	}
	if e.parent != 0 {
		if e.parentAnnots > annots {
			annots = e.parentAnnots
		}
		if e.parentAtts > atts {
			atts = e.parentAtts
		}
	}
	return annots, atts, words
}

func noteEditorSpans(e *noteEditor, base float32, p int, pstyle richtext.ParagraphStyle, spans []ui.Span, dark bool) []ui.Span {
	if pstyle.CodeBlock {
		return applyCodeSpans(spans, pstyle.CodeInfo, dark)
	}
	isTitle := (p == 0 && pstyle.Row == richtext.NoRow && !pstyle.CodeBlock && !pstyle.Quote && pstyle.List == richtext.NoList) || pstyle.Heading > 0
	annotCommentAt := noteAnnotCommentRuneOffset(e, p)
	runeOff := 0
	firstComment := true
	for i := range spans {
		nRunes := utf8.RuneCountInString(spans[i].Text)
		if isTitle {
			spans[i].Style = s.Of(spans[i].Style, s.Font(settingsTitleFont))
			if p == 0 && pstyle.Heading == 0 {
				spans[i].Style = s.Of(spans[i].Style, s.FontWeight(600), s.FontSize(base*1.48))
			}
		}
		if annotCommentAt >= 0 && runeOff >= annotCommentAt && strings.TrimSpace(spans[i].Text) != "" {
			spans[i].Style = s.Of(spans[i].Style, s.TextColor(marginStyle.Mark))
			if firstComment {
				spans[i].Style = s.Of(spans[i].Style, s.Padding(0, 0, 0, spaceInset))
				firstComment = false
			}
		}
		if dark {
			res := s.Resolve(spans[i].Style)
			if bg := res.Background(); bg.IsSet() && bg.A > 180 && !res.TextColor().IsSet() {
				lum := 0.299*float32(bg.R) + 0.587*float32(bg.G) + 0.114*float32(bg.B)
				if lum > 175 {
					spans[i].Style = s.Of(spans[i].Style, s.TextColor(s.Hex("#1a1d21")))
				}
			}
		}
		runeOff += nRunes
	}
	return spans
}

func noteAnnotCommentRuneOffset(e *noteEditor, p int) int {
	if e == nil || e.doc == nil || p < 0 {
		return -1
	}
	var target *richtext.Paragraph
	idx := 0
	for _, para := range ui.Untrack(e.doc.Text).Paragraphs() {
		if idx == p {
			cp := para
			target = &cp
			break
		}
		idx++
	}
	if target == nil {
		return -1
	}
	hasAnnot := false
	citeEnd := -1
	annotEnd := -1
	off := 0
	for _, r := range target.Runs {
		n := utf8.RuneCountInString(r.Text)
		if _, _, ok := note.ParseAnnotationTag(r.Attributes.Tag); ok {
			hasAnnot = true
			annotEnd = off + n
		}
		if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a.Kind == note.AtomCitation {
			citeEnd = off + n
		}
		off += n
	}
	if !hasAnnot {
		return -1
	}
	if citeEnd >= 0 {
		return citeEnd
	}
	return annotEnd
}

func noteAnnotationColor(data string) string {
	var meta struct {
		Color string `json:"color"`
	}
	if json.Unmarshal([]byte(data), &meta) != nil {
		return ""
	}
	return strings.TrimSpace(meta.Color)
}

func noteHighlightColor(hex string, dark bool) s.Color {
	col := s.Hex("#ffd400")
	if strings.HasPrefix(hex, "#") && len(hex) == 7 {
		col = s.Hex(hex)
	}
	if dark {
		return col.Alpha(0.26)
	}
	return col.Alpha(0.32)
}

func noteTagStyle(tag string, base float32, dark bool) s.Attr {
	switch tag {
	case note.TagSup:
		return s.Of(s.FontSize(base*0.75), s.BaselineShift(base*0.35))
	case note.TagSub:
		return s.Of(s.FontSize(base*0.75), s.BaselineShift(-base*0.2))
	}
	if class, data, ok := note.ParseAnnotationTag(tag); ok {
		switch class {
		case "highlight":
			return s.Of(s.Background(noteHighlightColor(noteAnnotationColor(data), dark)), s.Radius(2))
		case "underline":
			return s.Underline(true)
		}
	}
	return s.Attr{}
}

func (a *App) noteHeader() {
	c := ui.Current()
	e := a.ned
	es := e.sig()
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
	).Children(func() {
		if e.parent != 0 {
			label := e.parentTitle
			if label == "" {
				if d := a.sig().detail.Peek(); d != nil && d.ID == e.parent {
					label = d.Title
				}
			}
			if strings.TrimSpace(label) == "" {
				label = tr("上级条目")
			}
			ui.ButtonBase().Key("note-parent").
				Style(
					s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Gap(spaceTight), s.Align(s.Center),
					s.Shrink(1), s.MinWidth(0),
					hoverFade(s.Background(marginStyle.Fill)),
				).
				Label(tr("上级条目")).Tooltip(tr("返回上级条目")).
				OnClick(func() {
					if cur := a.tabs().cur; cur != nil && cur.kind == tabNote {
						a.showItemInLibrary(e.parent)
						return
					}
					a.choose(e.parent)
					a.selDirty = true
				}).
				Children(func() {
					ui.Icon(icons.Get("chevron-left")).Style(s.FontSize(13), s.TextColor(marginStyle.InkTertiary), s.NoShrink(true))
					ui.Text(label).Style(
						s.FontSize(12), s.TextColor(marginStyle.InkSecondary),
						s.Hover(s.TextColor(s.Palette.Text)),
						s.SingleLine(true), s.Shrink(1),
					)
				})
		} else {
			ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Text(tr("独立笔记")).Style(s.FontSize(12), s.TextColor(marginStyle.InkSecondary), s.SingleLine(true), s.Shrink(1))
		}
		ui.Spacer()
		statusInfo := func() (string, s.Color) {
			if es.readOnly.Get() || e.viewOnly {
				return tr("只读"), marginStyle.Idle
			}
			if es.failed.Get() != "" {
				return tr("保存失败"), marginStyle.Mark
			}
			if es.dirty.Get() {
				return tr("正在编辑"), marginStyle.Warn
			}
			return tr("已保存"), marginStyle.OK
		}
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(func() s.Color {
				_, dot := statusInfo()
				return dot
			}))
			ui.Text(func() string {
				st, _ := statusInfo()
				return st
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.ButtonBase().Key("note-more").
			Style(
				s.Width(22), s.Height(22), s.Radius(4), s.Justify(s.Center), s.Align(s.Center),
				hoverFade(s.Background(marginStyle.Fill)),
			).
			Label(tr("更多操作")).Tooltip(tr("更多操作")).
			PopoverMenuButton(func(menu *ui.Menu) {
				menu.Item(tr("查找…")).OnClick(e.openFind)
				if hs := noteHeadings(e.doc); len(hs) > 0 {
					menu.Submenu(tr("大纲目录"), func(sub *ui.Menu) {
						for _, h := range hs {
							h := h
							indent := strings.Repeat("  ", max(h.Level-1, 0))
							sub.Item(indent + h.Title).OnClick(func() {
								e.jumpToHeading(h)
							})
						}
					})
				}
				menu.Separator()
				menu.Item(tr("复制文本")).OnClick(func() {
					if e.doc != nil {
						c.Clipboard().SetText(note.PlainText(e.doc.Text()))
						a.setStatus(tr("已复制笔记内容"))
					}
				})
				menu.Item(tr("复制为 Markdown")).OnClick(func() {
					if e.doc != nil {
						c.Clipboard().SetText(note.ToMarkdown(e.doc.Text()))
						a.setStatus(tr("已复制 Markdown"))
					}
				})
				menu.Item(tr("导出为 Markdown…")).OnClick(func() {
					a.afterBuild(func() { a.exportNoteMarkdown(e) })
				})
				menu.Separator()
				menu.Item(tr("笔记与批注")).OnClick(a.openNotesHub)
				menu.Item(tr("管理笔记模板…")).OnClick(a.openNoteTemplates)
			}).
			Children(func() {
				ui.Icon(icons.Get("ellipsis")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			})
	})
}

func noteToolbar(_ *ui.Theme, e *noteEditor) {
	es := e.sig()
	doc := e.doc
	styles := noteStyleOptions()

	f0 := ui.Untrack(doc.Formatting)
	initStyle := styles[0]
	if h := f0.Paragraph.Heading; h >= 1 && h <= 3 {
		initStyle = styles[h]
	} else if h > 3 {
		initStyle = ""
	}
	if f0.ParagraphsMixed {
		initStyle = ""
	}

	styleLabel := ui.NewSignal(initStyle)
	boldOn := ui.NewSignal(f0.Bold == richtext.FormatOn)
	italicOn := ui.NewSignal(f0.Italic == richtext.FormatOn)
	underlineOn := ui.NewSignal(f0.Underline == richtext.FormatOn)
	ulOn := ui.NewSignal(f0.Paragraph.List == richtext.Bullets || f0.Paragraph.List == richtext.Tasks)
	olOn := ui.NewSignal(f0.Paragraph.List == richtext.Numbers)
	quoteOn := ui.NewSignal(f0.Paragraph.Quote)
	linkOn := ui.NewSignal(f0.Link != "")
	strikeOn := ui.NewSignal(f0.Strikethrough == richtext.FormatOn)
	supOn := ui.NewSignal(f0.Attributes.Tag == note.TagSup)
	subOn := ui.NewSignal(f0.Attributes.Tag == note.TagSub)

	syncFormatting := func(f richtext.Formatting) {
		st := styles[0]
		if h := f.Paragraph.Heading; h >= 1 && h <= 3 {
			st = styles[h]
		} else if h > 3 {
			st = ""
		}
		if f.ParagraphsMixed {
			st = ""
		}
		styleLabel.Set(st)
		boldOn.Set(f.Bold == richtext.FormatOn)
		italicOn.Set(f.Italic == richtext.FormatOn)
		underlineOn.Set(f.Underline == richtext.FormatOn)
		ulOn.Set(f.Paragraph.List == richtext.Bullets || f.Paragraph.List == richtext.Tasks)
		olOn.Set(f.Paragraph.List == richtext.Numbers)
		quoteOn.Set(f.Paragraph.Quote)
		linkOn.Set(f.Link != "")
		strikeOn.Set(f.Strikethrough == richtext.FormatOn)
		supOn.Set(f.Attributes.Tag == note.TagSup)
		subOn.Set(f.Attributes.Tag == note.TagSub)
	}
	ui.Watch(doc.Formatting, func(f, _ richtext.Formatting) {
		syncFormatting(f)
	})

	sep := func() {
		ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, spaceHair), s.Background(marginStyle.Separator), s.NoShrink(true))
	}
	toggle := func(key, tip, icon string, on *ui.Signal[bool], run func()) ui.Element {
		return ui.Toggle(on, "").Key("note-"+key).KeepFocus().
			Style(
				s.MinWidth(0), s.Width(21), s.Height(22), s.Padding(0), s.Radius(5),
				s.Justify(s.Center), s.Align(s.Center),
				s.TextColor(s.Palette.TextMuted),
				s.Hover(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
				s.Checked(s.Background(marginStyle.AccentSoft), s.TextColor(s.Palette.Accent)),
			).
			Label(tip).Tooltip(tip).
			OnChange(run).
			Children(func() {
				ui.Icon(icons.Get(icon)).Style(s.FontSize(13))
			})
	}
	tag := func(name string) {
		on := doc.Formatting().Attributes.Tag == name
		doc.Format(func(at *richtext.Attributes) {
			if on {
				at.Tag = ""
			} else {
				at.Tag = name
			}
		})
	}
	ui.Toolbar(func() {
		marginToolbarSelect(styleLabel, styles).Key("note-style").KeepFocus().
			Style(s.MinWidth(70), s.Width(70), s.Padding(spaceTight, spaceGroup)).Label(tr("格式化文本")).
			OnChange(func() {
				chosen := styleLabel.Peek()
				for i, lbl := range styles {
					if lbl == chosen {
						doc.SetHeading(i)
					}
				}
			})
		sep()
		toggle("bold", tr("加粗"), "bold", boldOn, doc.ToggleBold)
		toggle("italic", tr("斜体"), "italic", italicOn, doc.ToggleItalic)
		toggle("underline", tr("下划线"), "underline", underlineOn, doc.ToggleUnderline)
		sep()
		toggle("ul", tr("无序列表"), "list", ulOn, func() { doc.ToggleList(richtext.Bullets) })
		toggle("ol", tr("有序列表"), "list-ordered", olOn, func() { doc.ToggleList(richtext.Numbers) })
		sep()
		toggle("quote", tr("引用"), "quote", quoteOn, doc.ToggleQuote)
		link := toggle("link", tr("添加链接"), "link", linkOn, func() {
			linkOn.Set(doc.Formatting().Link != "")
			e.openLink()
		})
		marginPopover(link, es.linkOpen, func() {
			commitLink := func() {
				u := strings.TrimSpace(es.linkURL.Peek())
				e.linkURL = u
				doc.SetLink(u)
				e.onEditorChange(ui.Current())
				e.closeLinkPopover()
			}
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.TextInput(es.linkURL).Placeholder(tr("输入链接")).OnSubmit(commitLink).
					AutoFocus().Style(s.Width(240)).Label(tr("输入链接")).
					OnChange(func() { e.linkURL = es.linkURL.Peek() })
				ui.PrimaryButton(tr("确定")).Key("note-link-ok").OnClick(commitLink)
				ui.Show(func() bool { return linkOn.Get() }, func() {
					ui.Button(tr("断开链接")).Key("note-link-unlink").OnClick(func() {
						doc.SetLink("")
						e.onEditorChange(ui.Current())
						e.closeLinkPopover()
					})
				})
			})
		})
		toggle("strike", tr("删除线"), "strikethrough", strikeOn, doc.ToggleStrikethrough)
		toggle("sup", tr("上标"), "superscript", supOn, func() { tag(note.TagSup) })
		toggle("sub", tr("下标"), "subscript", subOn, func() { tag(note.TagSub) })
		colorBtn := ui.ButtonBase().Key("note-color").KeepFocus().
			Style(
				s.MinWidth(0), s.Width(21), s.Height(22), s.Padding(0), s.Radius(5),
				s.Justify(s.Center), s.Align(s.Center),
				s.TextColor(s.Palette.TextMuted),
				hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
			).
			Label(tr("文字颜色与高亮")).Tooltip(tr("文字颜色与高亮")).
			OnClick(func() { es.colorOpen.Set(!es.colorOpen.Peek()) }).
			Children(func() {
				ui.Icon(icons.Get("palette")).Style(s.FontSize(13))
			})
		noteColorPopover(colorBtn, e)
		mathBtn := ui.ButtonBase().Key("note-math").KeepFocus().
			Style(
				s.MinWidth(0), s.Width(21), s.Height(22), s.Padding(0), s.Radius(5),
				s.Justify(s.Center), s.Align(s.Center),
				s.TextColor(s.Palette.TextMuted),
				hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
			).
			Label(tr("插入公式")).Tooltip(tr("插入公式 ($…$ / \\(…\\))")).
			OnClick(e.openMathPopover).
			Children(func() {
				ui.Text("Σ").Style(s.FontSize(13), s.FontWeight(500))
			})
		marginPopover(mathBtn, es.mathOpen, func() {
			commitMath := func() {
				e.commitMathFormula(ui.Current())
			}
			ui.Column().Style(s.Gap(spaceGroup)).Children(func() {
				ui.TextInput(es.mathLatex).Placeholder(tr("输入 LaTeX 公式，如 \\frac{a}{b}")).OnSubmit(commitMath).
					AutoFocus().Style(s.Width(260)).Label(tr("输入 LaTeX 公式")).
					OnChange(func() { e.mathLatex = es.mathLatex.Peek() })
				ui.DynamicOn(func() string {
					return strings.TrimSpace(es.mathLatex.Get())
				}, func(latex string) {
					if latex == "" {
						return
					}
					var previewEl ui.Element
					previewEl = ui.Box().Ref(&previewEl).Label(latex).Style(
						s.Width(260), s.Height(48), s.Radius(6),
						s.Background(marginStyle.Fill), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
					).Draw(func(p *ui.Painter, r ui.Rect) {
						raw, inferred := stripUserMathInput(latex)
						if raw == "" {
							return
						}
						blk := es.mathBlock.Peek() || inferred
						mb := prepareMathBox(raw, 14, blk)
						fg := p.Theme().Text
						if !fg.IsSet() {
							fg = s.Hex("#1f2328")
						}
						paintMathBox(p, mb, r, 10, fg)
					})
					ui.Effect(func() {
						es.mathBlock.Get()
						if previewEl.Valid() {
							previewEl.Repaint()
						}
					})
				})
				ui.Row().Style(s.Width(260), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Checkbox(es.mathBlock, tr("块级公式")).Key("note-math-block").OnChange(func() {
						e.mathBlock = es.mathBlock.Peek()
					})
					ui.Spacer()
					ui.Show(es.mathEditing.Get, func() {
						ui.Button(tr("删除")).Key("note-math-del").OnClick(func() {
							e.deleteEditingMath(ui.Current())
						})
					})
					ui.PrimaryButton(tr("确定")).Key("note-math-ok").OnClick(commitMath)
				})
			})
		})
		insertBtn := ui.ButtonBase().Key("note-insert").KeepFocus().
			Style(
				s.MinWidth(0), s.Width(21), s.Height(22), s.Padding(0), s.Radius(5),
				s.Justify(s.Center), s.Align(s.Center),
				s.TextColor(s.Palette.TextMuted),
				hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
			).
			Label(tr("插入元素")).Tooltip(tr("插入元素")).
			PopoverMenuButton(func(m *ui.Menu) { noteInsertMenu(m, e) }).
			Children(func() {
				ui.Icon(icons.Get("plus")).Style(s.FontSize(13))
			})
		noteItemLinkPopover(insertBtn, e)
		ui.Button("").Key("note-clear").KeepFocus().
			Style(
				s.MinWidth(0), s.Width(21), s.Height(22), s.Padding(0), s.Radius(5),
				s.Justify(s.Center), s.Align(s.Center),
				s.TextColor(s.Palette.TextMuted),
				hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
			).
			Label(tr("清除格式")).Tooltip(tr("清除格式")).
			OnClick(func() { clearNoteFormatting(doc) }).
			Children(func() {
				ui.Icon(icons.Get("remove-formatting")).Style(s.FontSize(13))
			})
	}).Label(tr("格式")).Style(
		s.NoShrink(true), s.Padding(spaceTight, spaceTight), s.Gap(0),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
	)
}

func clearNoteFormatting(doc *richtext.Document) {
	doc.Format(func(at *richtext.Attributes) {
		*at = richtext.Attributes{Link: at.Link, Attachment: at.Attachment, Tag: annotationTagOnly(at.Tag)}
	})
	doc.FormatParagraphs(func(p *richtext.ParagraphStyle) {
		p.Heading, p.CodeBlock, p.Align = 0, false, richtext.AlignStart
	})
}

func (a *App) noteLinkKey() bool {
	e := a.ned
	if r := a.activeReader(); r != nil {
		if f := reflect.ValueOf(r).Elem().FieldByName("ned"); f.IsValid() && !f.IsNil() {
			if ned, ok := f.Interface().(*noteEditor); ok && ned != nil {
				e = ned
			}
		}
	}
	if e != nil && e.typing {
		e.openLink()
		return true
	}
	return false
}

func (e *noteEditor) openLink() {
	u := e.doc.Formatting().Link
	e.linkURL = u
	e.linkOpen = true
	if e.sigs != nil {
		e.sigs.linkURL.Set(u)
		e.sigs.linkOpen.Set(true)
	}
}

func (a *App) noteTarget() int64 {
	selID := a.sig().selID.Peek()
	if k, ok := a.kid[selID]; ok {
		return k.Parent
	}
	if d := a.sig().detail.Peek(); d != nil && d.ID == selID {
		switch d.Type {
		case "note", "attachment", "annotation":
		default:
			return d.ID
		}
	}
	return 0
}

func (a *App) newNote() {
	a.addNote(a.noteTarget() != 0)
}

func (a *App) addNote(child bool) {
	a.addNoteWithHTML(child, "")
}

func (a *App) addNoteWithHTML(child bool, html string) {
	a.flushNote()
	var parent, coll int64
	cur := a.sig().cur.Peek()
	if child {
		if parent = a.noteTarget(); parent == 0 {
			a.setStatus(tr("先选择一个条目再添加条目笔记"))
			return
		}
	} else if cur.kind == "coll" {
		coll = cur.id
	}
	var id int64
	var err error
	if html == "" {
		id, err = a.st.NewNoteWithHTML(parent, coll, "")
	} else {
		id, err = a.st.NewNoteWithHTML(parent, coll, "")
		if err == nil {
			if _, _, saveErr := a.st.SaveNoteWithExternalImages(id, html); saveErr != nil {
				_ = a.st.EraseItems([]int64{id})
				err = saveErr
			}
		}
	}
	if err != nil {
		a.setStatus(tr("无法新建笔记：") + err.Error())
		return
	}
	a.stats = ""
	if child {
		a.loadChildren()
		a.sig().detail.Set(nil)
		a.expandItem(parent)
		a.choose(id)
		if a.sig().detail.Peek() == nil {
			if d, err := a.st.Detail(parent); err == nil {
				a.sig().detail.Set(d)
			}
		}
	} else {
		a.reload()
		if i, ok := a.index[id]; ok {
			a.selectItem(i)
		} else if d, err := a.st.Detail(id); err == nil {
			a.sig().selID.Set(id)
			a.sig().detail.Set(d)
		}
	}
	a.selDirty = true
	a.openNote(id)
	a.ned.focus = true
}

func (a *App) openChildNote(id int64) {
	a.flushNote()
	if k, ok := a.kid[id]; ok {
		a.expandItem(k.Parent)
	}
	a.choose(id)
	a.selDirty = true
}

func (a *App) noteMenu(m *ui.Menu) {
	m.Item(tr("新建独立笔记")).OnClick(func() {
		a.addNote(false)
	})
	m.Item(tr("添加条目笔记")).Disabled(a.noteTarget() == 0).OnClick(func() {
		a.addNote(true)
	})
	m.Separator()
	m.Item(tr("从 Markdown 文件导入…")).OnClick(func() {
		a.afterBuild(func() { a.importMarkdownNote(false) })
	})
	itemTpls := a.noteTemplatesFor(true)
	m.Submenu(tr("从模板新建条目笔记"), func(sub *ui.Menu) {
		for _, tpl := range itemTpls {
			tpl := tpl
			sub.Item(tpl.Name).OnClick(func() {
				a.afterBuild(func() { a.addNoteFromTemplate(true, tpl) })
			})
		}
		if len(itemTpls) == 0 {
			sub.Item(tr("暂无条目模板")).Disabled(true)
		}
		sub.Separator()
		sub.Item(tr("管理笔记模板…")).OnClick(func() {
			a.afterBuild(a.openNoteTemplates)
		})
	}).Disabled(a.noteTarget() == 0)
	standaloneTpls := a.noteTemplatesFor(false)
	m.Submenu(tr("从模板新建独立笔记"), func(sub *ui.Menu) {
		for _, tpl := range standaloneTpls {
			tpl := tpl
			sub.Item(tpl.Name).OnClick(func() {
				a.afterBuild(func() { a.addNoteFromTemplate(false, tpl) })
			})
		}
		if len(standaloneTpls) == 0 {
			sub.Item(tr("暂无独立模板")).Disabled(true)
		}
		sub.Separator()
		sub.Item(tr("管理笔记模板…")).OnClick(func() {
			a.afterBuild(a.openNoteTemplates)
		})
	})
	m.Separator()
	m.Item(tr("管理笔记模板…")).OnClick(func() {
		a.afterBuild(a.openNoteTemplates)
	})
}

func (a *App) noteButton() {
	ui.ButtonBase().Key("new-note").
		Style(
			s.Height(28), s.Padding(0, spaceTight, 0, spaceGroup), s.Gap(0), s.Radius(6), s.Align(s.Center),
			s.TextColor(s.Palette.TextMuted),
			hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
		).
		Label(tr("新建笔记")).Tooltip(trf("新建笔记 (%s)", cmdShiftHint("O"))).
		PopoverMenuButton(a.noteMenu).
		Children(func() {
			ui.Icon(icons.Get("notebook-pen")).Style(s.FontSize(16))
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(11))
		})
}
