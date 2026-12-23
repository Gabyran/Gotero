package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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

var paneModeShadowCol = s.LightDark(s.RGBA(17, 19, 24, 0.08), s.RGBA(0, 0, 0, 0.25))

type previewSignals struct {
	mode *ui.Signal[int]
	rev  *ui.Signal[int]
}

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

	scroll *ui.ScrollState
	sigs   *previewSignals
}

func (p *previewState) sig() *previewSignals {
	if p.sigs == nil {
		p.sigs = &previewSignals{
			mode: ui.NewSignal(p.mode),
			rev:  ui.NewSignal(0),
		}
	}
	return p.sigs
}

func (p *previewState) scrollState() *ui.ScrollState {
	if p.scroll == nil {
		p.scroll = ui.NewScrollState()
	}
	return p.scroll
}

func (a *App) previewWant(id int64) {
	p := &a.pv
	ps := p.sig()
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
	bumpRev(ps.rev)
	token := p.token
	time.AfterFunc(previewDelay, func() {
		a.onUI(func() {
			if a.pv.token == token {
				a.previewTick()
			}
		})
	})
}

func (a *App) setPreviewMode(mode int) {
	if mode < 0 || mode > 1 {
		return
	}
	ps := a.pv.sig()
	if a.pv.mode == mode && ps.mode.Peek() == mode {
		return
	}
	a.pv.mode = mode
	ps.mode.Set(mode)
	if mode == 1 {
		if d := a.sig().detail.Peek(); d != nil {
			id := d.ID
			if a.pv.want != id {
				a.pv.want = 0
				a.previewWant(id)
			}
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
	bumpRev(ps.rev)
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
	d := a.sig().detail.Peek()
	if p.mode != 1 || d == nil {
		return
	}
	if p.want != d.ID {
		p.want = 0
		a.previewWant(d.ID)
	}
	if p.busy || p.loaded == p.want || time.Now().Before(p.due) {
		return
	}
	a.previewStart(d)
}

func (a *App) previewStart(d *store.Detail) {
	p := &a.pv
	ps := p.sig()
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
		p.err = tr("这条条目没有可以预览的附件")
		bumpRev(ps.rev)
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
		p.err = tr("找不到附件")
		bumpRev(ps.rev)
		return
	}
	bumpRev(ps.rev)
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
				bumpRev(ps.rev)
				return
			}
			p.pages = pages
			p.img = img
			p.bmp = nil
			p.text = text
			if pages > 0 {
				p.page = min(max(page, 0), pages-1)
			}
			bumpRev(ps.rev)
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
	return nil, 0, nil, errors.New(tr("这种附件暂时没有预览"))
}

func (a *App) previewRenderPDF(key string, page int) (*image.RGBA, int, []string, error) {
	doc, closeFn, err := a.wp2bOpenNativeDocument(key)
	if err != nil {
		return nil, 0, nil, err
	}
	if doc == nil {
		return nil, 0, nil, errors.New(tr("无法打开 PDF 文档"))
	}
	if closeFn != nil {
		defer closeFn()
	}
	defer doc.Close()
	pages := doc.PageCount()
	if pages <= 0 {
		return nil, 0, nil, errors.New(tr("这份 PDF 没有页面"))
	}
	page = min(max(page, 0), pages-1)
	sz, err := doc.Size(page)
	if err != nil {
		return nil, 0, nil, err
	}
	if sz.W <= 0 {
		return nil, 0, nil, errors.New(tr("页面尺寸为空"))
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

func (a *App) paneModeTabs() {
	ps := a.pv.sig()
	ui.Watch(ps.mode.Get, func(m, _ int) {
		if a.pv.mode != m {
			a.setPreviewMode(m)
		}
	})
	parts := ui.SegmentedBase(ps.mode)
	parts.Group.Key("pane-mode").
		Style(s.Align(s.Stretch), s.Padding(spaceHair), s.Gap(spaceTight), s.Radius(7), s.Background(marginStyle.Fill), s.NoShrink(true)).
		Label(tr("右侧栏")).
		Children(func() {
			labels := []string{tr("信息"), tr("预览")}
			for i, label := range labels {
				i, label := i, label
				on := func() bool { return ps.mode.Get() == i }
				seg := parts.Segment().Label(label).Style(
					s.Padding(spaceTight, spacePair), s.Radius(5),
					s.Checked(
						s.Background(s.Palette.Surface),
						s.BorderWidth(0.5), s.BorderColor(marginStyle.Separator),
						s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: paneModeShadowCol}),
					),
					s.When(func() bool { return !on() }, s.Hover(s.Background(marginStyle.Fill))),
				)
				seg.Children(func() {
					ui.Text(label).Style(
						s.FontSize(12), s.LineHeight(1.4), s.SingleLine(true),
						s.When(on, s.FontWeight(500), s.TextColor(s.Palette.Text)),
						s.When(func() bool { return !on() }, s.TextColor(marginStyle.InkSecondary)),
					)
				})
			}
		})
}

func (a *App) previewPane() {
	p := &a.pv
	ps := p.sig()

	ui.Watch(func() int64 {
		if d := a.sig().detail.Get(); d != nil {
			return d.ID
		}
		return 0
	}, func(id, _ int64) {
		if id != 0 {
			a.previewTick()
		}
	})

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.NoShrink(true), s.Padding(spacePair, spaceInset, spaceGroup, spaceInset), s.Gap(spaceTight)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				a.paneModeTabs()
			})
			ui.Text(func() string {
				ps.rev.Get()
				d := a.sig().detail.Get()
				title := strings.TrimSpace(p.title)
				if title == "" && d != nil {
					title = d.Title
				}
				if title == "" {
					title = tr("(无标题)")
				}
				return title
			}).Style(s.FontSize(13.5), s.FontWeight(s.Bold), s.MaxLines(2))

			subFn := func() string {
				ps.rev.Get()
				if p.kind == "pdf" && p.pages > 0 {
					return trf("PDF · 共 %d 页", p.pages)
				}
				if p.kind != "" {
					return previewKindName(p.kind)
				}
				return p.sub
			}
			ui.Show(func() bool { return subFn() != "" }, func() {
				ui.Text(subFn).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})

		ui.Row().Style(s.NoShrink(true), s.Padding(0, spaceInset, spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { ps.rev.Get(); return p.kind == "pdf" && p.pages > 0 }, func() {
				ui.Button(tr("上一页")).Key("pv-prev").
					Disabled(func() bool { ps.rev.Get(); return p.page <= 0 || p.busy }).
					OnClick(func() { a.previewPage(-1) })
				ui.Button(tr("下一页")).Key("pv-next").
					Disabled(func() bool { ps.rev.Get(); return p.page >= p.pages-1 || p.busy }).
					OnClick(func() { a.previewPage(1) })
				ui.Text(func() string {
					ps.rev.Get()
					return trf("第 %d / %d 页", p.page+1, p.pages)
				}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			ui.Spacer()
			ui.PrimaryButton(tr("在标签页打开")).Key("pv-open").
				Disabled(func() bool { ps.rev.Get(); return p.att == 0 }).
				OnClick(func() {
					a.openTab(p.att)
					a.setPreviewMode(0)
				})
		})

		ui.Divider()

		bodyState := func() string {
			ps.rev.Get()
			switch {
			case p.busy:
				return "busy"
			case p.err != "":
				return "err"
			case p.kind == "pdf" && (p.img != nil || p.bmp != nil):
				return "pdf"
			case len(p.text) > 0:
				return "text"
			default:
				return "empty"
			}
		}

		ui.DynamicOn(bodyState, func(st string) {
			switch st {
			case "busy":
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Spinner().Label(tr("正在打开预览…"))
					ui.Text(tr("正在打开预览…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			case "err":
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(spaceInset), s.Gap(spaceGroup)).Children(func() {
					ui.Icon(icons.Get("info")).Style(s.FontSize(20), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string { ps.rev.Get(); return p.err }).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
				})
			case "pdf":
				ui.ScrollView().TrackScroll(p.scrollState()).Style(s.Grow(1), s.Padding(spaceGroup, spacePair, spacePair, spacePair)).Children(func() {
					ui.Column().Style(s.Gap(spaceGroup), s.Width(s.Fill)).Children(func() {
						imgSrc := func() ui.ImageSource {
							ps.rev.Get()
							if p.bmp == nil && p.img != nil {
								p.bmp = ui.NewBitmap(p.img)
							}
							if p.bmp == nil {
								return nil
							}
							return p.bmp
						}
						ratioFn := func() float32 {
							ps.rev.Get()
							if p.bmp == nil && p.img != nil {
								p.bmp = ui.NewBitmap(p.img)
							}
							if p.bmp != nil {
								if bw, bh := p.bmp.Size(); bw > 0 && bh > 0 {
									return float32(bw) / float32(bh)
								}
							}
							return 1
						}
						ui.Image(imgSrc).Fit(ui.Contain).Style(s.Width(s.Fill), s.AspectRatio(ratioFn)).Label(tr("预览页"))
						ui.Text(tr("只读预览，点上面的按钮才在标签页里打开")).
							Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.Width(s.Fill))
					})
				})
			case "text":
				parasFn := func() []string {
					ps.rev.Get()
					return p.text
				}
				ui.ScrollView().TrackScroll(p.scrollState()).Style(s.Grow(1), s.Padding(spaceGroup, spaceInset, spaceInset, spaceInset)).Children(func() {
					ui.Column().Style(s.Gap(spaceGroup), s.Width(s.Fill)).Children(func() {
						ui.Dynamic(func() {
							for _, para := range parasFn() {
								ui.Text(para).Selectable().Style(s.FontSize(12.5), s.LineHeight(1.5))
							}
						})
					})
				})
			default:
				ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(tr("没有可以预览的内容")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}
		})
	})
}

func previewKindName(kind string) string {
	switch kind {
	case "pdf":
		return "PDF"
	case "epub":
		return "EPUB"
	case "snapshot":
		return tr("网页快照")
	case "docx":
		return tr("Word 文档")
	case "markdown":
		return "Markdown"
	}
	return tr("附件")
}

func (a *App) previewPage(delta int) {
	p := &a.pv
	ps := p.sig()
	page := p.page + delta
	if p.pages > 0 {
		page = min(max(page, 0), p.pages-1)
	}
	if page == p.page {
		return
	}
	p.page = page
	p.scrollState().ScrollTo(0, 0)
	p.token++
	token := p.token
	p.busy = true
	p.img = nil
	p.bmp = nil
	p.err = ""
	bumpRev(ps.rev)
	key, err := a.st.ItemKey(p.att)
	if err != nil || key == "" {
		p.busy = false
		bumpRev(ps.rev)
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
				a.pv.bmp = nil
				a.pv.pages = pages
			}
			bumpRev(ps.rev)
		})
	})
}

func (a *App) previewToggle() {
	a.setPreviewMode(1 - a.pv.mode)
}
