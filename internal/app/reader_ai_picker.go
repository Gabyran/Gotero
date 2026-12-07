package app

import (
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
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
	if ic, ok := aiPickerIcons[src]; ok {
		return ic
	}
	ic, _ := ui.ParseSVG([]byte(src))
	aiPickerIcons[src] = ic
	return ic
}

const aiStarGold = "#D4A017"

type aiPickEnv struct {
	key       string
	openSig   *ui.Signal[bool]
	qSig      *ui.Signal[string]
	railSig   *ui.Signal[string]
	revSig    *ui.Signal[int]
	open      *bool
	q         *string
	rail      *string
	providers []aichat.Provider
	favs      map[string]bool
	favsFn    func() map[string]bool
	toggleFav func(sel string)
	pick      func(provider, model string)
	manage    func()
	wake      func()
}

func aiFavoritesIn(pref func(key, def string) string) map[string]bool {
	out := map[string]bool{}
	if pref == nil {
		return out
	}
	var xs []string
	json.Unmarshal([]byte(pref(aiPrefFavorites, "")), &xs)
	for _, x := range xs {
		out[x] = true
	}
	return out
}

func aiToggleFavoriteIn(pref func(key, def string) string, set func(key, value string) error, sel string) {
	if pref == nil || set == nil {
		return
	}
	var xs []string
	json.Unmarshal([]byte(pref(aiPrefFavorites, "")), &xs)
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
	set(aiPrefFavorites, string(b))
}

func (r *nativeReader) aiFavorites() map[string]bool {
	if r.opts.NoteDB == nil {
		return map[string]bool{}
	}
	return aiFavoritesIn(r.opts.NoteDB.Pref)
}

func (r *nativeReader) aiToggleFavorite(sel string) {
	if r.opts.NoteDB == nil {
		return
	}
	aiToggleFavoriteIn(r.opts.NoteDB.Pref, r.opts.NoteDB.SetPref, sel)
	k := r.aiState()
	if k.pickRevSig != nil {
		bumpRev(k.pickRevSig)
	}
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

func (r *nativeReader) aiModelChip() {
	k := r.aiState()
	k.initSigs()
	ui.Watch(k.pickOpenSig.Get, func(open bool, _ bool) {
		k.pickOpen = open
	})
	ui.Show(func() bool {
		k.revSig.Get()
		_, _, ok := r.aiResolve()
		return ok
	}, func() {
		b := ui.ButtonBase().Key("ai-model").Label(tr("换模型")).OnClick(func() {
			next := !k.pickOpenSig.Peek()
			k.pickQ = ""
			k.pickQSig.Set("")
			k.pickOpen = next
			k.pickOpenSig.Set(next)
		}).Style(
			s.Height(26), s.Padding(0, 6, 0, 5), s.Radius(6), s.Gap(6), s.Align(s.Center), s.Shrink(1),
			s.Dynamic(func() s.Attr {
				if k.pickOpenSig.Get() {
					return s.Background(s.Palette.SurfacePressed)
				}
				return hoverFade(s.Background(s.Palette.SurfaceHover))
			}),
		)
		b.Children(func() {
			ui.DynamicOn(func() string {
				k.revSig.Get()
				cur, model, _ := r.aiResolve()
				return aiicons.For(cur.ID, cur.BaseURL, model)
			}, func(ic string) {
				aiicons.Show(ic, 14)
			})
			ui.Text(func() string {
				k.revSig.Get()
				_, model, _ := r.aiResolve()
				return model
			}).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true), s.Shrink(1))
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		marginPopoverBase(b, k.pickOpenSig, func(panel ui.Element) {
			panel.Style(
				s.Width(352), s.Background(s.Palette.Surface),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(11), s.Overflow(s.Clip),
				s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(17, 19, 24, 36.0/255.0)}),
			)
			cur, model, _ := r.aiResolve()
			r.aiPicker(cur.ID, model)
		})
	})
}

func (r *nativeReader) aiPickEnv() aiPickEnv {
	k := r.aiState()
	k.initSigs()
	return aiPickEnv{
		key:       "ai",
		openSig:   k.pickOpenSig,
		qSig:      k.pickQSig,
		railSig:   k.pickRailSig,
		revSig:    k.pickRevSig,
		open:      &k.pickOpen,
		q:         &k.pickQ,
		rail:      &k.pickRail,
		providers: r.aiProviders(),
		favsFn:    r.aiFavorites,
		toggleFav: r.aiToggleFavorite,
		pick: func(provider, model string) {
			r.aiSetModel(provider, model)
			k.bump()
		},
		manage: r.aiOpenSettings,
		wake:   r.opts.Wake,
	}
}

func (r *nativeReader) aiPicker(curID, curModel string) {
	aiPickerPanel(r.aiPickEnv(), curID, curModel)
}

func aiPickerPanel(env aiPickEnv, curID, curModel string) {
	qSig := env.qSig
	if qSig == nil {
		initQ := ""
		if env.q != nil {
			initQ = *env.q
		}
		qSig = ui.NewSignal(initQ)
	}
	railSig := env.railSig
	if railSig == nil {
		initRail := "all"
		if env.rail != nil && *env.rail != "" {
			initRail = *env.rail
		}
		railSig = ui.NewSignal(initRail)
	}
	revSig := env.revSig
	if revSig == nil {
		revSig = ui.NewSignal(0)
	}
	env.qSig, env.railSig, env.revSig = qSig, railSig, revSig

	var ps []aichat.Provider
	for _, p := range env.providers {
		if p.Usable() {
			ps = append(ps, p)
		}
	}
	getFavs := func() map[string]bool {
		if env.favsFn != nil {
			return env.favsFn()
		}
		if env.favs != nil {
			return env.favs
		}
		return map[string]bool{}
	}
	closePicker := func() {
		if env.open != nil {
			*env.open = false
		}
		if env.openSig != nil {
			env.openSig.Set(false)
		}
	}

	ui.Row().Style(s.Width(s.Fill), s.Height(38), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(icons.Get("search")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.TextInputBase(qSig).
			Placeholder(tr("搜索模型")).
			Label(tr("搜索模型")).
			OnChange(func() {
				if env.q != nil {
					*env.q = qSig.Peek()
				}
			}).
			AutoFocus().
			Key(env.key+"-pick-q").
			Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(13))
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
	ui.Row().Style(s.Width(s.Fill), s.Height(324)).Children(func() {
		ui.Column().Style(s.Width(36), s.Height(s.Fill), s.Padding(6, 0), s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			aiPickerRail(env, "all", tr("全部模型"), func() { ui.Icon(aiPickerIcon(aiGridSVG)).Style(s.FontSize(15)) })
			aiPickerRail(env, "fav", tr("收藏"), func() { ui.Icon(aiPickerIcon(aiStarSVG)).Style(s.FontSize(15)) })
			ui.Box().Style(s.Width(20), s.Height(1), s.Margin(2, 0), s.Background(s.Palette.Border), s.NoShrink(true))
			ui.ScrollView().Key(env.key+"-pick-rail").Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(3), s.Align(s.Center)).Children(func() {
					for _, p := range ps {
						p := p
						ic := aiGroupIcon(p)
						aiPickerRail(env, "p:"+p.ID, aiSvcTitle(p), func() {
							if !aiicons.Show(ic, 16) {
								title := aiSvcTitle(p)
								initial := "?"
								if len(title) > 0 {
									initial = strings.ToUpper(string([]rune(title)[:1]))
								}
								ui.Text(initial).Style(s.FontSize(12), s.FontWeight(s.Semibold))
							}
						})
					}
				})
			})
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(s.Palette.Border), s.NoShrink(true))
		ui.ScrollView().Key(env.key+"-pick-list").Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				revSig.Get()
				qRaw := qSig.Get()
				if env.q != nil && *env.q != qRaw {
					// Support tests mutating pickQ directly before Syncing.
					qRaw = qSig.Peek()
					if *env.q == "" && qRaw != "" {
						qRaw = ""
					}
				}
				q := strings.ToLower(strings.TrimSpace(qRaw))
				rail := railSig.Get()
				if rail == "" {
					rail = "all"
				}
				favs := getFavs()
				ui.Column().Style(s.Width(s.Fill), s.Padding(5)).Children(func() {
					n := 0
					for _, p := range ps {
						if strings.HasPrefix(rail, "p:") && rail != "p:"+p.ID {
							continue
						}
						var ms []string
						for _, m := range p.Models {
							if rail == "fav" && !favs[aichat.Selection(p.ID, m)] {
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
							topM := float32(2)
							if n == 0 {
								topM = 0
							}
							ui.Row().Style(
								s.Width(s.Fill), s.Height(24), s.Padding(6, 8, 0, 8),
								s.Gap(6), s.Align(s.Center), s.Margin(topM, 0, 0, 0),
							).Children(func() {
								aiicons.Show(aiGroupIcon(p), 12)
								ui.Text(aiSvcTitle(p)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
							})
						}
						for _, m := range ms {
							aiPickerRow(env, p, m, q != "", p.ID == curID && m == curModel, favs[aichat.Selection(p.ID, m)], closePicker)
							n++
						}
					}
					if n == 0 {
						msg := tr("没有对上的模型")
						if rail == "fav" && q == "" {
							msg = tr("还没收藏模型，悬停在模型上点星标就能收藏")
						}
						ui.Text(msg).Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted), s.Padding(12, 8))
					}
				})
			})
		})
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Palette.Border))
	ui.ButtonBase().Key(env.key+"-pick-manage").Label(tr("管理模型服务…")).OnClick(func() {
		closePicker()
		if env.manage != nil {
			env.manage()
		}
	}).Style(
		s.Width(s.Fill), s.Height(34), s.Padding(0, 12), s.Gap(8), s.Align(s.Center), s.Justify(s.Start),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Children(func() {
		ui.Icon(icons.Get("settings")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr("管理模型服务…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
	})
}

func aiPickerRail(env aiPickEnv, id, name string, body func()) {
	b := ui.ButtonBase().Key(env.key + "-rail-" + id).Label(name).OnClick(func() {
		if env.q != nil && *env.q == "" && env.qSig != nil && env.qSig.Peek() != "" {
			env.qSig.Set("")
		}
		if env.rail != nil {
			*env.rail = id
		}
		if env.railSig != nil {
			env.railSig.Set(id)
		}
	}).Style(
		s.Width(28), s.Height(28), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Dynamic(func() s.Attr {
			if env.railSig.Get() == id {
				return s.Of(
					s.Background(s.Palette.SurfacePressed),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.TextColor(s.Palette.Text),
				)
			}
			return s.Of(
				s.TextColor(s.Palette.TextMuted),
				s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
			)
		}),
	)
	b.Children(body)
	b.Tooltip(name)
}

func aiPickerRow(env aiPickEnv, p aichat.Provider, m string, note, cur, fav bool, closePicker func()) {
	sel := aichat.Selection(p.ID, m)
	hovered := ui.NewSignal(false)
	var rowLook s.Attr
	if cur {
		rowLook = s.Background(s.Palette.SurfacePressed)
	} else {
		rowLook = hoverFade(s.Background(s.Palette.SurfaceHover))
	}
	row := ui.Row().Key(env.key + "-pick-" + sel).
		OnHover(func(in bool) { hovered.Set(in) }).
		Style(
			s.Width(s.Fill), s.Height(34), s.Padding(0, 4, 0, 0), s.Radius(7), s.Gap(4), s.Align(s.Center),
			rowLook,
		)
	row.Children(func() {
		ui.ButtonBase().Key(env.key + "-pick-btn-" + sel).Label(m).
			OnClick(func() {
				if env.pick != nil {
					env.pick(p.ID, m)
				}
				closePicker()
			}).
			Style(
				s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill),
				s.Padding(0, 4, 0, 8), s.Gap(9), s.Align(s.Center),
			).
			Children(func() {
				ic := aiicons.For("", p.BaseURL, m)
				if ic == "" {
					ic = p.Icon
				}
				if !aiicons.Show(ic, 16) {
					ui.Box().Style(s.Width(16), s.Height(16), s.NoShrink(true))
				}
				ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(9), s.Align(s.Center)).Children(func() {
					ui.Text(m).Style(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1), s.FontFeatures("tnum"))
					if tag := aiContextTag(aichat.ContextOf(m, env.wake)); tag != "" {
						ui.Text(tag).Tooltip(fmt.Sprintf(tr("能装 %d 个 token"), aichat.ContextOf(m, nil))).Style(
							s.FontSize(9), s.LineHeight(1.4), s.Padding(0, 4), s.Radius(4),
							s.TextColor(s.Palette.TextMuted), s.Background(s.Palette.SurfacePressed),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							s.Margin(0, 0, 0, -4), s.NoShrink(true),
						)
					}
					if note {
						ui.Text(aiSvcTitle(p)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1))
					}
				})
			})
		ui.Show(func() bool { return fav || hovered.Get() }, func() {
			starLabel := tr("收藏")
			starCol := s.Palette.TextMuted
			svg := aiStarSVG
			if fav {
				starLabel = tr("取消收藏")
				starCol = s.Hex(aiStarGold)
				svg = aiStarOnSVG
			}
			ui.ButtonBase().Key(env.key + "-fav-" + sel).Label(starLabel).OnClick(func() {
				if env.toggleFav != nil {
					env.toggleFav(sel)
				}
				if env.revSig != nil {
					bumpRev(env.revSig)
				}
			}).Style(
				s.Width(22), s.Height(22), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.TextColor(starCol),
				s.Hover(s.Background(s.Palette.SurfacePressed)),
			).Children(func() {
				ui.Icon(aiPickerIcon(svg)).Style(s.FontSize(14))
			})
		})
		if cur {
			ui.Icon(icons.Get("check")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true), s.Margin(0, 4, 0, 0))
		}
	})
}
