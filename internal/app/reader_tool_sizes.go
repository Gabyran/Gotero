//go:build mygo_v0_pending

package app

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const (
	prefInkSize    = "reader.ink.size"
	prefEraserSize = "reader.eraser.size"
	prefTextSize   = "reader.text.size"

	defaultInkSize    = 2
	defaultEraserSize = 16
	minInkSize        = 0.2
	maxInkSize        = 25
	inkSizeStep       = 0.2
)

type readerToolSizes struct {
	ink    float32
	eraser float32
	text   float32
}

func (r *nativeReader) toolPref(key, def string) string {
	if r.opts.ThemePref == nil {
		return def
	}
	return r.opts.ThemePref(key, def)
}

func (r *nativeReader) setToolPref(key, val string) {
	if r.opts.ThemeSet == nil {
		return
	}
	_ = r.opts.ThemeSet(key, val)
}

func prefSize(raw string, def, lo, hi float32) float32 {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 32)
	if err != nil || v <= 0 {
		return def
	}
	return clampF(float32(v), lo, hi)
}

func formatSize(v float32) string {
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

func snapSize(v, lo, hi, step float32) float32 {
	if step <= 0 {
		return clampF(v, lo, hi)
	}
	n := math.Round(float64(v-lo) / float64(step))
	snapped := math.Round((float64(lo)+n*float64(step))*1000) / 1000
	return clampF(float32(snapped), lo, hi)
}

func (r *nativeReader) loadToolSizes() {
	r.sizes = readerToolSizes{
		ink:    prefSize(r.toolPref(prefInkSize, ""), defaultInkSize, minInkSize, maxInkSize),
		eraser: prefSize(r.toolPref(prefEraserSize, ""), defaultEraserSize, minInkSize, maxInkSize),
		text:   prefSize(r.toolPref(prefTextSize, ""), textToolFontSize, textFontSizeMin, textFontSizeMax),
	}
}

func (r *nativeReader) inkWidthDefault() float32 {
	if r.sizes.ink > 0 {
		return r.sizes.ink
	}
	return defaultInkSize
}

func (r *nativeReader) eraserWidth() float32 {
	if r.sizes.eraser > 0 {
		return r.sizes.eraser
	}
	return defaultEraserSize
}

func (r *nativeReader) eraserRadius() float32 {
	return max(0.5, r.eraserWidth()/2)
}

func (r *nativeReader) textSizeDefault() float32 {
	if r.sizes.text > 0 {
		return r.sizes.text
	}
	return textToolFontSize
}

func (r *nativeReader) setInkSize(v float32) {
	v = snapSize(v, minInkSize, maxInkSize, inkSizeStep)
	if r.sizes.ink == v {
		return
	}
	r.sizes.ink = v
	r.setToolPref(prefInkSize, formatSize(v))
	r.status = "墨迹粗细 " + formatSize(v)
}

func (r *nativeReader) setEraserSize(v float32) {
	v = snapSize(v, minInkSize, maxInkSize, inkSizeStep)
	if r.sizes.eraser == v {
		return
	}
	r.sizes.eraser = v
	r.setToolPref(prefEraserSize, formatSize(v))
	r.status = "橡皮大小 " + formatSize(v)
}

func (r *nativeReader) setTextSizeDefault(v float32) {
	v = clampF(v, textFontSizeMin, textFontSizeMax)
	if r.sizes.text == v {
		return
	}
	r.sizes.text = v
	r.setToolPref(prefTextSize, formatSize(v))
	r.status = "字号 " + formatSize(v)
}

func inkPositionWidth(a nreader.Annotation, pageH, width float32) []byte {
	ip := nreader.InkPosition{PageIndex: a.Page, Width: float64(width), Paths: make([][]float64, 0, len(a.Paths))}
	for _, path := range a.Paths {
		flat := make([]float64, 0, len(path)*2)
		for _, p := range path {
			flat = append(flat, roundCoord(p.X), roundCoord(pageH-p.Y))
		}
		ip.Paths = append(ip.Paths, flat)
	}
	raw, _ := json.Marshal(ip)
	return raw
}

func (r *nativeReader) setInkWidth(key string, width float32) {
	width = snapSize(width, minInkSize, maxInkSize, inkSizeStep)
	for i := range r.annots {
		a := &r.annots[i]
		if a.Key != key {
			continue
		}
		if a.External || r.opts.ReadOnly || len(a.Paths) == 0 {
			return
		}
		if inkWidthPoints(*a) == width {
			return
		}
		a.Position = string(inkPositionWidth(*a, r.pageH(a.Page), width))
		a.DateModified = isoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
				r.status = "保存墨迹粗细失败：" + err.Error()
				return
			}
		}
		r.invalidatePage(a.Page)
		r.status = "墨迹粗细已改为 " + formatSize(width)
		return
	}
}

func textFontSizeIndex(size float32) int {
	best, diff := 0, float32(math.MaxFloat32)
	for i, v := range textFontSizes {
		if d := float32(math.Abs(float64(v - size))); d < diff {
			best, diff = i, d
		}
	}
	return best
}

type toolSizeTarget struct {
	label string
	name  string
	value float32
	sizes []float32
	lo    float32
	hi    float32
	step  float32
	apply func(float32)
}

func (r *nativeReader) toolSizeTarget() (toolSizeTarget, bool) {
	switch r.tool {
	case toolInk:
		return toolSizeTarget{label: "粗细", name: "墨迹粗细", value: r.inkWidthDefault(),
			lo: minInkSize, hi: maxInkSize, step: inkSizeStep, apply: r.setInkSize}, true
	case toolEraser:
		return toolSizeTarget{label: "橡皮大小", name: "橡皮大小", value: r.eraserWidth(),
			lo: minInkSize, hi: maxInkSize, step: inkSizeStep, apply: r.setEraserSize}, true
	case toolText:
		return toolSizeTarget{label: "字号", name: "文字批注字号", value: r.textSizeDefault(),
			sizes: textFontSizes, apply: r.setTextSizeDefault}, true
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || !r.editable(a) {
		return toolSizeTarget{}, false
	}
	switch a.Type {
	case nreader.TypeInk:
		key := a.Key
		return toolSizeTarget{label: "粗细", name: "墨迹粗细", value: inkWidthPoints(a),
			lo: minInkSize, hi: maxInkSize, step: inkSizeStep, apply: func(v float32) { r.setInkWidth(key, v) }}, true
	case nreader.TypeText:
		key := a.Key
		return toolSizeTarget{label: "字号", name: "文字批注字号", value: textFontSize(a),
			sizes: textFontSizes, apply: func(v float32) { r.setTextFontSize(key, v) }}, true
	}
	return toolSizeTarget{}, false
}

const (
	toolSizeOverlayX = 10
	toolSizeOverlayY = 10
	toolSizeOverlayW = 240
	toolSizeOverlayH = 32
)

func (r *nativeReader) sizeOverlayRect() (ui.Rect, bool) {
	if _, ok := r.toolSizeTarget(); !ok {
		return ui.Rect{}, false
	}
	return ui.Rect{X: toolSizeOverlayX, Y: toolSizeOverlayY, W: toolSizeOverlayW, H: toolSizeOverlayH}, true
}

func (r *nativeReader) overSizeOverlay(x, y float32) bool {
	r2, ok := r.sizeOverlayRect()
	return ok && x >= r2.X && x < r2.X+r2.W && y >= r2.Y && y < r2.Y+r2.H
}

func (r *nativeReader) toolSizeOverlay(c *ui.Context) {
	tg, ok := r.toolSizeTarget()
	if !ok {
		return
	}
	t := c.Theme()
	ui.Row(c).Absolute().Left(toolSizeOverlayX).Top(toolSizeOverlayY).Width(toolSizeOverlayW).Height(toolSizeOverlayH).
		Padding(0, 10).Gap(8).Radius(8).
		Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Label("批注大小工具条").Children(func() {
		ui.Text(c, tg.label).FontSize(11).TextColor(t.TextMuted)
		if len(tg.sizes) > 0 {
			r.textSizeSlider(c, tg)
		} else {
			r.sizeSlider(c, tg)
		}
		ui.Text(c, formatSize(tg.value)).FontSize(11).TextColor(t.TextMuted).Width(30)
	})
}

func (r *nativeReader) sizeSlider(c *ui.Context, tg toolSizeTarget) {
	val := float64(tg.value)
	s := ui.StepSlider(c, &val, float64(tg.lo), float64(tg.hi), float64(tg.step)).Width(120).Label(tg.name)
	if s.Changed() {
		tg.apply(float32(val))
	}
}

func (r *nativeReader) textSizeSlider(c *ui.Context, tg toolSizeTarget) {
	top := float64(len(tg.sizes) - 1)
	idx := float64(textFontSizeIndex(tg.value))
	s := ui.StepSlider(c, &idx, 0, top, 1).Width(120).Label(tg.name)
	if s.Changed() {
		tg.apply(tg.sizes[clampInt(int(math.Round(idx)), 0, len(tg.sizes)-1)])
	}
}
