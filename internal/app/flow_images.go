//go:build mygo_v0_pending

package app

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/bmp"
	"golang.org/x/image/webp"
	"gotero/internal/flowdoc"
)

const defaultImageCacheMB = 64

func (r *flowReader) imageCacheLimit() int64 {
	mb := prefInt(r.pref("reader.imageCacheMB", ""), defaultImageCacheMB)
	if mb <= 0 {
		mb = defaultImageCacheMB
	}
	return int64(mb) << 20
}

func decodeFlowImage(data []byte) (image.Image, bool) {
	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		return img, true
	}
	if img, err := webp.Decode(bytes.NewReader(data)); err == nil {
		return img, true
	}
	if img, err := bmp.Decode(bytes.NewReader(data)); err == nil {
		return img, true
	}
	return nil, false
}

func (r *flowReader) srcIsSVG(src string) bool {
	s := strings.ToLower(src)
	return strings.Contains(s, ".svg") || strings.HasPrefix(s, "data:image/svg")
}

func (r *flowReader) imageInfo(ch *flowChapter, src string) *flowdoc.Image {
	if ch == nil || ch.doc == nil || src == "" {
		return nil
	}
	if ch.imgIndex == nil {
		ch.imgIndex = map[string]*flowdoc.Image{}
		for _, img := range ch.doc.Images() {
			ch.imgIndex[img.Src] = img
		}
	}
	return ch.imgIndex[src]
}

func (r *flowReader) imageData(ch *flowChapter, src string) ([]byte, bool) {
	if strings.HasPrefix(src, "data:") {
		if i := strings.IndexByte(src, ','); i > 0 {
			meta, payload := src[5:i], src[i+1:]
			if strings.Contains(meta, ";base64") {
				if data, err := base64.StdEncoding.DecodeString(payload); err == nil {
					return data, true
				}
			} else if data, err := url.QueryUnescape(payload); err == nil {
				return []byte(data), true
			}
		}
		return nil, false
	}
	if r.kind == flowEPUB && r.book != nil && ch != nil {
		if data, err := r.book.ReadFile(r.book.Resolve(ch.href, src)); err == nil {
			return data, true
		}
	}
	if r.res != nil {
		if data, err := r.res(src); err == nil {
			return data, true
		}
	}
	return nil, false
}

func (r *flowReader) imageFor(ch *flowChapter, src, alt string) *flowImage {
	if src == "" {
		return nil
	}
	r.imgsMu.Lock()
	if img, ok := r.imgs[src]; ok {
		r.imageUse++
		img.used = r.imageUse
		if img.decoded != nil && img.bmp == nil {
			b := img.decoded
			if bmpImg := ui.NewBitmap(b); bmpImg != nil {
				img.bmp = bmpImg
				r.trackImageLocked(img)
			}
		}
		r.imgsMu.Unlock()
		return img
	}
	info := r.imageInfo(ch, src)
	img := &flowImage{src: src, w: 0, h: 0}
	if info != nil && info.Width > 0 && info.Height > 0 {
		img.w, img.h = float32(info.Width), float32(info.Height)
	}
	if img.w <= 0 || img.h <= 0 {
		w := min(r.columnWidth()*0.6, 480)
		img.w, img.h = w, w*0.75
	}
	r.imageUse++
	img.used = r.imageUse
	img.decoding = true
	r.imgs[src] = img
	r.imgsMu.Unlock()

	go func() {
		if r.resImg != nil {
			decoded, err := r.resImg(src)
			r.imgsMu.Lock()
			img.decoding = false
			if err != nil || decoded == nil {
				img.failed = true
				r.imgsMu.Unlock()
				r.wake()
				return
			}
			bounds := decoded.Bounds()
			img.decoded = decoded
			img.nativeW, img.nativeH = bounds.Dx(), bounds.Dy()
			r.imgsMu.Unlock()
			r.wake()
			return
		}
		data, ok := r.imageData(ch, src)
		if !ok {
			r.imgsMu.Lock()
			img.failed = true
			img.decoding = false
			r.imgsMu.Unlock()
			r.wake()
			return
		}
		decoded, ok := decodeFlowImage(data)
		r.imgsMu.Lock()
		img.decoding = false
		if !ok {
			img.failed = true
			r.imgsMu.Unlock()
			r.wake()
			return
		}
		bounds := decoded.Bounds()
		img.decoded = decoded
		img.nativeW, img.nativeH = bounds.Dx(), bounds.Dy()
		r.imgsMu.Unlock()
		r.wake()
	}()
	return img
}

func (r *flowReader) trackImageLocked(img *flowImage) {
	if img.nativeW <= 0 || img.nativeH <= 0 {
		return
	}
	r.imageBytes += int64(img.nativeW) * int64(img.nativeH) * 4
	limit := r.imageCacheLimit()
	for r.imageBytes > limit {
		var oldest *flowImage
		for _, other := range r.imgs {
			if other == img || other.bmp == nil {
				continue
			}
			if oldest == nil || other.used < oldest.used {
				oldest = other
			}
		}
		if oldest == nil {
			break
		}
		r.imageBytes -= int64(oldest.nativeW) * int64(oldest.nativeH) * 4
		oldest.bmp = nil
		oldest.decoded = nil
	}
}

func (r *flowReader) closeImages() {
	r.imgsMu.Lock()
	r.imgs = map[string]*flowImage{}
	r.imageBytes = 0
	r.imgsMu.Unlock()
}
