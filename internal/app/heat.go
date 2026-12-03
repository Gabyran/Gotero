package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/importer"
	"gotero/internal/reader"
	"gotero/internal/store"
)

const (
	prefHeatOn      = "reader.readTimeHeat"
	prefHeatColor   = "reader.readTimeHeatColor"
	prefHeatOpacity = "reader.readTimeHeatOpacity"

	heatTimeKind = "readTime"

	defaultHeatColor   = "#ffc6d3"
	defaultHeatOpacity = float32(0.70)
	heatSoftFloorSecs  = 60.0
	heatReadTimeMaxSec = 600.0

	heatTickEvery   = time.Second
	heatIdleWindow  = 60 * time.Second
	heatSaveSeconds = 15
	heatStayLimit   = 30 * 60.0
	heatStepMax     = 3 * time.Second
	heatBuckets     = 120
	heatBarCount    = 30
)

type heatColorPreset struct {
	Name string
	Hex  string
}

var heatColorPresets = []heatColorPreset{
	{Name: "柔粉", Hex: "#ffc6d3"},
	{Name: "海青", Hex: "#62b6b7"},
	{Name: "雾蓝", Hex: "#60a5fa"},
	{Name: "薄荷", Hex: "#34d399"},
	{Name: "琥珀", Hex: "#f59e0b"},
	{Name: "薰衣草", Hex: "#a78bfa"},
}

type heatPos struct {
	key   string
	item  int64
	kind  string
	unit  int
	total int
	sig   string
}

type heatWrite struct {
	item  int64
	kind  string
	unit  int
	total int
	day   string
}

type heatState struct {
	loaded bool
	on     bool

	colorLoaded bool
	colorHex    string
	colorDraft  string
	colorErr    string

	opLoaded bool
	opacity  float32

	migrateMsg string

	key   string
	item  int64
	kind  string
	unit  int
	total int
	sig   string
	last  time.Time
	act   time.Time
	stay  float64

	pending map[heatWrite]float64
	pend    float64

	byRow  map[int64]store.ReadTimeHeat
	byAtt  map[int64]store.ReadTimeHeat
	detail map[int64]store.ReadTimeDetail
	book   map[int64]store.ReadTimeDetail
	ids    map[string]int64
	openID int64
}

func (a *App) heatUse() *heatState {
	h := &a.heat
	if h.byRow == nil {
		h.byRow = map[int64]store.ReadTimeHeat{}
	}
	if h.byAtt == nil {
		h.byAtt = map[int64]store.ReadTimeHeat{}
	}
	if h.detail == nil {
		h.detail = map[int64]store.ReadTimeDetail{}
	}
	if h.ids == nil {
		h.ids = map[string]int64{}
	}
	if h.book == nil {
		h.book = map[int64]store.ReadTimeDetail{}
	}
	return h
}

func (a *App) heatEnabled() bool {
	if a.st == nil {
		return false
	}
	h := &a.heat
	if !h.loaded {
		h.loaded = true
		h.on = a.st.PrefBool(prefHeatOn, true)
	}
	return h.on
}

func (a *App) setHeatEnabled(on bool) {
	if a.st == nil {
		return
	}
	a.heat.loaded, a.heat.on = true, on
	a.setBoolPref(prefHeatOn, on)
	if !on {
		a.heatLeave()
	}
	a.invalidate()
}

func (a *App) heatColorHex() string {
	h := &a.heat
	if !h.colorLoaded {
		h.colorLoaded = true
		h.colorHex = defaultHeatColor
		if a.st != nil {
			if raw := strings.TrimSpace(a.st.Pref(prefHeatColor, "")); raw != "" {
				if hex, ok := reader.ParseAnnotColorHex(raw); ok {
					h.colorHex = hex
				}
			}
		}
		h.colorDraft = h.colorHex
	}
	if h.colorHex == "" {
		return defaultHeatColor
	}
	return h.colorHex
}

func (a *App) setHeatColor(raw string) bool {
	hex, ok := reader.ParseAnnotColorHex(raw)
	if !ok {
		a.heat.colorErr = "请输入 #RRGGBB 格式的颜色值（例如 #ffc6d3）"
		return false
	}
	a.heat.colorLoaded = true
	a.heat.colorHex = hex
	a.heat.colorDraft = hex
	a.heat.colorErr = ""
	if a.st != nil {
		if err := a.st.SetPref(prefHeatColor, hex); err != nil {
			a.heat.colorErr = err.Error()
			return false
		}
	}
	a.invalidate()
	return true
}

func (a *App) heatOpacity() float32 {
	h := &a.heat
	if !h.opLoaded {
		h.opLoaded = true
		h.opacity = defaultHeatOpacity
		if a.st != nil {
			if raw := strings.TrimSpace(a.st.Pref(prefHeatOpacity, "")); raw != "" {
				if f, err := strconv.ParseFloat(raw, 64); err == nil && f >= 0.15 && f <= 1.0 {
					h.opacity = float32(f)
				}
			}
		}
	}
	if h.opacity < 0.15 {
		return defaultHeatOpacity
	}
	if h.opacity > 1 {
		return 1
	}
	return h.opacity
}

func (a *App) setHeatOpacity(v float32) {
	if v < 0.15 {
		v = 0.15
	}
	if v > 1 {
		v = 1
	}
	a.heat.opLoaded = true
	a.heat.opacity = v
	if a.st != nil {
		_ = a.st.SetPref(prefHeatOpacity, strconv.FormatFloat(float64(v), 'f', 2, 64))
	}
	a.invalidate()
}

func (a *App) resetHeatAppearance() {
	a.setHeatColor(defaultHeatColor)
	a.setHeatOpacity(defaultHeatOpacity)
}

func heatSoftMax(h store.ReadTimeHeat) float64 {
	span := h.Span
	if span < 1 {
		span = h.Total
	}
	if span < len(h.Buckets) {
		span = len(h.Buckets)
	}
	if span < 1 {
		span = 1
	}
	peak := h.Peak
	for _, b := range h.Buckets {
		if b > peak {
			peak = b
		}
	}
	mean := float64(h.Secs) / float64(span)
	soft := mean + (float64(peak)-mean)*0.5
	if soft < heatSoftFloorSecs {
		soft = heatSoftFloorSecs
	}
	return soft
}

func heatOwner(r store.ReadTimeHeat) int64 {
	if r.Parent != 0 {
		return r.Parent
	}
	return r.Item
}

func (a *App) loadHeat(rows []store.Row) {
	if a.st == nil || !a.heatEnabled() {
		return
	}
	ids := make([]int64, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, r := range rows {
		if seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		ids = append(ids, r.ID)
	}
	for id, k := range a.kid {
		if seen[id] || !seen[k.Parent] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	h := a.heatUse()
	byRow := make(map[int64]store.ReadTimeHeat, len(rows))
	byAtt := make(map[int64]store.ReadTimeHeat, len(ids))
	if len(ids) == 0 {
		h.byRow, h.byAtt = byRow, byAtt
		return
	}
	recs, err := a.st.ReadTimeBatch(ids, heatBuckets)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	for _, r := range recs {
		byAtt[r.Item] = r
		owner := heatOwner(r)
		if !seen[owner] {
			continue
		}
		if cur, ok := byRow[owner]; ok && cur.Secs >= r.Secs {
			continue
		}
		byRow[owner] = r
	}
	h.byRow, h.byAtt = byRow, byAtt
}

func heatFromDetail(id int64, d store.ReadTimeDetail, buckets int) store.ReadTimeHeat {
	if buckets < 1 {
		buckets = 1
	}
	span := d.Total
	units := 0
	peak := 0
	for _, u := range d.Units {
		if u.Kind != d.Kind || u.Secs <= 0 {
			continue
		}
		units++
		if u.Unit > span {
			span = u.Unit
		}
		if u.Secs > peak {
			peak = u.Secs
		}
	}
	if span < 1 {
		span = 1
	}
	nb := span
	if nb > buckets {
		nb = buckets
	}
	h := store.ReadTimeHeat{
		Item:    id,
		Parent:  d.Parent,
		Kind:    d.Kind,
		Secs:    d.Secs,
		Total:   d.Total,
		Span:    span,
		Peak:    peak,
		Units:   units,
		Buckets: make([]int, nb),
	}
	for _, u := range d.Units {
		if u.Kind != d.Kind || u.Secs <= 0 {
			continue
		}
		b := (u.Unit - 1) * nb / span
		if b < 0 {
			b = 0
		}
		if b >= nb {
			b = nb - 1
		}
		if u.Secs > h.Buckets[b] {
			h.Buckets[b] = u.Secs
		}
	}
	return h
}

func (a *App) heatDetailOf(id int64) (store.ReadTimeDetail, bool) {
	if a.st == nil || id == 0 {
		return store.ReadTimeDetail{}, false
	}
	h := a.heatUse()
	if d, ok := h.detail[id]; ok {
		return d, true
	}
	d, ok := a.st.ReadTimeDetail(id)
	if !ok {
		delete(h.detail, id)
		return store.ReadTimeDetail{}, false
	}
	h.detail[id] = d
	return d, true
}

func (a *App) heatRefresh(id int64) {
	if a.st == nil || id == 0 {
		return
	}
	h := a.heatUse()
	d, ok := a.st.ReadTimeDetail(id)
	if !ok {
		delete(h.detail, id)
		delete(h.byAtt, id)
		return
	}
	h.detail[id] = d
	delete(h.book, id)
	if d.Parent != 0 {
		delete(h.book, d.Parent)
	}
	heat := heatFromDetail(id, d, heatBuckets)
	h.byAtt[id] = heat
	owner := heatOwner(heat)
	if cur, ok := h.byRow[owner]; !ok || cur.Secs < heat.Secs {
		h.byRow[owner] = heat
	}
}

func (a *App) heatOf(id int64) store.ReadTimeHeat {
	if id == 0 {
		return store.ReadTimeHeat{}
	}
	if r, ok := a.heat.byRow[id]; ok {
		return r
	}
	return a.heat.byAtt[id]
}

func (a *App) heatSortValue(id int64) string {
	secs := a.heatOf(id).Secs
	if secs <= 0 {
		return ""
	}
	return fmt.Sprintf("%010d", secs)
}

func heatShortDuration(secs int) string {
	if secs <= 0 {
		return ""
	}
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%.1fm", float64(secs)/60.0)
	}
	return fmt.Sprintf("%.1fh", float64(secs)/3600.0)
}

func heatDuration(secs int) string {
	if secs <= 0 {
		return tr("0 秒")
	}
	if secs < 60 {
		return trf("%d 秒", secs)
	}
	hours, minutes := secs/3600, secs%3600/60
	if hours == 0 {
		return trf("%d 分钟", minutes)
	}
	if minutes == 0 {
		return trf("%d 小时", hours)
	}
	return trf("%d 小时 %d 分", hours, minutes)
}

func heatUnitPos(unit int, kind string) string {
	switch kind {
	case store.ReadTimeKindChapter:
		return trf("第 %d 章", unit)
	case store.ReadTimeKindSegment:
		return trf("第 %d 段", unit)
	}
	return trf("第 %d 页", unit)
}

func heatLongestText(top int, kind string) string {
	switch kind {
	case store.ReadTimeKindChapter:
		return trf("最久是在第 %d 章", top)
	case store.ReadTimeKindSegment:
		return trf("最久是在第 %d 段", top)
	}
	return trf("最久是在第 %d 页", top)
}

func heatHint(d store.ReadTimeDetail) string {
	if d.Secs <= 0 {
		return tr("还没记录阅读时长")
	}
	if d.Top <= 0 {
		return tr("共读了 ") + heatDuration(d.Secs)
	}
	switch d.Kind {
	case store.ReadTimeKindChapter:
		return trf("共读了 %s，最久的是第 %d 章", heatDuration(d.Secs), d.Top)
	case store.ReadTimeKindSegment:
		return trf("共读了 %s，最久的是第 %d 段", heatDuration(d.Secs), d.Top)
	}
	return trf("共读了 %s，最久的是第 %d 页", heatDuration(d.Secs), d.Top)
}

func (a *App) heatKeyID(libID int, key string) int64 {
	if a.st == nil || key == "" {
		return 0
	}
	h := a.heatUse()
	k := strconv.Itoa(libID) + ":" + key
	if id, ok := h.ids[k]; ok {
		return id
	}
	id, err := a.st.ItemIDByKey(libID, key)
	if err != nil {
		return 0
	}
	if id == 0 {
		return 0
	}
	h.ids[k] = id
	return id
}

func (a *App) heatTouch(ev ui.InputEvent) {
	if ev.Kind == ui.InputPointerMove {
		return
	}
	at := ev.Time
	if at.IsZero() {
		at = time.Now()
	}
	a.heatUse().act = at
}

func (a *App) heatEnter(now time.Time, p heatPos) {
	h := a.heatUse()
	if h.key != p.key || h.item != p.item {
		h.key, h.item, h.kind, h.unit, h.total, h.sig = p.key, p.item, p.kind, p.unit, p.total, p.sig
		h.last, h.act, h.stay = now, now, 0
		return
	}
	if p.sig != h.sig || p.unit != h.unit {
		h.act = now
	}
	if p.unit != h.unit {
		h.stay = 0
	}
	h.kind, h.unit, h.total, h.sig = p.kind, p.unit, p.total, p.sig
}

func (a *App) heatAdvance(now time.Time, counting bool) {
	h := &a.heat
	if h.last.IsZero() {
		h.last = now
		return
	}
	dt := now.Sub(h.last)
	h.last = now
	if !counting || dt <= 0 {
		return
	}
	if dt > heatStepMax {
		dt = heatStepMax
	}
	secs := dt.Seconds()
	if left := heatStayLimit - h.stay; secs > left {
		secs = left
	}
	if secs <= 0 {
		return
	}
	h.stay += secs
	if h.pending == nil {
		h.pending = map[heatWrite]float64{}
	}
	w := heatWrite{item: h.item, kind: h.kind, unit: h.unit, total: h.total, day: now.Format(store.ReadTimeDayFormat)}
	h.pending[w] += secs
	h.pend += secs
}

func (a *App) heatTick(c *ui.Context, p heatPos) {
	if a.st == nil || p.key == "" || p.item == 0 {
		return
	}
	now := c.Now()
	a.heatEnter(now, p)
	h := &a.heat
	counting := a.heatEnabled() && c.WindowActive() && !c.WindowHidden() &&
		now.Sub(h.act) < heatIdleWindow && h.stay < heatStayLimit
	a.heatAdvance(now, counting)
	if h.pend >= heatSaveSeconds {
		a.heatFlush()
	}
	if !counting {
		return
	}
	c.After(heatTickEvery)
}

func (a *App) heatFlush() {
	h := a.heatUse()
	if len(h.pending) == 0 || a.st == nil {
		return
	}
	touched := map[int64]bool{}
	for w, v := range h.pending {
		secs := int(v)
		if secs <= 0 {
			continue
		}
		if err := a.st.AddReadTime(store.ReadTimeWrite{Item: w.item, Kind: w.kind, Unit: w.unit, Total: w.total, Day: w.day, Secs: secs}); err != nil {
			h.pending[w] = 0
			h.pend -= v
			delete(h.pending, w)
			continue
		}
		h.pending[w] = v - float64(secs)
		h.pend -= float64(secs)
		touched[w.item] = true
		if h.pending[w] <= 0 {
			delete(h.pending, w)
		}
	}
	if h.pend < 0 {
		h.pend = 0
	}
	for id := range touched {
		a.heatRefresh(id)
	}
	if len(touched) > 0 {
		a.invalidate()
	}
}

func (a *App) heatLeave() {
	a.heatFlush()
	h := &a.heat
	h.key, h.item, h.kind, h.unit, h.total, h.sig = "", 0, "", 0, 0, ""
	h.last, h.act, h.stay = time.Time{}, time.Time{}, 0
}

func (a *App) heatClear(ids []int64) {
	if a.st == nil || len(ids) == 0 {
		return
	}
	n, err := a.st.ClearReadTime(ids)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if n == 0 {
		a.setStatus("这些条目还没有阅读时长")
		return
	}
	h := a.heatUse()
	h.detail = map[int64]store.ReadTimeDetail{}
	h.book = map[int64]store.ReadTimeDetail{}
	h.byAtt = map[int64]store.ReadTimeHeat{}
	h.byRow = map[int64]store.ReadTimeHeat{}
	h.openID = 0
	if h.item != 0 {
		a.heatLeave()
	}
	a.setStatus(fmt.Sprintf("已清除 %d 个条目的阅读时长", len(ids)))
	a.heatReload()
}

func (a *App) heatClearAll() {
	if a.st == nil {
		return
	}
	n, err := a.st.ClearAllReadTime()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if n == 0 {
		a.setStatus("还没有任何阅读时长记录")
		return
	}
	h := a.heatUse()
	h.detail = map[int64]store.ReadTimeDetail{}
	h.book = map[int64]store.ReadTimeDetail{}
	h.byAtt = map[int64]store.ReadTimeHeat{}
	h.byRow = map[int64]store.ReadTimeHeat{}
	h.openID = 0
	a.heatLeave()
	a.setStatus(fmt.Sprintf("已清除 %d 个条目的阅读时长", n))
	a.heatReload()
}

func (a *App) heatImportLegacy() {
	if a.st == nil {
		return
	}
	rep, err := importer.ImportEtherealReadingData(a.st, "", "")
	if err != nil {
		a.heat.migrateMsg = err.Error()
		a.invalidate()
		return
	}
	h := a.heatUse()
	h.detail = map[int64]store.ReadTimeDetail{}
	h.book = map[int64]store.ReadTimeDetail{}
	h.byAtt = map[int64]store.ReadTimeHeat{}
	h.byRow = map[int64]store.ReadTimeHeat{}
	a.load()
	if rep.ReadTimeItems == 0 && rep.ProgressItems == 0 {
		h.migrateMsg = "没有新的 Ethereal Style 阅读记录需要导入。"
	} else {
		h.migrateMsg = fmt.Sprintf("已导入 %d 条阅读热力图、%d 条阅读进度。", rep.ReadTimeItems, rep.ProgressItems)
	}
	a.invalidate()
}

func (a *App) heatReload() {
	if a.st == nil || !a.heatEnabled() {
		a.invalidate()
		return
	}
	a.loadHeat(a.items)
	a.invalidate()
}

func (a *App) heatMenuItems(b *itemMenuBuild, ids []int64) {
	if len(ids) == 0 {
		return
	}
	if b.Item("清除阅读时长").Chosen() {
		a.afterBuild(func() { a.heatClear(ids) })
	}
}
