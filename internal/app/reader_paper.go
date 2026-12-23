package app

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
)

const (
	prefReaderPaper   = "reader.paper"
	paperAuto         = "auto"
	paperCustomPrefix = "custom:"
)

var paperPresets = []readerThemeDef{
	{id: "white", label: "白", bg: [3]uint8{255, 255, 255}, fg: [3]uint8{0, 0, 0}},
	{id: "beige", label: "米黄", bg: [3]uint8{0xF6, 0xEF, 0xD9}, fg: [3]uint8{0x4E, 0x3D, 0x28}},
	{id: "gray", label: "灰", bg: [3]uint8{0xE2, 0xE2, 0xE2}, fg: [3]uint8{0x2C, 0x2C, 0x2C}},
	{id: "night", label: "夜间", bg: [3]uint8{0x1C, 0x20, 0x26}, fg: [3]uint8{0xD6, 0xDD, 0xE8}, dark: true},
}

type paperState struct {
	editing bool
	dark    bool
	doc     bool
	color   style.Color
}

func paperThemeDef(id string) (readerThemeDef, bool) {
	for _, def := range paperPresets {
		if def.id == id {
			return def, true
		}
	}
	if !strings.HasPrefix(id, paperCustomPrefix) {
		return readerThemeDef{}, false
	}
	bg, ok := themeRGB(strings.TrimPrefix(id, paperCustomPrefix))
	if !ok {
		return readerThemeDef{}, false
	}
	fg := [3]uint8{0x1E, 0x1E, 0x1E}
	if luma(bg) < 128 {
		fg = [3]uint8{0xEB, 0xEB, 0xEB}
	}
	return readerThemeDef{id: id, label: "自定义", bg: bg, fg: fg, dark: luma(bg) < luma(fg)}, true
}

func paperTheme(id string) *pdfapi.PageTheme {
	def, ok := paperThemeDef(id)
	if !ok {
		return nil
	}
	return def.pageTheme()
}

func paperFromState(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var st struct {
		Paper string `json:"paper"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return ""
	}
	if _, ok := paperThemeDef(st.Paper); !ok {
		return ""
	}
	return st.Paper
}

func paperIDForTheme(id string) string {
	switch id {
	case "sepia":
		return "beige"
	case "dark", "black", "snow":
		return "night"
	default:
		return "white"
	}
}

func (r *nativeReader) paperID() string {
	if r.paperDoc != "" {
		return r.paperDoc
	}
	return r.themePref(prefReaderPaper, paperAuto)
}

func (r *nativeReader) paperDocOn() bool { return r.paperDoc != "" }

func (r *nativeReader) setPaper(id string, doc bool, dark bool) {
	if doc {
		r.paperDoc = id
	} else {
		r.paperDoc = ""
		r.setThemePref(prefReaderPaper, id)
	}
	r.saveState()
	r.syncPageTheme(dark)
}

func (r *nativeReader) togglePaperDoc(on bool, dark bool) {
	if on {
		id := r.paperID()
		if _, ok := paperThemeDef(id); !ok {
			id = paperIDForTheme(r.themeID)
		}
		r.paperDoc = id
	} else {
		r.paperDoc = ""
	}
	r.saveState()
	r.syncPageTheme(dark)
}

var (
	paperSwatchLook   = style.Of(style.Width(48), style.Height(30), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
	paperSwatchOnLook = style.Of(style.BorderWidth(2), style.BorderColor(style.Palette.Accent))
)

func (r *nativeReader) paperRow(dark bool) {
	sg := r.sig()
	cur := func() string {
		sg.rev.Get()
		return r.paperID()
	}
	ui.Text(tr("纸张颜色")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	ui.Row().Style(style.Width(260), style.Wrap(true), style.Gap(spaceGroup)).Children(func() {
		for _, def := range paperPresets {
			on := func() bool { return cur() == def.id }
			label := tr(def.label)
			ui.ButtonBase().Key("paper-"+def.id).
				Style(paperSwatchLook, style.Background(style.RGB(def.bg[0], def.bg[1], def.bg[2])), style.When(on, paperSwatchOnLook)).
				Focusable().Label(label).Tooltip(label).
				Children(func() {
					ui.Text(label).Style(style.FontSize(11), style.TextColor(style.RGB(def.fg[0], def.fg[1], def.fg[2])))
				}).
				OnClick(r.do(func() { r.setPaper(def.id, r.paperDocOn(), dark) }))
		}
		edit := r.do(func() { r.openPaperEditor(dark, r.paperID()) })
		ui.Show(func() bool { return strings.HasPrefix(cur(), paperCustomPrefix) }, func() {
			ui.PrimaryButton(tr("自定义…")).Key("paper-custom").Label(tr("自定义背景色")).Tooltip(tr("自定义背景色")).OnClick(edit)
		}, func() {
			ui.Button(tr("自定义…")).Key("paper-custom").Label(tr("自定义背景色")).Tooltip(tr("自定义背景色")).OnClick(edit)
		})
	})
	doc := ui.NewSignal(r.paperDocOn())
	ui.Watch(func() bool {
		sg.rev.Get()
		return r.paperDocOn()
	}, func(on, _ bool) { doc.Set(on) })
	ui.Checkbox(doc, tr("这篇文档单独设置")).Style(style.FontSize(11)).Label(tr("这篇文档单独设置纸张颜色")).
		OnChange(r.do(func() { r.togglePaperDoc(doc.Peek(), dark) }))
}

func (r *nativeReader) openPaperEditor(dark bool, cur string) {
	s := &r.paper
	r.themes.open = false
	s.dark = dark
	s.doc = r.paperDocOn()
	s.color = style.RGB(255, 255, 255)
	if def, ok := paperThemeDef(cur); ok {
		s.color = style.RGB(def.bg[0], def.bg[1], def.bg[2])
	}
	s.editing = true
}

func (r *nativeReader) paperColorDialog() {
	p := &r.paper
	editing := bind(r, &p.editing)
	color := bind(r, &p.color)
	marginModal(editing, func() {
		ui.Column().Style(style.Width(280), style.Gap(spacePair)).Children(func() {
			ui.Text(tr("挑一个纸张底色")).Style(style.FontSize(12))
			ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
				ui.Text(tr("背景色："))
				ui.ColorWell(color).Label(tr("纸张背景色"))
			})
			ui.Text(tr("文字颜色会按底色自动配成深色或浅色。")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(spaceGroup), style.Justify(style.End)).Children(func() {
				ui.Button(tr("取消")).OnClick(r.do(func() { p.editing = false }))
				ui.PrimaryButton(tr("应用")).OnClick(r.do(func() {
					id := paperCustomPrefix + themeHex(themeRGBOf(p.color))
					p.editing = false
					r.setPaper(id, p.doc, p.dark)
				}))
			})
		})
	})
}

func (r *nativeReader) annotationContrast(c style.Color) style.Color {
	bg := pageBG(r)
	if contrastRatio(c, bg) >= 1.4 {
		return c
	}
	for i := 1; i <= 6; i++ {
		if d := scaleRGB(c, 1-0.16*float32(i)); contrastRatio(d, bg) >= 1.4 {
			return d
		}
		if d := scaleRGB(c, 1+0.16*float32(i)); contrastRatio(d, bg) >= 1.4 {
			return d
		}
	}
	return c
}

func scaleRGB(c style.Color, f float32) style.Color {
	clamp := func(v float32) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return style.RGB(clamp(float32(c.R)*f), clamp(float32(c.G)*f), clamp(float32(c.B)*f))
}

func contrastRatio(a, b style.Color) float32 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relLuminance(c style.Color) float32 {
	lin := func(v uint8) float32 {
		x := float32(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return float32(math.Pow((float64(x)+0.055)/1.055, 2.4))
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}
