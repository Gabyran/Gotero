package app

import (
	"context"
	"fmt"
	"html"
	"image"
	"os"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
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
	mu      sync.Mutex
	items   map[int64]*attThumb
	busy    map[int64]bool
	order   []int64
	drawn   int64
	sigOnce sync.Once
	revSig  *ui.Signal[int]
}

func (st *attState) rev() *ui.Signal[int] {
	st.sigOnce.Do(func() {
		st.revSig = ui.NewSignal(0)
	})
	return st.revSig
}

type attThumb struct {
	mtime int64
	width int
	pages int
	err   string
	img   *image.RGBA
	bmp   *ui.Bitmap
}

func attInfoLabelColWidth() float32 {
	return detailLabelColWidth()
}

func (a *App) attachmentPane() {
	c := ui.Current()
	t := themeSnap(c)
	d0 := a.sig().detail.Peek()
	if d0 == nil {
		return
	}
	attID := d0.ID
	curD := func() *store.Detail {
		if d := a.sig().detail.Get(); d != nil && d.ID == attID {
			return d
		}
		return d0
	}
	editable := a.canEdit()

	type attFileSnap struct {
		raw, ct, name, size, mod, hint string
		have                           bool
		mtime                          int64
	}
	fileInfo := func() attFileSnap {
		a.sig().detail.Get()
		raw, ct, _ := a.st.AttachmentPath(attID)
		name := attachmentBaseName(raw)
		file, ferr := a.wp2bFilePathOf(attID)
		st, serr := os.Stat(file)
		have := ferr == nil && serr == nil
		hint := ""
		if strings.HasPrefix(raw, "attachments:") {
			hint = "请检查链接附件基础目录设置"
		}
		var size, mod string
		var mtime int64
		if have {
			size = byteSize(st.Size())
			mod = st.ModTime().Format("2006/1/2 15:04:05")
			mtime = st.ModTime().UnixNano()
		}
		return attFileSnap{raw: raw, ct: ct, name: name, size: size, mod: mod, hint: hint, have: have, mtime: mtime}
	}

	snap0 := ui.Untrack(fileInfo)
	ct0, name0, hint0, have0 := snap0.ct, snap0.name, snap0.hint, snap0.have

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch)).Children(func() {
			a.resetPaneNav()
			scroll := ui.ScrollView().TrackScroll(a.wp2bPaneScroll()).Style(s.Grow(1), s.Padding(spaceHair, spaceInset, spaceInset, spaceInset), s.Gap(spacePair))
			scroll.Children(func() {
				top := ui.Column().Style(s.Gap(spacePair))
				top.Children(func() {
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() { a.paneModeTabs() })
					a.attachmentPreview(attID, ct0, have0, attPreviewH, attThumbW, hint0)
					ui.Box().Style(s.Columns(s.Tracks(s.Fixed(attInfoLabelColWidth()), s.Fr(1))), s.GapX(spaceGroup), s.GapY(spaceTight)).Children(func() {
						label := func(lbl string, pad bool) {
							tx := ui.Text(lbl).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.JustifySelf(s.End))
							if pad {
								tx.Style(s.Margin(spaceTight, 0, 0, 0))
							}
						}
						label("标题", editable)
						if editable {
							a.editableValue(t, "head", d0.Title, valueOpts{label: "条目标题", placeholder: "(无标题)"})
						} else {
							ui.Text(func() string { return curD().Title }).Selectable().Style(s.FontSize(12.5), s.Padding(0, spaceTight))
						}
						label("文件名", editable && have0)
						if !have0 {
							ui.Text(name0).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Padding(spaceHair, spaceTight))
						} else {
							a.editableValue(t, "fn", name0, valueOpts{label: "文件名"})
						}
						label("访问时间", false)
						attValue(func() string { return attachmentDate(curD()) })
						label("页数", false)
						attValue(func() string {
							a.att.rev().Get()
							fi := fileInfo()
							if fi.ct != "application/pdf" && fi.ct != "application/caj" {
								return "—"
							}
							if !fi.have {
								return "—"
							}
							pages := a.attPages(attID, fi.mtime)
							if pages <= 0 {
								return "…"
							}
							return fmt.Sprint(pages)
						})
						label("修改时间", false)
						attValue(func() string {
							return orDash(fileInfo().mod)
						})
						label("文件大小", false)
						attValue(func() string {
							return orDash(fileInfo().size)
						})
					})
				})
				a.recordPaneSection(top, secInfo, "信息")
				ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
					ui.Button("打开").Disabled(!have0).OnClick(func() {
						a.wp2bOpenAttachment(attID, ct0)
					})
					ui.Button(revealLabel()).Disabled(!have0).OnClick(func() {
						a.revealFile(attID)
					})
				})
				a.section(secNotes, "笔记", 0, func() {
					a.editableValue(t, "an", a.attachmentNoteText(d0), valueOpts{label: "附件笔记", placeholder: "添加笔记…", area: true, newline: true})
				})
				if editable {
					a.tagSection(t)
				} else {
					ui.Show(func() bool { return len(curD().Tags) > 0 }, func() {
						a.sectionWithCount(secTags, "标签", func() int { return len(curD().Tags) }, func() {
							ui.Dynamic(func() { a.tagChips(t, curD().Tags) })
						})
					})
				}
				a.relatedSection(t)
				a.renderPaneTail(scroll)
			})
			a.renderSectionNav(t, scroll)
		})
	})
}

func attValue(v func() string) {
	ui.Text(v).Selectable().Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Padding(0, spaceTight))
}

func orDash(str string) string {
	if str == "" {
		return "—"
	}
	return str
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
	if d == nil || a.st == nil {
		return ""
	}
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

func (a *App) attachmentPreview(id int64, ct string, have bool, h float32, renderW int, hint string) ui.Element {
	box := ui.Box().Style(s.Height(h), s.Overflow(s.Clip), s.Radius(6), s.Background(s.RGBA(0, 0, 0, 0.05)))
	if !have {
		box.Style(s.Height(110)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text("找不到文件").Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
				if hint != "" {
					ui.Text(hint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		return box
	}
	if ct != "application/pdf" && ct != "application/caj" {
		hovered := ui.NewSignal(false)
		box.Style(s.Height(attIconH)).OnHover(hovered.Set).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				icons.AttachmentHero(ct, icons.HeroOptions{
					Size:    52,
					Hovered: hovered.Get,
					Label:   attKind(ct),
				})
			})
		})
		return box
	}
	_, _ = a.attPicture(id, renderW)
	rev := a.att.rev()
	ui.Effect(func() {
		rev.Get()
		box.Repaint()
	})
	box.Draw(func(p *ui.Painter, rect ui.Rect) {
		a.att.mu.Lock()
		a.att.drawn = id
		a.att.mu.Unlock()
		bmp, msg := a.attPicture(id, renderW)
		if bmp == nil {
			if msg != "" {
				l := p.ShapeText(msg, s.FontSize(11), max(rect.W-24, 0))
				p.Text(l, rect.X+12, rect.Y+12, s.Palette.TextMuted)
			}
			return
		}
		page := rect
		if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
			inset := ui.Rect{X: rect.X + 10, Y: rect.Y + 10, W: rect.W - 20, H: rect.H - 20}
			sc := min(inset.W/float32(bw), inset.H/float32(bh))
			w, hh := float32(bw)*sc, float32(bh)*sc
			page = ui.Rect{X: inset.X + (inset.W-w)/2, Y: inset.Y + (inset.H-hh)/2, W: w, H: hh}
		}
		p.Fill(page, s.RGBA(255, 255, 255, 1), 0)
		p.Image(bmp, page, ui.Contain)
		p.Border(page, s.RGBA(0, 0, 0, 0.15), 1, 0)
	})
	return box
}

const attSectionPreviewH = 220

func (a *App) bestAttachment(d *store.Detail) (int64, string) {
	if d == nil {
		return 0, ""
	}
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
		if _, err := a.wp2bFilePathOf(att.ID); err != nil {
			continue
		}
		best, kind, ct = att.ID, k, att.Subtype
	}
	return best, ct
}

type bestAttPair struct {
	id int64
	ct string
}

func (a *App) attachmentSectionPreview(t *ui.Theme) {
	_ = t
	pairFn := func() bestAttPair {
		d := a.sig().detail.Get()
		att, ct := a.bestAttachment(d)
		return bestAttPair{id: att, ct: ct}
	}
	ui.DynamicOn(pairFn, func(pair bestAttPair) {
		if pair.id == 0 {
			return
		}
		b := ui.ButtonBase().Key("attpreview").
			Style(s.Padding(0), s.Grow(1), s.Width(s.Fill)).
			Label("附件预览").
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Kind == ui.PointerPress && ev.Clicks == 2 {
					a.wp2bOpenAttachment(pair.id, pair.ct)
				}
			})
		b.Children(func() {
			a.attachmentPreview(pair.id, pair.ct, true, attSectionPreviewH, attSectionW, "").
				PassThrough(true).Style(s.Grow(1), s.Width(s.Fill))
		})
	})
}

func (a *App) attPicture(id int64, width int) (*ui.Bitmap, string) {
	file, err := a.wp2bFilePathOf(id)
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
	rev := a.att.rev()
	a.bg(func() {
		th := &attThumb{mtime: mtime, width: width}
		doc, closeFn, err := a.wp2bOpenNativeDocument(key)
		if err == nil && doc != nil {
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
		a.onUI(func() {
			bumpRev(rev)
		})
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
