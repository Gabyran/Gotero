package app

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const heatBandHeight = 6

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

func heatFill(t *ui.Theme, secs, max int, hot bool) ui.Color {
	base := t.Accent
	if hot {
		base = t.AccentText
	}
	if secs <= 0 || max <= 0 {
		return ui.Transparent
	}
	f := float32(secs) / float32(max)
	if f > 1 {
		f = 1
	}
	if t.Dark {
		return base.Alpha(0.26 + 0.62*f)
	}
	return base.Alpha(0.16 + 0.56*f)
}

func (a *App) heatTitleBand(c *ui.Context, t *ui.Theme, id int64, on bool) {
	heat := a.heatOf(id)
	if heat.Secs <= 0 || len(heat.Buckets) == 0 {
		return
	}
	max := 0
	for _, b := range heat.Buckets {
		if b > max {
			max = b
		}
	}
	if max <= 0 {
		return
	}
	buckets := heat.Buckets
	ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(heatBandHeight).PassThrough().
		Draw(func(p *ui.Painter, r ui.Rect) {
			w := r.W / float32(len(buckets))
			for i, secs := range buckets {
				if secs <= 0 {
					continue
				}
				col := heatFill(t, secs, max, on)
				p.Fill(ui.Rect{X: r.X + float32(i)*w, Y: r.Y, W: w + 0.5, H: r.H}, col, 0)
			}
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
			ui.Text(c, fmt.Sprintf("最久是在第 %d %s", rd.Top, heatUnitName(rd.Kind))).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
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
	ui.Column(c).Gap(3).Padding(0, 0, 4, 0).Children(func() {
		ui.Box(c).Height(56).Shrink(0).Radius(4).Background(t.Surface).Border(1, t.Border).
			Tooltip(heatHint(d)).Draw(func(p *ui.Painter, r ui.Rect) {
			base := r
			base.Y += 4
			base.H -= 8
			for _, u := range units {
				x := r.X + float32(u.from-1)/float32(span)*r.W
				w := r.W / float32(span)
				if w < 1 {
					w = 1
				}
				h := base.H * float32(math.Sqrt(float64(u.secs)/float64(max)))
				if h < 1.5 {
					h = 1.5
				}
				p.Fill(ui.Rect{X: x, Y: base.Y + base.H - h, W: w, H: h}, heatFill(t, u.secs, max, false), 1)
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("第 1 %s", heatUnitName(d.Kind))).FontSize(10.5).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("第 %d %s", span, heatUnitName(d.Kind))).FontSize(10.5).TextColor(t.TextMuted)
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
	ui.Column(c).Shrink(0).Padding(6, 10, 8, 10).Gap(5).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("book-open")).FontSize(11).TextColor(t.TextMuted)
			ui.Text(c, "阅读热度").FontSize(11).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			ui.Text(c, heatDuration(d.Secs)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		ui.Row(c).Height(10).Gap(1).Children(func() {
			for _, s := range segs {
				name := fmt.Sprintf("第 %d %s", s.from, heatUnitName(d.Kind))
				cell := ui.Box(c).Height(10).Grow(1).Radius(2).Focusable().Background(heatFill(t, s.secs, max, false)).
					Label(name).Tooltip(name + "，读了 " + heatDuration(s.secs))
				if cell.Clicked() {
					jump(s.from)
				}
			}
		})
	})
	return true
}

func (a *App) heatSettings(c *ui.Context) {
	on := a.heatEnabled()
	if ui.Checkbox(c, &on, tr("记录每页读了多久，在标题下画出阅读热度")).FontSize(settingsTextSize).Changed() {
		a.setHeatEnabled(on)
	}
	a.settingsHint(c, tr("时长只记在这台电脑的本地库里，不会上传，也不会跟着账号同步。窗口不在前台、切到别的标签页或者一分钟没动，都不计时。"))
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		items, secs := a.st.ReadTimeTotal()
		if items <= 0 {
			a.settingsHint(c, tr("现在还没有阅读时长记录。"))
			return
		}
		a.settingsHint(c, trf("现在记着 %d 个条目、共 %s。", items, heatDuration(secs)))
		if ui.Button(c, tr("清除全部阅读时长")).Clicked() {
			a.heatClearAll()
		}
	})
	a.settingsHint(c, tr("想只清掉某一个条目，可以在条目上点右键选「清除阅读时长」。"))
}
