package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type marginTokens struct {
	Paper  s.Color
	Margin s.Color
	Card   s.Color

	Fill            s.Color
	FillStrong      s.Color
	Separator       s.Color
	SeparatorStrong s.Color

	Ink           s.Color
	InkSecondary  s.Color
	InkTertiary   s.Color
	InkQuaternary s.Color

	Accent     s.Color
	AccentSoft s.Color

	Mark     s.Color
	MarkSoft s.Color

	OK   s.Color
	Warn s.Color
	Idle s.Color
}

var marginLight = marginTokens{
	Paper:  s.Hex("#fbfbf9"),
	Margin: s.Hex("#f3f2ee"),
	Card:   s.Hex("#ffffff"),

	Fill:            s.RGBA(17, 19, 24, 0.045),
	FillStrong:      s.RGBA(17, 19, 24, 0.08),
	Separator:       s.RGBA(17, 19, 24, 0.09),
	SeparatorStrong: s.RGBA(17, 19, 24, 0.16),

	Ink:           s.Hex("#111318"),
	InkSecondary:  s.Hex("#4b5260"),
	InkTertiary:   s.Hex("#7b8291"),
	InkQuaternary: s.Hex("#a9aeb8"),

	Accent:     s.Hex("#1d3557"),
	AccentSoft: s.RGBA(29, 53, 87, 0.10),

	Mark:     s.Hex("#c43c2b"),
	MarkSoft: s.RGBA(196, 60, 43, 0.09),

	OK:   s.Hex("#2f7a4b"),
	Warn: s.Hex("#b06a1b"),
	Idle: s.Hex("#9aa0aa"),
}

var marginDark = marginTokens{
	Paper:  s.Hex("#16181c"),
	Margin: s.Hex("#1c1e23"),
	Card:   s.Hex("#22252b"),

	Fill:            s.RGBA(236, 235, 230, 0.06),
	FillStrong:      s.RGBA(236, 235, 230, 0.10),
	Separator:       s.RGBA(236, 235, 230, 0.08),
	SeparatorStrong: s.RGBA(236, 235, 230, 0.15),

	Ink:           s.Hex("#ecebe6"),
	InkSecondary:  s.Hex("#b3b6bd"),
	InkTertiary:   s.Hex("#858a95"),
	InkQuaternary: s.Hex("#5d626c"),

	Accent:     s.Hex("#9db8dc"),
	AccentSoft: s.RGBA(157, 184, 220, 0.12),

	Mark:     s.Hex("#e2725f"),
	MarkSoft: s.RGBA(226, 114, 95, 0.14),

	OK:   s.Hex("#6dbb88"),
	Warn: s.Hex("#e0a458"),
	Idle: s.Hex("#6f7580"),
}

var marginStyle = marginTokens{
	Paper:           s.LightDark(marginLight.Paper, marginDark.Paper),
	Margin:          s.LightDark(marginLight.Margin, marginDark.Margin),
	Card:            s.LightDark(marginLight.Card, marginDark.Card),
	Fill:            s.LightDark(marginLight.Fill, marginDark.Fill),
	FillStrong:      s.LightDark(marginLight.FillStrong, marginDark.FillStrong),
	Separator:       s.LightDark(marginLight.Separator, marginDark.Separator),
	SeparatorStrong: s.LightDark(marginLight.SeparatorStrong, marginDark.SeparatorStrong),
	Ink:             s.LightDark(marginLight.Ink, marginDark.Ink),
	InkSecondary:    s.LightDark(marginLight.InkSecondary, marginDark.InkSecondary),
	InkTertiary:     s.LightDark(marginLight.InkTertiary, marginDark.InkTertiary),
	InkQuaternary:   s.LightDark(marginLight.InkQuaternary, marginDark.InkQuaternary),
	Accent:          s.LightDark(marginLight.Accent, marginDark.Accent),
	AccentSoft:      s.LightDark(marginLight.AccentSoft, marginDark.AccentSoft),
	Mark:            s.LightDark(marginLight.Mark, marginDark.Mark),
	MarkSoft:        s.LightDark(marginLight.MarkSoft, marginDark.MarkSoft),
	OK:              s.LightDark(marginLight.OK, marginDark.OK),
	Warn:            s.LightDark(marginLight.Warn, marginDark.Warn),
	Idle:            s.LightDark(marginLight.Idle, marginDark.Idle),
}

func margin(t *ui.Theme) *marginTokens {
	if t != nil && t.Dark {
		return &marginDark
	}
	return &marginLight
}
