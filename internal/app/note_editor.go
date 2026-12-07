//go:build mygo_v0_pending

package app

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/icons"
	"gotero/internal/note"
	"gotero/internal/store"
	"gotero/model"
)

const noteSaveDelay = time.Second

const noteFontSize = 13.5

type noteEditor struct {
	id       int64
	parent   int64
	note     *note.Note
	doc      *richtext.Document
	saved    string
	seen     uint64
	dirty    bool
	due      time.Time
	focus    bool
	failed   string
	linkOpen bool
	linkURL  string
	typing   bool
	viewOnly bool
	rev      uint64
	dressed  uint64
	tried    map[*richtext.Attachment]bool

	lib          int
	fontSize     float32
	atomColor    ui.Color
	citeColor    ui.Color
	markColor    ui.Color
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
}

func noteStyleOptions() []string {
	return []string{tr("正文"), tr("标题 1"), tr("标题 2"), tr("标题 3")}
}

func (a *App) noteID() int64 {
	if k, ok := a.kid[a.focusKid]; ok && k.Note {
		return k.ID
	}
	if a.detail != nil && a.detail.Type == "note" && a.detail.ID == a.selID {
		return a.detail.ID
	}
	return 0
}

func (a *App) showNote(c *ui.Context) bool {
	id := a.noteID()
	if id == 0 {
		if a.ned != nil {
			a.flushNote()
			a.ned = nil
		}
		return false
	}
	if a.ned == nil || a.ned.id != id {
		a.openNote(id)
	}
	a.notePane(c)
	return true
}

func (a *App) openNote(id int64) {
	a.flushNote()
	e := loadNoteEditor(a.st, a.noteHub(), id)
	e.cites = a.noteCitationActions(e.lib)
	e.viewOnly = !a.canEdit()
	a.ned = e
}

func (a *App) flushNote() {
	if e := a.ned; e != nil && e.dirty {
		a.saveNote()
	}
}

func (a *App) saveNote() {
	if err := a.ned.save(a.st, a.noteHub()); err != nil {
		a.setStatus("笔记保存失败：" + err.Error())
		return
	}
	a.noteSaved(a.ned.id, a.ned.saved)
}

func (a *App) noteSaved(id int64, html string) {
	title := store.NoteTitle(html)
	if k, ok := a.kid[id]; ok {
		k.Title = title
		a.kid[id] = k
	}
	for _, rows := range [][]store.Row{a.all, a.items} {
		for i := range rows {
			if rows[i].ID == id {
				rows[i].Title = title
			}
		}
	}
	if d := a.detail; d != nil {
		if d.ID == id {
			d.Title = title
		}
		if a.bl.id == d.ID {
			a.bl.id = 0
			a.loadBacklinks(d.ID)
		}
		for i := range d.Notes {
			if d.Notes[i].ID == id {
				d.Notes[i].Title, d.Notes[i].Text = title, model.StripHTML(html)
			}
		}
	}
}

func (a *App) notePane(c *ui.Context) {
	t := a.styledTheme(c.Theme())
	c.SetTheme(t)
	e := a.ned
	e.fontSize = a.noteEditorFontSize()
	if e.parent != 0 && a.detail != nil && a.detail.ID == e.parent {
		if a.detail.Title != "" {
			e.parentTitle = a.detail.Title
		}
		e.parentAnnots = len(a.detail.Annotations)
		e.parentAtts = len(a.detail.Attachments)
	}
	e.tick(c, a.st, a.noteHub(), a.saveNote)
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.noteHeader(c, t)
		noteBody(c, t, e)
	})
}

func (e *noteEditor) textSize() float32 {
	if e.fontSize > 0 {
		return e.fontSize
	}
	return noteFontSize
}

func noteRichTextTheme(t *ui.Theme, m *marginTokens) *richtext.Theme {
	return &richtext.Theme{
		Text:             t.Text,
		Muted:            t.TextMuted,
		Link:             t.Accent,
		Caret:            t.Accent,
		Selection:        t.Selection,
		QuoteBar:         m.Mark.Alpha(0.75),
		QuoteText:        m.InkSecondary,
		QuoteBarWidth:    3,
		ParagraphSpacing: 0.55,
		Headings: [6]richtext.HeadingStyle{
			{Size: 1.48, Weight: 600, Color: t.Text, Top: 0.1, Bottom: 0.25, LineHeight: 1.3},
			{Size: 1.15, Weight: 600, Color: t.Text, Top: 0.65, Bottom: 0.25, LineHeight: 1.35},
			{Size: 1.05, Weight: 600, Color: t.Text, Top: 0.5, Bottom: 0.2, LineHeight: 1.35},
			{Size: 1.0, Weight: 600, Color: t.Text, Top: 0.4, Bottom: 0.15, LineHeight: 1.35},
			{Size: 0.95, Weight: 600, Color: t.Text, Top: 0.35, Bottom: 0.15, LineHeight: 1.35},
			{Size: 0.9, Weight: 600, Color: t.Text, Top: 0.3, Bottom: 0.15, LineHeight: 1.35},
		},
	}
}

func noteBody(c *ui.Context, t *ui.Theme, e *noteEditor) {
	m := margin(t)
	size := e.textSize()
	e.atomColor = m.InkSecondary
	e.citeColor = t.Accent
	e.markColor = m.Mark
	annotCards := noteAnnotCardParagraphs(e)
	metaText := noteMetaString(e)
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		if e.note.ReadOnly {
			msg := tr("此笔记含有 gotero 暂不能完全保留的排版样式（如合并单元格或自定义边框等），默认以只读方式显示，不会改动原文。")
			if e.note.Newer {
				msg = tr("此笔记是由更新版本的 gotero 编辑的。请更新 gotero 以进行修改。")
			}
			if e.failed != "" {
				msg = tr("无法打开笔记：") + e.failed
			}
			ui.Row(c).Shrink(0).Padding(8, 14).Gap(8).AlignItems(ui.Center).Background(m.Margin).
				BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
				ui.Icon(c, icons.Get("lock")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1)
				if !e.note.Newer && e.failed == "" && !e.viewOnly {
					unlock := ui.ButtonBase(c.Key(fmt.Sprint("note-unlock-", e.id))).Height(24).Padding(0, 10).Radius(5).
						AlignItems(ui.Center).Background(t.Surface).Border(1, m.Separator).Shrink(0).
						Label(tr("转为可编辑")).Tooltip(tr("解锁此笔记以进行编辑（保留文本、标题、表格、颜色、列表与批注，仅简化不支持的样式）"))
					hovered := unlock.Hovered()
					if hovered {
						unlock.Background(m.Fill)
					}
					hoverFade(unlock, hovered)
					unlock.Children(func() {
						ui.Text(c, tr("转为可编辑")).FontSize(11.5).FontWeight(500).TextColor(t.Text).SingleLine()
					})
					if unlock.Clicked() {
						e.note.ReadOnly = false
						e.focus = true
					}
				}
			})
		} else if !e.viewOnly {
			noteToolbar(c, t, e)
		}
		boxes := e.doc.VisibleParagraphs()
		ui.Column(c).Grow(1).MinWidth(0).Padding(14, 20, 14, 20).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				svc := c.Services()
				cardsLayer := ui.Box(c).Absolute().Fill().IgnoreInput(true)
				cardsLayer.Draw(func(p *ui.Painter, r ui.Rect) {
					if r.W > 40 && math.Abs(float64(r.W-e.editorW)) > 1.5 {
						e.editorW = r.W
						e.syncAnnotAtomWidths()
						e.spansVer++
						svc.Invalidate()
					}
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
						p.Fill(card, m.Fill, 8)
					}
				})
				if metaText != "" && !(e.failed != "" && e.note.ReadOnly) {
					metaY := float32(-1)
					for _, bx := range boxes {
						if bx.Index == 0 {
							metaY = bx.Top + bx.Height + 4
							break
						}
					}
					if len(boxes) == 0 {
						metaY = size*1.48*1.3 + 4
					}
					if metaY >= 0 {
						ui.Row(c).Absolute().Top(metaY).Left(0).Right(0).IgnoreInput(true).Children(func() {
							ui.Text(c, metaText).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
						})
					}
				}
				ed := richtext.EditorBase(c.Key(fmt.Sprint("note-editor-", e.id)), e.doc, richtext.EditorOptions{
					Label:         tr("笔记"),
					Font:          ui.Font{Size: size},
					ReadOnly:      e.note.ReadOnly || e.viewOnly,
					OnLinkCommand: e.openLink,
					TagStyle:      func(tag string, s *ui.Span) { noteTagStyle(tag, s, size, t) },
					Spans: func(p int, style richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
						return noteEditorSpans(e, m, size, p, style, spans)
					},
					SpansVersion: e.spansVer,
					Space:        func(p int) float32 { return noteEditorSpace(metaText != "", annotCards, p) },
					Theme:        noteRichTextTheme(t, m),
				}).Grow(1)
				e.typing = !e.note.ReadOnly && !e.viewOnly && ed.Focused()
				if !e.note.ReadOnly && !e.viewOnly {
					ed.OnShortcut(ui.Cmd, ui.KeyK, e.openLink)
				}
				e.citationMenu(c, ed)
				if e.focus {
					e.focus = false
					ed.Focus()
				}
			})
		})
		noteStatusBar(c, t, m, e)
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
	for _, para := range e.doc.Text().Paragraphs() {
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

func noteEditorSpace(hasMeta bool, annotCards []bool, p int) float32 {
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
	return extra
}

func noteStatusBar(c *ui.Context, t *ui.Theme, m *marginTokens, e *noteEditor) {
	annots, atts, words := noteEditorCounts(e)
	ui.Row(c).Shrink(0).Padding(7, 14).Gap(6).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
		ui.Icon(c, icons.Get("highlighter")).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, trf("%d 条批注", annots)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		ui.Text(c, "·").FontSize(11.5).TextColor(t.TextMuted)
		ui.Icon(c, icons.Get("paperclip")).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, trf("%d 个附件", atts)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		ui.Spacer(c)
		ui.Text(c, trf("%d 字", words)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
	})
}

func noteEditorCounts(e *noteEditor) (annots, atts, words int) {
	if e == nil || e.doc == nil {
		return 0, 0, 0
	}
	txt := e.doc.Text()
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

func noteEditorSpans(e *noteEditor, m *marginTokens, base float32, p int, style richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
	isTitle := (p == 0 && style.Row == richtext.NoRow && !style.CodeBlock && !style.Quote && style.List == richtext.NoList) || style.Heading > 0
	annotCommentAt := noteAnnotCommentRuneOffset(e, p)
	runeOff := 0
	firstComment := true
	for i := range spans {
		nRunes := utf8.RuneCountInString(spans[i].Text)
		if isTitle {
			spans[i].Font = settingsTitleFont
			if p == 0 && style.Heading == 0 {
				if spans[i].Weight == 0 {
					spans[i].Weight = 600
				}
				if spans[i].Size == 0 {
					spans[i].Size = base * 1.48
				}
			}
		}
		if annotCommentAt >= 0 && runeOff >= annotCommentAt && strings.TrimSpace(spans[i].Text) != "" {
			if spans[i].Color.A == 0 {
				spans[i].Color = m.Mark
			}
			if firstComment {
				spans[i].PaddingStart = 18
				firstComment = false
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
	for _, para := range e.doc.Text().Paragraphs() {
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

func noteHighlightColor(hex string, t *ui.Theme) ui.Color {
	col := ui.Hex("#ffd400")
	if strings.HasPrefix(hex, "#") && len(hex) == 7 {
		col = ui.Hex(hex)
	}
	if t != nil && t.Dark {
		return col.Alpha(0.26)
	}
	return col.Alpha(0.32)
}

func noteTagStyle(tag string, s *ui.Span, base float32, t *ui.Theme) {
	size := s.Size
	if size == 0 {
		size = base
	}
	switch tag {
	case note.TagSup:
		s.Size, s.BaselineShift = size*0.75, size*0.35
		return
	case note.TagSub:
		s.Size, s.BaselineShift = size*0.75, -size*0.2
		return
	}
	if class, data, ok := note.ParseAnnotationTag(tag); ok {
		switch class {
		case "highlight":
			s.Background = noteHighlightColor(noteAnnotationColor(data), t)
			s.Radius = 2
		case "underline":
			s.Underline = true
		}
	}
}

func (a *App) noteHeader(c *ui.Context, t *ui.Theme) {
	m := margin(t)
	e := a.ned
	ui.Row(c).Shrink(0).Padding(8, 14).Gap(8).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
		if e.parent != 0 {
			label := e.parentTitle
			if label == "" && a.detail != nil && a.detail.ID == e.parent {
				label = a.detail.Title
			}
			if strings.TrimSpace(label) == "" {
				label = tr("上级条目")
			}
			b := ui.ButtonBase(c.Key("note-parent")).Padding(2, 6).Radius(4).Gap(4).AlignItems(ui.Center).
				Label(tr("上级条目")).Tooltip(tr("返回上级条目")).Shrink(1).MinWidth(0)
			txtCol := m.InkSecondary
			hovered := b.Hovered()
			if hovered {
				b.Background(m.Fill)
				txtCol = t.Text
			}
			hoverFade(b, hovered)
			b.Children(func() {
				ui.Icon(c, icons.Get("chevron-left")).FontSize(13).TextColor(m.InkTertiary).Shrink(0)
				ui.Text(c, label).FontSize(12).TextColor(txtCol).SingleLine().Shrink(1)
			})
			if b.Clicked() {
				a.choose(e.parent)
				a.selDirty = true
			}
		} else {
			ui.Icon(c, icons.Get("notebook-pen")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, tr("独立笔记")).FontSize(12).TextColor(m.InkSecondary).SingleLine().Shrink(1)
		}
		ui.Spacer(c)
		status := tr("已保存")
		dot := m.OK
		switch {
		case e.note.ReadOnly, e.viewOnly:
			status, dot = tr("只读"), m.Idle
		case e.failed != "":
			status, dot = tr("保存失败"), m.Mark
		case e.dirty:
			status, dot = tr("正在编辑"), m.Warn
		}
		ui.Row(c).Gap(5).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Box(c).Size(6, 6).Radius(999).Background(dot)
			ui.Text(c, status).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
		more := ui.ButtonBase(c.Key("note-more")).Size(22, 22).Radius(4).Justify(ui.Center).AlignItems(ui.Center).
			Label(tr("更多操作")).Tooltip(tr("更多操作"))
		hovered := more.Hovered()
		if hovered {
			more.Background(m.Fill)
		}
		hoverFade(more, hovered)
		more.Children(func() {
			ui.Icon(c, icons.Get("ellipsis")).FontSize(13).TextColor(t.TextMuted)
		})
		more.PopoverMenuButton(func(menu *ui.Menu) {
			if menu.Item(tr("复制文本")).Chosen() {
				if e.doc != nil {
					mygo.Clipboard.WriteText(e.doc.Text().String())
					a.setStatus(tr("已复制笔记内容"))
				}
			}
			if menu.Item(tr("笔记与批注")).Chosen() {
				a.openNotesHub()
			}
			if menu.Item(tr("管理笔记模板…")).Chosen() {
				a.openNoteTemplates()
			}
		})
	})
}

func noteToolbar(c *ui.Context, t *ui.Theme, e *noteEditor) {
	m := margin(t)
	doc := e.doc
	f := doc.Formatting()
	styles := noteStyleOptions()
	sep := func() {
		ui.Box(c).Width(1).Height(14).Margin(0, 2).Background(m.Separator).Shrink(0)
	}
	toggle := func(key, tip, icon string, on bool, run func()) ui.Element {
		v := on
		tg := ui.Toggle(c.Key("note-"+key), &v, "").KeepFocus().Size(22, 22).Padding(0).Radius(5).
			Label(tip).Tooltip(tip)
		iconCol := t.TextMuted
		if on {
			tg.Background(m.AccentSoft)
			iconCol = t.Accent
		} else if tg.Hovered() {
			tg.Background(m.Fill)
			iconCol = t.Text
		}
		tg.Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(iconCol)
		})
		if tg.Changed() {
			run()
		}
		return tg
	}
	tag := func(name string) {
		on := f.Attributes.Tag == name
		doc.Format(func(at *richtext.Attributes) {
			if on {
				at.Tag = ""
			} else {
				at.Tag = name
			}
		})
	}
	ui.Toolbar(c, func() {
		style := styles[0]
		if h := f.Paragraph.Heading; h >= 1 && h <= 3 {
			style = styles[h]
		} else if h > 3 {
			style = ""
		}
		if f.ParagraphsMixed {
			style = ""
		}
		if marginToolbarSelect(c.Key("note-style"), &style, styles).KeepFocus().Width(66).Label(tr("格式化文本")).Changed() {
			for i, s := range styles {
				if s == style {
					doc.SetHeading(i)
				}
			}
		}
		sep()
		toggle("bold", tr("加粗"), "bold", f.Bold == richtext.FormatOn, doc.ToggleBold)
		toggle("italic", tr("斜体"), "italic", f.Italic == richtext.FormatOn, doc.ToggleItalic)
		toggle("underline", tr("下划线"), "underline", f.Underline == richtext.FormatOn, doc.ToggleUnderline)
		sep()
		toggle("ul", tr("无序列表"), "list", f.Paragraph.List == richtext.Bullets || f.Paragraph.List == richtext.Tasks, func() { doc.ToggleList(richtext.Bullets) })
		toggle("ol", tr("有序列表"), "list-ordered", f.Paragraph.List == richtext.Numbers, func() { doc.ToggleList(richtext.Numbers) })
		sep()
		toggle("quote", tr("引用"), "quote", f.Paragraph.Quote, doc.ToggleQuote)
		link := toggle("link", tr("添加链接"), "link", f.Link != "", e.openLink)
		marginPopover(c, link, &e.linkOpen, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				input := ui.TextInput(c.Key("note-link-url"), &e.linkURL).Placeholder(tr("输入链接")).Width(240).AutoFocus().Label(tr("输入链接"))
				if input.Submitted() || ui.PrimaryButton(c.Key("note-link-ok"), tr("确定")).Clicked() {
					doc.SetLink(strings.TrimSpace(e.linkURL))
					e.linkOpen = false
				}
				if f.Link != "" && ui.Button(c.Key("note-link-unlink"), tr("断开链接")).Clicked() {
					doc.SetLink("")
					e.linkOpen = false
				}
			})
		})
		toggle("strike", tr("删除线"), "strikethrough", f.Strikethrough == richtext.FormatOn, doc.ToggleStrikethrough)
		toggle("sup", tr("上标"), "superscript", f.Attributes.Tag == note.TagSup, func() { tag(note.TagSup) })
		toggle("sub", tr("下标"), "subscript", f.Attributes.Tag == note.TagSub, func() { tag(note.TagSub) })
		clr := ui.Button(c.Key("note-clear"), "").KeepFocus().Size(22, 22).Padding(0).Radius(5).
			Label(tr("清除格式")).Tooltip(tr("清除格式"))
		clrCol := t.TextMuted
		hovered := clr.Hovered()
		if hovered {
			clr.Background(m.Fill)
			clrCol = t.Text
		}
		hoverFade(clr, hovered)
		clr.Children(func() {
			ui.Icon(c, icons.Get("remove-formatting")).FontSize(13).TextColor(clrCol)
		})
		if clr.Clicked() {
			clearNoteFormatting(doc)
		}
	}).Label(tr("格式")).Shrink(0).Padding(3, 8).Gap(1).BorderWidth(0, 0, 1, 0).BorderColor(m.Separator)
}

func clearNoteFormatting(doc *richtext.Document) {
	doc.Format(func(at *richtext.Attributes) {
		*at = richtext.Attributes{Link: at.Link, Attachment: at.Attachment, Tag: annotationTagOnly(at.Tag)}
	})
	doc.FormatParagraphs(func(p *richtext.ParagraphStyle) {
		p.Heading, p.CodeBlock, p.Align = 0, false, ui.Start
	})
}

func (a *App) noteLinkKey() bool {
	e := a.ned
	if r := a.activeReader(); r != nil && r.ned != nil {
		e = r.ned
	}
	if e != nil && e.typing {
		e.openLink()
		return true
	}
	return false
}

func (e *noteEditor) openLink() {
	e.linkURL = e.doc.Formatting().Link
	e.linkOpen = true
}

func (a *App) noteTarget() int64 {
	if k, ok := a.kid[a.selID]; ok {
		return k.Parent
	}
	if d := a.detail; d != nil && d.ID == a.selID {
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
	if child {
		if parent = a.noteTarget(); parent == 0 {
			a.setStatus(tr("先选择一个条目再添加条目笔记"))
			return
		}
	} else if a.cur.kind == "coll" {
		coll = a.cur.id
	}
	id, err := a.st.NewNoteWithHTML(parent, coll, html)
	if err != nil {
		a.setStatus(tr("无法新建笔记：") + err.Error())
		return
	}
	a.stats = ""
	if child {
		a.loadChildren()
		a.detail = nil
		a.rows.Open.Add(parent)
		a.choose(id)
		if a.detail == nil {
			a.detail, _ = a.st.Detail(parent)
		}
	} else {
		a.reload()
		if i, ok := a.index[id]; ok {
			a.selectItem(i)
		} else if d, err := a.st.Detail(id); err == nil {
			a.selID, a.detail = id, d
		}
	}
	a.selDirty = true
	a.openNote(id)
	a.ned.focus = true
}

func (a *App) openChildNote(id int64) {
	a.flushNote()
	if k, ok := a.kid[id]; ok {
		a.rows.Open.Add(k.Parent)
	}
	a.choose(id)
	a.selDirty = true
}

func (a *App) noteMenu(m *ui.Menu) {
	if m.Item(tr("新建独立笔记")).Chosen() {
		a.addNote(false)
	}
	if m.Item(tr("添加条目笔记")).Disabled(a.noteTarget() == 0).Chosen() {
		a.addNote(true)
	}
	m.Separator()
	if m.Item(tr("从 Markdown 文件导入…")).Chosen() {
		a.afterBuild(func() { a.importMarkdownNote(false) })
	}
	itemTpls := a.noteTemplatesFor(true)
	m.Submenu(tr("从模板新建条目笔记"), func(sub *ui.Menu) {
		for _, tpl := range itemTpls {
			tpl := tpl
			if sub.Item(tpl.Name).Chosen() {
				a.afterBuild(func() { a.addNoteFromTemplate(true, tpl) })
			}
		}
		if len(itemTpls) == 0 {
			sub.Item(tr("暂无条目模板")).Disabled(true)
		}
		sub.Separator()
		if sub.Item(tr("管理笔记模板…")).Chosen() {
			a.afterBuild(a.openNoteTemplates)
		}
	}).Disabled(a.noteTarget() == 0)
	standaloneTpls := a.noteTemplatesFor(false)
	m.Submenu(tr("从模板新建独立笔记"), func(sub *ui.Menu) {
		for _, tpl := range standaloneTpls {
			tpl := tpl
			if sub.Item(tpl.Name).Chosen() {
				a.afterBuild(func() { a.addNoteFromTemplate(false, tpl) })
			}
		}
		if len(standaloneTpls) == 0 {
			sub.Item(tr("暂无独立模板")).Disabled(true)
		}
		sub.Separator()
		if sub.Item(tr("管理笔记模板…")).Chosen() {
			a.afterBuild(a.openNoteTemplates)
		}
	})
	m.Separator()
	if m.Item(tr("管理笔记模板…")).Chosen() {
		a.afterBuild(a.openNoteTemplates)
	}
}

func (a *App) noteButton(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	b := ui.ButtonBase(c.Key("new-note")).Height(28).Padding(0, 4, 0, 7).Gap(1).Radius(6).AlignItems(ui.Center).
		Label(tr("新建笔记")).Tooltip(trf("新建笔记 (%s)", cmdShiftHint("O")))
	iconColor := t.TextMuted
	hovered := b.Hovered()
	if hovered {
		b.Background(m.Fill)
		iconColor = t.Text
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get("notebook-pen")).FontSize(16).TextColor(iconColor)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(iconColor)
	})
	b.PopoverMenuButton(a.noteMenu)
}
