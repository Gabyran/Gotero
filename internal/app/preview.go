//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/docx"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
	"gotero/internal/mdhtml"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

const (
	previewDelay    = 150 * time.Millisecond
	previewRenderW  = 900
	previewMaxBlock = 14
	previewMaxChars = 1800
)

type previewState struct {
	mode   int
	want   int64
	loaded int64
	token  int
	due    time.Time

	att   int64
	ct    string
	kind  string
	pages int
	page  int
	img   *image.RGBA
	bmp   *ui.Bitmap
	text  []string
	err   string
	busy  bool
	title string
	sub   string

	scroll ui.ScrollState
}

func (a *App) previewWant(id int64) {
	p := &a.pv
	if p.want == id {
		return
	}
	p.want = id
	p.loaded = 0
	p.token++
	p.due = time.Now().Add(previewDelay)
	p.busy = false
	p.err = ""
	p.img = nil
	p.bmp = nil
	p.text = nil
	p.att = 0
	p.pages, p.page = 0, 0
	token := p.token
	time.AfterFunc(previewDelay, func() {
		a.onUI(func() {
			if a.pv.token == token {
				a.invalidate()
			}
		})
	})
}

func (a *App) setPreviewMode(mode int) {
	if mode < 0 || mode > 1 || a.pv.mode == mode {
		return
	}
	a.pv.mode = mode
	if mode == 1 && a.detail != nil {
		id := a.detail.ID
		if a.pv.want != id {
			a.pv.want = 0
			a.previewWant(id)
		}
	}
	if mode == 0 {
		a.pv.token++
		a.pv.loaded = 0
		a.pv.busy = false
		a.pv.img = nil
		a.pv.bmp = nil
		a.pv.text = nil
	}
	a.invalidate()
}

func (a *App) previewTarget(d *store.Detail) (int64, string) {
	if d == nil {
		return 0, ""
	}
	if d.Type == "attachment" {
		if ct := a.previewAttType(d.ID); ct != "" {
			return d.ID, ct
		}
		return 0, ""
	}
	for _, att := range d.Attachments {
		ct := a.previewTypeOf(att)
		if ct == "application/pdf" {
			return att.ID, ct
		}
	}
	for _, att := range d.Attachments {
		ct := a.previewTypeOf(att)
		if ct == "application/caj" {
			return att.ID, ct
		}
	}
	for _, att := range d.Attachments {
		switch prekind := previewKind(a.previewTypeOf(att)); prekind {
		case "epub", "snapshot", "docx", "markdown":
			return att.ID, a.previewTypeOf(att)
		}
	}
	return 0, ""
}

func (a *App) previewTypeOf(att store.Child) string {
	if att.Subtype != "" {
		return att.Subtype
	}
	return a.previewAttType(att.ID)
}

func (a *App) previewAttType(att int64) string {
	_, ct, err := a.st.AttachmentPath(att)
	if err != nil {
		return ""
	}
	return ct
}

func previewKind(ct string) string {
	switch {
	case ct == "application/pdf", ct == "application/caj":
		return "pdf"
	case ct == "application/epub+zip":
		return "epub"
	case ct == "application/x-mobipocket-ebook", ct == "application/x-fictionbook+xml":
		return ""
	case strings.HasPrefix(ct, "text/html"), strings.HasPrefix(ct, "application/xhtml"):
		return "snapshot"
	case ct == "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		return "docx"
	case strings.HasPrefix(ct, "text/markdown"), strings.HasPrefix(ct, "text/x-markdown"):
		return "markdown"
	}
	return ""
}

func (a *App) previewTick() {
	p := &a.pv
	if p.mode != 1 || a.detail == nil {
		return
	}
	if p.want != a.detail.ID {
		p.want = 0
		a.previewWant(a.detail.ID)
	}
	if p.busy || p.loaded == p.want || time.Now().Before(p.due) {
		return
	}
	a.previewStart(a.detail)
}

func (a *App) previewStart(d *store.Detail) {
	p := &a.pv
	att, ct := a.previewTarget(d)
	p.token++
	token := p.token
	p.busy = true
	p.err = ""
	p.img = nil
	p.bmp = nil
	p.text = nil
	p.att = att
	p.ct = ct
	p.kind = previewKind(ct)
	p.title = d.Title
	p.sub = typeName(d.Type)
	if att == 0 {
		p.busy = false
		p.loaded = d.ID
		p.err = "这条条目没有可以预览的附件"
		return
	}
	p.page = 0
	if p.kind == "pdf" {
		if rec, ok := a.st.ReadProgressItem(att); ok && rec.Pos > 1 {
			p.page = rec.Pos - 1
		}
	}
	page := p.page
	id := d.ID
	key, err := a.st.ItemKey(att)
	if err != nil || key == "" {
		p.busy = false
		p.loaded = id
		p.err = "找不到附件"
		return
	}
	a.bg(func() {
		img, pages, text, err := a.previewRender(key, p.kind, page)
		a.onUI(func() {
			if a.pv.token != token || a.pv.want != id {
				return
			}
			p := &a.pv
			p.busy = false
			p.loaded = id
			if err != nil {
				p.err = err.Error()
				return
			}
			p.pages = pages
			p.img = img
			p.text = text
			if pages > 0 {
				p.page = min(max(page, 0), pages-1)
			}
			a.invalidate()
		})
	})
}

func (a *App) previewRender(key, kind string, page int) (*image.RGBA, int, []string, error) {
	switch kind {
	case "pdf":
		return a.previewRenderPDF(key, page)
	case "epub":
		return nil, 0, a.previewEPUB(key), nil
	case "snapshot":
		return nil, 0, a.previewHTML(key), nil
	case "docx":
		return nil, 0, a.previewDocx(key), nil
	case "markdown":
		return nil, 0, a.previewMarkdown(key), nil
	}
	return nil, 0, nil, errors.New("这种附件暂时没有预览")
}

func (a *App) previewRenderPDF(key string, page int) (*image.RGBA, int, []string, error) {
	doc, closeFn, err := a.openNativeDocument(key)
	if err != nil {
		return nil, 0, nil, err
	}
	if closeFn != nil {
		defer closeFn()
	}
	defer doc.Close()
	pages := doc.PageCount()
	if pages <= 0 {
		return nil, 0, nil, errors.New("这份 PDF 没有页面")
	}
	page = min(max(page, 0), pages-1)
	sz, err := doc.Size(page)
	if err != nil {
		return nil, 0, nil, err
	}
	if sz.W <= 0 {
		return nil, 0, nil, errors.New("页面尺寸为空")
	}
	scale := float32(previewRenderW) / sz.W
	if scale > 3 {
		scale = 3
	}
	img, err := pdfapi.RenderTo(context.Background(), doc, pdfapi.RenderRequest{Page: page, Scale: scale, SkipMarkup: true})
	if err != nil {
		return nil, 0, nil, err
	}
	return img, pages, nil, nil
}

func (a *App) previewEPUB(key string) []string {
	rc, err := a.st.OpenAttachment(context.Background(), key)
	if err != nil {
		return nil
	}
	defer rc.Close()
	ra, ok := rc.(io.ReaderAt)
	if !ok {
		data, err := io.ReadAll(rc)
		if err != nil {
			return nil
		}
		book, err := epub.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil
		}
		return previewBookBlocks(book)
	}
	size, err := rc.Seek(0, io.SeekEnd)
	if err != nil {
		return nil
	}
	if _, err := rc.Seek(0, io.SeekStart); err != nil {
		return nil
	}
	book, err := epub.NewReader(ra, size)
	if err != nil {
		return nil
	}
	return previewBookBlocks(book)
}

func previewBookBlocks(book *epub.Book) []string {
	for i, item := range book.Spine() {
		mt := strings.ToLower(item.MediaType)
		if mt != "" && !strings.Contains(mt, "html") {
			continue
		}
		node, err := book.Document(i)
		if err != nil {
			continue
		}
		if doc, err := flowdoc.Parse(node, flowdoc.Options{}); err == nil {
			if blocks := previewBlocks(doc); len(blocks) > 0 {
				return blocks
			}
		}
	}
	return nil
}

func (a *App) previewHTML(key string) []string {
	rc, err := a.st.OpenAttachment(context.Background(), key)
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil
	}
	doc, _, err := flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{Readable: true})
	if err != nil {
		return nil
	}
	blocks := previewBlocks(doc)
	if len(blocks) == 0 {
		doc, _, err = flowdoc.ParseHTMLRoot(bytes.NewReader(data), flowdoc.Options{})
		if err != nil {
			return nil
		}
		blocks = previewBlocks(doc)
	}
	return blocks
}

func (a *App) previewDocx(key string) []string {
	rc, err := a.st.OpenAttachment(context.Background(), key)
	if err != nil {
		return nil
	}
	defer rc.Close()
	if ra, ok := rc.(io.ReaderAt); ok {
		size, err := rc.Seek(0, io.SeekEnd)
		if err == nil {
			if _, err := rc.Seek(0, io.SeekStart); err == nil {
				if doc, err := docx.NewReaderAt(ra, size, "preview.docx"); err == nil {
					if parsed, err := flowdoc.Parse(doc.Node(), flowdoc.Options{LoadResource: doc.ReadFile}); err == nil {
						return previewBlocks(parsed)
					}
				}
			}
		}
	}
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil
	}
	doc, err := docx.Parse(data, "preview.docx")
	if err != nil {
		return nil
	}
	parsed, err := flowdoc.Parse(doc.Node(), flowdoc.Options{LoadResource: doc.ReadFile})
	if err != nil {
		return nil
	}
	return previewBlocks(parsed)
}

func (a *App) previewMarkdown(key string) []string {
	rc, err := a.st.OpenAttachment(context.Background(), key)
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil
	}
	res := mdhtml.Parse(data, mdhtml.Options{})
	if res.Root == nil {
		return nil
	}
	doc, err := flowdoc.Parse(res.Root, flowdoc.Options{})
	if err != nil {
		return nil
	}
	return previewBlocks(doc)
}

func previewBlocks(doc *flowdoc.Doc) []string {
	if doc == nil {
		return nil
	}
	var out []string
	total := 0
	for _, b := range doc.Blocks {
		if b.Image != nil {
			continue
		}
		text := strings.TrimSpace(b.Text())
		if text == "" {
			continue
		}
		out = append(out, text)
		total += len([]rune(text))
		if len(out) >= previewMaxBlock || total >= previewMaxChars {
			break
		}
	}
	return out
}

func (a *App) paneModeTabs(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	mode := a.pv.mode
	parts := ui.SegmentedBase(c.Key("pane-mode"), &mode, 2)
	track := parts.Track.AlignItems(ui.Stretch).Padding(2).Gap(2).Radius(7).Background(m.Fill).Label(tr("右侧栏")).Shrink(0)
	shadowCol := ui.RGBA(17, 19, 24, 0.08)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.25)
	}
	labels := []string{tr("信息"), tr("预览")}
	track.Children(func() {
		for i, label := range labels {
			s := parts.Segment(i).Padding(3, 11).Radius(5)
			on := i == mode
			if on {
				s.Background(t.Surface).Border(0.5, m.Separator).Shadow(0, 1, 2, 0, shadowCol)
			} else if s.Hovered() {
				s.Background(m.Fill)
			}
			s.Children(func() {
				if on {
					ui.Text(c, label).FontSize(12).FontWeight(500).LineHeight(1.4).TextColor(t.Text).SingleLine()
				} else {
					ui.Text(c, label).FontSize(12).LineHeight(1.4).TextColor(m.InkSecondary).SingleLine()
				}
			})
		}
	})
	if track.Changed() {
		a.setPreviewMode(mode)
	}
}

func (a *App) previewPane(c *ui.Context) {
	t := c.Theme()
	a.previewTick()
	p := &a.pv
	d := a.detail
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Shrink(0).Padding(12, 14, 8, 18).Gap(3).Children(func() {
			titleRow := ui.Row(c).Gap(8).AlignItems(ui.Center)
			titleRow.Children(func() {
				a.paneModeTabs(c)
			})
			title := strings.TrimSpace(p.title)
			if title == "" && d != nil {
				title = d.Title
			}
			if title == "" {
				title = "(无标题)"
			}
			ui.Text(c, title).FontSize(13.5).Bold().MaxLines(2)
			sub := p.sub
			if p.kind == "pdf" && p.pages > 0 {
				sub = fmt.Sprintf("PDF · 共 %d 页", p.pages)
			} else if p.kind != "" {
				sub = previewKindName(p.kind)
			}
			if sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
		ui.Row(c).Shrink(0).Padding(0, 14, 8, 14).Gap(6).AlignItems(ui.Center).Children(func() {
			if p.kind == "pdf" && p.pages > 0 {
				prev := ui.Button(c.Key("pv-prev"), "上一页").Disabled(p.page <= 0 || p.busy)
				if prev.Clicked() {
					a.previewPage(-1)
				}
				next := ui.Button(c.Key("pv-next"), "下一页").Disabled(p.page >= p.pages-1 || p.busy)
				if next.Clicked() {
					a.previewPage(1)
				}
				ui.Text(c, fmt.Sprintf("第 %d / %d 页", p.page+1, p.pages)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
			ui.Spacer(c)
			if ui.PrimaryButton(c.Key("pv-open"), "在标签页打开").Disabled(p.att == 0).Clicked() {
				a.openTab(p.att)
				a.setPreviewMode(0)
			}
		})
		ui.Divider(c)
		switch {
		case p.busy:
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Spinner(c)
				ui.Text(c, "正在打开预览…").FontSize(12).TextColor(t.TextMuted)
			})
		case p.err != "":
			ui.Column(c).Grow(1).Center().Padding(16, 16).Gap(6).Children(func() {
				ui.Icon(c, icons.Get("info")).FontSize(20).TextColor(t.TextMuted)
				ui.Text(c, p.err).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		case p.kind == "pdf" && p.img != nil:
			if p.bmp == nil {
				p.bmp = ui.NewBitmap(p.img)
			}
			bmp := p.bmp
			ratio := float32(1)
			if bw, bh := bmp.Size(); bw > 0 && bh > 0 {
				ratio = float32(bw) / float32(bh)
			}
			ui.Scroll(c).TrackScroll(&p.scroll).Grow(1).Padding(6, 12, 12, 12).Children(func() {
				ui.Column(c).Gap(6).Children(func() {
					ui.Image(c, bmp).AspectRatio(ratio).Fit(ui.Contain).Label("预览页")
					ui.Text(c, "只读预览，点上面的按钮才在标签页里打开").FontSize(10.5).TextColor(t.TextMuted).TextAlign(ui.Center)
				})
			})
		case len(p.text) > 0:
			ui.Scroll(c).TrackScroll(&p.scroll).Grow(1).Padding(6, 14, 14, 18).Children(func() {
				ui.Column(c).Gap(8).Children(func() {
					for _, para := range p.text {
						ui.Text(c, para).FontSize(12.5).LineHeight(1.5).Selectable()
					}
				})
			})
		default:
			ui.Column(c).Grow(1).Center().Children(func() {
				ui.Text(c, "没有可以预览的内容").FontSize(12).TextColor(t.TextMuted)
			})
		}
	})
}

func previewKindName(kind string) string {
	switch kind {
	case "pdf":
		return "PDF"
	case "epub":
		return "EPUB"
	case "snapshot":
		return "网页快照"
	case "docx":
		return "Word 文档"
	case "markdown":
		return "Markdown"
	}
	return "附件"
}

func (a *App) previewPage(delta int) {
	p := &a.pv
	page := p.page + delta
	if p.pages > 0 {
		page = min(max(page, 0), p.pages-1)
	}
	if page == p.page {
		return
	}
	p.page = page
	p.scroll = ui.ScrollState{}
	token := p.token
	p.busy = true
	p.img = nil
	p.bmp = nil
	p.err = ""
	key, err := a.st.ItemKey(p.att)
	if err != nil || key == "" {
		p.busy = false
		return
	}
	id := p.loaded
	a.bg(func() {
		img, pages, _, err := a.previewRenderPDF(key, page)
		a.onUI(func() {
			if a.pv.token != token || a.pv.want != id {
				return
			}
			a.pv.busy = false
			if err != nil {
				a.pv.err = err.Error()
			} else {
				a.pv.img = img
				a.pv.pages = pages
			}
			a.invalidate()
		})
	})
}

func (a *App) previewToggle() {
	a.setPreviewMode(1 - a.pv.mode)
}
