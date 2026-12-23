package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/importer"
)

type migReceiptState struct {
	open   string
	ai     aiImportState
	picked map[string][]aichat.Provider
}

func (a *App) migOfferExternalAI(srcs []importer.ExternalAISource) bool {
	n := 0
	for _, src := range srcs {
		n += len(src.Providers)
	}
	if n == 0 {
		return false
	}
	a.mig.rc.ai = aiImportState{open: true, srcs: srcs, picked: map[string]bool{}}
	a.mig.rc.ai.init()
	a.mig.step = migStepAI
	return true
}

func (a *App) migrateAIView() {
	im := &a.mig.rc.ai
	im.init()
	names := make([]string, 0, len(im.srcs))
	for _, src := range im.srcs {
		names = append(names, src.Name)
	}
	ui.ScrollView().Key("mig-ai-scroll").Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("顺手导入模型配置？")).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.3))
			ui.Text(fmt.Sprintf(tr("在这台电脑上找到了 %s 的模型服务。想在 AI 问答里用就勾上，默认一条都不导。以后在设置的 AI 问答页也能导。"), strings.Join(names, tr(" 和 ")))).
				Style(s.FontSize(12.5), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceGroup, 0))
			a.aiImportList(im)
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(func() string {
			im.rev.Get()
			if im.msg != "" {
				return im.msg
			}
			if n := im.count(); n > 0 {
				return fmt.Sprintf(tr("勾了 %d 条，重复的不会再加"), n)
			}
			return tr("一条都没勾")
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))

		ui.Button(tr("跳过")).Key("mig-ai-skip").OnClick(func() {
			a.mig.step = migStepDone
			a.mig.syncSignals()
		})

		ui.PrimaryButton(func() string {
			im.rev.Get()
			if n := im.count(); n > 0 {
				return fmt.Sprintf(tr("导入 %d 条"), n)
			}
			return tr("导入")
		}).Key("mig-ai-go").
			Disabled(func() bool {
				im.rev.Get()
				return im.count() == 0
			}).
			OnClick(func() {
				chosen := im.chosen()
				added, err := importer.ApplyExternalAI(a.st, chosen)
				if err != nil {
					im.msg = err.Error()
					bumpRev(im.rev)
					return
				}
				a.mig.rc.picked = map[string][]aichat.Provider{}
				for _, src := range chosen {
					a.mig.rc.picked[src.ID] = src.Providers
				}
				if res := a.mig.result; res != nil {
					res.ImportedExternalAI += added
					res.Receipts = append(res.Receipts, importer.ExternalAIReceipts(chosen)...)
				}
				a.mig.step = migStepDone
				a.mig.syncSignals()
			})
	})
}

type migRoute struct{ label, legend string }

var migRoutes = []struct {
	route importer.ReceiptRoute
	migRoute
}{
	{importer.RouteBuiltin, migRoute{"内置", "Gotero 自带"}},
	{importer.RouteXPI, migRoute{"插件运行时", "原插件照跑"}},
	{importer.RouteSkip, migRoute{"不搬", "用不上"}},
}

func migRoutePill(r importer.ReceiptRoute) {
	c := ui.Current()
	label := ""
	for _, x := range migRoutes {
		if x.route == r {
			label = x.label
		}
	}
	if label == "" {
		return
	}
	var fg, bg any
	switch r {
	case importer.RouteBuiltin:
		fg = s.Palette.Accent
		bg = s.Palette.Accent.Alpha(0.1)
	case importer.RouteXPI:
		fg = s.Palette.Success
		bg = s.Palette.Success.Alpha(0.12)
	default:
		fg = s.Palette.TextMuted
		bg = func() s.Color {
			t := c.Theme()
			return colorMix(t.Resolve(t.Surface), t.Resolve(t.Text), 0.07)
		}
	}
	var bgAttr s.Attr
	switch v := bg.(type) {
	case s.Color:
		bgAttr = s.Background(v)
	case func() s.Color:
		bgAttr = s.Background(v)
	}
	ui.Text(tr(label)).Style(
		s.FontSize(10.5), s.FontWeight(500),
		s.TextColor(fg.(s.Color)), bgAttr,
		s.Padding(spaceHair, spaceTight), s.Radius(4), s.NoShrink(true),
	)
}

func migReceiptDesc(p importer.PluginReceipt) string {
	var parts []string
	if n := len(p.Carried); n > 0 {
		parts = append(parts, fmt.Sprintf(tr("搬了 %d 项"), n))
	}
	if n := len(p.Dropped); n > 0 {
		parts = append(parts, fmt.Sprintf(tr("%d 项没搬"), n))
	}
	if len(parts) == 0 {
		return tr(p.Reason)
	}
	return strings.Join(parts, " · ")
}

func (a *App) migReceiptRow(p importer.PluginReceipt) {
	ms := a.mig.sig()
	isOpen := func() bool { return ms.rcOpen.Get() == p.ID }

	ui.ButtonBase().Key("mig-rc-"+p.ID).
		Style(
			s.Direction(s.Horizontal), s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).
		Label(p.Name).
		OnClick(func() {
			if ms.rcOpen.Peek() == p.ID {
				a.mig.rc.open = ""
				ms.rcOpen.Set("")
			} else {
				a.mig.rc.open = p.ID
				ms.rcOpen.Set(p.ID)
			}
		}).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(p.Name).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1))
				migRoutePill(p.Route)
			})
			ui.Show(func() bool { return !isOpen() }, func() {
				ui.Text(migReceiptDesc(p)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
		ui.Icon(func() *ui.SVG {
			if isOpen() {
				return icons.Get("chevron-down")
			}
			return icons.Get("chevron-right")
		}).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
	})

	ui.Show(isOpen, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Padding(0, spaceInset, spacePair, spaceInset)).Children(func() {
			if p.Reason != "" {
				ui.Text(tr(p.Reason)).Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceTight, 0))
			}
			group := func(title, icon string, col s.Color, items []string) {
				if len(items) == 0 {
					return
				}
				ui.Text(fmt.Sprintf("%s · %d", tr(title), len(items))).
					Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Margin(spaceTight, 0, spaceHair, 0))
				for _, it := range items {
					it := it
					ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
						ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(col), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
						head, rest, ok := strings.Cut(tr(it), "：")
						if !ok {
							ui.Text(tr(it)).Style(s.FontSize(12.5), s.LineHeight(1.45), s.Shrink(1))
							return
						}
						ui.RichText(func() {
							ui.Text(head)
							ui.Text("：" + rest).Style(s.TextColor(s.Palette.TextMuted))
						}).Style(s.FontSize(12.5), s.LineHeight(1.45), s.Shrink(1))
					})
				}
			}
			if ps := a.mig.rc.picked[p.Family]; len(ps) > 0 {
				ui.Text(fmt.Sprintf("%s · %d", tr("搬过来的"), len(ps))).
					Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Margin(spaceTight, 0, spaceHair, 0))
				for _, pv := range ps {
					pv := pv
					ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						if !aiicons.Show(aiGroupIcon(pv), 14) {
							ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true))
						}
						ui.RichText(func() {
							ui.Text(aiSvcTitle(pv))
							ui.Text("  " + fmt.Sprintf(tr("%d 个模型"), len(pv.Models))).Style(s.TextColor(s.Palette.TextMuted))
						}).Style(s.FontSize(12.5), s.LineHeight(1.45), s.Shrink(1))
					})
				}
			} else {
				group("搬过来的", "check", s.Palette.Success, p.Carried)
			}
			group("没搬的", "minus", s.Palette.TextMuted, p.Dropped)
			for _, n := range p.Notes {
				ui.Text(tr(n)).Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted), s.Margin(spaceTight, 0, 0, 0))
			}
		})
	})
}

func (a *App) migReceiptCard(rs []importer.PluginReceipt) {
	ext := false
	for _, r := range rs {
		if r.Family == "magpie" || r.Family == "cc-switch" {
			ext = true
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spacePair, spaceTight, 0, spaceTight)).Children(func() {
		capTitle := tr("插件")
		if ext {
			capTitle = tr("插件和工具")
		}
		ui.Text(fmt.Sprintf("%s · "+tr("%d 个"), capTitle, len(rs))).
			Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		for _, x := range migRoutes {
			ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				migRoutePill(x.route)
				ui.Text(tr(x.legend)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
	if len(rs) == 0 {
		return
	}
	ui.Column().Style(
		s.Width(s.Fill), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip),
	).Children(func() {
		for i, r := range rs {
			if i > 0 {
				a.settingsRowSep()
			}
			a.migReceiptRow(r)
		}
	})
}
