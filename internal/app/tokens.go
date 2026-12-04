package app

import "github.com/egoist/mygo/ui"

type marginTokens struct {
	Paper  ui.Color
	Margin ui.Color
	Card   ui.Color

	Fill            ui.Color
	FillStrong      ui.Color
	Separator       ui.Color
	SeparatorStrong ui.Color

	Ink           ui.Color
	InkSecondary  ui.Color
	InkTertiary   ui.Color
	InkQuaternary ui.Color

	Accent     ui.Color
	AccentSoft ui.Color

	Mark     ui.Color
	MarkSoft ui.Color

	OK   ui.Color
	Warn ui.Color
	Idle ui.Color
}

var marginLight = marginTokens{
	Paper:  ui.Hex("#fbfbf9"),
	Margin: ui.Hex("#f3f2ee"),
	Card:   ui.Hex("#ffffff"),

	Fill:            ui.RGBA(17, 19, 24, 0.045),
	FillStrong:      ui.RGBA(17, 19, 24, 0.08),
	Separator:       ui.RGBA(17, 19, 24, 0.09),
	SeparatorStrong: ui.RGBA(17, 19, 24, 0.16),

	Ink:           ui.Hex("#111318"),
	InkSecondary:  ui.Hex("#4b5260"),
	InkTertiary:   ui.Hex("#7b8291"),
	InkQuaternary: ui.Hex("#a9aeb8"),

	Accent:     ui.Hex("#1d3557"),
	AccentSoft: ui.RGBA(29, 53, 87, 0.10),

	Mark:     ui.Hex("#c43c2b"),
	MarkSoft: ui.RGBA(196, 60, 43, 0.09),

	OK:   ui.Hex("#2f7a4b"),
	Warn: ui.Hex("#b06a1b"),
	Idle: ui.Hex("#9aa0aa"),
}

var marginDark = marginTokens{
	Paper:  ui.Hex("#16181c"),
	Margin: ui.Hex("#1c1e23"),
	Card:   ui.Hex("#22252b"),

	Fill:            ui.RGBA(236, 235, 230, 0.06),
	FillStrong:      ui.RGBA(236, 235, 230, 0.10),
	Separator:       ui.RGBA(236, 235, 230, 0.08),
	SeparatorStrong: ui.RGBA(236, 235, 230, 0.15),

	Ink:           ui.Hex("#ecebe6"),
	InkSecondary:  ui.Hex("#b3b6bd"),
	InkTertiary:   ui.Hex("#858a95"),
	InkQuaternary: ui.Hex("#5d626c"),

	Accent:     ui.Hex("#9db8dc"),
	AccentSoft: ui.RGBA(157, 184, 220, 0.12),

	Mark:     ui.Hex("#e2725f"),
	MarkSoft: ui.RGBA(226, 114, 95, 0.14),

	OK:   ui.Hex("#6dbb88"),
	Warn: ui.Hex("#e0a458"),
	Idle: ui.Hex("#6f7580"),
}

func margin(t *ui.Theme) *marginTokens {
	if t != nil && t.Dark {
		return &marginDark
	}
	return &marginLight
}
