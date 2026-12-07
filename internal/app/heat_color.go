//go:build mygo_v0_pending

package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	prefHeatColor    = "reader.readTimeHeatColor"
	prefHeatOpacity  = "reader.readTimeHeatOpacity"
	prefHeatStrength = "reader.readTimeHeatStrength"

	heatColorDefault    = "mark"
	heatStrengthDefault = 1
)

type heatPreset struct {
	Key  string
	Name string
	pick func(m *marginTokens) ui.Color
}

var heatEtherealPink = ui.Hex("#ffc6d3")

var heatPresets = []heatPreset{
	{Key: "mark", Name: "朱砂", pick: func(m *marginTokens) ui.Color { return m.Mark }},
	{Key: "accent", Name: "墨蓝", pick: func(m *marginTokens) ui.Color { return m.Accent }},
	{Key: "moss", Name: "苔绿", pick: func(m *marginTokens) ui.Color { return m.OK }},
	{Key: "ochre", Name: "赭石", pick: func(m *marginTokens) ui.Color { return m.Warn }},
	{Key: "ink", Name: "墨", pick: func(m *marginTokens) ui.Color { return m.Ink }},
	{Key: "ethereal", Name: "Ethereal 柔粉", pick: func(*marginTokens) ui.Color { return heatEtherealPink }},
}

type heatStrengthLevel struct {
	Key   string
	Name  string
	Delta float64
}

var heatStrengths = []heatStrengthLevel{
	{Key: "light", Name: "淡", Delta: 0.08},
	{Key: "normal", Name: "标准", Delta: 0.12},
	{Key: "strong", Name: "浓", Delta: 0.18},
}

func heatPresetOf(key string) (heatPreset, bool) {
	for _, p := range heatPresets {
		if p.Key == key {
			return p, true
		}
	}
	return heatPreset{}, false
}

func colorHex(c ui.Color) string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

func heatParseColor(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if _, ok := heatPresetOf(raw); ok {
		return raw, true
	}
	hex, ok := normalizeHex(raw)
	if !ok {
		return "", false
	}
	for _, p := range heatPresets {
		if colorHex(p.pick(&marginLight)) == hex {
			return p.Key, true
		}
	}
	return hex, true
}

func heatResolve(spec string, t *ui.Theme) ui.Color {
	if p, ok := heatPresetOf(spec); ok {
		return p.pick(margin(t))
	}
	if hex, ok := normalizeHex(spec); ok {
		return ui.Hex(hex)
	}
	return margin(t).Mark
}

func (a *App) heatColorSpec() string {
	h := &a.heat
	if !h.colorLoaded {
		h.colorLoaded = true
		h.colorSpec = heatColorDefault
		if a.st != nil {
			if spec, ok := heatParseColor(a.st.Pref(prefHeatColor, "")); ok {
				h.colorSpec = spec
			}
		}
	}
	if h.colorSpec == "" {
		return heatColorDefault
	}
	return h.colorSpec
}

func (a *App) heatColor(t *ui.Theme) ui.Color {
	return heatResolve(a.heatColorSpec(), t)
}

func (a *App) setHeatColor(raw string) bool {
	spec, ok := heatParseColor(raw)
	if !ok {
		a.heat.colorErr = tr("请输入 #RRGGBB 格式的颜色值")
		a.invalidate()
		return false
	}
	a.heat.colorLoaded = true
	a.heat.colorSpec = spec
	a.heat.colorDraft = ""
	a.heat.colorErr = ""
	if a.st != nil {
		if err := a.st.SetPref(prefHeatColor, spec); err != nil {
			a.heat.colorErr = err.Error()
			return false
		}
	}
	a.invalidate()
	return true
}

func heatLegacyStrength(opacity float64, spec string) int {
	c := heatResolve(spec, nil)
	delta := opacity * math.Abs(1-colorLuma(c))
	best, bestGap := heatStrengthDefault, math.Inf(1)
	for i, s := range heatStrengths {
		if gap := math.Abs(s.Delta - delta); gap < bestGap {
			best, bestGap = i, gap
		}
	}
	return best
}

func (a *App) heatStrength() int {
	h := &a.heat
	if !h.strengthLoaded {
		h.strengthLoaded = true
		h.strength = heatStrengthDefault
		if a.st != nil {
			raw := strings.TrimSpace(a.st.Pref(prefHeatStrength, ""))
			found := false
			for i, s := range heatStrengths {
				if s.Key == raw {
					h.strength, found = i, true
				}
			}
			if !found {
				if op, err := strconv.ParseFloat(strings.TrimSpace(a.st.Pref(prefHeatOpacity, "")), 64); err == nil && op > 0 {
					paired := "ethereal"
					if spec, ok := heatParseColor(a.st.Pref(prefHeatColor, "")); ok {
						paired = spec
					}
					h.strength = heatLegacyStrength(op, paired)
				}
			}
		}
	}
	if h.strength < 0 || h.strength >= len(heatStrengths) {
		return heatStrengthDefault
	}
	return h.strength
}

func (a *App) setHeatStrength(i int) {
	if i < 0 || i >= len(heatStrengths) {
		return
	}
	a.heat.strengthLoaded = true
	a.heat.strength = i
	if a.st != nil {
		_ = a.st.SetPref(prefHeatStrength, heatStrengths[i].Key)
	}
	a.invalidate()
}

func (a *App) resetHeatAppearance() {
	a.setHeatColor(heatColorDefault)
	a.setHeatStrength(heatStrengthDefault)
}

func heatMaxAlpha(col, paper ui.Color, strength int) float32 {
	if strength < 0 || strength >= len(heatStrengths) {
		strength = heatStrengthDefault
	}
	gap := math.Abs(colorLuma(col) - colorLuma(paper))
	if gap < 0.02 {
		gap = 0.02
	}
	a := heatStrengths[strength].Delta / gap
	return float32(max(0.10, min(a, 0.95)))
}

func heatBandFill(t *ui.Theme, col ui.Color, maxAlpha float32, secs int, softMax float64, hot bool) ui.Color {
	if secs <= 0 || softMax <= 0 {
		return ui.Transparent
	}
	f := float32(min(float64(secs)/softMax, 1))
	if hot {
		return t.AccentText.Alpha(0.08 + 0.24*f)
	}
	return col.Alpha(maxAlpha * max(f, 0.15))
}

func heatFill(t *ui.Theme, col ui.Color, secs, max int, hot bool) ui.Color {
	if secs <= 0 || max <= 0 {
		return ui.Transparent
	}
	if hot {
		col = t.AccentText
	}
	f := min(float32(secs)/float32(max), 1)
	if t.Dark {
		return col.Alpha(0.28 + 0.62*f)
	}
	return col.Alpha(0.22 + 0.68*f)
}
