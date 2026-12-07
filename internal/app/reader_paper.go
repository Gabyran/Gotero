//go:build mygo_v0_pending

package app

import (
	"encoding/json"
	"math"
	"strings"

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
	color   ui.Color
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

func (r *nativeReader) paperRow(c *ui.Context, dark bool) {
	t := c.Theme()
	cur := r.paperID()
	ui.Text(c, "纸张颜色").FontSize(11).TextColor(t.TextMuted)
	ui.Row(c).Width(260).Wrap().Gap(6).Children(func() {
		for _, def := range paperPresets {
			b := ui.ButtonBase(c).Key("paper-"+def.id).Size(48, 30).Radius(6).Focusable().
				Label(def.label).Tooltip(def.label).Background(ui.RGB(def.bg[0], def.bg[1], def.bg[2]))
			if cur == def.id {
				b.Border(2, t.Accent)
			} else {
				b.Border(1, t.Border)
			}
			b.Children(func() {
				ui.Text(c, def.label).FontSize(11).TextColor(ui.RGB(def.fg[0], def.fg[1], def.fg[2]))
			})
			id := def.id
			if b.Clicked() {
				r.setPaper(id, r.paperDocOn(), dark)
			}
		}
		custom := ui.Button(c.Key("paper-custom"), "自定义…").Label("自定义背景色").Tooltip("自定义背景色")
		if strings.HasPrefix(cur, paperCustomPrefix) {
			custom = ui.PrimaryButton(c.Key("paper-custom"), "自定义…").Label("自定义背景色").Tooltip("自定义背景色")
		}
		if custom.Clicked() {
			r.openPaperEditor(dark, cur)
		}
	})
	on := r.paperDocOn()
	if ui.Checkbox(c, &on, "这篇文档单独设置").FontSize(11).Label("这篇文档单独设置纸张颜色").Changed() {
		r.togglePaperDoc(on, dark)
	}
}

func (r *nativeReader) openPaperEditor(dark bool, cur string) {
	s := &r.paper
	r.themes.open = false
	s.dark = dark
	s.doc = r.paperDocOn()
	s.color = ui.RGB(255, 255, 255)
	if def, ok := paperThemeDef(cur); ok {
		s.color = ui.RGB(def.bg[0], def.bg[1], def.bg[2])
	}
	s.editing = true
}

func (r *nativeReader) paperColorDialog(c *ui.Context) {
	s := &r.paper
	if !s.editing {
		return
	}
	marginModal(c, &s.editing, func() {
		ui.Column(c).Width(280).Gap(10).Children(func() {
			ui.Text(c, "挑一个纸张底色").FontSize(12)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "背景色：")
				ui.ColorWell(c, &s.color).Label("纸张背景色")
			})
			ui.Text(c, "文字颜色会按底色自动配成深色或浅色。").FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					s.editing = false
				}
				if ui.PrimaryButton(c, "应用").Clicked() {
					id := paperCustomPrefix + themeHex(themeRGBOf(s.color))
					s.editing = false
					r.setPaper(id, s.doc, s.dark)
				}
			})
		})
	})
}

func (r *nativeReader) annotationContrast(c ui.Color) ui.Color {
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

func scaleRGB(c ui.Color, f float32) ui.Color {
	clamp := func(v float32) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v + 0.5)
	}
	return ui.RGB(clamp(float32(c.R)*f), clamp(float32(c.G)*f), clamp(float32(c.B)*f))
}

func contrastRatio(a, b ui.Color) float32 {
	la, lb := relLuminance(a), relLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relLuminance(c ui.Color) float32 {
	lin := func(v uint8) float32 {
		x := float32(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return float32(math.Pow((float64(x)+0.055)/1.055, 2.4))
	}
	return 0.2126*lin(c.R) + 0.7152*lin(c.G) + 0.0722*lin(c.B)
}
