package app

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"slices"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	imageThumbMaxH   = 200
	imageThumbWidth  = 222
	imageThumbMax    = 24
	imageThumbAhead  = 4
	imageThumbWorker = 4
)

type imageReadStore interface {
	AnnotationImage(ctx context.Context, key string) ([]byte, error)
}

type thumbKey struct {
	key string
	sig string
}

type thumbEntry struct {
	bmp  *ui.Bitmap
	used int64
}

type imageThumbs struct {
	mu      sync.Mutex
	entries map[thumbKey]*thumbEntry
	sizes   map[thumbKey][2]int
	order   []nreader.Annotation
	pending map[thumbKey]bool
	failed  map[thumbKey]bool
	widths  map[string]float32
	seq     int64
	closed  bool
	wg      sync.WaitGroup
	sem     chan struct{}
	notify  func()
}

func thumbSig(rects []pdfapi.Rect) string {
	if len(rects) == 0 {
		return ""
	}
	r := rects[0]
	return fmt.Sprintf("%.2f,%.2f,%.2f,%.2f", r.X0, r.Y0, r.X1, r.Y1)
}

func fitThumbSize(w, h, availW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 || availW <= 0 || maxH <= 0 {
		return 0, 0
	}
	outW := availW
	outH := outW * h / w
	if outH > maxH {
		outH = maxH
		outW = outH * w / h
	}
	return outW, outH
}

func (t *imageThumbs) get(k thumbKey) (*ui.Bitmap, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e := t.entries[k]
	if e == nil {
		return nil, false
	}
	return e.bmp, true
}

func (t *imageThumbs) begin(k thumbKey) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e := t.entries[k]; e != nil {
		t.seq++
		e.used = t.seq
		return false
	}
	if t.closed || t.pending[k] || t.failed[k] {
		return false
	}
	if t.pending == nil {
		t.pending = map[thumbKey]bool{}
	}
	t.pending[k] = true
	return true
}

func (t *imageThumbs) setClosed(closed bool) {
	t.mu.Lock()
	t.closed = closed
	t.mu.Unlock()
}

func (t *imageThumbs) isClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

func (t *imageThumbs) setNotify(fn func()) {
	t.mu.Lock()
	t.notify = fn
	t.mu.Unlock()
}

func (t *imageThumbs) fireNotify() {
	t.mu.Lock()
	fn := t.notify
	t.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (t *imageThumbs) cancel(k thumbKey) {
	t.mu.Lock()
	delete(t.pending, k)
	t.mu.Unlock()
}

func (t *imageThumbs) semaphore() chan struct{} {
	t.mu.Lock()
	if t.sem == nil {
		t.sem = make(chan struct{}, imageThumbWorker)
	}
	sem := t.sem
	t.mu.Unlock()
	return sem
}

func (t *imageThumbs) wait() {
	t.wg.Wait()
}

func (t *imageThumbs) put(k thumbKey, bmp *ui.Bitmap) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.entries == nil {
		t.entries = map[thumbKey]*thumbEntry{}
	}
	delete(t.pending, k)
	delete(t.failed, k)
	if t.sizes == nil {
		t.sizes = map[thumbKey][2]int{}
	}
	w, h := bmp.Size()
	t.sizes[k] = [2]int{w, h}
	t.seq++
	t.entries[k] = &thumbEntry{bmp: bmp, used: t.seq}
	for len(t.entries) > imageThumbMax {
		var old thumbKey
		var used int64
		first := true
		for key, e := range t.entries {
			if first || e.used < used {
				old, used, first = key, e.used, false
			}
		}
		delete(t.entries, old)
	}
}

func (t *imageThumbs) fail(k thumbKey) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.pending, k)
	if t.failed == nil {
		t.failed = map[thumbKey]bool{}
	}
	t.failed[k] = true
}

func (t *imageThumbs) size(k thumbKey) (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.sizes[k][0], t.sizes[k][1]
}

func (t *imageThumbs) len() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}

func (t *imageThumbs) width(key string) float32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.widths[key]; w > 0 {
		return w
	}
	return imageThumbWidth
}

func (t *imageThumbs) setWidth(key string, w float32) {
	if w <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.widths == nil {
		t.widths = map[string]float32{}
	}
	t.widths[key] = w
}

func (r *nativeReader) thumbBitmap(a nreader.Annotation) (*ui.Bitmap, bool) {
	if len(a.Rects) == 0 {
		return nil, false
	}
	return r.imgThumbs.get(thumbKey{key: a.Key, sig: thumbSig(a.Rects)})
}

func (r *nativeReader) thumbVisible(a nreader.Annotation) {
	if len(a.Rects) == 0 || r.doc == nil || r.imgThumbs.isClosed() {
		return
	}
	k := thumbKey{key: a.Key, sig: thumbSig(a.Rects)}
	if r.imgThumbs.begin(k) {
		page, rect := a.Page, a.Rects[0]
		r.imgThumbs.wg.Add(1)
		go r.loadThumb(k, page, rect)
	}
}

func (r *nativeReader) thumbPreload(key string) {
	list := r.imgThumbs.order
	i := slices.IndexFunc(list, func(a nreader.Annotation) bool { return a.Key == key })
	if i < 0 {
		return
	}
	for d := 1; d <= imageThumbAhead; d++ {
		if i+d < len(list) {
			r.thumbVisible(list[i+d])
		}
		if i-d >= 0 {
			r.thumbVisible(list[i-d])
		}
	}
}

func (r *nativeReader) loadThumb(k thumbKey, page int, rect pdfapi.Rect) {
	defer r.imgThumbs.wg.Done()
	if r.imgThumbs.isClosed() || r.doc == nil {
		r.imgThumbs.cancel(k)
		return
	}
	sem := r.imgThumbs.semaphore()
	sem <- struct{}{}
	defer func() { <-sem }()
	if r.imgThumbs.isClosed() || r.doc == nil {
		r.imgThumbs.cancel(k)
		return
	}
	data, err := r.thumbData(k.key, page, rect)
	if err == nil && len(data) > 0 {
		if bmp, derr := ui.DecodeBitmap(data); derr == nil {
			r.imgThumbs.put(k, bmp)
			r.imgThumbs.fireNotify()
			if r.onResult != nil {
				r.onResult()
			}
			return
		}
	}
	r.imgThumbs.fail(k)
	r.imgThumbs.fireNotify()
	if r.onResult != nil {
		r.onResult()
	}
}

func (r *nativeReader) thumbData(key string, page int, rect pdfapi.Rect) ([]byte, error) {
	if is, ok := r.opts.Store.(imageReadStore); ok {
		if b, err := is.AnnotationImage(context.Background(), key); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	img, err := pdfapi.RenderTo(context.Background(), r.doc, pdfapi.RenderRequest{Page: page, Scale: 2, Area: rect})
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	if !r.opts.ReadOnly {
		if is, ok := r.opts.Store.(imageStore); ok {
			_ = is.SaveAnnotationImage(context.Background(), key, buf.Bytes())
		}
	}
	return buf.Bytes(), nil
}

func (r *nativeReader) imageThumbCard(a nreader.Annotation) {
	sg := r.wp3bSigs()
	c := ui.Current()
	r.imgThumbs.setNotify(func() {
		c.Post(func() {
			bumpRev(sg.thumbRev)
			r.wp3bBump()
		})
	})
	wrap := ui.Box().Label("图片批注缩略图区")
	shown := wrap.InView(ui.InViewOptions{})
	wrap.DrawOver(func(_ *ui.Painter, rect ui.Rect) {
		r.imgThumbs.setWidth(a.Key, rect.W)
		if shown.Peek() {
			r.thumbVisible(a)
		}
	})
	ui.Effect(func() {
		if shown.Get() {
			r.thumbVisible(a)
			r.thumbPreload(a.Key)
		}
	})
	wrap.Children(func() {
		ui.Dynamic(func() {
			sg.thumbRev.Get()
			sg.rev.Get()
			if bmp, ok := r.thumbBitmap(a); ok {
				bw, bh := bmp.Size()
				iw, ih := fitThumbSize(float32(bw), float32(bh), r.imgThumbs.width(a.Key), imageThumbMaxH)
				if iw > 0 {
					ui.Image(bmp).Fit(ui.Contain).Label("图片批注缩略图").Style(s.Width(iw), s.Height(ih))
					return
				}
			}
			height := float32(80)
			bw, bh := r.imgThumbs.size(thumbKey{key: a.Key, sig: thumbSig(a.Rects)})
			if _, h := fitThumbSize(float32(bw), float32(bh), r.imgThumbs.width(a.Key), imageThumbMaxH); h > 0 {
				height = h
			}
			ui.Box().Label("图片生成中").Style(
				s.Height(height), s.Radius(4), s.Background(s.Palette.SurfaceHover),
			).Children(func() {
				ui.Text("正在生成图片…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}
