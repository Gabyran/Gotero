//go:build mygo_v0_pending

package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	prefReaderLightTheme = "reader.lightTheme"
	prefReaderDarkTheme  = "reader.darkTheme"
)

type readerThemeDef struct {
	id     string
	label  string
	bg, fg [3]uint8
	invert bool
	dark   bool
}

var readerThemeDefs = []readerThemeDef{
	{id: "", label: "原始", bg: [3]uint8{255, 255, 255}, fg: [3]uint8{0, 0, 0}},
	{id: "snow", label: "雪色", bg: [3]uint8{0xEC, 0xEF, 0xF4}, fg: [3]uint8{0x3B, 0x42, 0x52}},
	{id: "sepia", label: "棕褐", bg: [3]uint8{0xF4, 0xEC, 0xD8}, fg: [3]uint8{0x5B, 0x46, 0x36}},
	{id: "dark", label: "深色", bg: [3]uint8{0x24, 0x27, 0x2D}, fg: [3]uint8{0xD9, 0xD7, 0xD1}, dark: true},
	{id: "black", label: "黑色", bg: [3]uint8{0, 0, 0}, fg: [3]uint8{255, 255, 255}, invert: true, dark: true},
}

func readerThemeLookup(id string) (readerThemeDef, bool) {
	for _, t := range readerThemeDefs {
		if t.id == id {
			return t, true
		}
	}
	return readerThemeDef{}, false
}

func (t readerThemeDef) pageTheme() *pdfapi.PageTheme {
	if t.id == "" {
		return nil
	}
	return &pdfapi.PageTheme{Background: t.bg, Foreground: t.fg, InvertImages: t.invert}
}

func (t readerThemeDef) background() ui.Color {
	return ui.RGB(t.bg[0], t.bg[1], t.bg[2])
}

func (r *nativeReader) themePref(key, def string) string {
	if r.opts.ThemePref == nil {
		return def
	}
	return r.opts.ThemePref(key, def)
}

func (r *nativeReader) setThemePref(key, val string) {
	if r.opts.ThemeSet == nil {
		return
	}
	_ = r.opts.ThemeSet(key, val)
}

func (r *nativeReader) currentThemeID(dark bool) string {
	if dark {
		return r.themePref(prefReaderDarkTheme, "dark")
	}
	return r.themePref(prefReaderLightTheme, "")
}

func (r *nativeReader) syncPageTheme(dark bool) {
	if def, ok := paperThemeDef(r.paperID()); ok {
		r.setPageDef(def, dark)
		return
	}
	id := r.currentThemeID(dark)
	if _, ok := r.themeDef(id); !ok {
		id = ""
	}
	r.setPageTheme(id, dark)
}

func (r *nativeReader) setPageTheme(id string, dark bool) {
	def, ok := r.themeDef(id)
	if !ok {
		def = readerThemeDefs[0]
		id = ""
	}
	def.id = id
	r.setPageDef(def, dark)
}

func (r *nativeReader) setPageDef(def readerThemeDef, dark bool) {
	theme := def.pageTheme()
	if r.themeID == def.id && r.pageDark == dark && samePageTheme(r.pageTheme, theme) {
		return
	}
	changed := r.themeID != def.id || !samePageTheme(r.pageTheme, theme)
	r.themeID = def.id
	r.pageDark = dark
	r.pageTheme = theme
	if !changed {
		return
	}
	for k := range r.bmps {
		r.dropBitmap(k)
	}
	r.cache.Drop(nil)
	r.wants = nil
}

func (r *nativeReader) themeBackground() ui.Color {
	if r.pageTheme == nil {
		return ui.RGBA(0, 0, 0, 0.05)
	}
	b := r.pageTheme.Background
	return ui.RGB(b[0], b[1], b[2])
}

func (r *nativeReader) darkPage() bool {
	if r.pageTheme == nil {
		return false
	}
	return luma(r.pageTheme.Background) < luma(r.pageTheme.Foreground)
}

func pageBG(r *nativeReader) ui.Color {
	if r.pageTheme == nil {
		return ui.RGBA(255, 255, 255, 1)
	}
	b := r.pageTheme.Background
	return ui.RGB(b[0], b[1], b[2])
}

func luma(c [3]uint8) float32 {
	return 0.2126*float32(c[0]) + 0.7152*float32(c[1]) + 0.0722*float32(c[2])
}

func lumaColor(c ui.Color) float32 {
	return 0.2126*float32(c.R) + 0.7152*float32(c.G) + 0.0722*float32(c.B)
}

func (r *nativeReader) annotationColor(col string) ui.Color {
	c := ui.Hex(nreader.ColorHex(col))
	if r.darkPage() {
		if l := lumaColor(c) / 255; l < 0.55 {
			t := (0.85 - l) / (0.85 - 0)
			if t > 1 {
				t = 1
			}
			mix := func(v uint8) uint8 {
				return uint8(float32(v) + t*(255-float32(v))*0.8)
			}
			c = ui.RGB(mix(c.R), mix(c.G), mix(c.B))
		}
	}
	return r.annotationContrast(c)
}

func readerThemeLabel(id string) string {
	if t, ok := readerThemeLookup(id); ok {
		return t.label
	}
	return strings.TrimSpace(id)
}
