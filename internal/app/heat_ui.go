package app

import (
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/importer"
	"gotero/internal/store"
)

type heatSeg struct {
	from int
	secs int
}

func heatUnits(d store.ReadTimeDetail) []heatSeg {
	var out []heatSeg
	for _, u := range d.Units {
		if u.Kind != d.Kind || u.Secs <= 0 {
			continue
		}
		out = append(out, heatSeg{from: u.Unit, secs: u.Secs})
	}
	return out
}

func heatSegs(d store.ReadTimeDetail, n int) []heatSeg {
	units := heatUnits(d)
	if len(units) == 0 || n <= 0 {
		return nil
	}
	span := d.Total
	for _, u := range units {
		if u.from > span {
			span = u.from
		}
	}
	if span <= 0 {
		return nil
	}
	if n > span {
		n = span
	}
	out := make([]heatSeg, n)
	for i := range out {
		out[i].from = 1 + i*span/n
	}
	for _, u := range units {
		i := (u.from - 1) * n / span
		if i < 0 {
			i = 0
		}
		if i >= n {
			i = n - 1
		}
		out[i].secs += u.secs
	}
	return out
}

func heatPeak(segs []heatSeg) int {
	maxVal := 0
	for _, seg := range segs {
		if seg.secs > maxVal {
			maxVal = seg.secs
		}
	}
	return maxVal
}

func (a *App) heatTitleBand(t *ui.Theme, id int64, on bool) {
	c := ui.Current()
	h := a.heatUse()
	ui.Show(func() bool {
		h.rev.Get()
		a.sig().prefsRev.Get()
		if !a.heatEnabled() {
			return false
		}
		heat := a.heatOf(id)
		return heat.Secs > 0 && len(heat.Buckets) > 0 && heatSoftMax(heat) > 0
	}, func() {
		var box ui.Element
		ui.Effect(func() {
			h.rev.Get()
			a.sig().prefsRev.Get()
			a.sig().lookRev.Get()
			if box.Valid() {
				box.Repaint()
			}
		})
		box = ui.Box().Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(2), s.Bottom(2),
		).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
			heat := a.heatOf(id)
			softMax := heatSoftMax(heat)
			if softMax <= 0 || len(heat.Buckets) == 0 {
				return
			}
			th := c.Theme()
			col := a.heatColor(th)
			maxAlpha := heatMaxAlpha(col, th.Resolve(th.Background), h.strength)
			heatPaintBand(p, r, heat.Buckets, func(secs int) s.Color {
				return heatBandFill(th, col, maxAlpha, secs, softMax, on)
			})
		})
	})
}

func heatPaintBand(p *ui.Painter, r ui.Rect, buckets []int, fill func(secs int) s.Color) {
	if r.W <= 0 || r.H <= 0 || len(buckets) == 0 {
		return
	}
	scale := p.Scale()
	if scale <= 0 {
		scale = 1
	}
	edge := func(i int) float32 {
		x := r.X + r.W*float32(i)/float32(len(buckets))
		return float32(math.Round(float64(x*scale))) / scale
	}
	for i := 0; i < len(buckets); {
		col := fill(buckets[i])
		j := i + 1
		for j < len(buckets) && fill(buckets[j]) == col {
			j++
		}
		if col.A > 0 {
			x0, x1 := edge(i), edge(j)
			if x1 > x0 {
				p.Fill(ui.Rect{X: x0, Y: r.Y, W: x1 - x0, H: r.H}, col, 0)
			}
		}
		i = j
	}
}

func (a *App) heatTimeCell(t *ui.Theme, id int64, on bool) {
	c := ui.Current()
	h := a.heatUse()
	ui.Dynamic(func() {
		h.rev.Get()
		a.sig().prefsRev.Get()
		heat := a.heatOf(id)
		if heat.Secs <= 0 {
			return
		}
		fill := func() s.Color {
			if on {
				return s.Palette.AccentText
			}
			h.rev.Get()
			return a.heatColor(c.Theme())
		}
		track := marginStyle.SeparatorStrong
		num := s.Palette.TextMuted
		if on {
			track = s.Palette.AccentText.Alpha(0.30)
			num = s.Palette.AccentText
		}
		pct := float32(float64(heat.Secs) / heatReadTimeMaxSec * 100.0)
		if pct > 100 {
			pct = 100
		}
		if pct < 4 {
			pct = 4
		}
		hint := trf("共读了 %s", heatDuration(heat.Secs))
		if d, ok := a.heatDetailOf(heat.Item); ok {
			hint = heatHint(d)
		}
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Tooltip(hint).Label(tr("阅读时长") + " " + hint).Children(func() {
			ui.Box().Style(s.Width(42), s.Height(4), s.Radius(2), s.Background(track), s.NoShrink(true)).Children(func() {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(4), s.Radius(2),
					s.Width(s.Percent(pct)), s.Background(fill))
			})
			ui.Text(heatShortDuration(heat.Secs)).Style(s.FontSize(11), s.FontFeatures("tnum"), s.TextColor(num), s.NoShrink(true), s.SingleLine(true))
		})
	})
}

func (a *App) heatItems(d *store.Detail) []int64 {
	if d == nil {
		return nil
	}
	out := []int64{d.ID}
	for _, att := range d.Attachments {
		out = append(out, att.ID)
	}
	return out
}

func (a *App) heatBookDetail(d *store.Detail) (store.ReadTimeDetail, bool) {
	ids := a.heatItems(d)
	if len(ids) == 0 || a.st == nil {
		return store.ReadTimeDetail{}, false
	}
	if len(ids) == 1 {
		return a.heatDetailOf(ids[0])
	}
	h := a.heatUse()
	if rd, ok := h.book[d.ID]; ok {
		return rd, rd.Secs > 0
	}
	rd, ok := a.st.ReadTimeDetailMany(ids)
	if !ok {
		return store.ReadTimeDetail{}, false
	}
	h.book[d.ID] = rd
	return rd, true
}

func (a *App) heatInfoRow(t *ui.Theme, d *store.Detail) {
	h := a.heatUse()
	ui.Dynamic(func() {
		h.rev.Get()
		rd, ok := a.heatBookDetail(d)
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
			ui.Box().Style(s.Columns(s.Tracks(s.Fixed(infoLabelColWidth()), s.Fr(1))), s.GapX(spaceGroup), s.GapY(spaceTight)).Children(func() {
				ui.Text(tr("阅读时长")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.JustifySelf(s.End))
				if !ok || rd.Secs <= 0 {
					ui.Text(tr("还没有记录")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				isOpen := func() bool { return h.openIDSig.Get() == d.ID }
				ui.Row().Style(
					s.Gap(spaceTight), s.Align(s.Center),
					s.Dynamic(func() s.Attr {
						if isOpen() {
							return s.Background(s.Palette.SurfaceHover)
						}
						return s.Hover(s.Background(s.Palette.SurfaceHover))
					}),
				).Focusable().Label(tr("阅读时长详情")).Tooltip(tr("点开看每页读了多久")).OnClick(func() {
					if h.openIDSig.Peek() == d.ID {
						h.openID = 0
						h.openIDSig.Set(0)
					} else {
						h.openID = d.ID
						h.openIDSig.Set(d.ID)
					}
				}).Children(func() {
					ui.Text(heatDuration(rd.Secs)).Style(s.FontSize(12.5), s.SingleLine(true))
					ui.Text(heatLongestText(rd.Top, rd.Kind)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					ui.Icon(icons.Get("chevron-right")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Rotate(90))
				})
			})
			if ok && rd.Secs > 0 {
				ui.Show(func() bool { return h.openIDSig.Get() == d.ID }, func() {
					a.heatChart(rd)
				})
			}
		})
	})
}

func (a *App) heatChart(d store.ReadTimeDetail) {
	c := ui.Current()
	h := a.heatUse()
	units := heatUnits(d)
	if len(units) == 0 {
		return
	}
	maxVal := heatPeak(units)
	if maxVal <= 0 {
		return
	}
	span := d.Total
	for _, u := range units {
		if u.from > span {
			span = u.from
		}
	}
	if span <= 0 {
		return
	}
	var chartBox ui.Element
	ui.Effect(func() {
		h.rev.Get()
		a.sig().lookRev.Get()
		if chartBox.Valid() {
			chartBox.Repaint()
		}
	})
	ui.Column().Style(s.Gap(spaceTight), s.Padding(0, 0, spaceTight, 0)).Children(func() {
		chartBox = ui.Box().Style(
			s.Height(56), s.NoShrink(true), s.Radius(6),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
		).Tooltip(heatHint(d)).Draw(func(p *ui.Painter, r ui.Rect) {
			th := c.Theme()
			col := a.heatColor(th)
			base := r
			base.Y += 4
			base.H -= 8
			for _, u := range units {
				x := r.X + float32(u.from-1)/float32(span)*r.W
				w := r.W / float32(span)
				if w < 1.2 {
					w = 1.2
				}
				bh := base.H * float32(math.Sqrt(float64(u.secs)/float64(maxVal)))
				if bh < 1.5 {
					bh = 1.5
				}
				p.Fill(ui.Rect{X: x, Y: base.Y + base.H - bh, W: w, H: bh}, heatFill(th, col, u.secs, maxVal, false), 1)
			}
		})
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Text(heatUnitPos(1, d.Kind)).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text(heatUnitPos(span, d.Kind)).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) heatSidebarBar(t *ui.Theme, id int64, jump func(unit int)) bool {
	c := ui.Current()
	h := a.heatUse()
	d, ok := a.heatDetailOf(id)
	if !ok || d.Secs <= 0 {
		return false
	}
	segs := heatSegs(d, heatBarCount)
	if len(segs) == 0 {
		return false
	}
	maxVal := heatPeak(segs)
	ui.Column().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spacePair, spaceGroup, spacePair), s.Gap(spaceTight),
		s.BorderWidth(s.Pad(0, 0, 1, 0)), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("book-open")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("阅读热度")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Spacer()
			ui.Text(heatDuration(d.Secs)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Row().Style(s.Height(10), s.Gap(spaceLine)).Children(func() {
			for _, seg := range segs {
				seg := seg
				name := heatUnitPos(seg.from, d.Kind)
				ui.Box().Style(
					s.Height(10), s.Grow(1), s.Radius(2),
					s.Background(func() s.Color {
						h.rev.Get()
						th := c.Theme()
						return heatFill(th, a.heatColor(th), seg.secs, maxVal, false)
					}),
				).Focusable().Label(name).Tooltip(name + tr("，读了 ") + heatDuration(seg.secs)).OnClick(func() {
					jump(seg.from)
				})
			}
		})
	})
	return true
}

func (a *App) heatSettings() {
	h := a.heatUse()
	enabledSig := ui.NewSignal(a.heatEnabled())
	ui.Watch(func() int { return h.rev.Get() + a.sig().prefsRev.Get() }, func(int, int) {
		enabledSig.Set(a.heatEnabled())
	})
	ui.Checkbox(enabledSig, tr("记录每页读了多久，在标题背景画出整条阅读热力图")).
		Style(s.FontSize(settingsTextSize)).OnChange(func() {
		a.setHeatEnabled(enabledSig.Peek())
	})
	a.settingsHint(tr("时长只记在这台电脑的本地库里，不会上传，也不会跟着账号同步。窗口不在前台、切到别的标签页或者一分钟没动，都不计时。"))

	a.heatAppearanceSettings()

	if pending := importer.CountPendingEtherealNotes(a.st); pending > 0 {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			a.settingsHint(trf("检测到当前库里有 %d 条旧版 Ethereal Style 阅读记录。", pending))
			ui.Button(tr("导入 Ethereal Style 阅读记录")).Style(s.FontSize(settingsTextSize)).OnClick(a.heatImportLegacy)
		})
	}
	ui.Show(func() bool { return h.migrateMsgSig.Get() != "" }, func() {
		ui.Text(h.migrateMsgSig).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})

	ui.Dynamic(func() {
		h.rev.Get()
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			items, secs := a.st.ReadTimeTotal()
			if items <= 0 {
				a.settingsHint(tr("现在还没有阅读时长记录。"))
				return
			}
			a.settingsHint(trf("现在记着 %d 个条目、共 %s。", items, heatDuration(secs)))
			ui.Button(tr("清除全部阅读时长")).OnClick(a.heatClearAll)
		})
	})
	a.settingsHint(tr("想只清掉某一个条目，可以在条目上点右键选「清除阅读时长」。"))
}

func (a *App) heatAppearanceSettings() {
	c := ui.Current()
	h := a.heatUse()
	_ = a.heatColorSpec()
	strengthSig := ui.NewSignal(a.heatStrength())
	draftSig := ui.NewSignal(h.colorDraft)
	if h.colorDraft == "" {
		draftSig = ui.NewSignal(colorHex(a.heatColor(themeSnap(c))))
	}
	ui.Watch(func() int { return h.rev.Get() + a.sig().lookRev.Get() }, func(int, int) {
		strengthSig.Set(a.heatStrength())
		if h.colorDraft == "" {
			draftSig.Set(colorHex(a.heatColor(c.Theme())))
		}
	})

	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		a.settingsLabel(tr("热力图颜色："))
		for _, preset := range heatPresets {
			preset := preset
			name := tr(preset.Name)
			selected := func() bool {
				h.rev.Get()
				return a.heatColorSpec() == preset.Key
			}
			ui.ButtonBase().Style(
				s.Width(20), s.Height(20), s.Radius(10), s.NoShrink(true),
				s.Background(func() s.Color { return preset.pick(margin(c.Theme())) }),
				s.Dynamic(func() s.Attr {
					if selected() {
						return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Text))
					}
					return s.Of(s.BorderWidth(1), s.BorderColor(marginStyle.SeparatorStrong),
						s.Hover(s.BorderWidth(2), s.BorderColor(s.Palette.Text)))
				}),
			).Label(name).Tooltip(name + " " + colorHex(preset.pick(&marginLight))).OnClick(func() {
				a.setHeatColor(preset.Key)
			})
		}
		ui.TextInput(draftSig).OnChange(func() {
			draft := draftSig.Peek()
			h.colorDraft = draft
			if _, ok := normalizeHex(draft); ok {
				a.setHeatColor(draft)
			} else if len(strings.TrimPrefix(strings.TrimSpace(draft), "#")) >= 6 {
				a.setHeatColor(draft)
			} else {
				h.colorErr = ""
				h.colorErrSig.Set("")
			}
		}).Style(s.Width(92), s.FontSize(settingsTextSize), s.FontFeatures("tnum")).Label(tr("热力图颜色值"))
		ui.Button(tr("恢复默认")).Style(s.FontSize(settingsTextSize)).OnClick(a.resetHeatAppearance)
	})
	ui.Show(func() bool { return h.colorErrSig.Get() != "" }, func() {
		ui.Text(h.colorErrSig).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
	})

	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		a.settingsLabel(tr("热力图浓淡："))
		labels := make([]string, len(heatStrengths))
		for i, lvl := range heatStrengths {
			labels[i] = tr(lvl.Name)
		}
		ui.Segmented(strengthSig, labels...).Style(s.FontSize(settingsTextSize)).Label(tr("热力图浓淡")).OnChange(func() {
			a.setHeatStrength(strengthSig.Peek())
		})
	})
	a.settingsHint(tr("同一档浓淡下，换任何颜色最深的那页看起来都一样重。"))

	samples := []int{0, 40, 120, 340, 680, 900, 420, 180, 60, 0, 0, 210, 520, 150, 0, 0, 0, 0, 0, 0}
	soft := heatSoftMax(store.ReadTimeHeat{Secs: 3670, Span: len(samples), Peak: 900, Buckets: samples})
	var previewBand ui.Element
	ui.Effect(func() {
		h.rev.Get()
		a.sig().lookRev.Get()
		if previewBand.Valid() {
			previewBand.Repaint()
		}
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		a.settingsLabel(tr("效果预览："))
		ui.Box().Style(
			s.Width(280), s.Height(26), s.Radius(6),
			s.BorderWidth(1), s.BorderColor(marginStyle.Separator), s.Background(s.Palette.Background),
		).Children(func() {
			previewBand = ui.Box().Style(
				s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(2), s.Bottom(2),
			).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
				th := c.Theme()
				col := a.heatColor(th)
				maxAlpha := heatMaxAlpha(col, th.Resolve(th.Background), h.strength)
				heatPaintBand(p, r, samples, func(secs int) s.Color {
					return heatBandFill(th, col, maxAlpha, secs, soft, false)
				})
			})
			ui.Row().Style(
				s.Position(s.Absolute), s.Left(8), s.Right(8), s.Top(0), s.Bottom(0), s.Align(s.Center),
			).Children(func() {
				ui.Text("Historia del Pensamiento sobre Traducción").Style(s.FontSize(12), s.SingleLine(true))
			})
		})
	})
}
