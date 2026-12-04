package app

import (
	"fmt"
	"strings"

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
	for _, s := range srcs {
		n += len(s.Providers)
	}
	if n == 0 {
		return false
	}
	a.mig.rc.ai = aiImportState{open: true, srcs: srcs, picked: map[string]bool{}}
	a.mig.step = migStepAI
	return true
}

func (a *App) migrateAIView(c *ui.Context) {
	t := c.Theme()
	im := &a.mig.rc.ai
	names := make([]string, 0, len(im.srcs))
	for _, s := range im.srcs {
		names = append(names, s.Name)
	}
	ui.Scroll(c.Key("mig-ai-scroll")).Grow(1).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, tr("顺手导入模型配置？")).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.3)
			ui.Text(c, fmt.Sprintf(tr("在这台电脑上找到了 %s 的模型服务。想在 AI 问答里用就勾上，默认一条都不导。以后在设置的 AI 问答页也能导。"), strings.Join(names, tr(" 和 ")))).FontSize(12.5).LineHeight(1.5).TextColor(t.TextMuted).Margin(0, 0, 8, 0)
			a.aiImportList(c, im)
		})
	})
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		hint := tr("一条都没勾")
		if im.msg != "" {
			hint = im.msg
		} else if n := im.count(); n > 0 {
			hint = fmt.Sprintf(tr("勾了 %d 条，重复的不会再加"), n)
		}
		ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1)
		if ui.Button(c.Key("mig-ai-skip"), tr("跳过")).Clicked() {
			a.mig.step = migStepDone
			a.migInvalidate()
		}
		n := im.count()
		label := tr("导入")
		if n > 0 {
			label = fmt.Sprintf(tr("导入 %d 条"), n)
		}
		if ui.PrimaryButton(c.Key("mig-ai-go"), label).Disabled(n == 0).Clicked() {
			chosen := im.chosen()
			added, err := importer.ApplyExternalAI(a.st, chosen)
			if err != nil {
				im.msg = err.Error()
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
			a.migInvalidate()
		}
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

func migRouteColors(t *ui.Theme, r importer.ReceiptRoute) (ui.Color, ui.Color) {
	switch r {
	case importer.RouteBuiltin:
		return t.Accent, t.Accent.Alpha(0.1)
	case importer.RouteXPI:
		return t.Success, t.Success.Alpha(0.12)
	}
	return t.TextMuted, colorMix(t.Surface, t.Text, 0.07)
}

func migRoutePill(c *ui.Context, r importer.ReceiptRoute) {
	t := c.Theme()
	label := ""
	for _, x := range migRoutes {
		if x.route == r {
			label = x.label
		}
	}
	if label == "" {
		return
	}
	fg, bg := migRouteColors(t, r)
	ui.Text(c, tr(label)).FontSize(10.5).FontWeight(500).TextColor(fg).Background(bg).Padding(1, 5).Radius(4).Shrink(0)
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

func (a *App) migReceiptRow(c *ui.Context, p importer.PluginReceipt) {
	t := c.Theme()
	open := a.mig.rc.open == p.ID
	row := ui.ButtonBase(c.Key("mig-rc-"+p.ID)).FillWidth().Padding(9, 14).Gap(10).AlignItems(ui.Center).Label(p.Name)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, p.Name).FontSize(13).SingleLine().Shrink(1)
				migRoutePill(c, p.Route)
			})
			if !open {
				ui.Text(c, migReceiptDesc(p)).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})
		chev := "chevron-right"
		if open {
			chev = "chevron-down"
		}
		ui.Icon(c, icons.Get(chev)).FontSize(16).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		if open {
			a.mig.rc.open = ""
		} else {
			a.mig.rc.open = p.ID
		}
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Gap(4).Padding(0, 14, 12, 14).Children(func() {
		if p.Reason != "" {
			ui.Text(c, tr(p.Reason)).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).Margin(0, 0, 4, 0)
		}
		group := func(title, icon string, col ui.Color, items []string) {
			if len(items) == 0 {
				return
			}
			ui.Text(c, fmt.Sprintf("%s · %d", tr(title), len(items))).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Margin(6, 0, 2, 0)
			for _, it := range items {
				ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(col).Margin(2, 0, 0, 0).Shrink(0)
					head, rest, ok := strings.Cut(tr(it), "：")
					if !ok {
						ui.Text(c, tr(it)).FontSize(12.5).LineHeight(1.45).Shrink(1)
						return
					}
					ui.RichText(c, ui.Span{Text: head}, ui.Span{Text: "：" + rest, Color: t.TextMuted}).FontSize(12.5).LineHeight(1.45).Shrink(1)
				})
			}
		}
		if ps := a.mig.rc.picked[p.Family]; len(ps) > 0 {
			ui.Text(c, fmt.Sprintf("%s · %d", tr("搬过来的"), len(ps))).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Margin(6, 0, 2, 0)
			for _, pv := range ps {
				ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
					model := ""
					if len(pv.Models) > 0 {
						model = pv.Models[0]
					}
					if !aiicons.Show(c, aiicons.For(pv.ID, pv.BaseURL, model), 14) {
						ui.Box(c).Size(14, 14).Shrink(0)
					}
					ui.RichText(c, ui.Span{Text: aiSvcTitle(pv)}, ui.Span{Text: "  " + fmt.Sprintf(tr("%d 个模型"), len(pv.Models)), Color: t.TextMuted}).FontSize(12.5).LineHeight(1.45).Shrink(1)
				})
			}
		} else {
			group("搬过来的", "check", t.Success, p.Carried)
		}
		group("没搬的", "minus", t.TextMuted, p.Dropped)
		for _, n := range p.Notes {
			ui.Text(c, tr(n)).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).Margin(4, 0, 0, 0)
		}
	})
}

func (a *App) migReceiptCard(c *ui.Context, rs []importer.PluginReceipt) {
	t := c.Theme()
	ext := false
	for _, r := range rs {
		if r.Family == "magpie" || r.Family == "cc-switch" {
			ext = true
		}
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(10, 2, 0, 2).Children(func() {
		cap := tr("插件")
		if ext {
			cap = tr("插件和工具")
		}
		ui.Text(c, fmt.Sprintf("%s · "+tr("%d 个"), cap, len(rs))).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
		ui.Spacer(c)
		for _, x := range migRoutes {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				migRoutePill(c, x.route)
				ui.Text(c, tr(x.legend)).FontSize(11).TextColor(t.TextMuted)
			})
		}
	})
	if len(rs) == 0 {
		return
	}
	ui.Column(c).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(10).Clip().Children(func() {
		for i, r := range rs {
			if i > 0 {
				a.settingsRowSep(c)
			}
			a.migReceiptRow(c, r)
		}
	})
}
