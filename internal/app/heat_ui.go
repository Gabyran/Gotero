//go:build mygo_v0_pending

package app

import (
	"fmt"
	"math"
	"strings"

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
	max := 0
	for _, s := range segs {
		if s.secs > max {
			max = s.secs
		}
	}
	return max
}

func (a *App) heatTitleBand(c *ui.Context, t *ui.Theme, id int64, on bool) {
	if !a.heatEnabled() {
		return
	}
	heat := a.heatOf(id)
	if heat.Secs <= 0 || len(heat.Buckets) == 0 {
		return
	}
	softMax := heatSoftMax(heat)
	if softMax <= 0 {
		return
	}
	buckets := heat.Buckets
	col := a.heatColor(t)
	maxAlpha := heatMaxAlpha(col, t.Background, a.heatStrength())
	ui.Box(c).Absolute().Left(0).Right(0).Top(2).Bottom(2).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			heatPaintBand(p, r, buckets, func(secs int) ui.Color {
				return heatBandFill(t, col, maxAlpha, secs, softMax, on)
			})
		})
}

func heatPaintBand(p *ui.Painter, r ui.Rect, buckets []int, fill func(secs int) ui.Color) {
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

func (a *App) heatTimeCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	heat := a.heatOf(id)
	if heat.Secs <= 0 {
		return
	}
	fill := a.heatColor(t)
	track := margin(t).SeparatorStrong
	num := t.TextMuted
	if on {
		fill, track, num = t.AccentText, t.AccentText.Alpha(0.30), t.AccentText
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
	ui.Row(c).Gap(6).AlignItems(ui.Center).Tooltip(hint).Label(tr("阅读时长") + " " + hint).Children(func() {
		bar := ui.Box(c).Width(42).Height(4).Radius(2).Background(track).Shrink(0)
		bar.Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Height(4).Radius(2).WidthPercent(pct).Background(fill)
		})
		ui.Text(c, heatShortDuration(heat.Secs)).FontSize(11).FontFeatures("tnum").TextColor(num).Shrink(0).SingleLine()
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

func (a *App) heatInfoRow(c *ui.Context, t *ui.Theme, d *store.Detail) {
	rd, ok := a.heatBookDetail(d)
	ui.Grid(c).ColumnTracks(ui.Fixed(infoLabelColWidth()), ui.Fr(1)).GapX(10).GapY(5).Children(func() {
		ui.Text(c, tr("阅读时长")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
		if !ok || rd.Secs <= 0 {
			ui.Text(c, tr("还没有记录")).FontSize(12.5).TextColor(t.TextMuted)
			return
		}
		row := ui.Row(c).Gap(5).AlignItems(ui.Center).Focusable().
			Label(tr("阅读时长详情")).Tooltip(tr("点开看每页读了多久"))
		switch {
		case a.heatUse().openID == d.ID:
			row.Background(t.SurfaceHover)
		case row.Hovered():
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			ui.Text(c, heatDuration(rd.Secs)).FontSize(12.5).SingleLine()
			ui.Text(c, heatLongestText(rd.Top, rd.Kind)).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			ui.Icon(c, icons.Get("chevron-right")).FontSize(11).TextColor(t.TextMuted).Rotate(90)
		})
		if row.Clicked() {
			if a.heatUse().openID == d.ID {
				a.heatUse().openID = 0
			} else {
				a.heatUse().openID = d.ID
			}
		}
	})
	if a.heatUse().openID != d.ID || !ok || rd.Secs <= 0 {
		return
	}
	a.heatChart(c, t, rd)
}

func (a *App) heatChart(c *ui.Context, t *ui.Theme, d store.ReadTimeDetail) {
	units := heatUnits(d)
	if len(units) == 0 {
		return
	}
	max := heatPeak(units)
	if max <= 0 {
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
	col := a.heatColor(t)
	ui.Column(c).Gap(3).Padding(0, 0, 4, 0).Children(func() {
		ui.Box(c).Height(56).Shrink(0).Radius(6).Background(t.Surface).Border(1, margin(t).Separator).
			Tooltip(heatHint(d)).Draw(func(p *ui.Painter, r ui.Rect) {
			base := r
			base.Y += 4
			base.H -= 8
			for _, u := range units {
				x := r.X + float32(u.from-1)/float32(span)*r.W
				w := r.W / float32(span)
				if w < 1.2 {
					w = 1.2
				}
				h := base.H * float32(math.Sqrt(float64(u.secs)/float64(max)))
				if h < 1.5 {
					h = 1.5
				}
				p.Fill(ui.Rect{X: x, Y: base.Y + base.H - h, W: w, H: h}, heatFill(t, col, u.secs, max, false), 1)
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, heatUnitPos(1, d.Kind)).FontSize(10.5).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, heatUnitPos(span, d.Kind)).FontSize(10.5).TextColor(t.TextMuted)
		})
	})
}

func (a *App) heatSidebarBar(c *ui.Context, t *ui.Theme, id int64, jump func(unit int)) bool {
	d, ok := a.heatDetailOf(id)
	if !ok || d.Secs <= 0 {
		return false
	}
	segs := heatSegs(d, heatBarCount)
	if len(segs) == 0 {
		return false
	}
	max := heatPeak(segs)
	col := a.heatColor(t)
	ui.Column(c).Shrink(0).Padding(6, 10, 8, 10).Gap(5).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("book-open")).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, tr("阅读热度")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			ui.Text(c, heatDuration(d.Secs)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		ui.Row(c).Height(10).Gap(1).Children(func() {
			for i, s := range segs {
				name := heatUnitPos(s.from, d.Kind)
				cell := ui.Box(c.Key(fmt.Sprintf("heat-side-%d", i))).Height(10).Grow(1).Radius(2).Focusable().Background(heatFill(t, col, s.secs, max, false)).
					Label(name).Tooltip(name + tr("，读了 ") + heatDuration(s.secs))
				if cell.Clicked() {
					jump(s.from)
				}
			}
		})
	})
	return true
}

func (a *App) heatSettings(c *ui.Context) {
	t := c.Theme()
	on := a.heatEnabled()
	if ui.Checkbox(c.Key("heat-enabled"), &on, tr("记录每页读了多久，在标题背景画出整条阅读热力图")).FontSize(settingsTextSize).Changed() {
		a.setHeatEnabled(on)
	}
	a.settingsHint(c, tr("时长只记在这台电脑的本地库里，不会上传，也不会跟着账号同步。窗口不在前台、切到别的标签页或者一分钟没动，都不计时。"))

	a.heatAppearanceSettings(c, t)

	if pending := importer.CountPendingEtherealNotes(a.st); pending > 0 {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsHint(c, trf("检测到当前库里有 %d 条旧版 Ethereal Style 阅读记录。", pending))
			if ui.Button(c.Key("heat-import-ethereal"), tr("导入 Ethereal Style 阅读记录")).FontSize(settingsTextSize).Clicked() {
				a.heatImportLegacy()
			}
		})
	}
	if a.heat.migrateMsg != "" {
		ui.Text(c, a.heat.migrateMsg).FontSize(11).TextColor(t.TextMuted)
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		items, secs := a.st.ReadTimeTotal()
		if items <= 0 {
			a.settingsHint(c, tr("现在还没有阅读时长记录。"))
			return
		}
		a.settingsHint(c, trf("现在记着 %d 个条目、共 %s。", items, heatDuration(secs)))
		if ui.Button(c.Key("heat-clear-all"), tr("清除全部阅读时长")).Clicked() {
			a.heatClearAll()
		}
	})
	a.settingsHint(c, tr("想只清掉某一个条目，可以在条目上点右键选「清除阅读时长」。"))
}

func (a *App) heatAppearanceSettings(c *ui.Context, t *ui.Theme) {
	spec := a.heatColorSpec()
	col := a.heatColor(t)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("热力图颜色："))
		for _, preset := range heatPresets {
			pc := preset.pick(margin(t))
			name := tr(preset.Name)
			btn := ui.ButtonBase(c.Key("heat-preset-"+preset.Key)).Size(20, 20).Radius(10).Shrink(0).
				Background(pc).Label(name).Tooltip(name + " " + colorHex(pc))
			if spec == preset.Key || btn.Hovered() {
				btn.Border(2, t.Text)
			} else {
				btn.Border(1, margin(t).SeparatorStrong)
			}
			if btn.Clicked() {
				a.setHeatColor(preset.Key)
			}
		}
		draft := a.heat.colorDraft
		if draft == "" {
			draft = colorHex(col)
		}
		if ui.TextInput(c.Key("heat-color-hex"), &draft).Width(92).FontSize(settingsTextSize).FontFeatures("tnum").Label(tr("热力图颜色值")).Changed() {
			a.heat.colorDraft = draft
			if _, ok := normalizeHex(draft); ok {
				a.setHeatColor(draft)
			} else if len(strings.TrimPrefix(strings.TrimSpace(draft), "#")) >= 6 {
				a.setHeatColor(draft)
			} else {
				a.heat.colorErr = ""
			}
		}
		if ui.Button(c.Key("heat-color-reset"), tr("恢复默认")).FontSize(settingsTextSize).Clicked() {
			a.resetHeatAppearance()
		}
	})
	if a.heat.colorErr != "" {
		ui.Text(c, a.heat.colorErr).FontSize(11).TextColor(t.Danger)
	}

	strength := a.heatStrength()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("热力图浓淡："))
		labels := make([]string, len(heatStrengths))
		for i, s := range heatStrengths {
			labels[i] = tr(s.Name)
		}
		if ui.Segmented(c.Key("heat-strength"), &strength, labels...).FontSize(settingsTextSize).Label(tr("热力图浓淡")).Changed() {
			a.setHeatStrength(strength)
		}
	})
	a.settingsHint(c, tr("同一档浓淡下，换任何颜色最深的那页看起来都一样重。"))

	samples := []int{0, 40, 120, 340, 680, 900, 420, 180, 60, 0, 0, 210, 520, 150, 0, 0, 0, 0, 0, 0}
	soft := heatSoftMax(store.ReadTimeHeat{Secs: 3670, Span: len(samples), Peak: 900, Buckets: samples})
	maxAlpha := heatMaxAlpha(col, t.Background, strength)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("效果预览："))
		ui.Box(c).Width(280).Height(26).Radius(6).Border(1, margin(t).Separator).Background(t.Background).Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Top(2).Bottom(2).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				heatPaintBand(p, r, samples, func(secs int) ui.Color {
					return heatBandFill(t, col, maxAlpha, secs, soft, false)
				})
			})
			ui.Row(c).Absolute().Left(8).Right(8).Top(0).Bottom(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Historia del Pensamiento sobre Traducción").FontSize(12).SingleLine()
			})
		})
	})
}
