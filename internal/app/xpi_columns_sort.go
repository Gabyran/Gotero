//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gotero/internal/store"
)

const xpiasyncSortLimit = 20000

var xpiasyncSortTimeout = 30 * time.Second

var (
	xpiasyncSortSeq  atomic.Int64
	xpiasyncSortLive atomic.Int64
	xpiasyncCollOnce sync.Once
	xpiasyncColl     *collate.Collator
)

func xpiasyncCollator() *collate.Collator {
	xpiasyncCollOnce.Do(func() {
		xpiasyncColl = collate.New(language.Chinese, collate.Loose, collate.Numeric)
	})
	return xpiasyncColl
}

func xpiasyncNextSort() int64 {
	seq := xpiasyncSortSeq.Add(1)
	xpiasyncSortLive.Store(seq)
	return seq
}

func xpiasyncSortCurrent(seq int64) bool {
	return xpiasyncSortLive.Load() == seq
}

func (a *App) xpiasyncPluginKey() (string, string, bool) {
	if a.isDuplicates() {
		return "", "", false
	}
	pluginID, dataKey, ok := xcolsSplit(a.sort)
	if !ok {
		return "", "", false
	}
	for _, d := range a.xpiCols.defs {
		if d.PluginID == pluginID && d.DataKey == dataKey {
			return pluginID, dataKey, true
		}
	}
	return "", "", false
}

func (a *App) sortRowsByPlugin(rows []store.Row) bool {
	seq := xpiasyncNextSort()
	pluginID, dataKey, ok := a.xpiasyncPluginKey()
	if !ok {
		return false
	}
	n := len(rows)
	if n > xpiasyncSortLimit {
		n = xpiasyncSortLimit
	}
	if n == 0 {
		return true
	}
	ids := make([]int64, n)
	for i := 0; i < n; i++ {
		ids[i] = rows[i].ID
	}
	desc := a.desc
	a.bg(func() {
		vals, err := a.xpiasyncValues(pluginID, dataKey, ids)
		if err != nil {
			a.logf("插件列排序取值失败：%v", err)
			return
		}
		a.onUI(func() { a.xpiasyncApplySort(seq, n, vals, desc) })
	})
	return true
}

func (a *App) xpiasyncValues(pluginID, dataKey string, ids []int64) (map[int64]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), xpiasyncSortTimeout)
	defer cancel()
	if a.xpiCols.fetch != nil {
		return a.xpiCols.fetch(ctx, pluginID, dataKey, ids)
	}
	if a.xpi == nil {
		return nil, errors.New("xpi: 插件未运行")
	}
	return a.xpi.ColumnValues(ctx, pluginID, dataKey, ids)
}

func (a *App) xpiasyncApplySort(seq int64, n int, vals map[int64]string, desc bool) bool {
	if !xpiasyncSortCurrent(seq) {
		return false
	}
	if n > len(a.all) {
		n = len(a.all)
	}
	xpiasyncSortRows(a.all[:n], vals, desc)
	if a.srch.match != nil {
		rows := make([]store.Row, 0, len(a.items))
		for _, row := range a.all {
			if a.srch.match[row.ID] {
				rows = append(rows, row)
			}
		}
		a.setItems(rows)
	} else {
		a.setItems(a.all)
	}
	if a.selID != 0 {
		a.selDirty = true
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
	return true
}

func xpiasyncSortRows(rows []store.Row, vals map[int64]string, desc bool) {
	if len(rows) < 2 {
		return
	}
	coll := xpiasyncCollator()
	texts := make([]string, len(rows))
	empty := make([]bool, len(rows))
	nums := make([]float64, len(rows))
	numeric := true
	for i, r := range rows {
		v := strings.TrimSpace(vals[r.ID])
		texts[i] = v
		if v == "" {
			empty[i] = true
			continue
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			numeric = false
			continue
		}
		nums[i] = f
	}
	idx := make([]int, len(rows))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		x, y := idx[i], idx[j]
		if empty[x] {
			return false
		}
		if empty[y] {
			return true
		}
		c := 0
		if numeric {
			switch {
			case nums[x] < nums[y]:
				c = -1
			case nums[x] > nums[y]:
				c = 1
			}
		} else {
			c = coll.CompareString(texts[x], texts[y])
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
	sorted := make([]store.Row, len(rows))
	for i, at := range idx {
		sorted[i] = rows[at]
	}
	copy(rows, sorted)
}
