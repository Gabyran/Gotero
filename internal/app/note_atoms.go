package app

import (
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/note"
	"gotero/internal/platform"
	"gotero/internal/store"
)

const (
	noteImageWidth  = 160
	noteImageHeight = 120
)

type noteCitationActions struct {
	Show   func(key string)
	Page   func(key, label string)
	HasPDF func(key string) bool
}

func formatNoteCitationLabel(label string) string {
	str := strings.TrimSpace(label)
	if strings.HasPrefix(str, "(") && strings.HasSuffix(str, ")") && len(str) >= 2 {
		str = strings.TrimSpace(str[1 : len(str)-1])
	}
	if i18n.Current() != i18n.EnUS {
		for _, sep := range []string{", pp. ", ", p. "} {
			if i := strings.LastIndex(str, sep); i >= 0 {
				page := strings.TrimSpace(str[i+len(sep):])
				if page != "" {
					str = str[:i] + "，" + trf("第 %s 页", page)
				}
				break
			}
		}
		str = strings.ReplaceAll(str, ", ", "，")
	}
	return str
}

func (e *noteEditor) cardCitationWidth() float32 {
	if e.editorW > 40 {
		return e.editorW - 2
	}
	return 376
}

func (e *noteEditor) atomHasComment(target *note.Atom) bool {
	if e == nil || e.doc == nil || target == nil {
		return false
	}
	for _, p := range ui.Untrack(e.doc.Text).Paragraphs() {
		found := false
		for _, r := range p.Runs {
			if a, ok := note.AtomOf(r.Attributes.Attachment); ok && a == target {
				found = true
				continue
			}
			if found && strings.TrimSpace(r.Text) != "" {
				return true
			}
		}
		if found {
			return false
		}
	}
	return false
}

func (e *noteEditor) syncAnnotAtomWidths() {
	if e == nil || e.doc == nil {
		return
	}
	w := e.cardCitationWidth()
	for _, p := range ui.Untrack(e.doc.Text).Paragraphs() {
		hasAnnot := false
		for _, r := range p.Runs {
			if _, _, ok := note.ParseAnnotationTag(r.Attributes.Tag); ok {
				hasAnnot = true
				break
			}
		}
		for _, r := range p.Runs {
			at := r.Attributes.Attachment
			a, ok := note.AtomOf(at)
			if !ok {
				continue
			}
			if a.Kind == note.AtomHR || (hasAnnot && a.Kind == note.AtomCitation) || (a.Kind == note.AtomMath && a.Block) {
				at.Width = w
			}
		}
	}
}

func (e *noteEditor) dressNoteAtoms(st *store.Store) {
	if e.note == nil {
		return
	}
	size := float32(note.CitationFontSize)
	for _, p := range e.note.Text.Paragraphs() {
		hasAnnot := false
		for _, r := range p.Runs {
			if _, _, ok := note.ParseAnnotationTag(r.Attributes.Tag); ok {
				hasAnnot = true
				break
			}
		}
		for _, r := range p.Runs {
			at := r.Attributes.Attachment
			a, ok := note.AtomOf(at)
			if !ok {
				continue
			}
			switch a.Kind {
			case note.AtomHR:
				at.Width = e.cardCitationWidth()
				at.Height = 14
				at.Draw = func(p *ui.Painter, r ui.Rect) {
					col := e.atomColor
					if !col.IsSet() {
						col = s.Hex("#999999")
					}
					p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: 1}, col.Alpha(0.28), 0)
				}
			case note.AtomCitation:
				label := a.Label
				at.Name = label
				display := formatNoteCitationLabel(label)
				citeSize := float32(11.5)
				if size > 0 && size*0.85 < citeSize {
					citeSize = size * 0.85
				}
				layout := ui.ShapeText(display, s.FontSize(citeSize), 0)
				tw, th := layout.Width, layout.Height
				const iconS float32 = 12
				if hasAnnot {
					at.Width = e.cardCitationWidth()
					at.Height = max(th+8, iconS+10)
					atomRef := a
					citeColor := &e.citeColor
					markColor := &e.markColor
					at.Draw = func(p *ui.Painter, r ui.Rect) {
						col := *citeColor
						if !col.IsSet() {
							col = e.atomColor
						}
						if bk := icons.Get("book-open"); bk != nil {
							p.Icon(bk, ui.Rect{X: r.X, Y: r.Y + (r.H-iconS)/2, W: iconS, H: iconS}, col)
						}
						l := p.ShapeText(display, s.FontSize(citeSize), max(r.W-iconS-5, 1))
						p.Text(l, r.X+iconS+5, r.Y+(r.H-l.Height)/2, col)

						if e.atomHasComment(atomRef) {
							mc := *markColor
							if !mc.IsSet() {
								mc = s.Hex("#c43c2b")
							}
							const badgeS float32 = 16
							badge := ui.Rect{X: r.X, Y: r.Y + r.H + 2, W: badgeS, H: badgeS}
							p.Border(badge, mc.Alpha(0.72), 1, 3)
							bl := p.ShapeText("批", s.Of(s.FontSize(10.5), s.FontWeight(600)), 0)
							p.Text(bl, badge.X+(badge.W-bl.Width)/2, badge.Y+(badge.H-bl.Height)/2-0.5, mc)
						}
					}
				} else {
					at.Width = iconS + 5 + tw + 4
					at.Height = max(th+2, iconS+2)
					color := &e.atomColor
					at.Draw = func(p *ui.Painter, r ui.Rect) {
						if bk := icons.Get("book-open"); bk != nil {
							p.Icon(bk, ui.Rect{X: r.X + 1, Y: r.Y + (r.H-iconS)/2, W: iconS, H: iconS}, *color)
						}
						l := p.ShapeText(display, s.FontSize(citeSize), max(r.W-iconS-6, 1))
						p.Text(l, r.X+iconS+5, r.Y+(r.H-l.Height)/2, *color)
					}
				}
			case note.AtomMath:
				display := note.RenderMathUnicode(a.Latex)
				if strings.TrimSpace(display) == "" {
					display = a.Latex
				}
				at.Name = display
				mono := platform.FontStack(runtime.GOOS, platform.FontMono)
				atomCol := &e.atomColor
				citeCol := &e.citeColor
				if a.Block {
					mathSize := float32(13.5)
					at.Width = e.cardCitationWidth()
					layout := ui.ShapeText(display, s.Of(s.FontSize(mathSize), s.Font(mono)), max(at.Width-24, 1))
					at.Height = max(layout.Height+16, 32)
					at.Draw = func(p *ui.Painter, r ui.Rect) {
						bg := *atomCol
						if !bg.IsSet() {
							bg = s.Hex("#4b5563")
						}
						fg := *citeCol
						if !fg.IsSet() {
							fg = bg
						}
						p.Fill(r, bg.Alpha(0.07), 6)
						p.Border(r, bg.Alpha(0.22), 1, 6)
						l := p.ShapeText(display, s.Of(s.FontSize(mathSize), s.Font(mono)), max(r.W-24, 1))
						p.Text(l, r.X+(r.W-l.Width)/2, r.Y+(r.H-l.Height)/2, fg)
					}
				} else {
					mathSize := float32(13)
					layout := ui.ShapeText(display, s.Of(s.FontSize(mathSize), s.Font(mono)), 0)
					at.Width = max(layout.Width+12, 20)
					at.Height = max(layout.Height+4, 18)
					at.Draw = func(p *ui.Painter, r ui.Rect) {
						bg := *atomCol
						if !bg.IsSet() {
							bg = s.Hex("#4b5563")
						}
						fg := *citeCol
						if !fg.IsSet() {
							fg = bg
						}
						p.Fill(r, bg.Alpha(0.09), 4)
						p.Border(r, bg.Alpha(0.22), 1, 4)
						l := p.ShapeText(display, s.Of(s.FontSize(mathSize), s.Font(mono)), max(r.W-10, 1))
						p.Text(l, r.X+(r.W-l.Width)/2, r.Y+(r.H-l.Height)/2, fg)
					}
				}
			case note.AtomImage:
				if at.Image == nil && st != nil && a.Key != "" {
					if id, err := st.ItemIDByKey(e.lib, a.Key); err == nil && id != 0 {
						if path, err := st.AttachmentStoragePath(id); err == nil {
							if data, err := os.ReadFile(path); err == nil {
								if bmp, err := ui.DecodeBitmap(data); err == nil {
									at.Image = bmp
								}
							}
						}
					}
				}
				if at.Width <= 0 || at.Height <= 0 {
					at.Width, at.Height = noteImageWidth, noteImageHeight
				}
				if at.Name == "" {
					at.Name = "图片"
				}
			}
		}
	}
}

func (e *noteEditor) citationNearCaret() (*note.Atom, bool) {
	if e.doc == nil {
		return nil, false
	}
	a, z := e.doc.Selection()
	if a != z {
		return nil, false
	}
	text := e.doc.Text()
	runes := []rune(text.String())
	for _, i := range []int{a, a - 1} {
		if i < 0 || i >= len(runes) || runes[i] != richtext.ObjectReplacement {
			continue
		}
		if at, ok := note.AtomOf(text.AttributesAt(i).Attachment); ok && at.Kind == note.AtomCitation {
			return at, true
		}
	}
	return nil, false
}

func citationTarget(at *note.Atom) (key, label string) {
	if at == nil {
		return "", ""
	}
	i := strings.Index(at.HTML, `data-citation="`)
	if i < 0 {
		return "", ""
	}
	rest := at.HTML[i+len(`data-citation="`):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return "", ""
	}
	raw, ok := uriDecode(rest[:j])
	if !ok {
		return "", ""
	}
	var data struct {
		CitationItems []struct {
			URIs    []string `json:"uris"`
			Locator string   `json:"locator"`
		} `json:"citationItems"`
	}
	if json.Unmarshal([]byte(raw), &data) != nil || len(data.CitationItems) == 0 {
		return "", ""
	}
	item := data.CitationItems[0]
	if len(item.URIs) > 0 {
		uri := strings.TrimSuffix(item.URIs[0], "/")
		if k := uri[strings.LastIndexByte(uri, '/')+1:]; k != "" {
			key = k
		}
	}
	return key, strings.TrimSpace(item.Locator)
}

func (e *noteEditor) citationMenu(ed ui.Element) {
	if e.cites == nil {
		return
	}
	es := e.sig()
	ed.OnClick(func() {
		if !es.citeOpen.Peek() {
			if at, ok := e.citationNearCaret(); ok {
				e.citeAtom = at
				e.citeOpen = true
				es.citeOpen.Set(true)
			}
		}
	})
	marginPopover(ed, es.citeOpen, func() {
		key, label := citationTarget(e.citeAtom)
		ui.Column().Style(s.Padding(6, 8), s.Gap(2)).Children(func() {
			if key != "" {
				ui.Button("显示条目").OnClick(func() {
					e.cites.Show(key)
					e.citeOpen = false
					es.citeOpen.Set(false)
				})
			}
			if key != "" && label != "" && e.cites.HasPDF != nil && e.cites.HasPDF(key) {
				ui.Button("打开 PDF 第 " + label + " 页").OnClick(func() {
					e.cites.Page(key, label)
					e.citeOpen = false
					es.citeOpen.Set(false)
				})
			}
		})
	})
}

func (a *App) noteCitationActions(lib int) *noteCitationActions {
	find := func(key string) int64 {
		id, err := a.st.ItemIDByKey(lib, key)
		if err != nil {
			return 0
		}
		return id
	}
	pdf := func(key string) (int64, bool) {
		id := find(key)
		if id == 0 {
			return 0, false
		}
		att, err := a.st.FirstAttachment(id)
		if err != nil || att == 0 {
			return 0, false
		}
		path, _, err := a.st.AttachmentPath(att)
		if err != nil {
			return 0, false
		}
		if !strings.HasSuffix(strings.ToLower(path), ".pdf") {
			return 0, false
		}
		return att, true
	}
	return &noteCitationActions{
		Show: func(key string) {
			if id := find(key); id != 0 {
				a.showItemInLibrary(id)
			}
		},
		Page: func(key, label string) {
			att, ok := pdf(key)
			if !ok {
				return
			}
			a.openTab(att)
			if r := a.activeReader(); r != nil {
				if p := r.pageOfLabel(label); p >= 0 {
					r.jumpToRecorded(p)
				}
			}
		},
		HasPDF: func(key string) bool {
			_, ok := pdf(key)
			return ok
		},
	}
}

func (r *nativeReader) noteCitationActions() *noteCitationActions {
	find := func(key string) int64 {
		if r.opts.NoteDB == nil {
			return 0
		}
		id, err := r.opts.NoteDB.ItemIDByKey(r.opts.LibraryID, key)
		if err != nil {
			return 0
		}
		return id
	}
	return &noteCitationActions{
		Show: func(key string) {
			if id := find(key); id != 0 && r.opts.OnShowItem != nil {
				r.opts.OnShowItem(id)
			}
		},
		Page: func(key, label string) {
			parent := ""
			if pf, ok := readerNotesField(r, "parent"); ok {
				parent = pf.String()
			}
			if key != parent {
				return
			}
			if p := r.pageOfLabel(label); p >= 0 {
				r.jumpToRecorded(p)
			}
		},
		HasPDF: func(key string) bool {
			parent := ""
			if pf, ok := readerNotesField(r, "parent"); ok {
				parent = pf.String()
			}
			return key != "" && key == parent
		},
	}
}

func (r *nativeReader) pageOfLabel(label string) int {
	label = strings.TrimSpace(label)
	if label == "" {
		return -1
	}
	for i, l := range r.labels {
		if l == label {
			return i
		}
	}
	if n, err := strconv.Atoi(label); err == nil && n >= 1 && n <= r.pages {
		return n - 1
	}
	return -1
}
