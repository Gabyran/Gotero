package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
)

const aiPrefFavorites = "ai.favorites"

const aiStarSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="m8 2 1.8 3.7 4.1.6-3 2.9.7 4.1L8 11.4l-3.6 1.9.7-4.1-3-2.9 4.1-.6z"/></svg>`
const aiStarOnSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="currentColor" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="m8 2 1.8 3.7 4.1.6-3 2.9.7 4.1L8 11.4l-3.6 1.9.7-4.1-3-2.9 4.1-.6z"/></svg>`
const aiGridSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><path d="M3 3h4v4H3zM9 3h4v4H9zM3 9h4v4H3zM9 9h4v4H9z"/></svg>`

var aiPickerIcons = map[string]*ui.SVG{}

func aiPickerIcon(src string) *ui.SVG {
	if s, ok := aiPickerIcons[src]; ok {
		return s
	}
	s, _ := ui.ParseSVG([]byte(src))
	aiPickerIcons[src] = s
	return s
}

const aiStarGold = "#D4A017"

func (r *nativeReader) aiFavorites() map[string]bool {
	out := map[string]bool{}
	if r.opts.NoteDB == nil {
		return out
	}
	var xs []string
	json.Unmarshal([]byte(r.opts.NoteDB.Pref(aiPrefFavorites, "")), &xs)
	for _, x := range xs {
		out[x] = true
	}
	return out
}

func (r *nativeReader) aiToggleFavorite(sel string) {
	if r.opts.NoteDB == nil {
		return
	}
	var xs []string
	json.Unmarshal([]byte(r.opts.NoteDB.Pref(aiPrefFavorites, "")), &xs)
	out := xs[:0]
	found := false
	for _, x := range xs {
		if x == sel {
			found = true
			continue
		}
		out = append(out, x)
	}
	if !found {
		out = append(out, sel)
	}
	b, _ := json.Marshal(out)
	r.opts.NoteDB.SetPref(aiPrefFavorites, string(b))
}

func aiGroupIcon(p aichat.Provider) string {
	if p.Icon != "" && aiicons.Source(p.Icon) != nil {
		return p.Icon
	}
	model := ""
	if len(p.Models) > 0 {
		model = p.Models[0]
	}
	return aiicons.For(p.ID, p.BaseURL, model)
}

func aiContextTag(n int) string {
	if n < 1_000_000 {
		return ""
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
}

func (r *nativeReader) aiModelChip(c *ui.Context) {
	t := c.Theme()
	cur, model, ok := r.aiResolve()
	if !ok {
		return
	}
	k := r.aiState()
	b := ui.ButtonBase(c.Key("ai-model")).Height(26).Padding(0, 6, 0, 5).Radius(6).Gap(6).AlignItems(ui.Center).Label(tr("换模型")).Shrink(1)
	if k.pickOpen {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		aiicons.Show(c, aiicons.For(cur.ID, cur.BaseURL, model), 14)
		ui.Text(c, model).FontSize(12).FontWeight(500).SingleLine().Shrink(1)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
	})
	if b.Clicked() {
		k.pickOpen = !k.pickOpen
		k.pickQ = ""
	}
	ui.PopoverBase(c, b, &k.pickOpen, func(panel ui.Element) {
		panel.Width(352).Background(t.Surface).Border(1, t.Border).Radius(11).Clip().
			Shadow(0, 10, 28, 0, ui.RGBA(17, 19, 24, 36)).
			Children(func() { r.aiPicker(c, cur.ID, model) })
	})
}

func (r *nativeReader) aiPicker(c *ui.Context, curID, curModel string) {
	t := c.Theme()
	k := r.aiState()
	var ps []aichat.Provider
	for _, p := range r.aiProviders() {
		if p.Usable() {
			ps = append(ps, p)
		}
	}
	favs := r.aiFavorites()
	if k.pickRail == "" {
		k.pickRail = "all"
	}
	ui.Row(c).FillWidth().Height(38).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Get("search")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
		ui.TextInputBase(c.Key("ai-pick-q"), &k.pickQ).Grow(1).Shrink(1).MinWidth(0).FontSize(13).Placeholder(tr("搜索模型")).Label(tr("搜索模型")).AutoFocus()
	})
	ui.Box(c).FillWidth().Height(1).Background(t.Border)
	ui.Row(c).FillWidth().Height(324).Children(func() {
		ui.Column(c).Width(36).FillHeight().Padding(6, 0).Gap(3).AlignItems(ui.Center).Shrink(0).Children(func() {
			r.aiRailItem(c, "all", tr("全部模型"), func() { ui.Icon(c, aiPickerIcon(aiGridSVG)).FontSize(15) })
			r.aiRailItem(c, "fav", tr("收藏"), func() { ui.Icon(c, aiPickerIcon(aiStarSVG)).FontSize(15) })
			ui.Box(c).Width(20).Height(1).Margin(2, 0).Background(t.Border).Shrink(0)
			ui.Scroll(c.Key("ai-pick-rail")).Grow(1).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(3).AlignItems(ui.Center).Children(func() {
					for _, p := range ps {
						ic := aiGroupIcon(p)
						r.aiRailItem(c, "p:"+p.ID, aiSvcTitle(p), func() {
							if !aiicons.Show(c, ic, 16) {
								ui.Text(c, strings.ToUpper(aiSvcTitle(p)[:1])).FontSize(12).FontWeight(600)
							}
						})
					}
				})
			})
		})
		ui.Box(c).Width(1).FillHeight().Background(t.Border).Shrink(0)
		ui.Scroll(c.Key("ai-pick-list")).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(5).Children(func() {
				q := strings.ToLower(strings.TrimSpace(k.pickQ))
				n := 0
				for _, p := range ps {
					if strings.HasPrefix(k.pickRail, "p:") && k.pickRail != "p:"+p.ID {
						continue
					}
					var ms []string
					for _, m := range p.Models {
						if k.pickRail == "fav" && !favs[aichat.Selection(p.ID, m)] {
							continue
						}
						if q != "" && !strings.Contains(strings.ToLower(m), q) {
							continue
						}
						ms = append(ms, m)
					}
					if len(ms) == 0 {
						continue
					}
					if q == "" {
						ui.Row(c).FillWidth().Height(24).Padding(6, 8, 0, 8).Gap(6).AlignItems(ui.Center).Margin(map[bool]float32{true: 0, false: 2}[n == 0], 0, 0, 0).Children(func() {
							aiicons.Show(c, aiGroupIcon(p), 12)
							ui.Text(c, aiSvcTitle(p)).FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine()
						})
					}
					for _, m := range ms {
						r.aiPickRow(c, p, m, q != "", p.ID == curID && m == curModel, favs[aichat.Selection(p.ID, m)])
						n++
					}
				}
				if n == 0 {
					msg := tr("没有对上的模型")
					if k.pickRail == "fav" && q == "" {
						msg = tr("还没收藏模型，悬停在模型上点星标就能收藏")
					}
					ui.Text(c, msg).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).Padding(12, 8)
				}
			})
		})
	})
	ui.Box(c).FillWidth().Height(1).Background(t.Border)
	f := ui.ButtonBase(c.Key("ai-pick-manage")).FillWidth().Height(34).Padding(0, 12).Gap(8).AlignItems(ui.Center).Justify(ui.Start).Label(tr("管理模型服务…"))
	if f.Hovered() {
		f.Background(t.SurfaceHover)
	}
	f.Children(func() {
		ui.Icon(c, icons.Get("settings")).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, tr("管理模型服务…")).FontSize(12.5).TextColor(t.TextMuted)
	})
	if f.Clicked() {
		k.pickOpen = false
		r.aiOpenSettings()
	}
}

func (r *nativeReader) aiRailItem(c *ui.Context, id, name string, body func()) {
	t := c.Theme()
	k := r.aiState()
	on := k.pickRail == id
	b := ui.ButtonBase(c.Key("ai-rail-"+id)).Size(28, 28).Radius(7).AlignItems(ui.Center).Justify(ui.Center).Label(name).TextColor(t.TextMuted).Shrink(0)
	switch {
	case on:
		b.Background(t.SurfacePressed).Border(1, t.Border).TextColor(t.Text)
	case b.Hovered():
		b.Background(t.SurfaceHover).TextColor(t.Text)
	}
	b.Children(body)
	ui.TooltipBase(c, b, func(tip ui.Element) {
		tip.AttachTo(b, ui.AnchorRight, ui.AnchorLeft).MarginStart(7).Padding(3, 8).Radius(6).Background(t.Text).TextColor(t.Surface).
			Children(func() { ui.Text(c, name).FontSize(11.5).FontWeight(500).TextColor(t.Surface).SingleLine() })
	})
	if b.Clicked() {
		k.pickRail = id
	}
}

func (r *nativeReader) aiPickRow(c *ui.Context, p aichat.Provider, m string, note, cur, fav bool) {
	t := c.Theme()
	k := r.aiState()
	sel := aichat.Selection(p.ID, m)
	row := ui.ButtonBase(c.Key("ai-pick-"+sel)).FillWidth().Height(34).Padding(0, 4, 0, 8).Radius(7).Gap(9).AlignItems(ui.Center).Label(m)
	hov := row.Hovered()
	switch {
	case cur:
		row.Background(t.SurfacePressed)
	case hov:
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ic := aiicons.For("", p.BaseURL, m)
		if ic == "" {
			ic = p.Icon
		}
		if !aiicons.Show(c, ic, 16) {
			ui.Box(c).Size(16, 16).Shrink(0)
		}
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
			ui.Text(c, m).FontSize(12.5).SingleLine().Shrink(1).FontFeatures("tnum")
			if tag := aiContextTag(aichat.ContextOf(m, r.opts.Wake)); tag != "" {
				ui.Text(c, tag).FontSize(9).LineHeight(1.4).Padding(0, 4).Radius(4).TextColor(t.TextMuted).Background(t.SurfacePressed).Border(1, t.Border).Margin(0, 0, 0, -4).Shrink(0).
					Tooltip(fmt.Sprintf(tr("能装 %d 个 token"), aichat.ContextOf(m, nil)))
			}
			if note {
				ui.Text(c, aiSvcTitle(p)).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1).Shrink(1)
			}
		})
		if fav || hov {
			star := ui.ButtonBase(c.Key("ai-fav-"+sel)).Size(22, 22).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Shrink(0)
			if fav {
				star.Label(tr("取消收藏")).TextColor(ui.Hex(aiStarGold))
			} else {
				star.Label(tr("收藏")).TextColor(t.TextMuted)
			}
			if star.Hovered() {
				star.Background(t.SurfacePressed)
			}
			star.Children(func() {
				svg := aiStarSVG
				if fav {
					svg = aiStarOnSVG
				}
				ui.Icon(c, aiPickerIcon(svg)).FontSize(14)
			})
			if star.Clicked() {
				r.aiToggleFavorite(sel)
				return
			}
		}
		if cur {
			ui.Icon(c, icons.Get("check")).FontSize(14).TextColor(t.Accent).Shrink(0).Margin(0, 4, 0, 0)
		}
	})
	if row.Clicked() {
		r.aiSetModel(p.ID, m)
		k.pickOpen = false
	}
}
