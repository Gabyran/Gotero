package std14

import (
	"embed"
	"strings"
	"sync"
)

//go:embed fonts/*.pfb fonts/*.ttf
var files embed.FS

type Metrics struct {
	Name        string
	Ascent      float64
	Descent     float64
	CapHeight   float64
	XHeight     float64
	ItalicAngle float64
	BBox        [4]float64
	Flags       int
	StemV       float64
	StemH       float64
	Encoding    string
	glyphs      []string
	widths      []uint16
}

var (
	widthOnce [len(fonts)]sync.Once
	widthMaps [len(fonts)]map[string]uint16
)

func index(name string) int {
	for i := range fonts {
		if fonts[i].Name == name {
			return i
		}
	}
	return -1
}

func Lookup(stdName string) (*Metrics, bool) {
	i := index(stdName)
	if i < 0 {
		return nil, false
	}
	return &fonts[i], true
}

func (m *Metrics) Glyphs() []string { return m.glyphs }

func (m *Metrics) Width(glyph string) (float64, bool) {
	i := index(m.Name)
	if i < 0 {
		return 0, false
	}
	widthOnce[i].Do(func() {
		mp := make(map[string]uint16, len(m.glyphs))
		for j, g := range m.glyphs {
			if j < len(m.widths) {
				mp[g] = m.widths[j]
			}
		}
		widthMaps[i] = mp
	})
	w, ok := widthMaps[i][glyph]
	return float64(w), ok
}

func (m *Metrics) Symbolic() bool { return m.Name == "Symbol" || m.Name == "ZapfDingbats" }

func Normalize(name string) string {
	if len(name) > 7 && name[6] == '+' {
		up := true
		for i := 0; i < 6; i++ {
			if name[i] < 'A' || name[i] > 'Z' {
				up = false
				break
			}
		}
		if up {
			name = name[7:]
		}
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch c {
		case ' ', '\t':
		case ',', '_':
			b.WriteByte('-')
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func Standard(name string) (string, bool) {
	n := Normalize(name)
	if s, ok := stdFontMap[n]; ok {
		return s, true
	}
	if s, ok := nonStdFontMap[n]; ok {
		return s, true
	}
	return "", false
}

func IsSerif(name string) bool {
	n := strings.ToLower(Normalize(name))
	if i := strings.IndexByte(n, '-'); i > 0 {
		n = n[:i]
	}
	for _, suf := range []string{"mt", "ps", "psmt", "std", "pro", "lt"} {
		if t, ok := strings.CutSuffix(n, suf); ok && serifFonts[t] {
			return true
		}
	}
	return serifFonts[n]
}

const (
	FlagFixedPitch = 1 << 0
	FlagSerif      = 1 << 1
	FlagSymbolic   = 1 << 2
	FlagItalic     = 1 << 6
	FlagForceBold  = 1 << 18
)

func Substitute(name string, flags int, weight float64) string {
	if s, ok := Standard(name); ok {
		return s
	}
	low := strings.ToLower(Normalize(name))
	bold := weight >= 600 || flags&FlagForceBold != 0
	for _, w := range []string{"bold", "black", "heavy", "semibold", "demi"} {
		if strings.Contains(low, w) {
			bold = true
		}
	}
	italic := flags&FlagItalic != 0 || strings.Contains(low, "italic") || strings.Contains(low, "oblique")
	switch {
	case strings.Contains(low, "dingbat"):
		return "ZapfDingbats"
	case strings.Contains(low, "symbol") && flags&FlagSymbolic != 0:
		return "Symbol"
	}
	family := "Helvetica"
	switch {
	case flags&FlagFixedPitch != 0 || strings.Contains(low, "courier") || strings.Contains(low, "mono") || strings.Contains(low, "consol"):
		family = "Courier"
	case IsSerif(name) || (flags&FlagSerif != 0 && !strings.Contains(low, "sans")) || strings.Contains(low, "times") || (strings.Contains(low, "serif") && !strings.Contains(low, "sans")):
		family = "Times"
	}
	return styled(family, bold, italic)
}

func styled(family string, bold, italic bool) string {
	switch family {
	case "Times":
		switch {
		case bold && italic:
			return "Times-BoldItalic"
		case bold:
			return "Times-Bold"
		case italic:
			return "Times-Italic"
		}
		return "Times-Roman"
	}
	switch {
	case bold && italic:
		return family + "-BoldOblique"
	case bold:
		return family + "-Bold"
	case italic:
		return family + "-Oblique"
	}
	return family
}

var fileNames = map[string]string{
	"Courier":               "FoxitFixed.pfb",
	"Courier-Bold":          "FoxitFixedBold.pfb",
	"Courier-Oblique":       "FoxitFixedItalic.pfb",
	"Courier-BoldOblique":   "FoxitFixedBoldItalic.pfb",
	"Helvetica":             "LiberationSans-Regular.ttf",
	"Helvetica-Bold":        "LiberationSans-Bold.ttf",
	"Helvetica-Oblique":     "LiberationSans-Italic.ttf",
	"Helvetica-BoldOblique": "LiberationSans-BoldItalic.ttf",
	"Times-Roman":           "FoxitSerif.pfb",
	"Times-Bold":            "FoxitSerifBold.pfb",
	"Times-Italic":          "FoxitSerifItalic.pfb",
	"Times-BoldItalic":      "FoxitSerifBoldItalic.pfb",
	"Symbol":                "FoxitSymbol.pfb",
	"ZapfDingbats":          "FoxitDingbats.pfb",
}

func FontFile(stdName string) ([]byte, bool) {
	f, ok := fileNames[stdName]
	if !ok {
		return nil, false
	}
	b, err := files.ReadFile("fonts/" + f)
	return b, err == nil
}

func Names() []string {
	out := make([]string, len(fonts))
	for i := range fonts {
		out[i] = fonts[i].Name
	}
	return out
}
