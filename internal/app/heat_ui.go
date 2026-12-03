package app

import (
	"fmt"
	"math"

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

func heatBaseColor(hex string, t *ui.Theme, hot bool) ui.Color {
	if hot {
		return t.AccentText
	}
	if hex != "" {
		return ui.Hex(hex)
	}
	return t.Accent
}

func heatBandFill(t *ui.Theme, hex string, opacity float32, secs int, softMax float64, hot bool) ui.Color {
	if secs <= 0 || softMax <= 0 {
		return ui.Transparent
	}
	f := float32(float64(secs) / softMax)
	if f > 1 {
		f = 1
	}
	base := heatBaseColor(hex, t, hot)
	if hot {
		a := float32(0.08) + 0.24*f
		return base.Alpha(a)
	}
	scale := opacity
	if t.Dark {
		scale *= 0.62
	}
	a := scale * f
	if a < 0.08 {
		a = 0.08
	}
	if a > 0.95 {
		a = 0.95
	}
	return base.Alpha(a)
}

func heatFill(t *ui.Theme, hex string, secs, max int, hot bool) ui.Color {
	base := heatBaseColor(hex, t, hot)
	if secs <= 0 || max <= 0 {
		return ui.Transparent
	}
	f := float32(secs) / float32(max)
	if f > 1 {
		f = 1
	}
	if t.Dark {
		return base.Alpha(0.28 + 0.62*f)
	}
	return base.Alpha(0.22 + 0.68*f)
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
	hex := a.heatColorHex()
	opacity := a.heatOpacity()
	ui.Box(c).Absolute().Left(0).Right(0).Top(2).Bottom(2).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			w := r.W / float32(len(buckets))
			for i, secs := range buckets {
				if secs <= 0 {
					continue
				}
				col := heatBandFill(t, hex, opacity, secs, softMax, on)
				x := r.X + float32(i)*w
				bw := w + 0.5
				if x+bw > r.X+r.W {
					bw = r.X + r.W - x
				}
				if bw <= 0 {
					continue
				}
				p.Fill(ui.Rect{X: x, Y: r.Y, W: bw, H: r.H}, col, 0)
			}
		})
}

func (a *App) heatTimeCell(c *ui.Context, t *ui.Theme, id int64, on bool) {
	heat := a.heatOf(id)
	if heat.Secs <= 0 {
		return
	}
	hex := a.heatColorHex()
	fill := ui.Hex(hex)
	track := fill.Alpha(0.24)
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
	hint := "共读了 " + heatDuration(heat.Secs)
	if d, ok := a.heatDetailOf(heat.Item); ok {
		hint = heatHint(d)
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Tooltip(hint).Label("阅读时长 " + hint).Children(func() {
		bar := ui.Box(c).Width(42).Height(4).Radius(2).Background(track).Shrink(0)
		bar.Children(func() {
			ui.Box(c).Absolute().Left(0).Top(0).Height(4).Radius(2).WidthPercent(pct).Background(fill)
		})
		ui.Text(c, heatShortDuration(heat.Secs)).FontSize(10.5).TextColor(num).Shrink(0).SingleLine()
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
	hex := a.heatColorHex()
	ui.Column(c).Gap(3).Padding(0, 0, 4, 0).Children(func() {
		ui.Box(c).Height(56).Shrink(0).Radius(4).Background(t.Surface).Border(1, t.Border).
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
				p.Fill(ui.Rect{X: x, Y: base.Y + base.H - h, W: w, H: h}, heatFill(t, hex, u.secs, max, false), 1)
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
	hex := a.heatColorHex()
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
				cell := ui.Box(c.Key(fmt.Sprintf("heat-side-%d", i))).Height(10).Grow(1).Radius(2).Focusable().Background(heatFill(t, hex, s.secs, max, false)).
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

	// Color customization row: presets + hex input + reset
	curHex := a.heatColorHex()
	if a.heat.colorDraft == "" {
		a.heat.colorDraft = curHex
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("热力图颜色："))
		for _, preset := range heatColorPresets {
			active := curHex == preset.Hex
			btn := ui.ButtonBase(c.Key("heat-preset-"+preset.Hex)).Size(20, 20).Radius(10).
				Background(ui.Hex(preset.Hex)).Label("热力图颜色 " + preset.Name).Tooltip(preset.Name + " " + preset.Hex)
			if active {
				btn.Border(2, t.Text)
			} else {
				btn.Border(1, t.Border)
			}
			if btn.Clicked() {
				a.setHeatColor(preset.Hex)
			}
		}
		ui.Box(c).Size(16, 16).Radius(4).Background(ui.Hex(curHex)).Border(1, t.Border)
		if ui.TextInput(c.Key("heat-color-hex"), &a.heat.colorDraft).Width(92).FontSize(settingsTextSize).Label(tr("热力图颜色值")).Changed() {
			a.setHeatColor(a.heat.colorDraft)
		}
		if ui.Button(c.Key("heat-color-reset"), tr("恢复默认")).FontSize(settingsTextSize).Clicked() {
			a.resetHeatAppearance()
		}
	})
	if a.heat.colorErr != "" {
		ui.Text(c, a.heat.colorErr).FontSize(11).TextColor(t.Danger)
	}

	// Opacity row
	opOpts := []struct {
		Label string
		Value float32
	}{
		{"40%（淡）", 0.40},
		{"55%（柔和）", 0.55},
		{"70%（推荐）", 0.70},
		{"85%（浓）", 0.85},
		{"100%（鲜明）", 1.00},
	}
	curOp := a.heatOpacity()
	opLabels := make([]string, len(opOpts))
	shownOp := fmt.Sprintf("%d%%", int(math.Round(float64(curOp)*100)))
	matched := false
	for i, o := range opOpts {
		opLabels[i] = o.Label
		if math.Abs(float64(curOp-o.Value)) < 0.03 {
			shownOp = o.Label
			matched = true
		}
	}
	if !matched {
		opLabels = append([]string{shownOp}, opLabels...)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("热力图透明度："))
		if ui.Select(c.Key("heat-opacity"), &shownOp, opLabels).Width(150).FontSize(settingsTextSize).Label(tr("热力图透明度")).Changed() {
			for _, o := range opOpts {
				if o.Label == shownOp {
					a.setHeatOpacity(o.Value)
					break
				}
			}
		}
	})

	// Live preview bar
	previewSamples := []int{0, 40, 120, 340, 680, 900, 420, 180, 60, 0, 0, 210, 520, 150, 0, 0, 0, 0, 0, 0}
	previewHeat := store.ReadTimeHeat{Secs: 3670, Span: len(previewSamples), Peak: 900, Buckets: previewSamples}
	previewSoft := heatSoftMax(previewHeat)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("效果预览："))
		box := ui.Box(c).Width(280).Height(26).Radius(4).Border(1, t.Border).Background(t.Surface)
		box.Children(func() {
			ui.Box(c).Absolute().Left(0).Right(0).Top(2).Bottom(2).PassThrough().Draw(func(p *ui.Painter, r ui.Rect) {
				w := r.W / float32(len(previewSamples))
				for i, secs := range previewSamples {
					if secs <= 0 {
						continue
					}
					col := heatBandFill(t, curHex, curOp, secs, previewSoft, false)
					p.Fill(ui.Rect{X: r.X + float32(i)*w, Y: r.Y, W: w + 0.5, H: r.H}, col, 0)
				}
			})
			ui.Row(c).Absolute().Left(8).Right(8).Top(0).Bottom(0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Historia del Pensamiento sobre Traducción").FontSize(12).SingleLine()
			})
		})
	})

	// Legacy Ethereal Style one-click migration if pending notes exist in already-migrated DB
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
