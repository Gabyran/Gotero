package app

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const (
	prefInkSize    = "reader.ink.size"
	prefEraserSize = "reader.eraser.size"
	prefTextSize   = "reader.text.size"

	defaultInkSize    = 0.5
	minInkSize        = 0.1
	maxInkSize        = 1
	inkSizeStep       = 0.1
	defaultEraserSize = 16
	minEraserSize     = 0.2
	maxEraserSize     = 25
	eraserSizeStep    = 0.2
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
	return wp3bClampF(float32(v), lo, hi)
}

func formatSize(v float32) string {
	return strconv.FormatFloat(float64(v), 'f', -1, 32)
}

func snapSize(v, lo, hi, step float32) float32 {
	if step <= 0 {
		return wp3bClampF(v, lo, hi)
	}
	n := math.Round(float64(v-lo) / float64(step))
	snapped := math.Round((float64(lo)+n*float64(step))*1000) / 1000
	return wp3bClampF(float32(snapped), lo, hi)
}

func (r *nativeReader) loadToolSizes() {
	r.sizes = readerToolSizes{
		ink:    prefSize(r.toolPref(prefInkSize, ""), defaultInkSize, minInkSize, maxInkSize),
		eraser: prefSize(r.toolPref(prefEraserSize, ""), defaultEraserSize, minEraserSize, maxEraserSize),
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
	r.wp3bBump()
}

func (r *nativeReader) setEraserSize(v float32) {
	v = snapSize(v, minEraserSize, maxEraserSize, eraserSizeStep)
	if r.sizes.eraser == v {
		return
	}
	r.sizes.eraser = v
	r.setToolPref(prefEraserSize, formatSize(v))
	r.status = "橡皮大小 " + formatSize(v)
	r.wp3bBump()
}

func (r *nativeReader) setTextSizeDefault(v float32) {
	v = wp3bClampF(v, textFontSizeMin, textFontSizeMax)
	if r.sizes.text == v {
		return
	}
	r.sizes.text = v
	r.setToolPref(prefTextSize, formatSize(v))
	r.status = "字号 " + formatSize(v)
	r.wp3bBump()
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
		a.DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(*a)); err != nil {
				r.status = "保存墨迹粗细失败：" + err.Error()
				r.wp3bBump()
				return
			}
		}
		r.status = "墨迹粗细已改为 " + formatSize(width)
		r.wp3bBump()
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
	id    string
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
		return toolSizeTarget{id: "tool:ink", label: "粗细", name: "墨迹粗细", value: r.inkWidthDefault(),
			lo: minInkSize, hi: maxInkSize, step: inkSizeStep, apply: r.setInkSize}, true
	case toolEraser:
		return toolSizeTarget{id: "tool:eraser", label: "橡皮大小", name: "橡皮大小", value: r.eraserWidth(),
			lo: minEraserSize, hi: maxEraserSize, step: eraserSizeStep, apply: r.setEraserSize}, true
	case toolText:
		return toolSizeTarget{id: "tool:text", label: "字号", name: "文字批注字号", value: r.textSizeDefault(),
			sizes: textFontSizes, apply: r.setTextSizeDefault}, true
	}
	a, ok := r.annotationByKey(r.active)
	if !ok || !r.wp3bEditable(a) {
		return toolSizeTarget{}, false
	}
	switch a.Type {
	case nreader.TypeInk:
		key := a.Key
		return toolSizeTarget{id: "annot:ink:" + key, label: "粗细", name: "墨迹粗细", value: inkWidthPoints(a),
			lo: minInkSize, hi: maxInkSize, step: inkSizeStep, apply: func(v float32) { r.setInkWidth(key, v) }}, true
	case nreader.TypeText:
		key := a.Key
		return toolSizeTarget{id: "annot:text:" + key, label: "字号", name: "文字批注字号", value: textFontSize(a),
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

func (r *nativeReader) toolSizeOverlay() {
	sg := r.wp3bSigs()
	ui.DynamicOn(func() string {
		sg.rev.Get()
		tg, ok := r.toolSizeTarget()
		if !ok {
			return ""
		}
		return tg.id
	}, func(id string) {
		if id == "" {
			return
		}
		tg, ok := r.toolSizeTarget()
		if !ok {
			return
		}
		ui.Row().Label("批注大小工具条").Style(
			s.Position(s.Absolute),
			s.Left(toolSizeOverlayX), s.Top(toolSizeOverlayY),
			s.Width(toolSizeOverlayW), s.Height(toolSizeOverlayH),
			s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(8),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Align(s.Center),
		).Children(func() {
			ui.Text(tg.label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			if len(tg.sizes) > 0 {
				r.textSizeSlider(tg)
			} else {
				r.sizeSlider(tg)
			}
			ui.Text(func() string {
				sg.rev.Get()
				cur, ok := r.toolSizeTarget()
				if !ok {
					return formatSize(tg.value)
				}
				return formatSize(cur.value)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(30))
		})
	})
}

func (r *nativeReader) sizeSlider(tg toolSizeTarget) {
	valSig := ui.NewSignal(float64(tg.value))
	ui.Watch(valSig.Get, func(v float64, _ float64) {
		tg.apply(float32(v))
	})
	ui.StepSlider(valSig, float64(tg.lo), float64(tg.hi), float64(tg.step)).
		Label(tg.name).
		Style(s.Width(120))
}

func (r *nativeReader) textSizeSlider(tg toolSizeTarget) {
	top := float64(len(tg.sizes) - 1)
	idxSig := ui.NewSignal(float64(textFontSizeIndex(tg.value)))
	ui.Watch(idxSig.Get, func(idx float64, _ float64) {
		tg.apply(tg.sizes[clampInt(int(math.Round(idx)), 0, len(tg.sizes)-1)])
	})
	ui.StepSlider(idxSig, 0, top, 1).
		Label(tg.name).
		Style(s.Width(120))
}
