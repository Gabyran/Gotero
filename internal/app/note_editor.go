package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/icons"
	"gotero/internal/note"
	"gotero/internal/store"
	"gotero/model"
)

const noteSaveDelay = time.Second

const noteFontSize = 13.5

var noteStyles = []string{"段落", "标题1", "标题2", "标题3"}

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

	lib       int
	fontSize  float32
	atomColor ui.Color
	cites     *noteCitationActions
	citeAtom  *note.Atom
	citeOpen  bool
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
	t := c.Theme()
	e := a.ned
	e.fontSize = a.noteEditorFontSize()
	e.tick(c, a.st, a.noteHub(), a.saveNote)
	ui.Column(c).Fill().Children(func() {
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

func noteBody(c *ui.Context, t *ui.Theme, e *noteEditor) {
	size := e.textSize()
	ui.Column(c).Grow(1).Children(func() {
		if e.note.ReadOnly {
			msg := "此笔记含有 gotero 暂不能编辑的内容（引注、批注、表格、图片或文字颜色等），以只读方式显示，不会改动原文。"
			if e.note.Newer {
				msg = "此笔记是由更新版本的 gotero 编辑的。请更新 gotero 以进行修改。"
			}
			if e.failed != "" {
				msg = "无法打开笔记：" + e.failed
			}
			ui.Row(c).Shrink(0).Padding(8, 14).Gap(8).AlignItems(ui.Start).Background(t.Surface).
				BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				ui.Icon(c, icons.Get("lock")).FontSize(13).TextColor(t.TextMuted).Margin(1, 0, 0, 0)
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1)
			})
		} else if !e.viewOnly {
			noteToolbar(c, t, e)
		}
		ui.Column(c).Grow(1).Padding(14, 8, 14, 18).Children(func() {
			ed := richtext.EditorBase(c.Key(fmt.Sprint("note-editor-", e.id)), e.doc, richtext.EditorOptions{
				Label:         "笔记",
				Font:          ui.Font{Size: size},
				ReadOnly:      e.note.ReadOnly || e.viewOnly,
				OnLinkCommand: e.openLink,
				TagStyle:      func(tag string, s *ui.Span) { noteTagStyle(tag, s, size) },
				Theme:         &richtext.Theme{ParagraphSpacing: 0.5},
			}).Grow(1)
			e.typing = !e.note.ReadOnly && !e.viewOnly && ed.Focused()
			if !e.note.ReadOnly && !e.viewOnly {
				ed.OnShortcut(ui.Cmd, ui.KeyK, e.openLink)
			}
			e.atomColor = t.TextMuted
			e.citationMenu(c, ed)
			if e.focus {
				e.focus = false
				ed.Focus()
			}
		})
	})
}

func noteTagStyle(tag string, s *ui.Span, base float32) {
	size := s.Size
	if size == 0 {
		size = base
	}
	switch tag {
	case note.TagSup:
		s.Size, s.BaselineShift = size*0.75, size*0.35
	case note.TagSub:
		s.Size, s.BaselineShift = size*0.75, -size*0.2
	}
}

func (a *App) noteHeader(c *ui.Context, t *ui.Theme) {
	e := a.ned
	ui.Row(c).Shrink(0).Padding(9, 14).Gap(7).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Icon(c, icons.Get("notebook-pen")).FontSize(14).TextColor(t.TextMuted)
		label := "独立笔记"
		if e.parent != 0 {
			label = "笔记"
			if a.detail != nil && a.detail.ID == e.parent && a.detail.Title != "" {
				label = a.detail.Title
			}
		}
		if e.parent != 0 {
			b := ui.ButtonBase(c.Key("note-parent")).Padding(1, 4).Radius(4).Label("返回上级条目").Tooltip("返回上级条目")
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			b.Shrink(1).Children(func() {
				ui.Text(c, label).FontSize(12.5).Bold().SingleLine()
			})
			if b.Clicked() {
				a.choose(e.parent)
				a.selDirty = true
			}
		} else {
			ui.Text(c, label).FontSize(12.5).Bold().SingleLine().Shrink(1)
		}
		ui.Spacer(c)
		status := "已保存"
		switch {
		case e.note.ReadOnly, e.viewOnly:
			status = "只读"
		case e.failed != "":
			status = "保存失败"
		case e.dirty:
			status = "正在编辑"
		}
		ui.Text(c, status).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func noteToolbar(c *ui.Context, t *ui.Theme, e *noteEditor) {
	doc := e.doc
	f := doc.Formatting()
	toggle := func(key, tip, icon string, on bool, run func()) ui.Element {
		v := on
		tg := ui.Toggle(c.Key("note-"+key), &v, "").KeepFocus().Label(tip).Tooltip(tip).Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(14)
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
		style := noteStyles[0]
		if h := f.Paragraph.Heading; h >= 1 && h <= 3 {
			style = noteStyles[h]
		} else if h > 3 {
			style = ""
		}
		if f.ParagraphsMixed {
			style = ""
		}
		if ui.Select(c.Key("note-style"), &style, noteStyles).KeepFocus().Width(86).Label("格式化文本").Changed() {
			for i, s := range noteStyles {
				if s == style {
					doc.SetHeading(i)
				}
			}
		}
		toggle("bold", "加粗", "bold", f.Bold == richtext.FormatOn, doc.ToggleBold)
		toggle("italic", "斜体", "italic", f.Italic == richtext.FormatOn, doc.ToggleItalic)
		toggle("underline", "下划线", "underline", f.Underline == richtext.FormatOn, doc.ToggleUnderline)
		toggle("ul", "无序列表", "list", f.Paragraph.List == richtext.Bullets || f.Paragraph.List == richtext.Tasks, func() { doc.ToggleList(richtext.Bullets) })
		toggle("ol", "有序列表", "list-ordered", f.Paragraph.List == richtext.Numbers, func() { doc.ToggleList(richtext.Numbers) })
		toggle("quote", "引用", "quote", f.Paragraph.Quote, doc.ToggleQuote)
		link := toggle("link", "添加链接", "link", f.Link != "", e.openLink)
		ui.Popover(c, link, &e.linkOpen, func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				input := ui.TextInput(c, &e.linkURL).Placeholder("输入链接").Width(240).AutoFocus().Label("输入链接")
				if input.Submitted() || ui.PrimaryButton(c, "确定").Clicked() {
					doc.SetLink(strings.TrimSpace(e.linkURL))
					e.linkOpen = false
				}
				if f.Link != "" && ui.Button(c, "断开链接").Clicked() {
					doc.SetLink("")
					e.linkOpen = false
				}
			})
		})
		toggle("strike", "删除线", "strikethrough", f.Strikethrough == richtext.FormatOn, doc.ToggleStrikethrough)
		toggle("sup", "上标", "superscript", f.Attributes.Tag == note.TagSup, func() { tag(note.TagSup) })
		toggle("sub", "下标", "subscript", f.Attributes.Tag == note.TagSub, func() { tag(note.TagSub) })
		if ui.Button(c.Key("note-clear"), "").KeepFocus().Label("清除格式").Tooltip("清除格式").Children(func() {
			ui.Icon(c, icons.Get("remove-formatting")).FontSize(14)
		}).Clicked() {
			clearNoteFormatting(doc)
		}
	}).Label("格式").Shrink(0).Padding(4, 8).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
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
	a.flushNote()
	var parent, coll int64
	if child {
		if parent = a.noteTarget(); parent == 0 {
			a.setStatus("先选择一个条目再添加条目笔记")
			return
		}
	} else if a.cur.kind == "coll" {
		coll = a.cur.id
	}
	id, err := a.st.NewNote(parent, coll)
	if err != nil {
		a.setStatus("无法新建笔记：" + err.Error())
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
	if m.Item("新建独立笔记").Chosen() {
		a.addNote(false)
	}
	if m.Item("添加条目笔记").Disabled(a.noteTarget() == 0).Chosen() {
		a.addNote(true)
	}
}

func (a *App) noteButton(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	b := ui.ButtonBase(c.Key("new-note")).Height(28).Padding(0, 4, 0, 7).Gap(1).Radius(6).AlignItems(ui.Center).
		Label(tr("新建笔记")).Tooltip(trf("新建笔记 (%s)", cmdShiftHint("O")))
	iconColor := t.TextMuted
	if b.Hovered() {
		b.Background(m.Fill)
		iconColor = t.Text
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("notebook-pen")).FontSize(16).TextColor(iconColor)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(iconColor)
	})
	b.PopoverMenuButton(a.noteMenu)
}
