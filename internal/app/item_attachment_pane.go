//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"html"
	"image"
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
	"gotero/model"
)

const (
	attPreviewH = 260
	attIconH    = 150
	attThumbW   = 780
	attSectionW = 480
	attKeep     = 1
)

type attState struct {
	mu    sync.Mutex
	items map[int64]*attThumb
	busy  map[int64]bool
	order []int64
	drawn int64
}

type attThumb struct {
	mtime int64
	width int
	pages int
	err   string
	img   *image.RGBA
	bmp   *ui.Bitmap
}

func (a *App) attachmentPane(c *ui.Context) {
	d := a.detail
	t := c.Theme()
	raw, ct, _ := a.st.AttachmentPath(d.ID)
	name := attachmentBaseName(raw)
	file, ferr := a.filePathOf(d.ID)
	st, serr := os.Stat(file)
	have := ferr == nil && serr == nil
	hint := ""
	if strings.HasPrefix(raw, "attachments:") {
		hint = "请检查链接附件基础目录设置"
	}
	var size, mod string
	if have {
		size = byteSize(st.Size())
		mod = st.ModTime().Format("2006/1/2 15:04:05")
	}
	pages := 0
	if have && (ct == "application/pdf" || ct == "application/caj") {
		pages = a.attPages(d.ID, st.ModTime().UnixNano())
	}
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.paneSectionsReset()
			scroll := ui.Scroll(c).TrackScroll(&a.pane.scroll).Grow(1).Padding(2, 16, 16, 16).Gap(10)
			scroll.Children(func() {
				top := ui.Column(c).Gap(10)
				top.Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() { a.paneModeTabs(c) })
					a.attachmentPreview(c, t, d.ID, ct, have, attPreviewH, attThumbW, hint)
					ui.Grid(c).ColumnTracks(ui.Fixed(infoLabelColWidth()), ui.Fr(1)).GapX(10).GapY(5).Children(func() {
						label := func(s string, pad bool) {
							tx := ui.Text(c, s).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
							if pad {
								tx.Margin(4, 0, 0, 0)
							}
						}
						label("标题", a.canEdit())
						if a.canEdit() {
							a.editableValue(c, t, "head", d.Title, valueOpts{label: "条目标题", placeholder: "(无标题)"})
						} else {
							ui.Text(c, d.Title).FontSize(12.5).Selectable().Padding(0, 5)
						}
						label("文件名", a.canEdit() && have)
						if !have {
							ui.Text(c, name).FontSize(12.5).TextColor(t.TextMuted).SingleLine().Padding(2, 5)
						} else {
							a.editableValue(c, t, "fn", name, valueOpts{label: "文件名"})
						}
						label("访问时间", false)
						attValue(c, t, attachmentDate(d))
						label("页数", false)
						switch {
						case ct != "application/pdf" && ct != "application/caj":
							attValue(c, t, "—")
						case pages <= 0:
							attValue(c, t, "…")
						default:
							attValue(c, t, fmt.Sprint(pages))
						}
						label("修改时间", false)
						attValue(c, t, orDash(mod))
						label("文件大小", false)
						attValue(c, t, orDash(size))
					})
				})
				a.paneSection(top, sectionIcons[secInfo], "信息")
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "打开").Disabled(!have).Clicked() {
						a.openAttachment(d.ID, ct)
					}
					if ui.Button(c, revealLabel()).Disabled(!have).Clicked() {
						a.revealFile(d.ID)
					}
				})
				a.section(c, secNotes, "笔记", 0, func() {
					a.editableValue(c, t, "an", a.attachmentNoteText(d), valueOpts{label: "附件笔记", placeholder: "添加笔记…", area: true, newline: true})
				})
				if a.canEdit() {
					a.tagSection(c, t)
				} else if len(d.Tags) > 0 {
					a.section(c, secTags, "标签", len(d.Tags), func() {
						a.tagChips(c, t, d.Tags)
					})
				}
				a.relatedSection(c, t)
				a.paneTail(c, scroll)
			})
			a.sectionNav(c, t, scroll)
		})
	})
	a.typeDialog(c)
	a.tagClearDialog(c)
	a.relatedDialog(c)
}

func attValue(c *ui.Context, t *ui.Theme, v string) {
	ui.Text(c, v).FontSize(12.5).TextColor(t.TextMuted).Selectable().Padding(0, 5)
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func attachmentBaseName(path string) string {
	path = strings.TrimPrefix(path, "storage:")
	path = strings.TrimPrefix(path, "attachments:")
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	return path
}

func attachmentDate(d *store.Detail) string {
	if v := fieldText(d, "accessDate"); v != "" {
		return localTime(v)
	}
	return "—"
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func (a *App) attachmentNoteText(d *store.Detail) string {
	data, err := a.st.ItemData(d.ID)
	if err != nil {
		return ""
	}
	note, _ := data["note"].(string)
	return strings.TrimSpace(model.StripHTML(note))
}

func (a *App) saveAttachmentNote(id int64, text string) {
	text = strings.TrimSpace(text)
	if d := a.currentDetail(id); d != nil && a.attachmentNoteText(d) == text {
		return
	}
	if err := a.st.SetField(id, "note", noteHTML(text)); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshItem(id)
}

func noteHTML(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		b.WriteString("<p>")
		b.WriteString(html.EscapeString(line))
		b.WriteString("</p>")
	}
	return b.String()
}

func (a *App) attachmentPreview(c *ui.Context, t *ui.Theme, id int64, ct string, have bool, h float32, renderW int, hint string) ui.Element {
	box := ui.Box(c).Height(h).Clip().Radius(6).Background(ui.RGBA(0, 0, 0, 0.05))
	if !have {
		box.Height(110)
		box.Children(func() {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Text(c, "找不到文件").FontSize(12.5).TextColor(t.TextMuted)
				if hint != "" {
					ui.Text(c, hint).FontSize(11).TextColor(t.TextMuted)
				}
			})
		})
		return box
	}
	if ct != "application/pdf" && ct != "application/caj" {
		box.Height(attIconH).Children(func() {
			ui.Column(c).Fill().Center().Children(func() {
				ui.Icon(c, icons.Attachment(ct)).FontSize(56).TextColor(t.TextMuted).Label(attKind(ct))
			})
		})
		return box
	}
	bmp, err := a.attPicture(id, renderW)
	box.Draw(func(p *ui.Painter, rect ui.Rect) {
		a.att.mu.Lock()
		a.att.drawn = id
		a.att.mu.Unlock()
		if bmp == nil {
			if err != "" {
				p.Text(rect.X+12, rect.Y+12, err, 11, t.TextMuted)
			}
			return
		}
		page := rect
		if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
			inset := ui.Rect{X: rect.X + 10, Y: rect.Y + 10, W: rect.W - 20, H: rect.H - 20}
			sc := min(inset.W/float32(bw), inset.H/float32(bh))
			w, h := float32(bw)*sc, float32(bh)*sc
			page = ui.Rect{X: inset.X + (inset.W-w)/2, Y: inset.Y + (inset.H-h)/2, W: w, H: h}
		}
		p.Fill(page, ui.RGBA(255, 255, 255, 1), 0)
		p.Image(bmp, page, ui.Contain)
		p.Stroke(page, ui.RGBA(0, 0, 0, 0.15), 0, 1)
	})
	return box
}

const attSectionPreviewH = 220

func (a *App) bestAttachment(d *store.Detail) (int64, string) {
	best, kind, ct := int64(0), 0, ""
	for _, att := range d.Attachments {
		k := 0
		switch {
		case att.Subtype == "application/pdf":
			k = 3
		case att.Subtype == "application/epub+zip", att.Subtype == "application/caj":
			k = 2
		case strings.HasPrefix(att.Subtype, "text/html"):
			k = 1
		}
		if k == 0 || k <= kind {
			continue
		}
		if _, err := a.filePathOf(att.ID); err != nil {
			continue
		}
		best, kind, ct = att.ID, k, att.Subtype
	}
	return best, ct
}

func (a *App) attachmentSectionPreview(c *ui.Context, t *ui.Theme) {
	d := a.detail
	att, ct := a.bestAttachment(d)
	if att == 0 {
		return
	}
	b := ui.ButtonBase(c.Key("attpreview")).Padding(0).Grow(1).Label("附件预览")
	b.Children(func() {
		a.attachmentPreview(c, t, att, ct, true, attSectionPreviewH, attSectionW, "").Grow(1)
	})
	if b.DoubleClicked() {
		a.openAttachment(att, ct)
	}
}

func (a *App) attPicture(id int64, width int) (*ui.Bitmap, string) {
	file, err := a.filePathOf(id)
	if err != nil {
		return nil, err.Error()
	}
	key, err := a.st.ItemKey(id)
	if err != nil || key == "" {
		return nil, ""
	}
	st, err := os.Stat(file)
	if err != nil {
		return nil, err.Error()
	}
	mtime := st.ModTime().UnixNano()
	a.att.mu.Lock()
	th := a.att.items[id]
	if th == nil || th.mtime != mtime || th.width != width {
		busy := a.att.busy[id]
		a.att.mu.Unlock()
		if !busy {
			a.startAttThumb(id, key, mtime, width)
		}
		return nil, ""
	}
	if th.bmp == nil && th.img != nil {
		th.bmp = ui.NewBitmap(th.img)
		th.img = nil
	}
	bmp, msg := th.bmp, th.err
	a.att.mu.Unlock()
	return bmp, msg
}

func (a *App) attPages(id int64, mtime int64) int {
	a.att.mu.Lock()
	defer a.att.mu.Unlock()
	th := a.att.items[id]
	if th == nil || th.mtime != mtime {
		return 0
	}
	return th.pages
}

func (a *App) startAttThumb(id int64, key string, mtime int64, width int) {
	a.att.mu.Lock()
	if a.att.busy == nil {
		a.att.busy = map[int64]bool{}
	}
	a.att.busy[id] = true
	a.att.mu.Unlock()
	a.bg(func() {
		th := &attThumb{mtime: mtime, width: width}
		doc, closeFn, err := a.openNativeDocument(key)
		if err == nil {
			if closeFn != nil {
				defer closeFn()
			}
			th.pages = doc.PageCount()
			if th.pages > 0 {
				th.img, err = renderAttThumb(doc, width)
			}
			doc.Close()
		}
		if err != nil {
			th.err = err.Error()
		}
		a.putAttThumb(id, th)
		a.onUI(func() {})
	})
}

func (a *App) putAttThumb(id int64, th *attThumb) {
	a.att.mu.Lock()
	defer a.att.mu.Unlock()
	if a.att.items == nil {
		a.att.items = map[int64]*attThumb{}
	}
	if _, ok := a.att.items[id]; !ok {
		a.att.order = append(a.att.order, id)
	}
	a.att.items[id] = th
	delete(a.att.busy, id)
	for len(a.att.order) > attKeep {
		old := a.att.order[0]
		a.att.order = a.att.order[1:]
		if old != id {
			delete(a.att.items, old)
		}
	}
}

func renderAttThumb(doc pdfapi.Document, width int) (*image.RGBA, error) {
	sz, err := doc.Size(0)
	if err != nil {
		return nil, err
	}
	if sz.W <= 0 {
		return nil, fmt.Errorf("页面尺寸为空")
	}
	scale := float32(width) / sz.W
	if scale > 3 {
		scale = 3
	}
	return pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: 0, Scale: scale, SkipMarkup: true})
}

func (a *App) renameAttachmentFile(id int64, name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	got, err := a.st.RenameAttachmentFile(id, name)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.setStatus("文件已重命名为 " + got)
	a.refreshItem(id)
}
